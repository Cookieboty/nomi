//go:build !linux

package filewatch

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

type fileFP struct {
	mtime int64
	size  int64
}

// Watcher polls project roots (mtime+size) and fires file:changed with debouncing.
type Watcher struct {
	roots RootsFunc
	deb   *debounce

	mu      sync.Mutex
	files   map[string]fileFP
	stop    chan struct{}
	done    chan struct{}
	started bool
}

// New builds a watcher. Call Start to begin; Stop to tear down.
func New(roots RootsFunc, fire FireFunc) *Watcher {
	if roots == nil {
		roots = func() []string { return nil }
	}
	return &Watcher{
		roots: roots,
		deb:   newDebounce(fire),
		files: map[string]fileFP{},
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
}

// Start begins the poll loop. Idempotent.
func (w *Watcher) Start() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started {
		return nil
	}
	w.started = true
	w.scanLocked(false) // seed baseline; do not fire
	go w.loop()
	return nil
}

// Stop ends the poll loop.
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
	w.mu.Unlock()
	<-w.done
}

// Resync refreshes the fingerprint set from current roots (no events).
func (w *Watcher) Resync() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.started {
		return
	}
	w.scanLocked(false)
}

func (w *Watcher) loop() {
	defer close(w.done)
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		select {
		case <-w.stop:
			w.deb.flush()
			return
		case <-tick.C:
			w.mu.Lock()
			w.scanLocked(true)
			w.mu.Unlock()
		}
	}
}

func (w *Watcher) scanLocked(emit bool) {
	next := map[string]fileFP{}
	dirs := 0
	for _, root := range cleanRoots(w.roots()) {
		w.walk(root, 1, &dirs, next)
	}
	if emit {
		for path, fp := range next {
			prev, ok := w.files[path]
			if !ok || prev.mtime != fp.mtime || prev.size != fp.size {
				w.deb.schedule(path)
			}
		}
		for path := range w.files {
			if _, ok := next[path]; !ok {
				w.deb.schedule(path)
			}
		}
	}
	w.files = next
}

func (w *Watcher) walk(dir string, depth int, dirs *int, out map[string]fileFP) {
	if depth > maxDepth || *dirs >= maxWatches || len(out) >= maxFiles {
		return
	}
	base := filepath.Base(dir)
	if depth > 1 && skipName(base) {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	*dirs++
	for _, e := range ents {
		name := e.Name()
		if skipName(name) {
			continue
		}
		path := filepath.Join(dir, name)
		if e.IsDir() {
			w.walk(path, depth+1, dirs, out)
			continue
		}
		if len(out) >= maxFiles {
			return
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out[path] = fileFP{mtime: info.ModTime().UnixNano(), size: info.Size()}
	}
}
