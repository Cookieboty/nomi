package botrt

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

func TestResolveBotToolsAndGrantRequestScope(t *testing.T) {
	reg := tools.NewInMemory()
	for _, name := range []string{"desktop_request_scope", "fs_list", "fs_read_text", "ask_user"} {
		n := name
		reg.Register(tools.Definition{
			Name:    n,
			Execute: func(context.Context, any, tools.ExecContext) (any, error) { return nil, nil },
		})
	}
	app := &Runtime{toolRegistry: reg}

	if got := app.resolveBotTools(nil, true, false, true); !slices.Contains(got, "desktop_request_scope") {
		t.Fatalf("expected desktop_request_scope exposed to interactive project bot, got %v", got)
	}
	if got := app.resolveBotTools(nil, true, false, false); slices.Contains(got, "desktop_request_scope") {
		t.Fatalf("expected desktop_request_scope blocked for non-interactive bot, got %v", got)
	}
	if got := app.resolveBotTools(nil, false, true, true); slices.Contains(got, "desktop_request_scope") {
		t.Fatalf("expected desktop_request_scope blocked when project ops disabled, got %v", got)
	}
	if got := app.resolveBotTools([]string{"desktop_request_scope", "fs_list"}, true, false, false); slices.Contains(got, "desktop_request_scope") {
		t.Fatalf("expected explicit desktop_request_scope blocked for non-interactive bot, got %v", got)
	}
	if got := app.resolveBotTools([]string{"desktop_request_scope", "fs_list"}, false, false, true); slices.Contains(got, "desktop_request_scope") {
		t.Fatalf("expected explicit desktop_request_scope blocked when project ops disabled, got %v", got)
	}
	if got := app.resolveBotTools([]string{"desktop_request_scope", "fs_list"}, true, false, true); !slices.Contains(got, "desktop_request_scope") {
		t.Fatalf("expected explicit desktop_request_scope allowed for interactive project bot, got %v", got)
	}
	if got := app.resolveBotTools(nil, false, false, true, true); !slices.Contains(got, "fs_read_text") {
		t.Fatalf("expected clean manual Bot to receive attachment read tools, got %v", got)
	}
	if got := app.resolveBotTools(nil, false, false, true); got == nil || len(got) != 0 {
		t.Fatalf("expected explicit empty allowlist without grants or attachments, got %#v", got)
	}
	if got := app.resolveBotTools([]string{"fs_list"}, false, false, true); got == nil || len(got) != 0 {
		t.Fatalf("expected project tools blocked without a grant or attachments, got %#v", got)
	}
	empty := &Runtime{toolRegistry: tools.NewInMemory()}
	if got := empty.resolveBotTools(nil, false, false, true, true); got == nil || len(got) != 0 {
		t.Fatalf("expected explicit empty allowlist with no attachment tools, got %#v", got)
	}
	if got := app.resolveBotTools(nil, false, false, false); slices.Contains(got, "fs_read_text") {
		t.Fatalf("expected non-interactive Bot to omit attachment read tools, got %v", got)
	}

	s, err := bots.NewStore(filepath.Join(t.TempDir(), "grant.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.UpsertBot(bots.BotSpec{ID: "b1", Name: "B1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	projOff := false
	if _, err := s.UpsertBot(bots.BotSpec{
		ID:           "b_noproj",
		Name:         "NoProj",
		Enabled:      true,
		Capabilities: bots.CapabilityGrant{ProjectOps: &projOff},
	}); err != nil {
		t.Fatal(err)
	}

	_, _ = s.CreateRun(bots.BotRun{ID: "r_manual", BotID: "b1", Status: bots.RunRunning, TriggerKind: "manual", LeaseOwner: "l1"})
	_, _ = s.CreateRun(bots.BotRun{ID: "r_tainted", BotID: "b1", Status: bots.RunRunning, TriggerKind: "manual", TaintedFromExternal: true, LeaseOwner: "l1"})
	_, _ = s.CreateRun(bots.BotRun{ID: "r_sched", BotID: "b1", Status: bots.RunRunning, TriggerKind: "schedule", LeaseOwner: "l1"})
	_, _ = s.CreateRun(bots.BotRun{ID: "r_noproj", BotID: "b_noproj", Status: bots.RunRunning, TriggerKind: "manual", LeaseOwner: "l1"})

	if !(&botWork{store: s, run: "r_manual", lease: "l1"}).granted("desktop_request_scope") {
		t.Fatal("expected clean manual project bot granted desktop_request_scope")
	}
	if (&botWork{store: s, run: "r_tainted", lease: "l1"}).granted("desktop_request_scope") {
		t.Fatal("expected tainted run denied desktop_request_scope")
	}
	if (&botWork{store: s, run: "r_sched", lease: "l1"}).granted("desktop_request_scope") {
		t.Fatal("expected scheduled run denied desktop_request_scope")
	}
	noProject := &botWork{store: s, run: "r_noproj", lease: "l1"}
	if noProject.granted("desktop_request_scope") {
		t.Fatal("expected projectOps=false bot denied desktop_request_scope")
	}
	if !noProject.grantedInput("fs_read_text", map[string]any{"path": "attachment:a1"}) || !noProject.grantedInput("fs_search", map[string]any{"root": "attachment:"}) {
		t.Fatal("expected clean manual Bot to read conversation attachments")
	}
	if noProject.grantedInput("fs_read_text", map[string]any{"path": "/tmp/private"}) || noProject.grantedInput("fs_search", map[string]any{"root": "/tmp", "path": "attachment:"}) {
		t.Fatal("attachment access must not grant access to ordinary files")
	}
	for _, bad := range []string{"attachment:", "attachment:../secret", "attachment:a/b", "attachment:bad id"} {
		if noProject.grantedInput("fs_read_text", map[string]any{"path": bad}) {
			t.Fatalf("expected invalid attachment ref %q denied", bad)
		}
	}
	if noProject.grantedInput("fs_write_text", map[string]any{"path": "attachment:a1"}) {
		t.Fatal("expected clean manual Bot without project ops to deny file writes")
	}
	if !noProject.grantedInput("view_image", map[string]any{"attachment_id": "a1"}) || !noProject.grantedInput("view_image", map[string]any{"path": "attachment:a1"}) {
		t.Fatal("expected clean manual Bot to allow view_image for owned attachment refs")
	}
	for _, bad := range []map[string]any{
		{"path": "/tmp/private.png"},
		{"path": "attachment:../secret"},
		{"attachment_id": "a1", "path": "attachment:a1"},
	} {
		if noProject.grantedInput("view_image", bad) {
			t.Fatalf("expected view_image denied for %v", bad)
		}
	}
}

func TestManualGrantedPathsMergePreservingProjectRoots(t *testing.T) {
	s, err := bots.NewStore(filepath.Join(t.TempDir(), "merge.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	canon := func(dir string) string {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return real
		}
		return dir
	}
	projRoot := canon(t.TempDir())
	extraRoot := canon(t.TempDir())
	scratchDir := canon(t.TempDir())

	if _, err := s.UpsertBot(bots.BotSpec{
		ID: "b_merge", Name: "Merge", Enabled: true,
		Workflows: []bots.Workflow{{ID: "secondary", Name: "Secondary"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRun(bots.BotRun{
		ID:          "r_merge_1",
		BotID:       "b_merge",
		Status:      bots.RunRunning,
		TriggerKind: "manual",
		LeaseOwner:  "l1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRun(bots.BotRun{
		ID:          "r_sched_1",
		BotID:       "b_merge",
		Status:      bots.RunRunning,
		TriggerKind: "schedule",
		LeaseOwner:  "l2",
	}); err != nil {
		t.Fatal(err)
	}

	broker := desktop.NewPermissionBroker(filepath.Join(t.TempDir(), "perm.json"), desktop.GuardEnv{Platform: desktop.Platform()}, desktop.BrokerOpts{})
	broker.ProjectRoots = func(id string) (string, []string) {
		if id == "p1" {
			return projRoot, nil
		}
		return "", nil
	}
	scope := broker.Grant(extraRoot, "read", "folder", false)
	if err := s.SaveManualScope("r_merge_1", "l1", scope.ID, extraRoot); err != nil {
		t.Fatal(err)
	}

	grant, ok := currentBotLiveGrantWithScratch(s, "r_merge_1", "l1", []string{"p1"}, scratchDir, broker)
	if !ok {
		t.Fatal("expected manual live grant ok")
	}
	if !slices.Contains(grant.Paths, projRoot) || !slices.Contains(grant.Paths, extraRoot) || !slices.Contains(grant.Paths, scratchDir) {
		t.Fatalf("expected project root, extra granted path, and scratch dir preserved, got %v", grant.Paths)
	}

	if sched, ok := currentBotLiveGrantWithScratch(s, "r_sched_1", "l2", []string{"p1"}, scratchDir, broker); ok && slices.Contains(sched.Paths, extraRoot) {
		t.Fatal("scheduled run inherited a manual grant")
	}
	if _, err := s.CreateRun(bots.BotRun{
		ID: "r_other", BotID: "b_merge", Status: bots.RunRunning, TriggerKind: "manual", LeaseOwner: "l3",
		PlaybookSnapshot: &bots.PlaybookSnapshot{WorkflowID: "secondary"},
	}); err != nil {
		t.Fatal(err)
	}
	if other, ok := currentBotLiveGrant(s, "r_other", "l3", []string{"p1"}, broker); !ok || slices.Contains(other.Paths, extraRoot) {
		t.Fatalf("another workflow inherited the grant: %+v", other)
	}
	if removed, err := s.RevokeManualScope("b_merge", "primary", extraRoot); !removed || err != nil {
		t.Fatalf("revoke workflow grant: %v %v", removed, err)
	}
	if live, ok := currentBotLiveGrant(s, "r_merge_1", "l1", []string{"p1"}, broker); !ok || slices.Contains(live.Paths, extraRoot) || !slices.Contains(live.Paths, projRoot) {
		t.Fatalf("unexpected paths after workflow revocation: %+v", live)
	}
	if err := s.SaveManualScope("r_merge_1", "l1", scope.ID, extraRoot); err != nil {
		t.Fatal(err)
	}
	if !broker.Revoke(scope.ID) {
		t.Fatal("revoke failed")
	}
	broker.Grant(extraRoot, "read-write", "folder", false)
	if grant, ok := currentBotLiveGrantWithScratch(s, "r_merge_1", "l1", []string{"p1"}, scratchDir, broker); !ok || slices.Contains(grant.Paths, extraRoot) || !slices.Contains(grant.Paths, projRoot) {
		t.Fatalf("unexpected grant after broker reauthorization: %+v", grant)
	}
}
