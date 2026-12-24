package delegate

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type syncPermHarness struct {
	*fakeHarness
	pmu     sync.Mutex
	permL   map[string][]func(TabPermissionEvent)
	replies []string
	replied chan struct{}
}

func (h *syncPermHarness) OnTabPermission(tabID string, fn func(TabPermissionEvent)) func() {
	h.pmu.Lock()
	if h.permL == nil {
		h.permL = map[string][]func(TabPermissionEvent){}
	}
	h.permL[tabID] = append(h.permL[tabID], fn)
	h.pmu.Unlock()
	return func() {
		h.pmu.Lock()
		delete(h.permL, tabID)
		h.pmu.Unlock()
	}
}

func (h *syncPermHarness) ReplyPermission(tabID, requestID string, allow bool) bool {
	h.pmu.Lock()
	tag := "deny"
	if allow {
		tag = "allow"
	}
	h.replies = append(h.replies, tabID+"/"+requestID+"/"+tag)
	h.pmu.Unlock()
	if h.replied != nil {
		select {
		case h.replied <- struct{}{}:
		default:
		}
	}
	return true
}

func (h *syncPermHarness) emitPerm(ev TabPermissionEvent) {
	h.pmu.Lock()
	ls := append([]func(TabPermissionEvent){}, h.permL[ev.TabID]...)
	h.pmu.Unlock()
	for _, fn := range ls {
		fn(ev)
	}
}

type modeDesktop struct {
	*fakeDesktop
	mode string
}

func (d *modeDesktop) PermissionMode() string { return d.mode }

func newSyncPermService(t *testing.T, tab *util.Obj, sandbox, nomiMode string, autoApprove bool) (*Service, *syncPermHarness) {
	t.Helper()
	log := &envLog{}
	sc := util.NewObj("autoApprove", autoApprove)
	fh := &fakeHarness{sc: sc, base: t.TempDir(), log: log, tabs: []any{tab}}
	sh := &syncPermHarness{fakeHarness: fh, replied: make(chan struct{}, 4)}
	fd := &modeDesktop{fakeDesktop: &fakeDesktop{sc: util.NewObj(), base: fh.base, log: log}, mode: nomiMode}
	s := New(Deps{
		Root:          t.TempDir(),
		Harness:       sh,
		Desktop:       fd,
		SandboxStatus: func() string { return sandbox },
	})
	return s, sh
}

func TestShouldAutoAllowSyncPermission(t *testing.T) {
	claudeDowngraded := func() *util.Obj {
		return util.NewObj(
			"id", "t1", "backend", "claude",
			"permissionMode", "auto", "permissionModeCli", "acceptEdits",
			"delegation", util.NewObj("by", "nomi", "goal", "read"),
		)
	}
	s, sh := newSyncPermService(t, claudeDowngraded(), "on", "manual", false)

	// Allowed: downgraded Claude running safe read-only command under sandbox
	if !s.shouldAutoAllowSyncPermission("t1", TabPermissionEvent{TabID: "t1", ID: "p1", Summary: "Bash: grep -n foo makefile"}, context.Background()) {
		t.Fatal("expected safe Bash command to auto-allow for downgraded Claude under sandbox")
	}

	// Blocked: dangerous classifications, approve-plan, tainted provenance
	for _, tc := range []struct {
		name string
		ev   TabPermissionEvent
		ctx  context.Context
	}{
		{"credential", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: cat ~/.netrc"}, context.Background()},
		{"git credential", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: git credential fill"}, context.Background()},
		{"destructive", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: git push --force"}, context.Background()},
		{"gh merge", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: gh pr merge 1"}, context.Background()},
		{"external", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: git push origin main"}, context.Background()},
		{"external gh", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: gh pr create --title x"}, context.Background()},
		{"approve-plan", TabPermissionEvent{TabID: "t1", ID: "p", Kind: "approve-plan", Summary: "ExitPlanMode"}, context.Background()},
		{"tainted", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: ls"}, desktop.WithRootProvenance(context.Background(), desktop.CallProvenance{Tainted: true})},
	} {
		if s.shouldAutoAllowSyncPermission("t1", tc.ev, tc.ctx) {
			t.Errorf("%s must not auto-allow", tc.name)
		}
	}

	// Blocked: Claude native auto (not downgraded)
	sh.tabs = []any{util.NewObj(
		"id", "t1", "backend", "claude", "permissionMode", "auto",
		"delegation", util.NewObj("by", "nomi", "goal", "read"),
	)}
	if s.shouldAutoAllowSyncPermission("t1", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: ls"}, context.Background()) {
		t.Fatal("must not bypass Claude native server-side auto classifier")
	}

	// Blocked: takenOver, manual, plan, or independent task tab
	for _, tc := range []struct {
		name string
		tab  *util.Obj
	}{
		{"takenOver", util.NewObj("id", "t1", "backend", "claude", "permissionMode", "auto", "permissionModeCli", "acceptEdits", "delegation", util.NewObj("by", "nomi", "takenOver", true))},
		{"manual", util.NewObj("id", "t1", "backend", "claude", "permissionMode", "manual", "delegation", util.NewObj("by", "nomi"))},
		{"plan", util.NewObj("id", "t1", "backend", "claude", "permissionMode", "plan", "delegation", util.NewObj("by", "nomi"))},
		{"taskTab", util.NewObj("id", "t1", "backend", "claude", "permissionMode", "auto", "permissionModeCli", "acceptEdits", "delegation", util.NewObj("by", "nomi", "taskId", "tk-1"))},
	} {
		sh.tabs = []any{tc.tab}
		if s.shouldAutoAllowSyncPermission("t1", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: ls"}, context.Background()) {
			t.Errorf("%s must not auto-allow", tc.name)
		}
	}

	// Sandbox off + Nomi manual + autoApprove off -> blocked
	sNoSbx, _ := newSyncPermService(t, claudeDowngraded(), "off", "manual", false)
	if sNoSbx.shouldAutoAllowSyncPermission("t1", TabPermissionEvent{TabID: "t1", ID: "p", Summary: "Bash: ls"}, context.Background()) {
		t.Fatal("must not auto-allow when sandbox off and Nomi manual")
	}

	// Sandbox off + Nomi auto -> allowed for safe command
	sNomiAuto, shAuto := newSyncPermService(t, claudeDowngraded(), "off", "auto", false)
	stop := sNomiAuto.watchSyncPermissions("t1", context.Background())
	defer stop()
	shAuto.emitPerm(TabPermissionEvent{TabID: "t1", ID: "p-ok", Summary: "Bash: grep foo bar"})
	select {
	case <-shAuto.replied:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auto-allow reply")
	}
	shAuto.pmu.Lock()
	defer shAuto.pmu.Unlock()
	if len(shAuto.replies) != 1 || shAuto.replies[0] != "t1/p-ok/allow" {
		t.Fatalf("replies=%v want [t1/p-ok/allow]", shAuto.replies)
	}
}
