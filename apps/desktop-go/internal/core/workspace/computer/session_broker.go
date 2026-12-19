package computer

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

// Priority tiers for desktop session arbitration. Foreground user chats always
// outrank background Bot runs and can preempt them immediately.
const (
	PriorityBot        = 0
	PriorityCLI        = 1
	PriorityForeground = 2
)

// LeaseOwner identifies a caller requesting desktop access via SessionBroker.
type LeaseOwner struct {
	ID       string
	RunID    string
	Actor    string
	Priority int
}

type activeLease struct {
	owner  LeaseOwner
	depth  int
	ctx    context.Context
	cancel context.CancelFunc
	appKey string
}

// SessionBroker arbitrates concurrent desktop access between foreground chats,
// CLI MCP sessions, and Bot runs with two-tier locking:
//   - AX leases: mutually exclusive per target app (different apps may run concurrently)
//   - Pointer lease: globally exclusive across all AX and pointer operations
type SessionBroker struct {
	mu      sync.Mutex
	now     func() time.Time
	notify  chan struct{}
	ax      map[string]*activeLease
	pointer *activeLease
	botRuns map[string]time.Time
	stopped map[string]time.Time
}

// NewSessionBroker constructs a SessionBroker using the provided clock (or time.Now).
func NewSessionBroker(now func() time.Time) *SessionBroker {
	if now == nil {
		now = time.Now
	}
	return &SessionBroker{
		now:     now,
		notify:  make(chan struct{}),
		ax:      map[string]*activeLease{},
		botRuns: map[string]time.Time{},
		stopped: map[string]time.Time{},
	}
}

func (b *SessionBroker) signalLocked() {
	close(b.notify)
	b.notify = make(chan struct{})
}

func (b *SessionBroker) pruneLocked(now time.Time) {
	for id, at := range b.botRuns {
		if now.Sub(at) > activeFor && !b.hasActiveRunLocked(id) {
			delete(b.botRuns, id)
		}
	}
	for id, at := range b.stopped {
		if now.Sub(at) > blockedKeep {
			delete(b.stopped, id)
		}
	}
}

func (b *SessionBroker) hasActiveRunLocked(runID string) bool {
	if b.pointer != nil && b.pointer.owner.RunID == runID {
		return true
	}
	for _, l := range b.ax {
		if l.owner.RunID == runID {
			return true
		}
	}
	return false
}

func normalizeAppKey(app string) string {
	k := strings.ToLower(strings.Join(strings.Fields(app), " "))
	if k == "" {
		return "*"
	}
	return k
}

