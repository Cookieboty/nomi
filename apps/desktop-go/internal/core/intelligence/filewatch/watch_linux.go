//go:build linux

package filewatch

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Watcher watches project roots via inotify and fires file:changed with debouncing.
type Watcher struct {
	roots RootsFunc
	deb   *debounce

	mu       sync.Mutex
	fd       int
	wdToPath map[int]string
	pathToWd map[string]int
	rootOf   map[string]string // watched dir -> project root (for depth)
	stop     chan struct{}
	done     chan struct{}
	started  bool
}

// New builds a watcher. Call Start to begin; Stop to tear down.
func New(roots RootsFunc, fire FireFunc) *Watcher {
	if roots == nil {
		roots = func() []string { return nil }
	}
	return &Watcher{
		roots:    roots,
		deb:      newDebounce(fire),
		fd:       -1,
		wdToPath: map[int]string{},
		pathToWd: map[string]int{},
		rootOf:   map[string]string{},
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// Start opens inotify and begins watching. Idempotent.
func (w *Watcher) Start() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started {
		return nil
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return err
	}
	w.fd = fd
	w.started = true
	go w.loop()
	w.resyncLocked()
	return nil
}

// Stop closes inotify and waits for the loop to exit.
func (w *Watcher) Stop() {
	w.mu.Lock()
	if !w.started {
		w.mu.Unlock()
		return
	}
	select {
	case <-w.stop:
	default:
		close(w.stop)
	}
	fd := w.fd
	w.mu.Unlock()
	if fd >= 0 {
		_ = unix.Close(fd)
	}
	<-w.done
}

// Resync refreshes watches from the current roots snapshot.
func (w *Watcher) Resync() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.started {
		return
	}
	w.resyncLocked()
}

func (w *Watcher) resyncLocked() {
	wanted := map[string]struct{}{}
	for _, root := range cleanRoots(w.roots()) {
		w.addTreeLocked(root, root, 1, wanted)
	}
	for path, wd := range w.pathToWd {
		if _, ok := wanted[path]; ok {
			continue
		}
		_, _ = unix.InotifyRmWatch(w.fd, uint32(wd))
		delete(w.pathToWd, path)
		delete(w.wdToPath, wd)
		delete(w.rootOf, path)
	}
}

func (w *Watcher) addTreeLocked(dir, root string, depth int, wanted map[string]struct{}) {
	if depth > maxDepth || len(w.pathToWd) >= maxWatches {
		return
	}
	base := filepath.Base(dir)
	if depth > 1 && skipName(base) {
		return
	}
	if _, ok := w.pathToWd[dir]; !ok {
		mask := uint32(unix.IN_MODIFY | unix.IN_CLOSE_WRITE | unix.IN_MOVED_TO | unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM)
		wd, err := unix.InotifyAddWatch(w.fd, dir, mask)
		if err != nil {
			return
		}
		w.pathToWd[dir] = wd
		w.wdToPath[wd] = dir
		w.rootOf[dir] = root
	}
	wanted[dir] = struct{}{}
	if depth >= maxDepth {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		name := e.Name()
		if skipName(name) || !e.IsDir() {
			continue
		}
		w.addTreeLocked(filepath.Join(dir, name), root, depth+1, wanted)
	}
}

func depthFromRoot(root, dir string) int {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." {
		return 1
	}
	if strings.HasPrefix(rel, "..") {
		return maxDepth + 1
	}
	n := 1
	for _, p := range strings.Split(rel, string(os.PathSeparator)) {
		if p != "" && p != "." {
			n++
		}
	}
	return n
}

func (w *Watcher) loop() {
	defer close(w.done)
	buf := make([]byte, 64*1024)
	for {
		select {
		case <-w.stop:
			w.deb.flush()
			return
		default:
		}
		n, err := unix.Read(w.fd, buf)
		if err != nil {
			if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
				select {
				case <-w.stop:
					w.deb.flush()
					return
				case <-time.After(50 * time.Millisecond):
				}
				continue
			}
			w.deb.flush()
			return
		}
		var offset int
		for offset+unix.SizeofInotifyEvent <= n {
			raw := buf[offset:]
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&raw[0]))
			nameLen := int(ev.Len)
			offset += unix.SizeofInotifyEvent + nameLen
			w.mu.Lock()
			dir := w.wdToPath[int(ev.Wd)]
			root := w.rootOf[dir]
			w.mu.Unlock()
			if dir == "" {
				continue
			}
			name := ""
			if nameLen > 0 {
				nameBytes := raw[unix.SizeofInotifyEvent : unix.SizeofInotifyEvent+nameLen]
				name = strings.TrimRight(string(nameBytes), "\x00")
			}
			if skipName(name) {
				continue
			}
			path := dir
			if name != "" {
				path = filepath.Join(dir, name)
			}
			if ev.Mask&unix.IN_ISDIR != 0 && ev.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
				w.mu.Lock()
				wanted := map[string]struct{}{}
				for p := range w.pathToWd {
					wanted[p] = struct{}{}
				}
				depth := depthFromRoot(root, path)
				w.addTreeLocked(path, root, depth, wanted)
				w.mu.Unlock()
			}
			if ev.Mask&(unix.IN_MODIFY|unix.IN_CLOSE_WRITE|unix.IN_MOVED_TO|unix.IN_CREATE|unix.IN_DELETE|unix.IN_MOVED_FROM) == 0 {
				continue
			}
			w.deb.schedule(path)
		}
	}
}
