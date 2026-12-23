package claude

import (
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func testOptionIDs(ev *util.Obj) []string {
	raw, _ := ev.Get("options").([]any)
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if o := util.AsObj(x); o != nil {
			out = append(out, util.Str(o.Get("id")))
		}
	}
	return out
}

func TestClaudeCanUseToolEmitsOptionsAndSuggestions(t *testing.T) {
	line := `{"type":"control_request","request_id":"req-1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"git status"},"permission_suggestions":[{"type":"addRules","rules":[{"toolName":"Bash"}]}]}}`
	evs := ParseLine(line, nil)
	if len(evs) != 1 || evs[0].Get("type") != "permission" {
		t.Fatalf("expected 1 permission event, got %v", evs)
	}
	ids := testOptionIDs(evs[0])
	want := []string{"allow_once", "allow_session", "allow_suggestions", "deny"}
	if len(ids) != len(want) {
		t.Fatalf("got options %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("got options %v, want %v", ids, want)
		}
	}
	sugs, ok := evs[0].Get("permissionSuggestions").([]any)
	if !ok || len(sugs) != 1 {
		t.Fatalf("expected permissionSuggestions preserved, got %v", evs[0].Get("permissionSuggestions"))
	}

	// ExitPlanMode stays approve-plan with no session options
	exitLine := `{"type":"control_request","request_id":"req-2","request":{"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"steps"}}}`
	exitEvs := ParseLine(exitLine, nil)
	if len(exitEvs) != 1 || exitEvs[0].Get("kind") != "approve-plan" || exitEvs[0].Has("options") {
		t.Fatalf("ExitPlanMode should stay approve-plan without options, got %v", exitEvs)
	}
}
