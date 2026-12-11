//go:build !linux

package filewatch

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type fileFP struct {
	mtime int64
	size  int64
}

// Watcher polls project roots on demand with adaptive backoff (1s -> 3s -> 10s)
// and dispatches batched file:changed events (A3).
type Watcher struct {
	roots RootsFunc
	deb   *debounce

	mu          sync.Mutex
	files       map[string]fileFP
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
		files:      map[string]fileFP{},
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		resyncCh:   make(chan struct{}, 1),
		demandCh:   make(chan struct{}, 1),
		baselineCh: make(chan struct{}),
	}
}

// SetDemand installs an optional predicate controlling whether scanning should run.
// When fn returns false, polling halts completely with zero directory walks.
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

// ScanCount returns the number of completed directory scans (used by tests).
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

// Start begins the background loop asynchronously without blocking the caller. Idempotent.
func (w *Watcher) Start() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started {
		return nil
	}
	w.started = true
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

// Resync schedules an asynchronous fingerprint refresh from current roots without blocking callers (A3).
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

func nextPollInterval(idleTicks int) time.Duration {
	switch {
	case idleTicks >= 8:
		return pollIdleInterval
	case idleTicks >= 3:
		return pollWarmInterval
	default:
		return pollFastInterval
	}
}

func (w *Watcher) loop() {
	defer close(w.done)
	defer w.markBaselineReady()

	active := false
	idleTicks := 0
	var timer *time.Timer

	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
		}
	}
	resetTimer := func() {
		d := nextPollInterval(idleTicks)
		if timer == nil {
			timer = time.NewTimer(d)
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(d)
	}

	activate := func() {
		w.mu.Lock()
		w.scanLocked(false)
		w.mu.Unlock()
		w.markBaselineReady()
		active = true
		idleTicks = 0
		resetTimer()
	}

	deactivate := func() {
		stopTimer()
		w.deb.flush()
		w.mu.Lock()
		clear(w.files)
		w.mu.Unlock()
		active = false
		idleTicks = 0
	}

	if w.isDemanded() {
		activate()
	} else {
		w.markBaselineReady()
	}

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
			stopTimer()
			w.deb.flush()
			return
		case <-w.demandCh:
			if !w.isDemanded() {
				deactivate()
			}
		case <-w.resyncCh:
			if !w.isDemanded() {
				deactivate()
				continue
			}
			w.mu.Lock()
			w.scanLocked(false)
			w.mu.Unlock()
			idleTicks = 0
			resetTimer()
		case <-timer.C:
			if !w.isDemanded() {
				deactivate()
				continue
			}
			w.mu.Lock()
			changed := w.scanLocked(true)
			w.mu.Unlock()
			if changed {
				idleTicks = 0
			} else {
				idleTicks++
			}
			resetTimer()
		}
	}
}

func (w *Watcher) scanLocked(emit bool) bool {
	w.scanCount.Add(1)
	next := map[string]fileFP{}
	dirs := 0
	for _, root := range cleanRoots(w.roots()) {
		w.walk(root, 1, &dirs, next)
	}
	changed := false
	for path, fp := range next {
		prev, ok := w.files[path]
		if !ok || prev.mtime != fp.mtime || prev.size != fp.size {
			changed = true
			if emit {
				w.deb.schedule(path)
			}
		}
	}
	for path := range w.files {
		if _, ok := next[path]; !ok {
			changed = true
			if emit {
				w.deb.schedule(path)
			}
		}
	}
	w.files = next
	return changed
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
