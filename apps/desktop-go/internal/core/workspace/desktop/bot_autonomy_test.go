package desktop

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
)

type autoAnswerUI struct {
	mu      sync.Mutex
	seen    []ConfirmRequest
	broker  *PermissionBroker
	allow   bool
	session bool
}

func (u *autoAnswerUI) Request(r ConfirmRequest) {
	u.mu.Lock()
	u.seen = append(u.seen, r)
	b := u.broker
	allow := u.allow
	session := u.session
	u.mu.Unlock()
	if b != nil {
		go func() {
			time.Sleep(5 * time.Millisecond)
			b.AnswerFull(r.ID, allow, false, false, session)
		}()
	}
}

func (u *autoAnswerUI) Cancel(string) {}

func (u *autoAnswerUI) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.seen)
}

func (u *autoAnswerUI) last() ConfirmRequest {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.seen[len(u.seen)-1]
}

func newAutonomousTestBroker(t *testing.T, verdict *CommandReview) (*PermissionBroker, *autoAnswerUI) {
	t.Helper()
	b := NewPermissionBroker(filepath.Join(t.TempDir(), "s.json"), GuardEnv{Platform: "linux"}, BrokerOpts{TimeoutMs: 2000})
	ui := &autoAnswerUI{broker: b, allow: true}
	b.UI = ui
	b.AIReview = func() bool { return true }
	if verdict != nil {
		b.Reviewer = func(context.Context, CommandReviewInput) *CommandReview { return verdict }
	}
	return b, ui
}

func newAutonomousBotCtx(t *testing.T, b *PermissionBroker, conv string, tainted bool) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ctx = tools.WithConversation(ctx, conv)
	return WithBackground(ctx, &BackgroundRun{
		Level:            3,
		Tainted:          tainted,
		Trusted:          false,
		IgnoreLocalTaint: true,
		Autonomous:       true,
		AutoJudge:        true,
		AskConfirm: func(in AuthorizeInput, review *CommandReview) Decision {
			if in.Signal == nil {
				in.Signal = ctx
			}
			return b.PromptConfirm(in, review)
		},
	})
}

func TestAutonomousCleanBotIgnoresLocalReadTaintAndAutoApprovesAuthorizedWork(t *testing.T) {
	b, ui := newAutonomousTestBroker(t, &CommandReview{Risk: "low", Outcome: "allow", Rationale: "read-only checks"})
	b.PermissionMode = func() PermMode { return "acceptEdits" }
	b.AddCommandRule("git status")

	ctx := newAutonomousBotCtx(t, b, "bot:manual:b1", false)
	// Simulate local file reads calling MarkRead; clean autonomous Bot must NOT self-taint.
	b.MarkRead(ctx)

	cases := []AuthorizeInput{
		{Tool: "fs_edit", Danger: "write", Summary: "edit file", Signal: ctx},
		{Tool: "fs_write_text", Danger: "write", Summary: "write file", Signal: ctx},
		{Tool: "fs_trash", Danger: "destructive", Summary: "trash file", Signal: ctx},
		{Tool: "computer_click", Danger: "write", Summary: "click button", Signal: ctx},
		{Tool: "code_run", Danger: "write", Summary: "run js", Args: json.RawMessage(`{"language":"javascript"}`), Signal: ctx},
		{Tool: "workspace_run", Danger: "write", Summary: "format check", Args: json.RawMessage(`{"cwd":"/repo","command":"pnpm format:check"}`), Signal: ctx},
	}
	for _, tc := range cases {
		if d := b.Authorize(tc); d != "auto" {
			t.Fatalf("expected auto for %s after local MarkRead, got %s", tc.Tool, d)
		}
	}

	// Verify command whitelist was NOT suspended by editing after local MarkRead.
	if b.commandRuleFor(AuthorizeInput{Tool: "workspace_run", Args: json.RawMessage(`{"command":"git status"}`), Signal: ctx}) == "" {
		t.Fatal("expected git status command rule to remain active")
	}

	// Medium-risk review with Outcome=allow auto-allows for clean autonomous Bot.
	b.Reviewer = func(context.Context, CommandReviewInput) *CommandReview {
		return &CommandReview{Risk: "medium", Authorization: "high", Outcome: "allow", Rationale: "runs build script"}
	}
	if d := b.Authorize(AuthorizeInput{Tool: "workspace_run", Danger: "write", Summary: "build", Args: json.RawMessage(`{"cwd":"/repo","command":"pnpm build"}`), Signal: ctx}); d != "auto" {
		t.Fatalf("expected authorized medium-risk command auto-allowed for autonomous clean Bot, got %s", d)
	}

	if ui.count() != 0 {
		t.Fatalf("expected 0 UI prompts for authorized clean autonomous Bot work, got %d: %+v", ui.count(), ui.seen)
	}

	// Medium-risk with Authorization=low auto-allows for clean autonomous Bot.
	b.Reviewer = func(context.Context, CommandReviewInput) *CommandReview {
		return &CommandReview{Risk: "medium", Authorization: "low", Outcome: "ask", Rationale: "prepares release version"}
	}
	if d := b.Authorize(AuthorizeInput{Tool: "workspace_run", Danger: "write", Summary: "bump", Args: json.RawMessage(`{"cwd":"/repo","command":"pnpm changelog"}`), Signal: ctx}); d != "auto" {
		t.Fatalf("expected medium-risk Authorization=low command auto-allowed for autonomous clean Bot, got %s", d)
	}

	// Medium-risk with Outcome=ask and Authorization=unknown must fail closed and prompt even for autonomous Bot.
	b.Reviewer = func(context.Context, CommandReviewInput) *CommandReview {
		return &CommandReview{Risk: "medium", Authorization: "unknown", Outcome: "ask", Rationale: "runs build script"}
	}
	if d := b.Authorize(AuthorizeInput{Tool: "workspace_run", Danger: "write", Summary: "build-ask", Args: json.RawMessage(`{"cwd":"/repo","command":"pnpm build"}`), Signal: ctx}); d != "allowed" {
		t.Fatalf("expected medium-risk Outcome=ask command to prompt UI, got %s", d)
	}

	// Unconfigured reviewer (nil review) must fail closed and prompt, never fail open.
	b.Reviewer = nil
	if d := b.Authorize(AuthorizeInput{Tool: "workspace_run", Danger: "write", Summary: "test", Args: json.RawMessage(`{"cwd":"/repo","command":"pnpm test"}`), Signal: ctx}); d != "allowed" {
		t.Fatalf("expected unreviewed command to fail closed and prompt UI, got %s", d)
	}

	if ui.count() != 2 {
		t.Fatalf("expected 2 UI prompts for unreviewed / ask commands, got %d: %+v", ui.count(), ui.seen)
	}
}