// AcquireAX acquires a per-app headless AX lease for owner.
// Same-owner calls are re-entrant so internal relocate/observe calls never deadlock.
func (b *SessionBroker) AcquireAX(ctx context.Context, owner LeaseOwner, app string) (context.Context, func(), error) {
	if owner.ID == "" {
		owner.ID = "anon"
	}
	appKey := normalizeAppKey(app)
	for {
		b.mu.Lock()
		now := b.now()
		b.pruneLocked(now)
		if owner.RunID != "" {
			if _, isStopped := b.stopped[owner.RunID]; isStopped {
				b.mu.Unlock()
				return ctx, func() {}, errStopped()
			}
		}
		if b.pointer != nil && b.pointer.owner.ID == owner.ID {
			b.pointer.depth++
			l := b.pointer
			if owner.RunID != "" {
				b.botRuns[owner.RunID] = now
			}
			b.mu.Unlock()
			var once sync.Once
			return l.ctx, func() {
				once.Do(func() { b.releasePointer(l) })
			}, nil
		}
		if cur := b.ax[appKey]; cur != nil && cur.owner.ID == owner.ID {
			cur.depth++
			if owner.RunID != "" {
				b.botRuns[owner.RunID] = now
			}
			b.mu.Unlock()
			var once sync.Once
			return cur.ctx, func() {
				once.Do(func() { b.releaseAX(appKey, cur) })
			}, nil
		}

		conflicts := b.axConflictsLocked(owner.ID, appKey)
		if len(conflicts) == 0 {
			leaseCtx, cancel := context.WithCancel(ctx)
			l := &activeLease{owner: owner, depth: 1, ctx: leaseCtx, cancel: cancel, appKey: appKey}
			b.ax[appKey] = l
			if owner.RunID != "" {
				b.botRuns[owner.RunID] = now
			}
			b.mu.Unlock()
			var once sync.Once
			return leaseCtx, func() {
				once.Do(func() {
					b.releaseAX(appKey, l)
				})
			}, nil
		}
		if owner.Priority == PriorityForeground && allBotPriority(conflicts) {
			b.preemptLocked(conflicts)
			leaseCtx, cancel := context.WithCancel(ctx)
			l := &activeLease{owner: owner, depth: 1, ctx: leaseCtx, cancel: cancel, appKey: appKey}
			b.ax[appKey] = l
			b.mu.Unlock()
			var once sync.Once
			return leaseCtx, func() {
				once.Do(func() {
					b.releaseAX(appKey, l)
				})
			}, nil
		}
		if owner.RunID != "" {
			b.botRuns[owner.RunID] = now
		}
		ch := b.notify
		b.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return ctx, func() {}, ctx.Err()
		}
	}
}

// AcquirePointer acquires the global exclusive pointer/screenshot lease.
func (b *SessionBroker) AcquirePointer(ctx context.Context, owner LeaseOwner) (context.Context, func(), error) {
	if owner.ID == "" {
		owner.ID = "anon"
	}
	for {
		b.mu.Lock()
		now := b.now()
		b.pruneLocked(now)
		if owner.RunID != "" {
			if _, isStopped := b.stopped[owner.RunID]; isStopped {
				b.mu.Unlock()
				return ctx, func() {}, errStopped()
			}
		}
		if b.pointer != nil && b.pointer.owner.ID == owner.ID {
			b.pointer.depth++
			l := b.pointer
			if owner.RunID != "" {
				b.botRuns[owner.RunID] = now
			}
			b.mu.Unlock()
			var once sync.Once
			return l.ctx, func() {
				once.Do(func() { b.releasePointer(l) })
			}, nil
		}
		conflicts := b.pointerConflictsLocked(owner.ID)
		if len(conflicts) == 0 {
			leaseCtx, cancel := context.WithCancel(ctx)
			l := &activeLease{owner: owner, depth: 1, ctx: leaseCtx, cancel: cancel}
			b.pointer = l
			if owner.RunID != "" {
				b.botRuns[owner.RunID] = now
			}
			b.mu.Unlock()
			var once sync.Once
			return leaseCtx, func() {
				once.Do(func() {
					b.releasePointer(l)
				})
			}, nil
		}
		if owner.Priority == PriorityForeground && allBotPriority(conflicts) {
			b.preemptLocked(conflicts)
			leaseCtx, cancel := context.WithCancel(ctx)
			l := &activeLease{owner: owner, depth: 1, ctx: leaseCtx, cancel: cancel}
			b.pointer = l
			b.mu.Unlock()
			var once sync.Once
			return leaseCtx, func() {
				once.Do(func() {
					b.releasePointer(l)
				})
			}, nil
		}
		if owner.RunID != "" {
			b.botRuns[owner.RunID] = now
		}
		ch := b.notify
		b.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return ctx, func() {}, ctx.Err()
		}
	}
}

func (b *SessionBroker) axConflictsLocked(ownerID, appKey string) []*activeLease {
	var out []*activeLease
	if b.pointer != nil && b.pointer.owner.ID != ownerID {
		out = append(out, b.pointer)
	}
	if appKey == "*" {
		for _, l := range b.ax {
			if l.owner.ID != ownerID {
				out = append(out, l)
			}
		}
		return out
	}
	if l := b.ax[appKey]; l != nil && l.owner.ID != ownerID {
		out = append(out, l)
	}
	if l := b.ax["*"]; l != nil && l.owner.ID != ownerID && !slices.Contains(out, l) {
		out = append(out, l)
	}
	return out
}

