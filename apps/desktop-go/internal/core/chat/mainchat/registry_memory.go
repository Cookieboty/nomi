package mainchat

import (
	"time"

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
	r.mu.Unlock()
	// 被取消的 actor 不能继续接收新消息。完整释放租约，下一次访问从检查点恢复。
	if a == nil || r.release(convID, a, time.Time{}, reason) != nil {
		return killed > 0
	}
	r.changed(convID)
	return true
}
