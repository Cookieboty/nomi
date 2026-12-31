package utils

import (
	"path/filepath"
	"sync"
)

var (
	pathLocksMu sync.Mutex
	pathLocks   = map[string]*pathLockEntry{}
)

type pathLockEntry struct {
	mu   sync.Mutex
	refs int
}

// LockPath returns an unlock function guarding in-process read-modify-write access
// to the same file path across distinct store instances (e.g. settings.json shared
// between app/settings and app/mobilecp).
func LockPath(path string) func() {
	key := filepath.Clean(path)
	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}
	pathLocksMu.Lock()
	entry := pathLocks[key]
	if entry == nil {
		entry = &pathLockEntry{}
		pathLocks[key] = entry
	}
	entry.refs++
	pathLocksMu.Unlock()

	entry.mu.Lock()
	var once sync.Once
	return func() {
		once.Do(func() {
			entry.mu.Unlock()
			pathLocksMu.Lock()
			entry.refs--
			if entry.refs == 0 {
				delete(pathLocks, key)
			}
			pathLocksMu.Unlock()
		})
	}
}