func (b *SessionBroker) pointerConflictsLocked(ownerID string) []*activeLease {
	var out []*activeLease
	if b.pointer != nil && b.pointer.owner.ID != ownerID {
		out = append(out, b.pointer)
	}
	for _, l := range b.ax {
		if l.owner.ID != ownerID {
			out = append(out, l)
		}
	}
	return out
}

func allBotPriority(leases []*activeLease) bool {
	for _, l := range leases {
		if l.owner.Priority > PriorityBot {
			return false
		}
	}
	return true
}

func (b *SessionBroker) preemptLocked(leases []*activeLease) {
	for _, l := range leases {
		if b.pointer == l {
			b.pointer = nil
		}
		if l.appKey != "" && b.ax[l.appKey] == l {
			delete(b.ax, l.appKey)
		}
		if l.cancel != nil {
			l.cancel()
		}
	}
	b.signalLocked()
}

func (b *SessionBroker) releaseAX(appKey string, l *activeLease) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ax[appKey] != l {
		return
	}
	l.depth--
	if l.depth <= 0 {
		delete(b.ax, appKey)
		if l.cancel != nil {
			l.cancel()
		}
		b.signalLocked()
	}
}

func (b *SessionBroker) releasePointer(l *activeLease) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pointer != l {
		return
	}
	l.depth--
	if l.depth <= 0 {
		b.pointer = nil
		if l.cancel != nil {
			l.cancel()
		}
		b.signalLocked()
	}
}

// ReleaseOwner forcefully releases all AX and pointer leases held by ownerID.
func (b *SessionBroker) ReleaseOwner(ownerID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := false
	if b.pointer != nil && b.pointer.owner.ID == ownerID {
		if b.pointer.cancel != nil {
			b.pointer.cancel()
		}
		b.pointer = nil
		changed = true
	}
	for k, l := range b.ax {
		if l.owner.ID == ownerID {
			if l.cancel != nil {
				l.cancel()
			}
			delete(b.ax, k)
			changed = true
		}
	}
	if changed {
		b.signalLocked()
	}
}

// StopAllBots cancels all active Bot desktop leases, marks active and recently
// active Bot run IDs as stopped, and returns those run IDs so callers can invoke CancelRun.
func (b *SessionBroker) StopAllBots() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	seen := map[string]bool{}
	var runs []string
	record := func(runID string) {
		if runID == "" || seen[runID] {
			return
		}
		seen[runID] = true
		b.stopped[runID] = now
		runs = append(runs, runID)
	}
	for runID, at := range b.botRuns {
		if now.Sub(at) <= activeFor || b.hasActiveRunLocked(runID) {
			record(runID)
		}
	}
	changed := false
	if b.pointer != nil && b.pointer.owner.Priority == PriorityBot {
		record(b.pointer.owner.RunID)
		if b.pointer.cancel != nil {
			b.pointer.cancel()
		}
		b.pointer = nil
		changed = true
	}
	for k, l := range b.ax {
		if l.owner.Priority == PriorityBot {
			record(l.owner.RunID)
			if l.cancel != nil {
				l.cancel()
			}
			delete(b.ax, k)
			changed = true
		}
	}
	if changed || len(runs) > 0 {
		b.signalLocked()
	}
	return runs
}

// IsRunStopped reports whether runID was stopped via StopAllBots.
func (b *SessionBroker) IsRunStopped(runID string) bool {
	if runID == "" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.stopped[runID]
	return ok
}

// SessionBroker returns the Service's desktop session arbitrator.
func (s *Service) SessionBroker() *SessionBroker {
	if s == nil {
		return nil
	}
	return s.broker
}
