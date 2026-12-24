package fleet

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

// BuildExternalManagedUnits 将 nodeproc 注册表中非 harness（mainchat/mcp/shell）的活跃托管进程
// 按 (OwnerKind, OwnerID) 聚合成统一的 ManagedUnit 切片，供 fleet 内存守护监管。
func BuildExternalManagedUnits() []ManagedUnit {
	live := nodeproc.LiveManaged()
	if len(live) == 0 {
		return nil
	}
	byKey := map[string]*ManagedUnit{}
	for _, p := range live {
		if p.Meta.OwnerKind == "" || p.Meta.OwnerKind == "harness" {
			continue
		}
		id := p.Meta.OwnerID
		if id == "" {
			id = fmt.Sprintf("%d", p.Pid)
		}
		key := p.Meta.OwnerKind + ":" + id
		u := byKey[key]
		if u == nil {
			origin := p.Meta.OwnerKind
			if origin == "mainchat" {
				origin = "chat"
			}
			title := p.Meta.Label
			if title == "" {
				title = origin
			}
			u = &ManagedUnit{Kind: p.Meta.OwnerKind, ID: id, Title: title, Origin: origin}
			byKey[key] = u
		}
		u.RootPids = append(u.RootPids, p.Pid)
	}
	if len(byKey) == 0 {
		return nil
	}
	out := make([]ManagedUnit, 0, len(byKey))
	for _, u := range byKey {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return out
}

// FormatAbortMessage 根据强杀原因生成面向用户的双语文案（i18n）。
func FormatAbortMessage(u ManagedUnit, r AbortReason) string {
	title := u.Title
	if title == "" {
		title = u.Kind
	}
	if r.Code == "total_budget" {
		return i18n.T("electron.common.cli-aborted-memory-budget", title, FormatBytes(r.TotalBytes), FormatBytes(r.BudgetBytes))
	}
	return i18n.T("electron.common.cli-aborted-memory-limit", title, FormatBytes(r.UsedBytes), FormatBytes(r.LimitBytes))
}

// FormatTopProcs 将 Top 进程摘要拼接为简短字符串。
func FormatTopProcs(top []string) string {
	if len(top) == 0 {
		return "unknown"
	}
	return strings.Join(top, ", ")
}

// FormatTrimNotice 生成第一层精准清理子进程时的前端轻提示文案。
func FormatTrimNotice(r AbortReason) string {
	return i18n.T("electron.common.cli-trimmed-memory-notice", FormatBytes(r.UsedBytes), FormatBytes(r.LimitBytes))
}

// FormatTrimSteerMessage 生成第一层精准清理后注入给 CLI 的内存保护 steer 提示。
func FormatTrimSteerMessage(r AbortReason) string {
	return i18n.T("electron.common.cli-trimmed-memory-steer", FormatBytes(r.UsedBytes), FormatBytes(r.LimitBytes), FormatTopProcs(r.TopProcs))
}

// FormatMemoryContinuePrompt 生成第二层整树强杀后的自动续跑提示词。
func FormatMemoryContinuePrompt(attempt, maxAttempts int, r AbortReason) string {
	return i18n.T("electron.common.cli-memory-continue-prompt", attempt, maxAttempts, FormatBytes(r.UsedBytes), FormatBytes(r.LimitBytes), FormatTopProcs(r.TopProcs))
}

// FormatAbortExhaustedMessage 生成达到自动续跑上限后的强杀提示文案。
func FormatAbortExhaustedMessage(u ManagedUnit, r AbortReason) string {
	title := u.Title
	if title == "" {
		title = u.Kind
	}
	return i18n.T("electron.common.cli-aborted-memory-limit-exhausted", title, FormatBytes(r.UsedBytes), FormatBytes(r.LimitBytes), FormatTopProcs(r.TopProcs))
}

// ExternalFromAgentState 将 agent 监视状态转为外部会话列表（仅限 file 来源）。
func ExternalFromAgentState(st *util.Obj) []ExtSession {
	out := []ExtSession{}
	arr, _ := st.Get("sessions").([]any)
	for _, x := range arr {
		v, ok := x.(*util.Obj)
		if !ok || v.Get("source") != "file" {
			continue
		}
		str := func(k string) string { s, _ := v.Get(k).(string); return s }
		at, _ := v.Get("mtime").(float64)
		if at == 0 {
			at, _ = v.Get("updatedAt").(float64)
		}
		e := ExtSession{ID: str("id"), Kind: str("kind"), Title: str("title"), Cwd: str("cwd"), Status: str("status"),
			Summary: str("summary"), UpdatedAt: int64(at)}
		if b, ok := v.Get("alive").(bool); ok {
			e.Alive = &b
		}
		out = append(out, e)
	}
	return out
}

// TabFromObj 将编排器 ListTabs 的单项转换为看板 Tab 结构。
func TabFromObj(t *util.Obj, pids func(string) []int, perms func(string) int, extraWait func(string) int) Tab {
	str := func(o *util.Obj, k string) string { v, _ := o.Get(k).(string); return v }
	num := func(o *util.Obj, k string) int64 { v, _ := o.Get(k).(float64); return int64(v) }
	id := str(t, "id")
	wait := 0
	if extraWait != nil {
		wait = extraWait(id)
	}
	ft := Tab{ID: id, Title: str(t, "title"), Backend: str(t, "backend"), Cwd: str(t, "cwd"), Status: str(t, "status"),
		HasSession: str(t, "cliSessionId") != "", UpdatedAt: num(t, "updatedAt"), Pids: pids(id),
		PendingPerms: perms(id) + wait}
	if sp, ok := t.Get("sandboxPending").([]any); ok {
		ft.SandboxPending = len(sp)
	}
	if d, ok := t.Get("delegation").(*util.Obj); ok && d.Get("by") == "nomi" && d.Get("takenOver") != true {
		ft.Delegated, ft.CallID, ft.TaskID = true, str(d, "callId"), str(d, "taskId")
		ft.ParentTaskID = str(d, "parentTaskId")
	}
	return ft
}

// ForceKillTrees 强制终止一组进程的完整进程树，返回是否至少终止了一个进程。
func ForceKillTrees(pids []int) bool {
	killed := 0
	for _, pid := range pids {
		killed += nodeproc.ForceKillTree(pid)
	}
	return killed > 0
}

// TabsFromObjs 将编排器 ListTabs 返回的列表批量转换为看板 Tab 结构，并补齐等待提问、冻结与摘要。
func TabsFromObjs(arr []any, tabPids func(string) []int, perms, extraWait func(string) int, waitingQuestions map[string]bool, pausedOf func(string) *Paused, lastReply func(string) string) []Tab {
	out := []Tab{}
	for _, x := range arr {
		t, ok := x.(*util.Obj)
		if !ok {
			continue
		}
		ft := TabFromObj(t, tabPids, perms, extraWait)
		if waitingQuestions[ft.ID] {
			ft.PendingQuestions = 1
		}
		if pausedOf != nil {
			ft.Paused = pausedOf(ft.ID)
		}
		// 已完成卡片上的总结：没在跑的才取（第一次会读一次消息文件，之后在内存里）
		if ft.HasSession && ft.Status != "running" && ft.Status != "queued" && lastReply != nil {
			ft.Summary = lastReply(ft.ID)
		}
		out = append(out, ft)
	}
	return out
}
