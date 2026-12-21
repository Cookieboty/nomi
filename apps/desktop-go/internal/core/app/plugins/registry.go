package plugins

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

type PluginScope = pluginport.PluginScope
type ContributionConsumer = pluginport.ContributionConsumer
type ContributionConsumerFunc = pluginport.ContributionConsumerFunc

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
	order := append([]string(nil), r.order...)
	logFn := r.logFn
	r.mu.Unlock()

	var errs map[string]error
	for _, kind := range order {
		if r.syncGen.Load() != gen {
			break
		}
		r.mu.Lock()
		rc := r.consumers[kind]
		if rc == nil || rc.consumer == nil {
			r.mu.Unlock()
			continue
		}
		prevScope := rc.scope
		consumer := rc.consumer
		nextScope := pluginport.NewPluginScope(logFn)
		rc.scope = nextScope
		r.mu.Unlock()

		if prevScope != nil {
			prevScope.Dispose()
		}
		if r.syncGen.Load() != gen {
			nextScope.Dispose()
			break
		}
		err := callConsumerProtected(ctx, consumer, active, nextScope)
		if err != nil {
			if errs == nil {
				errs = make(map[string]error)
			}
			errs[kind] = err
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
