// Package runtimecache holds one native owner per conversation. A switch may
// provision a replacement, but cannot retire the source before durable commit.
package runtimecache

import "sync"

type entry[T any] struct {
	key     string
	owner   *T
	release func()
}

type selection[T any] struct {
	entry[T]
	apply func()
}

type Cache[T any] struct {
	mu      sync.Mutex
	current map[string]entry[T]
	pending map[string]*selection[T]
	close   func(*T)
}

func New[T any](close func(*T)) *Cache[T] {
	return &Cache[T]{current: make(map[string]entry[T]), pending: make(map[string]*selection[T]), close: close}
}

// Begin and its completion are serialized by the conversation's admission lock.
func (c *Cache[T]) Begin(id string) func(bool) {
	c.mu.Lock()
	candidate := new(selection[T])
	c.pending[id] = candidate
	c.mu.Unlock()
	return func(commit bool) {
		c.mu.Lock()
		if c.pending[id] != candidate {
			c.mu.Unlock()
			return
		}
		delete(c.pending, id)
		old := c.current[id]
		discard := candidate.entry
		if commit && candidate.owner != nil {
			c.current[id] = candidate.entry
			discard = old
		}
		c.mu.Unlock()
		if commit && candidate.apply != nil {
			candidate.apply()
		}
		// Replacements share the backend's MCP scope. Only an abandoned first
		// owner can release it without invalidating the previously selected one.
		if !commit && old.owner == nil && candidate.release != nil {
			candidate.release()
		}
		if discard.owner != nil {
			c.close(discard.owner)
		}
	}
}

// OnCommit defers updates to an existing owner while a selection is pending.
func (c *Cache[T]) OnCommit(id string, apply func()) {
	c.mu.Lock()
	if p := c.pending[id]; p != nil {
		p.apply = apply
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	apply()
}

func (c *Cache[T]) Get(id, key string, release func(), create func() *T) (*T, bool) {
	c.mu.Lock()
	old := c.current[id]
	if old.owner != nil && old.key == key {
		c.mu.Unlock()
		return old.owner, true
	}
	next := entry[T]{key, create(), release}
	if p := c.pending[id]; p != nil {
		p.entry = next
		c.mu.Unlock()
	} else {
		c.current[id] = next
		c.mu.Unlock()
		if old.owner != nil {
			c.close(old.owner)
		}
	}
	return next.owner, false
}

func (c *Cache[T]) Release(id string) {
	if id == "" {
		c.ReleaseAll()
		return
	}
	c.mu.Lock()
	old, p := c.current[id], c.pending[id]
	delete(c.current, id)
	delete(c.pending, id)
	c.mu.Unlock()
	if p != nil && p.owner != nil {
		c.close(p.owner)
	}
	if old.owner != nil {
		c.close(old.owner)
	}
	if old.release != nil {
		old.release()
	} else if p != nil && p.release != nil {
		p.release()
	}
}

func (c *Cache[T]) ReleaseAll() {
	c.mu.Lock()
	ids := make(map[string]bool)
	for id := range c.current {
		ids[id] = true
	}
	for id := range c.pending {
		ids[id] = true
	}
	c.mu.Unlock()
	for id := range ids {
		c.Release(id)
	}
}

// KeepWarm is queried outside the registry lock, including for inactive backends.
func (c *Cache[T]) KeepWarm(id string) bool {
	c.mu.Lock()
	owner := c.current[id].owner
	c.mu.Unlock()
	if owner == nil {
		return false
	}
	w, ok := any(owner).(interface{ RequiresWarmProcess() bool })
	return ok && w.RequiresWarmProcess()
}
