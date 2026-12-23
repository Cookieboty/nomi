package fleet

import (
	"fmt"
	"sort"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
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
