package mainchat

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

const (
	maxMemoryContinues         = 2
	memoryContinueWindow       = 15 * time.Minute
	defaultMemoryContinueDelay = 3 * time.Second
	defaultMemoryContinuePoll  = 1 * time.Second
	defaultMemoryContinueWait  = 30 * time.Second
	defaultTrimSteerDelay      = 300 * time.Millisecond
)

func (r *Registry) isClosed() bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	return closed
}

// TrimMemoryDescendants 第一层内存止血：仅强杀高内存非受保护子孙进程（保留 CLI 主进程继续完成任务），
// 并在会话仍活跃时写入轻提示 Notice 与异步静默 steer 指令。
func (r *Registry) TrimMemoryDescendants(convID string, descendantPids []int, steerPrompt, noticeText string) bool {
	self := os.Getpid()
	killed := 0
	for _, pid := range descendantPids {
		if pid > 1 && pid != self {
			if nodeproc.KillPid(pid, "SIGKILL") == nil {
				killed++
			}
		}
	}
	if killed == 0 {
		return false
	}
	if r == nil || convID == "" {
		return true
	}
	r.mu.Lock()
	a := r.actors[convID]
	delay := r.trimSteerDelay
	r.mu.Unlock()
	if a == nil {
		return true
	}
	if noticeText != "" && a.session.SetNotice(cr.RuntimeNotice{
		Tag:  "memory",
		Text: noticeText,
		At:   r.nowTime().UnixMilli(),
	}) {
		r.streamChanged(convID)
	}
	if strings.TrimSpace(steerPrompt) != "" {
		if delay == 0 {
			delay = defaultTrimSteerDelay
		}
		go func() {
			if delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-timer.C:
				case <-a.ctx.Done():
					return
				}
			}
			if r.isClosed() || a.ctx.Err() != nil {
				return
			}
			st := a.session.State()
			if st.Phase != cr.PhaseRunning || !st.Capabilities.Steer {
				return
			}
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			defer cancel()
			accepted, err := a.session.SteerWithOptions(ctx, st.Token, steerPrompt, cr.SteerOptions{Silent: true})
			if err != nil {
				log.Printf("[mainchat] steer after memory trim failed for %s: %v", convID, err)
				return
			}
			if accepted {
				log.Printf("[mainchat] steered %s after memory trim", convID)
				r.changed(convID)
			}
		}()
	}
	return true
}

// ForceAbortForMemory 内存守护专用：先在 Session 锁内原子围栏并落盘明确中止原因，
// 再立即强杀进程树/进程组（即使会话 actor 尚未加载），最后释放全部常驻 runtime 句柄。
func (r *Registry) ForceAbortForMemory(convID string, pids []int, reason string) bool {
	ok, _ := r.ForceAbortForMemoryWithSnapshot(convID, pids, reason)
	return ok
}

// ForceAbortForMemoryWithSnapshot 同 ForceAbortForMemory，并返回围栏前活跃状态快照供有界自动续跑使用。
func (r *Registry) ForceAbortForMemoryWithSnapshot(convID string, pids []int, reason string) (bool, cr.MemoryAbortSnapshot) {
	if strings.TrimSpace(reason) == "" {
		reason = "aborted by memory governor; no automatic replay"
	}
	var a *actor
	var snap cr.MemoryAbortSnapshot
	if r != nil && convID != "" {
		r.mu.Lock()
		a = r.actors[convID]
		r.mu.Unlock()
		if a != nil {
			// 先围栏并落盘明确错误原因，防止后续 SIGKILL 触发的 EventFailed 抢先写成无原因 Stopped。
			snap = a.session.AbortForMemory(reason)
		}
	}
	killed := 0
	for _, pid := range pids {
		if pid > 1 {
			killed += nodeproc.ForceKillTree(pid)
		}
	}
	if r == nil || convID == "" {
		return killed > 0, snap
	}
	releasedOK := false
	// 被取消的 actor 不能继续接收新消息。完整释放租约，下一次访问从检查点恢复。
	if a != nil && r.release(convID, a, time.Time{}, reason) == nil {
		releasedOK = true
		r.changed(convID)
	}
	return killed > 0 || snap.WasActive || releasedOK, snap
}