func TestAutonomousBotStillPromptsHardAndHighRiskWithFullConfirmCard(t *testing.T) {
	b, ui := newAutonomousTestBroker(t, &CommandReview{Risk: "high", Outcome: "ask", Rationale: "modifies git history"})
	b.PermissionMode = func() PermMode { return "acceptEdits" }
	ctx := newAutonomousBotCtx(t, b, "bot:manual:b2", false)

	// High-risk ordinary command must prompt with full structured ConfirmRequest (no forced destructive dialog).
	ui.session = true
	preview := "$ git reset --hard HEAD~1"
	args := json.RawMessage(`{"cwd":"/repo","command":"git reset --hard HEAD~1"}`)
	if d := b.Authorize(AuthorizeInput{Tool: "workspace_run", Danger: "write", Summary: "reset repo", Preview: &preview, Args: args, Signal: ctx}); d != "allowed" {
		t.Fatalf("expected allowed from UI prompt, got %s", d)
	}
	req := ui.last()
	if !strings.Contains(req.ArgsJSON, "git reset --hard HEAD~1") {
		t.Fatalf("expected real ArgsJSON in ConfirmRequest, got %q", req.ArgsJSON)
	}
	if req.Danger != "write" || req.Dialog {
		t.Fatalf("expected non-destructive Danger=write Dialog=false, got danger=%q dialog=%v", req.Danger, req.Dialog)
	}
	if req.Review == nil || req.Review.Risk != "high" || req.Review.Rationale != "modifies git history" {
		t.Fatalf("expected structured Review, got %+v", req.Review)
	}
	if req.Preview == nil || strings.Contains(*req.Preview, "high:") {
		t.Fatalf("expected clean Preview without duplicated review text, got %v", req.Preview)
	}
	if req.SessionCommand != "git reset --hard HEAD~1" {
		t.Fatalf("expected SessionCommand for ordinary high-risk command, got %q", req.SessionCommand)
	}

	// Approving with session=true must allow subsequent ordinary commands in /repo automatically.
	before := ui.count()
	if d := b.Authorize(AuthorizeInput{Tool: "workspace_run", Danger: "write", Summary: "another", Args: json.RawMessage(`{"cwd":"/repo","command":"git clean -fd"}`), Signal: ctx}); d != "auto" {
		t.Fatalf("expected session-approved cwd command auto-allowed, got %s", d)
	}
	if ui.count() != before {
		t.Fatal("expected no extra UI prompt for session-approved cwd")
	}

	// Hard-classified commands must ALWAYS prompt and must NOT offer SessionCommand.
	ui.session = false
	for _, cmd := range []string{"cat ~/.git-credentials", "gh pr merge 1", "git push origin main"} {
		prev := ui.count()
		in := AuthorizeInput{
			Tool:    "workspace_run",
			Danger:  "write",
			Summary: "hard cmd",
			Args:    json.RawMessage(`{"cwd":"/repo","command":"` + cmd + `"}`),
			Signal:  ctx,
		}
		if d := b.Authorize(in); d != "allowed" {
			t.Fatalf("expected hard command %q to prompt user, got %s", cmd, d)
		}
		if ui.count() != prev+1 {
			t.Fatalf("expected UI prompt for hard command %q", cmd)
		}
		if last := ui.last(); last.SessionCommand != "" {
			t.Fatalf("hard command %q must not expose SessionCommand, got %q", cmd, last.SessionCommand)
		}
	}
}

