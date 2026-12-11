//go:build linux

package filewatch

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Watcher watches project roots via inotify on demand and fires batched file:changed events.
type Watcher struct {
	roots RootsFunc
	deb   *debounce

	mu          sync.Mutex
	fd          int
	wdToPath    map[int]string
	pathToWd    map[string]int
	rootOf      map[string]string // watched dir -> project root (for depth)
	demand      DemandFunc
	stop        chan struct{}
	done        chan struct{}
	resyncCh    chan struct{}
	demandCh    chan struct{}
	baselineCh  chan struct{}
	baselineSet atomic.Bool
	scanCount   atomic.Int64
	started     bool
}

// New builds a watcher. Call Start to begin; Stop to tear down.
func New(roots RootsFunc, fire FireFunc) *Watcher {
	if roots == nil {
		roots = func() []string { return nil }
	}
	return &Watcher{
		roots:      roots,
		deb:        newDebounce(fire),
		fd:         -1,
		wdToPath:   map[int]string{},
		pathToWd:   map[string]int{},
		rootOf:     map[string]string{},
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		resyncCh:   make(chan struct{}, 1),
		demandCh:   make(chan struct{}, 1),
		baselineCh: make(chan struct{}),
	}
}

// SetDemand installs a predicate controlling whether inotify watches stay active.
func (w *Watcher) SetDemand(fn DemandFunc) {
	w.mu.Lock()
	w.demand = fn
	w.mu.Unlock()
	w.NotifyDemandChanged()
}

// NotifyDemandChanged wakes the watcher loop asynchronously to re-evaluate DemandFunc.
func (w *Watcher) NotifyDemandChanged() {
	select {
	case w.demandCh <- struct{}{}:
	default:
	}
}

// ScanCount returns the number of completed watch sync passes (used by tests).
func (w *Watcher) ScanCount() int64 {
	return w.scanCount.Load()
}

func (w *Watcher) isDemanded() bool {
	w.mu.Lock()
	fn := w.demand
	w.mu.Unlock()
	if fn == nil {
		return true
	}
	return fn()
}

func (w *Watcher) markBaselineReady() {
	if w.baselineSet.CompareAndSwap(false, true) {
		close(w.baselineCh)
	}
}

// Start begins watching asynchronously without blocking callers. Idempotent.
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

// Resync schedules an asynchronous watch refresh from current roots without blocking callers.
func (w *Watcher) Resync() {
	w.mu.Lock()
	started := w.started
	w.mu.Unlock()
	if !started {
		return
	}
	select {
	case w.resyncCh <- struct{}{}:
	default:
	}
}

func (w *Watcher) clearWatchesLocked() {
	for path, wd := range w.pathToWd {
		_, _ = unix.InotifyRmWatch(w.fd, uint32(wd))
		delete(w.pathToWd, path)
		delete(w.wdToPath, wd)
		delete(w.rootOf, path)
	}
}

func (w *Watcher) resyncLocked() {
	w.scanCount.Add(1)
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
	defer w.markBaselineReady()

	active := false
	activate := func() {
		w.mu.Lock()
		w.resyncLocked()
		w.mu.Unlock()
		w.markBaselineReady()
		active = true
	}
	deactivate := func() {
		w.deb.flush()
		w.mu.Lock()
		w.clearWatchesLocked()
		w.mu.Unlock()
		active = false
	}

	if w.isDemanded() {
		activate()
	} else {
		w.markBaselineReady()
	}

	buf := make([]byte, 64*1024)
	for {
		if !active {
			select {
			case <-w.stop:
				w.deb.flush()
				return
			case <-w.demandCh:
				if w.isDemanded() {
					activate()
				}
			case <-w.resyncCh:
				if w.isDemanded() {
					activate()
				}
			}
			continue
		}

		select {
		case <-w.stop:
			w.deb.flush()
			return
		case <-w.demandCh:
			if !w.isDemanded() {
				deactivate()
				continue
			}
		case <-w.resyncCh:
			if !w.isDemanded() {
				deactivate()
				continue
			}
			w.mu.Lock()
			w.resyncLocked()
			w.mu.Unlock()
		default:
		}

		n, err := unix.Read(w.fd, buf)
		if err != nil {
			if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
				select {
				case <-w.stop:
					w.deb.flush()
					return
				case <-w.demandCh:
					if !w.isDemanded() {
						deactivate()
					}
				case <-w.resyncCh:
					if w.isDemanded() {
						w.mu.Lock()
						w.resyncLocked()
						w.mu.Unlock()
					} else {
						deactivate()
					}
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
