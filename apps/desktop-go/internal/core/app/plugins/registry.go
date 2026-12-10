package plugins

import (
	"context"
	"fmt"
	"log"
	"sync"
)

// PluginScope tracks side-effect cleanup callbacks registered during a contribution sync
// pass and executes them in reverse (LIFO) order before the next sync or on shutdown.
type PluginScope struct {
	mu        sync.Mutex
	disposers []func()
	disposed  bool
}

// OnDispose registers a cleanup callback to run when this scope is torn down.
func (s *PluginScope) OnDispose(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		runProtectedDispose(fn)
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
	s.mu.Unlock()

	for i := len(list) - 1; i >= 0; i-- {
		runProtectedDispose(list[i])
	}
}

func runProtectedDispose(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[plugins] scope disposer panic: %v", r)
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
	mu        sync.Mutex
	order     []string
	consumers map[string]*registeredConsumer
}

func NewContributionRegistry() *ContributionRegistry {
	return &ContributionRegistry{
		consumers: make(map[string]*registeredConsumer),
	}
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
	defer r.mu.Unlock()
	if prev, exists := r.consumers[kind]; exists {
		if prev.scope != nil {
			prev.scope.Dispose()
		}
		prev.consumer = c
		prev.scope = nil
		return
	}
	r.order = append(r.order, kind)
	r.consumers[kind] = &registeredConsumer{kind: kind, consumer: c}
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

// SyncAll reconciles every registered consumer with the current active plugin snapshot,
// disposing each previous scope in LIFO order before running the fresh pass.
func (r *ContributionRegistry) SyncAll(ctx context.Context, active []InstalledPlugin) map[string]error {
	if r == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.mu.Lock()
	snapshot := make([]*registeredConsumer, 0, len(r.order))
	prevScopes := make([]*PluginScope, 0, len(r.order))
	nextScopes := make([]*PluginScope, 0, len(r.order))
	for _, kind := range r.order {
		rc := r.consumers[kind]
		snapshot = append(snapshot, rc)
		prevScopes = append(prevScopes, rc.scope)
		ns := &PluginScope{}
		rc.scope = ns
		nextScopes = append(nextScopes, ns)
	}
	r.mu.Unlock()

	var errs map[string]error
	for i, rc := range snapshot {
		if prevScopes[i] != nil {
			prevScopes[i].Dispose()
		}
		err := callConsumerProtected(ctx, rc.consumer, active, nextScopes[i])
		if err != nil {
			if errs == nil {
				errs = make(map[string]error)
			}
			errs[rc.kind] = err
		}
	}
	return errs
}

// DisposeAll tears down all active consumer scopes in reverse registration order.
func (r *ContributionRegistry) DisposeAll() {
	if r == nil {
		return
	}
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
