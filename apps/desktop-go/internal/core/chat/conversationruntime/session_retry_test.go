package conversationruntime

import (
	"context"
	"strings"
	"testing"
)

func TestRetryRestoresOnlyInterruptedTurnSettings(t *testing.T) {
	f := newFakeRuntime("r")
	c := testSession(t, f, nil)
	ctx := context.Background()
	first := Request{MessageID: "u1", TurnID: "turn_u1", Text: "please", SystemExtra: "Review please",
		ModelOverride: ModelOverride{ProviderID: "p", ModelID: "m", FallbackModelID: "backup"}}
	if _, err := c.Start(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := f.call(t, 0).deliver(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Start(ctx, Request{MessageID: first.MessageID, TurnID: first.TurnID, Text: first.Text, Retry: true}); err != nil {
		t.Fatal(err)
	}
	got := f.call(t, 1).request
	if got.SystemExtra != first.SystemExtra || got.ModelOverride != first.ModelOverride {
		t.Fatalf("lost settings: %+v", got)
	}
	f.call(t, 1).complete(t, "ok", Activity{Known: true})
	sendFake(t, c, "u2")
	if next := f.call(t, 2).request; next.SystemExtra != "" || next.ModelOverride != (ModelOverride{}) {
		t.Fatal("agent settings leaked to next turn")
	}
}

// retryHistory 造一轮里"已经完整跑完的步骤 + 掉线留下的半截"：
// 网关断开 / 掉线时这一轮的最后一步会留一条 Stopped 的半截回复。
func retryHistory() []Entry {
	return []Entry{
		{ID: "u1", Role: "user", Text: "request u1", TurnID: "turn_u1"},
		{ID: "a1", Role: "assistant", Text: "step one done", TurnID: "turn_u1"},
		{ID: "a2", Role: "assistant", Text: "half of step two", TurnID: "turn_u1", Stopped: true},
	}
}

// 显式重试要接着已完成的步骤往下走：半截的回复挡在上下文外，完整的步骤照旧带上，
// 不再把整轮从头重跑（工具白跑一遍、上下文翻倍）。
func TestSessionRetryKeepsCompletedStepsAndDropsThePartialTail(t *testing.T) {
	f := newFakeRuntime("r")
	c := testSession(t, f, retryHistory())

	if _, err := c.Start(context.Background(), Request{
		MessageID: "u1", TurnID: "turn_u1", Text: "request u1", Retry: true,
	}); err != nil {
		t.Fatal(err)
	}
	plan := f.call(t, 0).request.Plan
	if !strings.Contains(plan.Payload, "step one done") {
		t.Fatalf("retry dropped the completed step: %q", plan.Payload)
	}
	if strings.Contains(plan.Payload, "half of step two") {
		t.Fatalf("retry kept the interrupted partial reply in history: %q", plan.Payload)
	}
	// 用户这次的要求本身当然要在（是当前请求，不是历史）
	if !strings.Contains(plan.Payload, "request u1") {
		t.Fatalf("retry lost the current request: %q", plan.Payload)
	}
}

// 正常新提问不受影响：上一条被取消留下的半截仍然进上下文（用户取消后接着聊，模型要知道说到哪）。
func TestSessionNewRequestStillCarriesThePreservedPartialReply(t *testing.T) {
	f := newFakeRuntime("r")
	c := testSession(t, f, retryHistory())

	if _, err := c.Start(context.Background(), Request{
		MessageID: "u2", TurnID: "turn_u2", Text: "next question",
	}); err != nil {
		t.Fatal(err)
	}
	plan := f.call(t, 0).request.Plan
	if !strings.Contains(plan.Payload, "half of step two") {
		t.Fatalf("new request dropped the preserved partial reply: %q", plan.Payload)
	}
}

// 已有安全原生绑定时（Claude / Codex / ACP 走 TargetResume），重试同样不能被 HistoryBeforeOrder 拦死，
// 且半截 Stopped 回复仍被挡在上下文之外。
func TestSessionRetryOnResumedBindingDropsPartialTailWithoutStaleError(t *testing.T) {
	claude, codex := newFakeRuntime("claude"), newFakeRuntime("codex")
	c := testSession(t, claude, nil)

	// 先在 claude 上完成一轮，建立可复用的安全原生绑定
	sendFake(t, c, "u1")
	claude.call(t, 0).complete(t, "reply 1", Activity{Known: true})

	// 切到 codex 发 u2，生成半截后被取消，留下 Stopped 回复（claude 绑定仍保持安全可恢复）
	expectErrIs(t, c.Select(sessionTarget(codex, "codex")), nil)
	if _, err := c.Start(context.Background(), Request{
		MessageID: "u2", TurnID: "turn_u2", Text: "request u2",
	}); err != nil {
		t.Fatal(err)
	}
	call2 := codex.call(t, 0)
	if err := call2.deliver(); err != nil {
		t.Fatal(err)
	}
	ev := call2.event(EventText)
	ev.Text = "half of turn two"
	if err := call2.emit(ev); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}

	// 切回 claude 走 RecoveryResumed (TargetResume) 重试 u2：不能报 ErrStaleBinding，且不含半截回复
	expectErrIs(t, c.Select(sessionTarget(claude, "claude")), nil)
	if _, err := c.Start(context.Background(), Request{
		MessageID: "u2", TurnID: "turn_u2", Text: "request u2", Retry: true,
	}); err != nil {
		t.Fatalf("retry on resumed binding failed: %v", err)
	}
	if got := c.State().Recovery.Kind; got != RecoveryResumed {
		t.Fatalf("recovery = %s, want %s", got, RecoveryResumed)
	}
	plan := claude.call(t, 1).request.Plan
	if strings.Contains(plan.Payload, "half of turn two") {
		t.Fatalf("retry on resumed binding kept partial reply: %q", plan.Payload)
	}
}

// 同一轮多次重试后，只挡掉 Stopped 的半截，中间已经完整完成的步骤必须保留。
func TestSessionRetryAcrossMultipleInterruptsKeepsCompletedMiddleStep(t *testing.T) {
	f := newFakeRuntime("r")
	c := testSession(t, f, []Entry{
		{ID: "u1", Role: "user", Text: "request u1", TurnID: "turn_u1"},
		{ID: "a1", Role: "assistant", Text: "first partial", TurnID: "turn_u1", Stopped: true},
		{ID: "a2", Role: "assistant", Text: "middle step done", TurnID: "turn_u1"},
		{ID: "a3", Role: "assistant", Text: "second partial", TurnID: "turn_u1", Stopped: true},
	})

	if _, err := c.Start(context.Background(), Request{
		MessageID: "u1", TurnID: "turn_u1", Text: "request u1", Retry: true,
	}); err != nil {
		t.Fatal(err)
	}
	plan := f.call(t, 0).request.Plan
	if !strings.Contains(plan.Payload, "middle step done") {
		t.Fatalf("retry dropped completed middle step: %q", plan.Payload)
	}
	if strings.Contains(plan.Payload, "first partial") || strings.Contains(plan.Payload, "second partial") {
		t.Fatalf("retry kept partial replies: %q", plan.Payload)
	}
	if !strings.Contains(plan.Payload, "request u1") {
		t.Fatalf("retry lost current request: %q", plan.Payload)
	}
}