func TestExternalTaintedBotStillRequiresApproval(t *testing.T) {
	b, ui := newAutonomousTestBroker(t, &CommandReview{Risk: "low", Outcome: "allow", Rationale: "safe"})
	b.PermissionMode = func() PermMode { return "acceptEdits" }
	ctx := newAutonomousBotCtx(t, b, "bot:run:ext1", true)

	if d := b.Authorize(AuthorizeInput{Tool: "fs_write_text", Danger: "write", Summary: "write", Signal: ctx}); d != "allowed" {
		t.Fatalf("expected tainted Bot write to prompt, got %s", d)
	}
	if d := b.Authorize(AuthorizeInput{Tool: "workspace_run", Danger: "write", Summary: "run", Args: json.RawMessage(`{"cwd":"/repo","command":"echo hi"}`), Signal: ctx}); d != "allowed" {
		t.Fatalf("expected tainted Bot command to prompt, got %s", d)
	}
	if ui.count() != 2 {
		t.Fatalf("expected 2 UI prompts for externally tainted Bot, got %d", ui.count())
	}
}

func TestAutonomousBotWeakCommandsLowRiskAndSessionBrowserDedup(t *testing.T) {
	b, ui := newAutonomousTestBroker(t, &CommandReview{Risk: "low", Authorization: "low", Outcome: "ask", Rationale: "read-only inspection"})
	b.PermissionMode = func() PermMode { return "manual" }
	ctx := newAutonomousBotCtx(t, b, "bot:manual:weak1", false)
	b.MarkRead(ctx)

	// 1) Deterministic weak command passes even when reviewer is nil and global mode is manual.
	b.Reviewer = nil
	if d := b.Authorize(AuthorizeInput{
		Tool:    "workspace_run",
		Danger:  "destructive",
		Summary: "grep exports",
		Args:    json.RawMessage(`{"cwd":"/repo","command":"grep -in 'export' src/a.ts | head -25"}`),
		Signal:  ctx,
	}); d != "auto" {
		t.Fatalf("expected deterministic weak command auto-allowed for clean autonomous Bot, got %s", d)
	}

	// 2) AI-reviewed low-risk command passes even when user_authorization=low (Outcome=ask) and mode=manual.
	b.Reviewer = func(context.Context, CommandReviewInput) *CommandReview {
		return &CommandReview{Risk: "low", Authorization: "low", Outcome: "ask", Rationale: "safe check"}
	}
	if d := b.Authorize(AuthorizeInput{
		Tool:    "workspace_run",
		Danger:  "destructive",
		Summary: "run script",
		Args:    json.RawMessage(`{"cwd":"/repo","command":"pnpm test"}`),
		Signal:  ctx,
	}); d != "auto" {
		t.Fatalf("expected AI low-risk command auto-allowed for clean autonomous Bot, got %s", d)
	}
	if ui.count() != 0 {
		t.Fatalf("expected 0 prompts for weak and low-risk commands, got %d", ui.count())
	}

	// 3) High-risk workspace_run prompt must NOT carry destructive/trash reason.
	b.Reviewer = func(context.Context, CommandReviewInput) *CommandReview {
		return &CommandReview{Risk: "high", Authorization: "unknown", Outcome: "ask", Rationale: "dangerous"}
	}
	force := &struct{ Dialog bool }{Dialog: true}
	if d := b.Authorize(AuthorizeInput{
		Tool:    "workspace_run",
		Danger:  "destructive",
		Summary: "run",
		Force:   force,
		Args:    json.RawMessage(`{"cwd":"/repo","command":"git reset --hard HEAD~1"}`),
		Signal:  ctx,
	}); d != "allowed" {
		t.Fatalf("expected prompt allowed, got %s", d)
	}
	if last := ui.last(); last.Reason == "destructive" {
		t.Fatalf("workspace_run confirm must not use trash destructive reason, got %+v", last)
	}

	// 4) Same-site browser_* approvals deduplicate inside clean autonomous Bot conversation, and reset after handoff revoke.
	before := ui.count()
	if d := b.Authorize(AuthorizeInput{
		Tool:    "browser_open",
		Danger:  "write",
		Summary: "open",
		Force:   force,
		Args:    map[string]any{"site": "api.example.com"},
		Signal:  ctx,
	}); d != "allowed" {
		t.Fatalf("first browser_open = %s, want allowed", d)
	}
	if d := b.Authorize(AuthorizeInput{
		Tool:    "browser_open",
		Danger:  "write",
		Summary: "open again",
		Force:   force,
		Args:    map[string]any{"site": "api.example.com"},
		Signal:  ctx,
	}); d != "auto" {
		t.Fatalf("repeat same-site browser_open = %s, want auto", d)
	}
	if ui.count() != before+1 {
		t.Fatalf("expected exactly 1 browser prompt before revoke, got %d", ui.count()-before)
	}
	b.RevokeConversationBrowserGrants("bot:manual:weak1", "api.example.com")
	if d := b.Authorize(AuthorizeInput{
		Tool:    "browser_open",
		Danger:  "write",
		Summary: "open after handoff",
		Force:   force,
		Args:    map[string]any{"site": "api.example.com"},
		Signal:  ctx,
	}); d != "allowed" {
		t.Fatalf("browser_open after handoff revoke = %s, want allowed", d)
	}
}