func (r *Registry) pruneMemoryContinueLocked(convID string, now time.Time) []time.Time {
	hist := r.memContinueHistory[convID]
	if len(hist) == 0 {
		return nil
	}
	cutoff := now.Add(-memoryContinueWindow)
	kept := hist[:0]
	for _, ts := range hist {
		if !ts.Before(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(r.memContinueHistory, convID)
		return nil
	}
	r.memContinueHistory[convID] = kept
	return kept
}

// CanAutoContinueMemory 检查该会话当前是否仍在内存强杀自动续跑窗口配额内。
func (r *Registry) CanAutoContinueMemory(convID string) bool {
	if r == nil || convID == "" {
		return false
	}
	now := r.nowTime()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	return len(r.pruneMemoryContinueLocked(convID, now)) < maxMemoryContinues
}

func lastNonTombstoneEntryID(entries []cr.Entry) string {
	for i := len(entries) - 1; i >= 0; i-- {
		if !entries[i].Tombstone {
			return entries[i].ID
		}
	}
	return ""
}

// ScheduleMemoryContinue 在内存强杀活跃轮次后安排一次有界自动续跑：
// 等待短暂冷却及内存压力解除，确认用户期间未介入后收敛状态并发送全新的续跑消息。
func (r *Registry) ScheduleMemoryContinue(convID string, snap cr.MemoryAbortSnapshot, promptFn func(attempt, max int) string, holding func() bool) bool {
	if r == nil || convID == "" || !snap.WasActive || promptFn == nil {
		return false
	}
	now := r.nowTime()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return false
	}
	kept := r.pruneMemoryContinueLocked(convID, now)
	if len(kept) >= maxMemoryContinues {
		r.mu.Unlock()
		return false
	}
	if r.memContinueHistory == nil {
		r.memContinueHistory = map[string][]time.Time{}
	}
	r.memContinueHistory[convID] = append(kept, now)
	attempt := len(r.memContinueHistory[convID])
	delay := r.memoryContinueDelay
	poll := r.memoryContinuePoll
	maxWait := r.memoryContinueWait
	r.mu.Unlock()

	if delay <= 0 {
		delay = defaultMemoryContinueDelay
	}
	if poll <= 0 {
		poll = defaultMemoryContinuePoll
	}
	if maxWait <= 0 {
		maxWait = defaultMemoryContinueWait
	}

	go func() {
		time.Sleep(delay)
		if r.isClosed() {
			return
		}
		if holding != nil {
			deadline := time.Now().Add(maxWait)
			for holding() {
				if r.isClosed() || time.Now().After(deadline) {
					return
				}
				time.Sleep(poll)
			}
		}
		if r.isClosed() {
			return
		}
		a, err := r.get(convID)
		if err != nil {
			log.Printf("[mainchat] memory auto-continue skipped for %s: get failed: %v", convID, err)
			return
		}
		st := a.session.State()
		switch {
		case st.Phase == cr.PhaseUncertain:
			if st.Generation < snap.Generation {
				return
			}
			if snap.Backend != "" && st.Backend != snap.Backend {
				return
			}
			if snap.EntryID != "" && lastNonTombstoneEntryID(a.session.Messages()) != snap.EntryID {
				return
			}
			if snap.Reason != "" && st.Detail != snap.Reason {
				return
			}
			gen := st.Generation
			if err := r.Resolve(convID, "abandon", true, &gen); err != nil {
				log.Printf("[mainchat] memory auto-continue abandon failed for %s: %v", convID, err)
				return
			}
			st, err = r.State(convID)
			if err != nil {
				return
			}
		case st.Phase == cr.PhaseIdle:
			if snap.Backend != "" && st.Backend != snap.Backend {
				return
			}
			if snap.EntryID != "" && lastNonTombstoneEntryID(a.session.Messages()) != snap.EntryID {
				return
			}
		default:
			return
		}
		nowMs := r.nowTime().UnixMilli()
		req := cr.Request{
			MessageID: fmt.Sprintf("mem-continue-%d", nowMs),
			TurnID:    fmt.Sprintf("turn-mem-continue-%d", nowMs),
			Text:      promptFn(attempt, maxMemoryContinues),
			Retry:     false,
		}
		if _, err := r.Send(context.Background(), convID, req, st.Generation); err != nil {
			log.Printf("[mainchat] memory auto-continue send failed for %s: %v", convID, err)
		}
	}()
	return true
}

// AbortMemoryConversation 内存守护第二层强杀入口：按续跑配额选择文案、围栏强杀并在允许时调度有界自动续跑。
func (r *Registry) AbortMemoryConversation(convID string, pids []int, allowContinue bool, abortMsg, exhaustedMsg string, promptFn func(attempt, max int) string, isHolding func() bool) bool {
	if r == nil {
		return false
	}
	canContinue := allowContinue && r.CanAutoContinueMemory(convID)
	msg := abortMsg
	if !canContinue && allowContinue && exhaustedMsg != "" {
		msg = exhaustedMsg
	}
	ok, snap := r.ForceAbortForMemoryWithSnapshot(convID, pids, msg)
	if ok && snap.WasActive && canContinue {
		r.ScheduleMemoryContinue(convID, snap, promptFn, isHolding)
	}
	return ok
}
