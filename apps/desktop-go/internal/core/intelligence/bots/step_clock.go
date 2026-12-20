package bots

import (
	"context"
	"sync"
	"time"
)

// A login pauses only this node's active-time budget. Cancellation from the
// parent run always wins. Activity heartbeats renew the inactivity budget up to
// maxActive. The tool separately bounds total wall time per handoff.
type stepClock struct {
	mu            sync.Mutex
	idleBudget    time.Duration
	maxActive     time.Duration
	activeElapsed time.Duration
	remaining     time.Duration
	start         time.Time
	timer         *time.Timer
	cancel        context.CancelCauseFunc
	waits         int
	stopped       bool
	gen           uint64
}
type clockKey struct{}

func defaultMaxForIdle(d time.Duration) time.Duration {
	if d >= time.Minute {
		return max(d*8, DefaultInteractiveMaxStepTimeout)
	}
	return d * 8
}

func interactiveStepContext(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return interactiveStepContextWithMax(parent, d, defaultMaxForIdle(d))
}

func interactiveStepContextWithMax(parent context.Context, idle, maxActive time.Duration) (context.Context, context.CancelFunc) {
	if maxActive < idle {
		maxActive = idle
	}
	ctx, cancel := context.WithCancelCause(parent)
	c := &stepClock{idleBudget: idle, maxActive: maxActive, remaining: idle, cancel: cancel}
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

// TouchStepActivity renews an interactive step's inactivity timer up to maxActive.
// It is a no-op for non-interactive steps, paused steps, or cancelled contexts.
func TouchStepActivity(ctx context.Context) {
	if ctx == nil {
		return
	}
	c, _ := ctx.Value(clockKey{}).(*stepClock)
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.stopped || c.waits > 0 || ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	elapsed := time.Since(c.start)
	minInterval := min(time.Second, c.idleBudget/4)
	if minInterval > 0 && elapsed < minInterval {
		c.mu.Unlock()
		return
	}
	c.activeElapsed += elapsed
	capLeft := c.maxActive - c.activeElapsed
	if capLeft <= 0 {
		if c.timer != nil {
			c.timer.Stop()
		}
		c.stopped = true
		c.gen++
		cancel := c.cancel
		c.mu.Unlock()
		cancel(context.DeadlineExceeded)
		return
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.remaining = min(c.idleBudget, capLeft)
	c.arm()
	c.mu.Unlock()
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
		elapsed := time.Since(c.start)
		c.activeElapsed += elapsed
		c.remaining -= elapsed
		if capLeft := c.maxActive - c.activeElapsed; c.remaining > capLeft {
			c.remaining = capLeft
		}
		if c.remaining < time.Millisecond {
			c.remaining = time.Millisecond
		}
	}
	c.waits++
	return sync.OnceFunc(func() {
		c.mu.Lock()
		if c.waits > 0 {
			c.waits--
		}
		if c.waits == 0 && !c.stopped && ctx.Err() == nil {
			if c.activeElapsed >= c.maxActive {
				c.stopped = true
				c.gen++
				cancel := c.cancel
				c.mu.Unlock()
				cancel(context.DeadlineExceeded)
				return
			}
			c.arm()
		}
		c.mu.Unlock()
	})
}
