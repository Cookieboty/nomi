package compatible

import (
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/llm"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// thinking 模式下，带 tool_calls 的 assistant 必须回传 reasoning_content：
// 某一步本来没有思考内容（断流重试 / 自动续轮 / 上游没给）也要写空串，否则
// thinking 系上游会 400：The `reasoning_content` ... must be passed back to the API.
func TestConvertMessagesFillsReasoningContentInThinkingMode(t *testing.T) {
	prompt := []llm.Message{
		{Role: "user", Parts: []llm.Part{{Type: "text", Text: "q"}}},
		{Role: "assistant", Parts: []llm.Part{
			{Type: "reasoning", Text: "thought"},
			{Type: "tool-call", ToolCallID: "call_1", ToolName: "look", Input: map[string]any{}},
		}},
		{Role: "tool", Parts: []llm.Part{{
			Type: "tool-result", ToolCallID: "call_1", ToolName: "look",
			Output: &llm.ToolResultOutput{Type: "text", Value: "seen"},
		}}},
		// 这一步没有思考内容
		{Role: "assistant", Parts: []llm.Part{
			{Type: "tool-call", ToolCallID: "call_2", ToolName: "look", Input: map[string]any{}},
		}},
		{Role: "tool", Parts: []llm.Part{{
			Type: "tool-result", ToolCallID: "call_2", ToolName: "look",
			Output: &llm.ToolResultOutput{Type: "text", Value: "seen2"},
		}}},
	}

	out, err := convertMessages(prompt, "openaiCompatible", false)
	if err != nil {
		t.Fatal(err)
	}
	var assistants []string
	for _, v := range out {
		o, ok := v.(*u.Obj)
		if !ok || o.Get("role") != "assistant" {
			continue
		}
		assistants = append(assistants, u.Stringify(o))
	}
	if len(assistants) != 2 {
		t.Fatalf("want 2 assistant messages, got %d", len(assistants))
	}
	for i, a := range assistants {
		if !strings.Contains(a, `"reasoning_content"`) {
			t.Fatalf("assistant[%d] 缺 reasoning_content 字段（thinking 模式会 400）：%s", i, a)
		}
	}
	if !strings.Contains(assistants[0], `"reasoning_content":"thought"`) {
		t.Fatalf("assistant[0] 应保留真实思考：%s", assistants[0])
	}
	if !strings.Contains(assistants[1], `"reasoning_content":""`) {
		t.Fatalf("assistant[1] 应补空串：%s", assistants[1])
	}
}

// 非 thinking（既没有 reasoning_effort，历史里也没有思考内容）不要凭空加这个字段，
// 否则严格校验的 OpenAI 官方接口会因为未知字段报错。
func TestConvertMessagesNoReasoningContentOutsideThinkingMode(t *testing.T) {
	prompt := []llm.Message{
		{Role: "user", Parts: []llm.Part{{Type: "text", Text: "q"}}},
		{Role: "assistant", Parts: []llm.Part{
			{Type: "tool-call", ToolCallID: "call_1", ToolName: "look", Input: map[string]any{}},
		}},
		{Role: "tool", Parts: []llm.Part{{
			Type: "tool-result", ToolCallID: "call_1", ToolName: "look",
			Output: &llm.ToolResultOutput{Type: "text", Value: "seen"},
		}}},
	}

	out, err := convertMessages(prompt, "openaiCompatible", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range out {
		if strings.Contains(u.Stringify(v), "reasoning_content") {
			t.Fatalf("非 thinking 模式不应出现 reasoning_content：%s", u.Stringify(v))
		}
	}
}
