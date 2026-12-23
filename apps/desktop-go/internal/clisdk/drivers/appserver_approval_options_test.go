package drivers

import (
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func optionIDs(req *util.Obj) []string {
	raw, _ := req.Get("options").([]any)
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if o := util.AsObj(x); o != nil {
			out = append(out, util.Str(o.Get("id")))
		}
	}
	return out
}

func assertSliceEq(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestAppServerApprovalOptionsAndSessionPersist(t *testing.T) {
	d := NewAppServerDriver(AppServerDriverOptions{Child: newFakeChild()})
	var permCount int
	var lastID string
	var lastReq *util.Obj
	d.On(func(e SessionEvent) {
		if e.Get("kind") == "permission" {
			permCount++
			lastID = util.Str(e.Get("id"))
			lastReq = util.AsObj(e.Get("request"))
		}
	})

	// 1. Elicitation without _meta.persist=always exposes accept/accept_session/decline, no raw _meta
	f1 := d.onRequest("mcpServer/elicitation/request", O(
		"serverName", "cua_repl",
		"mode", "form",
		"message", "Allow Computer Use?",
		"_meta", O("codex_approval_kind", "mcp_tool_call", "persist", []any{"session"}),
	))
	if lastReq.Has("_meta") {
		t.Fatalf("raw _meta leaked: %s", util.Stringify(lastReq))
	}
	assertSliceEq(t, optionIDs(lastReq), []string{"accept", "accept_session", "decline"})
	// Single allow does not remember
	if !d.RespondPermission(lastID, O("decision", "allow", "optionId", "accept")) {
		t.Fatal("RespondPermission failed")
	}
	if v, err := f1.Wait(); err != nil || getp(v, "action") != "accept" || util.AsObj(v).Has("_meta") {
		t.Fatalf("unexpected single accept resp: %s err=%v", util.Stringify(v), err)
	}

	// 2. Second request with persist=["session","always"] exposes accept_always
	f2 := d.onRequest("mcpServer/elicitation/request", O(
		"serverName", "cua_repl",
		"mode", "form",
		"message", "Allow Computer Use?",
		"_meta", O("codex_approval_kind", "mcp_tool_call", "persist", []any{"session", "always"}),
	))
	if permCount != 2 {
		t.Fatalf("expected second prompt after single accept, got %d", permCount)
	}
	assertSliceEq(t, optionIDs(lastReq), []string{"accept", "accept_session", "accept_always", "decline"})
	if !d.RespondPermission(lastID, O("decision", "allow", "optionId", "accept_session")) {
		t.Fatal("RespondPermission failed")
	}
	v2, err := f2.Wait()
	if err != nil || getp(v2, "action") != "accept" {
		t.Fatalf("unexpected session accept resp: %s err=%v", util.Stringify(v2), err)
	}
	if meta := util.AsObj(util.AsObj(v2).Get("_meta")); meta == nil || meta.Get("persist") != "session" {
		t.Fatalf("missing _meta.persist=session: %s", util.Stringify(v2))
	}

	// 3. Third identical elicitation is auto-accepted without emitting permission event
	f3 := d.onRequest("mcpServer/elicitation/request", O(
		"serverName", "cua_repl",
		"mode", "form",
		"message", "Allow Computer Use?",
		"_meta", O("codex_approval_kind", "mcp_tool_call"),
	))
	if permCount != 2 {
		t.Fatalf("expected auto-accept without new prompt, permCount=%d", permCount)
	}
	v3, err := f3.Wait()
	if err != nil || getp(v3, "action") != "accept" {
		t.Fatalf("unexpected auto-accept resp: %s err=%v", util.Stringify(v3), err)
	}
	if meta := util.AsObj(util.AsObj(v3).Get("_meta")); meta == nil || meta.Get("persist") != "session" {
		t.Fatalf("missing _meta.persist=session on auto-accept: %s", util.Stringify(v3))
	}

	// 4. Command execution with execpolicy & network amendments
	f4 := d.onRequest("item/commandExecution/requestApproval", O(
		"command", "curl https://example.com",
		"proposedExecpolicyAmendment", []any{"curl"},
		"proposedNetworkPolicyAmendments", []any{
			O("action", "deny", "host", "bad.local"),
			O("action", "allow", "host", "example.com"),
		},
	))
	assertSliceEq(t, optionIDs(lastReq), []string{
		"accept", "acceptForSession", "acceptWithExecpolicyAmendment", "applyNetworkPolicyAmendment", "decline",
	})
	if !d.RespondPermission(lastID, O("decision", "allow", "optionId", "acceptWithExecpolicyAmendment")) {
		t.Fatal("RespondPermission failed")
	}
	v4, err := f4.Wait()
	dec4 := util.AsObj(util.AsObj(v4).Get("decision"))
	if err != nil || dec4 == nil || util.AsObj(dec4.Get("acceptWithExecpolicyAmendment")) == nil {
		t.Fatalf("unexpected execpolicy resp: %s err=%v", util.Stringify(v4), err)
	}

	// 5. File change acceptForSession
	f5 := d.onRequest("item/fileChange/requestApproval", O("reason", "edit"))
	assertSliceEq(t, optionIDs(lastReq), []string{"accept", "acceptForSession", "decline"})
	if !d.RespondPermission(lastID, O("decision", "allow", "optionId", "acceptForSession")) {
		t.Fatal("RespondPermission failed")
	}
	if v5, err := f5.Wait(); err != nil || getp(v5, "decision") != "acceptForSession" {
		t.Fatalf("unexpected fileChange resp: %s err=%v", util.Stringify(v5), err)
	}

	// 6. Permissions requestApproval scope_session
	f6 := d.onRequest("item/permissions/requestApproval", O("permissions", O("network", O("enabled", true))))
	assertSliceEq(t, optionIDs(lastReq), []string{"scope_turn", "scope_session", "decline"})
	if !d.RespondPermission(lastID, O("decision", "allow", "optionId", "scope_session")) {
		t.Fatal("RespondPermission failed")
	}
	if v6, err := f6.Wait(); err != nil || getp(v6, "scope") != "session" {
		t.Fatalf("unexpected permissions resp: %s err=%v", util.Stringify(v6), err)
	}
}

func TestAppServerApprovalFailsClosed(t *testing.T) {
	d := NewAppServerDriver(AppServerDriverOptions{Child: newFakeChild()})
	var id string
	d.On(func(e SessionEvent) { id = util.Str(e.Get("id")) })
	for _, tc := range []struct{ decision, option, want string }{
		{"deny", "acceptForSession", "decline"},
		{"cancel", "accept", "cancel"},
		{"allow", "unknown", "decline"},
		{"allow", "decline", "decline"},
		{"allow", "scope_session", "decline"},
		{"allow", "acceptForSession", "acceptForSession"},
	} {
		f := d.onRequest("item/fileChange/requestApproval", O("reason", "edit"))
		if !d.RespondPermission(id, O("decision", tc.decision, "optionId", tc.option)) {
			t.Fatal("missing permission")
		}
		v, err := f.Wait()
		if err != nil || getp(v, "decision") != tc.want {
			t.Errorf("%s/%s got %s (%v), want %s", tc.decision, tc.option, util.Stringify(v), err, tc.want)
		}
	}
}

func TestSessionApprovalUsesUnclippedRequest(t *testing.T) {
	d := NewAppServerDriver(AppServerDriverOptions{Child: newFakeChild()})
	var events int
	var id string
	d.On(func(e SessionEvent) {
		if e.Get("kind") == "permission" {
			events++
			id = util.Str(e.Get("id"))
		}
	})
	for i, op := range []struct{ suffix, tool string }{{"A", "first"}, {"B", "first"}, {"B", "other"}} {
		f := d.onRequest("mcpServer/elicitation/request", O("serverName", "demo", "mode", "form",
			"message", strings.Repeat("x", 210)+op.suffix, "_meta", O("codex_approval_kind", "mcp_tool_call", "tool", op.tool)))
		if events != i+1 || !d.RespondPermission(id, O("decision", "allow", "optionId", "accept_session")) {
			t.Fatal("different request reused a grant", op)
		}
		if _, err := f.Wait(); err != nil {
			t.Fatal(err)
		}
	}
}
