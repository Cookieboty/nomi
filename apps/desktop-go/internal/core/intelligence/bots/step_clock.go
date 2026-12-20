package bots

import (
	"context"
	"sync"
	"time"
)

// A login pauses only this node's active-time budget. Cancellation from the
// parent run always wins. The tool separately bounds total wall time per handoff.
type stepClock struct {
	mu        sync.Mutex
	remaining time.Duration
	start     time.Time
	timer     *time.Timer
	cancel    context.CancelCauseFunc
	waits     int
	stopped   bool
	gen       uint64
}
type clockKey struct{}

func interactiveStepContext(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	c := &stepClock{remaining: d, cancel: cancel}
	c.mu.Lock()
	c.arm()
	c.mu.Unlock()
	return context.WithValue(ctx, clockKey{}, c), func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.stopped = true
		c.gen++
		if c.timer != nil {
			c.timer.Stop()
		}
		cancel(context.Canceled)
	}
}
func (c *stepClock) arm() {
	c.gen++
	armedGen := c.gen
	rem := c.remaining
	if rem < time.Millisecond {
		rem = time.Millisecond
	}
	c.start = time.Now()
	c.timer = time.AfterFunc(rem, func() {
		c.mu.Lock()
		fire := !c.stopped && c.waits == 0 && c.gen == armedGen
		c.mu.Unlock()
		if fire {
			c.cancel(context.DeadlineExceeded)
		}
	})
}

// PauseStepForUser returns an idempotent resume function, including for non-browser steps.
func PauseStepForUser(ctx context.Context) func() {
	c, _ := ctx.Value(clockKey{}).(*stepClock)
	if c == nil {
		return func() {}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waits == 0 {
		c.gen++
		if c.timer != nil {
			c.timer.Stop()
		}
		c.remaining -= time.Since(c.start)
		if c.remaining < time.Millisecond {
			c.remaining = time.Millisecond
		}
	}
	c.waits++
	return sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.waits--
		if c.waits == 0 && !c.stopped && ctx.Err() == nil {
			c.arm()
		}
	})
}