func TestAutonomousBotNoAutoExpireAndScopeIdempotentAndNonDestructiveCmd(t *testing.T) {
	dir := t.TempDir()
	b := NewPermissionBroker(filepath.Join(dir, "s.json"), GuardEnv{Platform: runtime.GOOS}, BrokerOpts{TimeoutMs: ConfirmTimeoutMs})
	ui := &autoAnswerUI{broker: b, allow: true}
	b.UI = ui
	b.PermissionMode = func() PermMode { return "acceptEdits" }
	b.Grant(dir, "read-write", "folder", false)

	ctx := newAutonomousBotCtx(t, b, "bot:manual:autonoexp", false)

	// 1. Already-granted folder RequestScope returns allowed immediately with zero UI prompts.
	dec, real := b.RequestScope(dir, "read-write", "already granted", ctx)
	if dec != "allowed" || real == "" {
		t.Fatalf("expected idempotent allowed scope, got dec=%q real=%q", dec, real)
	}
	if ui.count() != 0 {
		t.Fatalf("expected 0 UI prompts for already-granted folder, got %d", ui.count())
	}

	// 2. PromptConfirm for non-high/non-hard workspace_run strips destructive badge and 1s dialog lock, and disables 120s auto-expire.
	force := &struct{ Dialog bool }{Dialog: true}
	argsJSON, err := json.Marshal(map[string]string{"cwd": dir, "command": "npm run custom"})
	if err != nil {
		t.Fatal(err)
	}
	got := b.PromptConfirm(AuthorizeInput{
		Tool:    "workspace_run",
		Danger:  "destructive",
		Summary: "run script",
		Force:   force,
		Args:    argsJSON,
		Signal:  ctx,
	}, &CommandReview{Risk: "medium", Authorization: "unknown", Outcome: "ask", Rationale: "custom script"})
	if got != "allowed" {
		t.Fatalf("expected allowed, got %s", got)
	}
	req := ui.last()
	if req.Danger != "write" || req.Dialog {
		t.Fatalf("expected non-destructive Danger=write Dialog=false, got danger=%q dialog=%v", req.Danger, req.Dialog)
	}
	if req.ExpiresAt != 0 {
		t.Fatalf("expected autonomous Bot confirm request ExpiresAt=0 (no 120s auto-deny), got %v", req.ExpiresAt)
	}
}
