package igtools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestAutonomousCleanBotBrowserSameSiteAutoAndCrossSitePrompts(t *testing.T) {
	e := newCuEnv(t)
	ui := &autoAllowUI{broker: e.svc.Broker}
	e.svc.Broker.UI = ui
	e.svc.Broker.PermissionMode = func() desktop.PermMode { return "acceptEdits" }

	b := &scriptedBrowser{}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = tools.WithConversation(ctx, "bot:manual:browser-auto")
	ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{
		Level:            3,
		Tainted:          false,
		IgnoreLocalTaint: true,
		Autonomous:       true,
		AutoJudge:        true,
		AskConfirm: func(in desktop.AuthorizeInput, review *desktop.CommandReview) desktop.Decision {
			return e.svc.Broker.PromptConfirm(in, review)
		},
	})
	ctx = WithBotBrowser(ctx, "b1", "Bot", "r1", "n1", []string{"browser_open", "browser_read", "browser_scroll", "browser_click"}, nil, nil)
	ec := tools.ExecContext{ConversationID: "bot:manual:browser-auto", Provider: &tools.ToolCallProvider{ID: "p1", BaseURL: "http://localhost:9000"}}

	// open + read + scroll + same-site click -> 0 UI prompts
	b.pages = append(b.pages,
		normalPage,
		normalPage, normalPage,
		normalPage, `{"done":true,"scrollTop":100,"maxScroll":500,"clientHeight":400}`,
		normalPage, `{"url":"https://8.8.8.8/","target":{"tag":"button","label":"Export","destination":"https://8.8.8.8/csv"}}`, `{"done":true}`, normalPage,
	)
	if out, err := k.browserTool("browser_open", openIn).Execute(ctx, u.NewObj("url", "https://8.8.8.8/"), ec); err != nil || !strings.Contains(u.Stringify(out), `"opened":true`) {
		t.Fatalf("browser_open failed: %s %v", u.Stringify(out), err)
	}
	if out, err := k.browserTool("browser_read", bReadIn).Execute(ctx, u.NewObj(), ec); err != nil || !strings.Contains(u.Stringify(out), `"ok":true`) {
		t.Fatalf("browser_read failed: %s %v", u.Stringify(out), err)
	}
	if out, err := k.browserTool("browser_scroll", bScrollIn).Execute(ctx, u.NewObj("direction", "down"), ec); err != nil || !strings.Contains(u.Stringify(out), `"scrolled":true`) {
		t.Fatalf("browser_scroll failed: %s %v", u.Stringify(out), err)
	}
	if out, err := k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), ec); err != nil || !strings.Contains(u.Stringify(out), `"dispatched":true`) {
		t.Fatalf("same-site browser_click failed: %s %v", u.Stringify(out), err)
	}
	if ui.asked != 0 {
		t.Fatalf("expected 0 prompts for clean autonomous bot same-site browser ops, got %d", ui.asked)
	}

	// cross-site click MUST still prompt user confirmation
	b.pages = append(b.pages,
		normalPage, `{"url":"https://8.8.8.8/","target":{"tag":"a","label":"External","destination":"https://1.1.1.1/"}}`, `{"done":true}`, normalPage,
	)
	if out, err := k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), ec); err != nil || !strings.Contains(u.Stringify(out), `"dispatched":true`) {
		t.Fatalf("cross-site browser_click failed: %s %v", u.Stringify(out), err)
	}
	if ui.asked != 1 {
		t.Fatalf("expected 1 prompt for cross-site browser_click, got %d", ui.asked)
	}
}

func TestResolveWorkspaceRunSkipsWorktreeForWeakCmdAndAllowsGrantedExternalDir(t *testing.T) {
	base := t.TempDir()
	projDir := filepath.Join(base, "repo")
	extDir := filepath.Join(base, "downloads-maas")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	b := desktop.NewPermissionBroker(filepath.Join(base, "s.json"), desktop.GuardEnv{Platform: runtime.GOOS}, desktop.BrokerOpts{})
	b.Grant(projDir, "read-write", "folder", false)
	b.Grant(extDir, "read-write", "folder", false)
	b.ProjectRoots = func(id string) (string, []string) {
		if id == "p1" {
			return projDir, nil
		}
		return "", nil
	}
	k := &deskKit{DeskDeps{Broker: b}}

	ensureCalls := 0
	ctx := desktop.WithRootProvenance(context.Background(), desktop.CallProvenance{
		RootKind:          desktop.ProvenanceBotManual,
		AllowedProjectIDs: []string{"p1"},
		EnsureWriteScope: func(context.Context, string, string, string) (string, error) {
			ensureCalls++
			return "", nil
		},
	})
	ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{
		Level:      3,
		Autonomous: true,
		Paths:      []string{projDir, extDir},
	})

	// 1. Weak read-only command must skip EnsureWriteScope.
	if _, _, err := k.resolveWorkspaceRunTargetForCmd(ctx, "p1", "", "git status", tools.ExecContext{ProjectID: "p1"}); err != nil {
		t.Fatalf("weak command target failed: %v", err)
	}
	if ensureCalls != 0 {
		t.Fatalf("expected weak command to skip EnsureWriteScope, got %d calls", ensureCalls)
	}

	// 2. Write/arbitrary command still calls EnsureWriteScope.
	if _, _, err := k.resolveWorkspaceRunTargetForCmd(ctx, "p1", "", "npm run build", tools.ExecContext{ProjectID: "p1"}); err != nil {
		t.Fatalf("write command target failed: %v", err)
	}
	if ensureCalls != 1 {
		t.Fatalf("expected non-weak command to call EnsureWriteScope once, got %d", ensureCalls)
	}

	// 3. Granted external directory (e.g. ~/Downloads/maas) works without cwd_outside_workspace.
	ws, runCwd, err := k.resolveWorkspaceRunTargetForCmd(ctx, "", extDir, "ls -la", tools.ExecContext{})
	if err != nil {
		t.Fatalf("expected granted external dir allowed, got err=%v", err)
	}
	if ws.Primary == "" || runCwd == "" {
		t.Fatalf("unexpected empty resolved target: ws=%+v runCwd=%q", ws, runCwd)
	}
}
