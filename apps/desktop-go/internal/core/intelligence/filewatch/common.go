// Package filewatch fires hooks "file:changed" for edits under active project roots.
//
// Platform backends:
//   - Linux: inotify via golang.org/x/sys/unix
//   - Other (Windows/macOS/…): stdlib polling (mtime+size); no fsnotify
//
// Caps (bound cost on huge trees; documented so hosts know the limit):
//   - maxDepth   = 16    — directory nesting from each project root
//   - maxWatches = 4000  — inotify watches (Linux) / polled directories (other)
//   - maxFiles   = 12000 — polled file fingerprint entries (non-Linux only)
//
// Empty roots => watch nothing (never falls back to $HOME). Dot dirs and
// node_modules are skipped. Bursts are debounced; file:changed fires only when
// something actually changed.
package filewatch

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxDepth       = 16
	maxWatches     = 4000
	maxFiles       = 12000
	debounceWindow = 250 * time.Millisecond
	pollInterval   = time.Second
)

// FireFunc dispatches a lifecycle hook (typically hooks.Fire).
type FireFunc func(ctx context.Context, event string, payload map[string]string)

// RootsFunc returns the directories that are safe to watch (active project roots).
// An empty list means nothing is watched (never falls back to $HOME).
type RootsFunc func() []string

func skipName(name string) bool {
	return name == "" || strings.HasPrefix(name, ".") || name == "node_modules"
}

func cleanRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	seen := map[string]struct{}{}
	for _, root := range roots {
		root = filepath.Clean(strings.TrimSpace(root))
		if root == "" || root == "/" || root == "." {
			continue
		}
		if _, ok := seen[root]; ok {
			continue
		}
		seen[root] = struct{}{}
		out = append(out, root)
	}
	return out
}

// debounce holds per-path AfterFunc timers shared by both backends.
type debounce struct {
	mu      sync.Mutex
	pending map[string]*time.Timer
	fire    FireFunc
}

func newDebounce(fire FireFunc) *debounce {
	return &debounce{pending: map[string]*time.Timer{}, fire: fire}
}

func (d *debounce) schedule(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t, ok := d.pending[path]; ok {
		t.Stop()
	}
	pathCopy := path
	d.pending[path] = time.AfterFunc(debounceWindow, func() {
		d.mu.Lock()
		delete(d.pending, pathCopy)
		fire := d.fire
		d.mu.Unlock()
		if fire == nil {
			return
		}
		fire(context.Background(), "file:changed", map[string]string{"path": pathCopy})
	})
}

func (d *debounce) flush() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for path, t := range d.pending {
		t.Stop()
		delete(d.pending, path)
	}
}

func (d *debounce) setFire(fire FireFunc) {
	d.mu.Lock()
	d.fire = fire
	d.mu.Unlock()
}
