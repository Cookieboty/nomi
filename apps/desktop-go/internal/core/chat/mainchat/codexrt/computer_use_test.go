package codexrt

import (
	"strings"
	"testing"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestComputerUseFailureHint(t *testing.T) {
	const host = "The browser access host is unavailable"
	o := util.NewObj
	item := o("type", "mcpToolCall", "server", "cua_repl", "tool", "js", "status", "failed",
		"error", o("message", host+". Secret output."))
	feedback := computerUseFeedback(nil, "auto")
	if hint, notice := feedback(item); hint != browserHostUnavailable || notice != i18n.T("electron.common.codex-browser-no-connection") || strings.Contains(hint+notice, "Secret") {
		t.Fatal(hint, notice)
	}
	env := []string{"BROWSER_USE_ACCESS_EXECUTOR_ID=Secret", "BROWSER_USE_ACCESS_PIPE_PATH=Secret", "BROWSER_USE_ACCESS_VERIFYING_IDENTITY=Secret"}
	if _, notice := computerUseFeedback(env, "auto")(item); notice != i18n.T("electron.common.codex-browser-unavailable") || strings.Contains(notice, "Secret") {
		t.Fatal(notice)
	}
	withContext := append(append([]string(nil), env...), "NOMI_MCP_TOKEN_NOMI_CONTEXT=tok-123")
	if hint, notice := computerUseFeedback(withContext, "auto")(item); hint != browserHostFallbackToNomi || notice != "" {
		t.Fatalf("expected fallback hint when nomi-context MCP is mounted, got hint=%q notice=%q", hint, notice)
	}
	if browserEnvComplete(env[:2]) || browserEnvComplete(append(env, "BROWSER_USE_ACCESS_EXECUTOR_ID= ")) || computerUseFeedback(env, "deny") != nil {
		t.Fatal("incomplete environment or denied tools should not count as usable")
	}
	for key, value := range map[string]string{"status": "completed", "server": "other", "tool": "js_reset", "type": "commandExecution"} {
		other := item.Clone()
		other.Set(key, value)
		if hint, notice := feedback(other); hint != "" || notice != "" {
			t.Fatal("false match on", key)
		}
	}
	item.Set("error", o("message", "window minimized"))
	if hint, notice := feedback(item); hint != "" || notice != "" {
		t.Fatal("unrelated failure")
	}
	item.Set("result", o("content", []any{o("type", "text", "text", "unknown or expired node_repl continuation")}))
	if hint, notice := feedback(item); hint != continuationExpired || notice != i18n.T("electron.common.codex-action-expired") {
		t.Fatal("missing expiry hint")
	}
}

func TestMcpApprovalLabel(t *testing.T) {
	w := &worker{active: &turn{started: true, events: make(chan cr.Event, 1), approvals: make(map[string]*util.Obj)}}
	for method, want := range map[string]string{"mcpServer/elicitation/request": "MCP: cua_repl", "item/commandExecution/requestApproval": "bash"} {
		req := util.NewObj("method", method, "serverName", "cua_repl", "summary", "Allow?")
		if failure := w.onPermissionLocked(util.NewObj("id", method, "request", req)); failure != "" {
			t.Fatal(failure)
		}
		info := (<-w.active.events).ApprovalInfo
		if info.Tool != want || info.Summary != "Allow?" {
			t.Fatal(info)
		}
		if want == "bash" && (info.Danger != "destructive" || info.Risk != "high") ||
			want != "bash" && (info.Danger != "" || info.Risk != "") {
			t.Fatal(info)
		}
	}
}
