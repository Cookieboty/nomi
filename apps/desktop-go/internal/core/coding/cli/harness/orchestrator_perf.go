package harness

import (
	"sync"
)

const winKeyCacheMax = 1024

var (
	winKeyCacheMu sync.RWMutex
	winKeyCache   = map[string]string{}
)

// winKeyCached memoizes winKey(p) so KnownDir does not invoke filepath.EvalSymlinks
// repeatedly for every tab, recent directory, and worktree under o.mu.
func winKeyCached(p string) string {
	if p == "" {
		return ""
	}
	winKeyCacheMu.RLock()
	if v, ok := winKeyCache[p]; ok {
		winKeyCacheMu.RUnlock()
		return v
	}
	winKeyCacheMu.RUnlock()

	v := winKey(p)
	winKeyCacheMu.Lock()
	if len(winKeyCache) >= winKeyCacheMax {
		clear(winKeyCache)
	}
	winKeyCache[p] = v
	winKeyCacheMu.Unlock()
	return v
}
