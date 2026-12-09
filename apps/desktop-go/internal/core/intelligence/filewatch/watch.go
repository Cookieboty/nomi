// Package filewatch fires hooks "file:changed" for edits under active project roots.
// It uses Linux inotify via golang.org/x/sys/unix (no fsnotify module).
package filewatch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	maxDepth       = 3
	maxWatches     = 2000
	debounceWindow = 250 * time.Millisecond
)

// FireFunc dispatches a lifecycle hook (typically hooks.Fire).
type FireFunc func(ctx context.Context, event string, payload map[string]string)

// RootsFunc returns the directories that are safe to watch (active project roots).
// An empty list means nothing is watched (never falls back to $HOME).
type RootsFunc func() []string

// Watcher watches project roots and fires file:changed with debouncing.
type Watcher struct {
	roots RootsFunc
	fire  FireFunc

	mu       sync.Mutex
	fd       int
	wdToPath map[int]string
	pathToWd map[string]int
	pending  map[string]*time.Timer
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
		fire:     fire,
		fd:       -1,
		wdToPath: map[int]string{},
		pathToWd: map[string]int{},
		pending:  map[string]*time.Timer{},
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
	for _, root := range w.roots() {
		root = filepath.Clean(strings.TrimSpace(root))
		if root == "" || root == "/" {
			continue
		}
		w.addTreeLocked(root, 1, wanted)
	}
	for path, wd := range w.pathToWd {
		if _, ok := wanted[path]; ok {
			continue
		}
		_, _ = unix.InotifyRmWatch(w.fd, uint32(wd))
		delete(w.pathToWd, path)
		delete(w.wdToPath, wd)
	}
}

func (w *Watcher) addTreeLocked(dir string, depth int, wanted map[string]struct{}) {
	if depth > maxDepth || len(w.pathToWd) >= maxWatches {
		return
	}
	base := filepath.Base(dir)
	if depth > 1 && (strings.HasPrefix(base, ".") || base == "node_modules") {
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
		if strings.HasPrefix(name, ".") || name == "node_modules" {
			continue
		}
		if !e.IsDir() {
			continue
		}
		w.addTreeLocked(filepath.Join(dir, name), depth+1, wanted)
	}
}

func (w *Watcher) loop() {
	defer close(w.done)
	buf := make([]byte, 64*1024)
	for {
		select {
		case <-w.stop:
			w.flushPending()
			return
		default:
		}
		n, err := unix.Read(w.fd, buf)
		if err != nil {
			if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
				select {
				case <-w.stop:
					w.flushPending()
					return
				case <-time.After(50 * time.Millisecond):
				}
				continue
			}
			w.flushPending()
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
			w.mu.Unlock()
			if dir == "" {
				continue
			}
			name := ""
			if nameLen > 0 {
				nameBytes := raw[unix.SizeofInotifyEvent : unix.SizeofInotifyEvent+nameLen]
				name = strings.TrimRight(string(nameBytes), "\x00")
			}
			if name != "" && (strings.HasPrefix(name, ".") || name == "node_modules") {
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
				w.addTreeLocked(path, 1, wanted)
				w.mu.Unlock()
			}
			if ev.Mask&(unix.IN_MODIFY|unix.IN_CLOSE_WRITE|unix.IN_MOVED_TO|unix.IN_CREATE|unix.IN_DELETE|unix.IN_MOVED_FROM) == 0 {
				continue
			}
			w.schedule(path)
		}
	}
}

func (w *Watcher) schedule(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t, ok := w.pending[path]; ok {
		t.Stop()
	}
	pathCopy := path
	w.pending[path] = time.AfterFunc(debounceWindow, func() {
		w.mu.Lock()
		delete(w.pending, pathCopy)
		fire := w.fire
		w.mu.Unlock()
		if fire == nil {
			return
		}
		fire(context.Background(), "file:changed", map[string]string{"path": pathCopy})
	})
}

func (w *Watcher) flushPending() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for path, t := range w.pending {
		t.Stop()
		delete(w.pending, path)
	}
}
