package delegate

import (
	"context"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// TabPermissionEvent carries a narrow snapshot of a CLI tab permission request.
type TabPermissionEvent struct {
	TabID   string
	ID      string
	Kind    string
	Summary string
}

// PermissionHarness is an optional harness extension used by synchronous delegations
// to auto-allow safe commands using the same deterministic classifier as background tasks.
type PermissionHarness interface {
	OnTabPermission(tabID string, fn func(TabPermissionEvent)) func()
	ReplyPermission(tabID, requestID string, allow bool) bool
}

var permClassRank = map[string]int{"external": 1, "never": 2, "credential": 3}

func classifyPermissionSummary(summary string) string {
	a := desktop.ClassifyCommand(summary)
	b := ""
	if i := strings.Index(summary, ":"); i >= 0 {
		b = desktop.ClassifyCommand(summary[i+1:])
	}
	if a == "" {
		return b
	}
	if b == "" || permClassRank[a] >= permClassRank[b] {
		return a
	}
	return b
}

func (s *Service) shouldAutoAllowSyncPermission(tabID string, ev TabPermissionEvent, sig context.Context) bool {
	if ev.ID == "" || ev.Kind == "approve-plan" {
		return false
	}
	if prov, ok := desktop.ProvenanceFrom(sig); ok && prov.Tainted {
		return false
	}
	if classifyPermissionSummary(ev.Summary) != "" {
		return false
	}
	relaxed := s.sandboxStatus() == "on" ||
		(s.d.Desktop != nil && s.d.Desktop.PermissionMode() == "auto") ||
		(s.d.Harness != nil && s.d.Harness.AutoApproveEnabled()) ||
		(func() bool {
			bg := desktop.BackgroundFrom(sig)
			return bg != nil && !bg.Tainted && (bg.Autonomous || bg.AutoJudge)
		})()
	if !relaxed {
		return false
	}
	tab := s.findTab(tabID)
	if tab == nil {
		return false
	}
	d := delegationOf(tab)
	if d == nil || d.Get("by") != "nomi" || util.Truthy(d.Get("takenOver")) || util.Truthy(d.Get("taskId")) {
		return false
	}
	mode := util.Str(tab.Get("permissionMode"))
	if mode == "plan" || mode == "manual" {
		return false
	}
	backend := util.Str(tab.Get("backend"))
	cliMode := util.Str(tab.Get("permissionModeCli"))
	// Never bypass Claude's native server-side auto classifier; only intervene when
	// Claude was downgraded to acceptEdits (permissionModeCli != "") or another CLI asks in acceptEdits/auto.
	if backend == "claude" && mode == "auto" && cliMode == "" {
		return false
	}
	return true
}

// WatchHarnessPermission subscribes to permission events for tabID on a harness event bus.
func WatchHarnessPermission(events interface{ OnOff(string, func(any)) func() }, tabID string, fn func(TabPermissionEvent)) func() {
	if events == nil || tabID == "" || fn == nil {
		return func() {}
	}
	return events.OnOff("event", func(v any) {
		if ev, ok := ParseTabPermissionEvent(tabID, v); ok {
			fn(ev)
		}
	})
}

// ParseTabPermissionEvent extracts a permission event targeting tabID from an orchestrator event payload.
func ParseTabPermissionEvent(tabID string, v any) (TabPermissionEvent, bool) {
	x, ok := v.(*util.Obj)
	if !ok || util.Str(x.Get("tabId")) != tabID {
		return TabPermissionEvent{}, false
	}
	ev, _ := x.Get("event").(*util.Obj)
	if ev == nil || util.Str(ev.Get("type")) != "permission" {
		return TabPermissionEvent{}, false
	}
	return TabPermissionEvent{
		TabID: tabID, ID: util.Str(ev.Get("id")),
		Kind: util.Str(ev.Get("kind")), Summary: util.Str(ev.Get("summary")),
	}, true
}

func (s *Service) watchSyncPermissions(tabID string, sig context.Context) func() {
	ph, ok := s.d.Harness.(PermissionHarness)
	if !ok || tabID == "" {
		return func() {}
	}
	return ph.OnTabPermission(tabID, func(ev TabPermissionEvent) {
		if !s.shouldAutoAllowSyncPermission(tabID, ev, sig) {
			return
		}
		go ph.ReplyPermission(tabID, ev.ID, true)
	})
}
