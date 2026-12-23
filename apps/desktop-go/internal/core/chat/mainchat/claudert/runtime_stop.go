package claudert

import (
	"context"
	"time"
)

func (r *Runtime) close() {
	r.titleMu.Lock()
	r.onTitle = nil
	r.titleMu.Unlock()
	r.mu.Lock()
	r.closed = true
	w := r.worker
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = stop(ctx, w)
}

func stop(ctx context.Context, w *worker) bool {
	if w == nil {
		return true
	}
	w.mu.Lock()
	child := w.child
	stopped := w.stopped
	w.mu.Unlock()
	if stopped {
		return true
	}
	w.kill()
	var pid int
	if child != nil {
		pid = child.Pid
	}
	if pid <= 0 {
		return true
	}
	closedCh := w.closed
	exited := false
	select {
	case <-closedCh:
		exited = true
		closedCh = nil
	default:
	}
	if exited && groupGone(pid) {
		w.mu.Lock()
		w.stopped = true
		w.mu.Unlock()
		return true
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-closedCh:
			exited = true
			closedCh = nil
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		case <-tick.C:
		}
		if exited && groupGone(pid) {
			w.mu.Lock()
			w.stopped = true
			w.mu.Unlock()
			return true
		}
	}
}
