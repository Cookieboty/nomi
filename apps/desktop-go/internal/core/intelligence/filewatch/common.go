// Package filewatch fires hooks "file:changed" for edits under active project roots.
//
// Platform backends:
//   - Linux: inotify via golang.org/x/sys/unix
//   - Other (Windows/macOS/…): stdlib polling (mtime+size); no fsnotify
//
// Caps (bound cost on huge trees; documented so hosts know the limit):
//   - maxDepth      = 16    — directory nesting from each project root
//   - maxWatches    = 4000  — inotify watches (Linux) / polled directories (other)
//   - maxFiles      = 12000 — polled file fingerprint entries (non-Linux only)
//   - maxBatchPaths = 200   — unique paths batched into a single debounce fire
//
// Empty roots or false DemandFunc => watch nothing (never falls back to $HOME).
package filewatch

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxDepth         = 16
	maxWatches       = 4000
	maxFiles         = 12000
	maxBatchPaths    = 200
	debounceWindow   = 250 * time.Millisecond
	pollFastInterval = time.Second
	pollWarmInterval = 3 * time.Second
	pollIdleInterval = 10 * time.Second
)

// FireFunc dispatches a lifecycle hook (typically hooks.FireAsync).
type FireFunc func(ctx context.Context, event string, payload map[string]string)

// RootsFunc returns the directories that are safe to watch (active project roots).
// An empty list means nothing is watched (never falls back to $HOME).
type RootsFunc func() []string

// DemandFunc reports whether any consumer (enabled file:* hooks or enabled filewatch
// bot triggers) is currently interested in filesystem change notifications (A3).
type DemandFunc func() bool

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

// debounce coalesces burst file changes across paths into a single file:changed event (A3).
type debounce struct {
	mu    sync.Mutex
	paths map[string]struct{}
	timer *time.Timer
	fire  FireFunc
}

func newDebounce(fire FireFunc) *debounce {
	return &debounce{paths: map[string]struct{}{}, fire: fire}
}

func (d *debounce) schedule(path string) {
	if path == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.paths) < maxBatchPaths {
		d.paths[path] = struct{}{}
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(debounceWindow, d.fireBatch)
}

func (d *debounce) fireBatch() {
	d.mu.Lock()
	if len(d.paths) == 0 {
		d.mu.Unlock()
		return
	}
	batch := make([]string, 0, len(d.paths))
	for p := range d.paths {
		batch = append(batch, p)
	}
	clear(d.paths)
	d.timer = nil
	fire := d.fire
	d.mu.Unlock()

	if fire == nil || len(batch) == 0 {
		return
	}
	slices.Sort(batch)
	if len(batch) > maxBatchPaths {
		batch = batch[:maxBatchPaths]
	}
	encoded, _ := json.Marshal(batch)
	fire(context.Background(), "file:changed", map[string]string{
		"path":  batch[0],
		"paths": string(encoded),
		"count": strconv.Itoa(len(batch)),
	})
}

func (d *debounce) flush() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	clear(d.paths)
}

func (d *debounce) setFire(fire FireFunc) {
	d.mu.Lock()
	d.fire = fire
	d.mu.Unlock()
}
