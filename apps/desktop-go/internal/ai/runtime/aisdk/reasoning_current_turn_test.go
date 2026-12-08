package aisdk

import (
	"strings"
	"testing"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// 本轮的思考要留着：thinking 模式（DeepSeek / Kimi 等）要求带 tool_calls 的 assistant 回传
// reasoning_content，历史轮次可以剥（省输入计费），但「最后一个 user 之后」的那一段必须保留，
// 否则发出去只能补空串，模型看不到自己上一步推了什么。
func TestDropHistoryReasoningKeepsCurrentTurn(t *testing.T) {
	assistant := func(id, thoughts string) *u.Obj {
		return u.NewObj("role", "assistant", "content", []any{
			u.NewObj("type", "reasoning", "text", thoughts),
			u.NewObj("type", "tool-call", "toolCallId", id, "toolName", "look", "input", u.NewObj()),
		})
	}
	msgs := []*u.Obj{
		u.NewObj("role", "user", "content", "q1"),
		assistant("c1", "OLD-THOUGHTS"),
		u.NewObj("role", "tool", "content", []any{u.NewObj("type", "tool-result", "toolCallId", "c1")}),
		u.NewObj("role", "user", "content", "q2"),
		assistant("c2", "CURRENT-THOUGHTS"),
		u.NewObj("role", "tool", "content", []any{u.NewObj("type", "tool-result", "toolCallId", "c2")}),
	}

	out := DropHistoryReasoning(msgs)
	all := ""
	for _, m := range out {
		all += u.Stringify(m)
	}
	if strings.Contains(all, "OLD-THOUGHTS") {
		t.Fatalf("历史轮次的思考应被剥掉：%s", all)
	}
	if !strings.Contains(all, "CURRENT-THOUGHTS") {
		t.Fatalf("本轮的思考必须保留（thinking 模式要求回传）：%s", all)
	}
	if len(out) != len(msgs) {
		t.Fatalf("不应增删消息：want %d got %d", len(msgs), len(out))
	}
}

// 没有思考内容时原样返回（不伪造）
func TestDropHistoryReasoningNoReasoningUnchanged(t *testing.T) {
	msgs := []*u.Obj{
		u.NewObj("role", "user", "content", "q1"),
		u.NewObj("role", "assistant", "content", []any{u.NewObj("type", "text", "text", "hi")}),
	}
	if got := DropHistoryReasoning(msgs); len(got) != 2 {
		t.Fatalf("want 2 got %d", len(got))
	}
}
