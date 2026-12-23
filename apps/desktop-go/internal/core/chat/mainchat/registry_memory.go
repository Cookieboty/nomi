package mainchat

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

// ForceAbortForMemory 内存守护专用：先立即强杀进程树/进程组（即使会话 actor 尚未加载），
// 再取消当前会话运行、写入明确的终止原因（不触发自动重放）并释放全部常驻 runtime 句柄。
func (r *Registry) ForceAbortForMemory(convID string, pids []int, reason string) bool {
	killed := 0
	for _, pid := range pids {
		if pid > 1 {
			killed += nodeproc.ForceKillTree(pid)
		}
	}
	if r == nil || convID == "" {
		return killed > 0
	}
	if reason == "" {
		reason = "aborted by memory governor; no automatic replay"
	}
	r.mu.Lock()
	a := r.actors[convID]
	var hooks []func(string)
	for _, release := range r.releases {
		if release != nil {
			hooks = append(hooks, release)
		}
	}
	r.mu.Unlock()

	if a == nil {
		return killed > 0
	}
	a.cancel()
	a.session.Interrupt(reason)
	releaseHooksParallel(convID, hooks)
	r.changed(convID)
	return true
}
