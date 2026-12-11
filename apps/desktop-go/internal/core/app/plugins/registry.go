package plugins

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

// PluginScope tracks side-effect cleanup callbacks registered during a contribution sync
// pass and executes them in reverse (LIFO) order before the next sync or on shutdown.
type PluginScope struct {
	mu        sync.Mutex
	disposers []func()
	disposed  bool
	logFn     func(string, ...any)
}

// OnDispose registers a cleanup callback to run when this scope is torn down.
func (s *PluginScope) OnDispose(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	if s.disposed {
		logFn := s.logFn
		s.mu.Unlock()
		runProtectedDispose(fn, logFn)
		return
	}
	s.disposers = append(s.disposers, fn)
	s.mu.Unlock()
}

// Dispose runs registered cleanup callbacks once in reverse registration order.
func (s *PluginScope) Dispose() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		return
	}
	s.disposed = true
	list := s.disposers
	s.disposers = nil
	logFn := s.logFn
	s.mu.Unlock()

	for i := len(list) - 1; i >= 0; i-- {
		runProtectedDispose(list[i], logFn)
	}
}

func runProtectedDispose(fn func(), logFn func(string, ...any)) {
	defer func() {
		if r := recover(); r != nil && logFn != nil {
			logFn("scope disposer panic", "panic", fmt.Sprintf("%v", r))
		}
	}()
	fn()
}

// ContributionConsumer reconciles enabled plugin assets for a specific subsystem
// (MCP, Bots, Workbench, Studios, etc.) without hard-coding consumer wiring in bootstrap.
type ContributionConsumer interface {
	Kind() string
	Sync(ctx context.Context, active []InstalledPlugin, scope *PluginScope) error
}

// ContributionConsumerFunc adapts a plain function into a ContributionConsumer.
type ContributionConsumerFunc struct {
	KindName string
	Fn       func(ctx context.Context, active []InstalledPlugin, scope *PluginScope) error
}

func (f ContributionConsumerFunc) Kind() string { return f.KindName }

func (f ContributionConsumerFunc) Sync(ctx context.Context, active []InstalledPlugin, scope *PluginScope) error {
	if f.Fn == nil {
		return nil
	}
	return f.Fn(ctx, active, scope)
}

type registeredConsumer struct {
	kind     string
	consumer ContributionConsumer
	scope    *PluginScope
}

// ContributionRegistry manages decoupled contribution consumers and their PluginScopes.
type ContributionRegistry struct {
	syncMu    sync.Mutex
	syncGen   atomic.Uint64
	mu        sync.Mutex
	order     []string
	consumers map[string]*registeredConsumer
	logFn     func(string, ...any)
}

func NewContributionRegistry() *ContributionRegistry {
	return &ContributionRegistry{
		consumers: make(map[string]*registeredConsumer),
	}
}

// SetLogger injects a structured logger function used for consumer panic/error reporting.
func (r *ContributionRegistry) SetLogger(fn func(string, ...any)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.logFn = fn
	r.mu.Unlock()
}

// Register adds or replaces a ContributionConsumer while preserving registration order.
func (r *ContributionRegistry) Register(c ContributionConsumer) {
	if r == nil || c == nil {
		return
	}
	kind := c.Kind()
	if kind == "" {
		return
	}
	r.mu.Lock()
	var oldScope *PluginScope
	if prev, exists := r.consumers[kind]; exists {
		oldScope = prev.scope
		prev.consumer = c
		prev.scope = nil
		r.mu.Unlock()
		if oldScope != nil {
			oldScope.Dispose()
		}
		return
	}
	r.order = append(r.order, kind)
	r.consumers[kind] = &registeredConsumer{kind: kind, consumer: c}
	r.mu.Unlock()
}

// Kinds returns the currently registered consumer kinds in sync order.
func (r *ContributionRegistry) Kinds() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

type syncSnapshotItem struct {
	kind      string
	consumer  ContributionConsumer
	prevScope *PluginScope
	nextScope *PluginScope
}

// SyncAll reconciles every registered consumer with the current active plugin snapshot,
// serialized via syncMu with generation tracking to prevent out-of-order replays.
func (r *ContributionRegistry) SyncAll(ctx context.Context, active []InstalledPlugin) map[string]error {
	return r.SyncAllWithSnapshot(ctx, func() []InstalledPlugin { return active })
}

// SyncAllWithSnapshot serializes consumer syncs while taking the active snapshot inside
// syncMu so concurrent SetSafeMode/SyncConsumers calls never apply a stale snapshot out of order.
func (r *ContributionRegistry) SyncAllWithSnapshot(ctx context.Context, snapshotActive func() []InstalledPlugin) map[string]error {
	if r == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	gen := r.syncGen.Add(1)
	r.syncMu.Lock()
	defer r.syncMu.Unlock()
	// If another caller already bumped the generation while we waited, this snapshot is stale.
	if r.syncGen.Load() != gen {
		return nil
	}
	active := snapshotActive()

	r.mu.Lock()
	snapshot := make([]syncSnapshotItem, 0, len(r.order))
	logFn := r.logFn
	for _, kind := range r.order {
		rc := r.consumers[kind]
		ns := &PluginScope{logFn: logFn}
		snapshot = append(snapshot, syncSnapshotItem{
			kind:      kind,
			consumer:  rc.consumer,
			prevScope: rc.scope,
			nextScope: ns,
		})
		rc.scope = ns
	}
	r.mu.Unlock()

	var errs map[string]error
	for _, item := range snapshot {
		if item.prevScope != nil {
			item.prevScope.Dispose()
		}
		if r.syncGen.Load() != gen {
			item.nextScope.Dispose()
			break
		}
		err := callConsumerProtected(ctx, item.consumer, active, item.nextScope)
		if err != nil {
			if errs == nil {
				errs = make(map[string]error)
			}
			errs[item.kind] = err
		}
	}
	return errs
}

// DisposeAll tears down all active consumer scopes in reverse registration order.
func (r *ContributionRegistry) DisposeAll() {
	if r == nil {
		return
	}
	r.syncMu.Lock()
	defer r.syncMu.Unlock()

	r.mu.Lock()
	scopes := make([]*PluginScope, 0, len(r.order))
	for _, kind := range r.order {
		if rc := r.consumers[kind]; rc != nil && rc.scope != nil {
			scopes = append(scopes, rc.scope)
			rc.scope = nil
		}
	}
	r.mu.Unlock()

	for i := len(scopes) - 1; i >= 0; i-- {
		scopes[i].Dispose()
	}
}

func callConsumerProtected(ctx context.Context, c ContributionConsumer, active []InstalledPlugin, scope *PluginScope) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("consumer %s panic: %v", c.Kind(), r)
		}
	}()
	return c.Sync(ctx, active, scope)
}
