package stream

import (
	"strings"
	"testing"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestOllamaSingleChunkToolCallWithStopFinishReason(t *testing.T) {
	raw := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"","tool_calls":[{"id":"call_mgbxeq5k","index":0,"type":"function","function":{"name":"xxx__wx_kit_options","arguments":"{\"text\":\"广东暴雨\"}"}}]},"finish_reason":null}]}`,
		"",
		`data: {"choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":"stop"}]}`,
		"",
		`data: [DONE]`,
		"",
	}, "\n")

	t.Run("passthrough patcher normalizes finish_reason to tool_calls", func(t *testing.T) {
		p := NewChatStreamPatcher(nil)
		out := p.Push(raw) + p.End()
		if !strings.Contains(out, `\"text\":\"广东暴雨\"`) {
			t.Fatalf("expected arguments preserved, got:\n%s", out)
		}
		if !strings.Contains(out, `"finish_reason":"tool_calls"`) {
			t.Fatalf("expected finish_reason normalized to tool_calls, got:\n%s", out)
		}
		if strings.Contains(out, `"finish_reason":"stop"`) {
			t.Fatalf("did not expect finish_reason stop after tool_calls, got:\n%s", out)
		}
	})

	t.Run("chat to messages preserves arguments and emits stop_reason tool_use", func(t *testing.T) {
		conv := CreateStreamConverter("chat", "messages", ConvertOptions{Model: "qwen2.5:3b"})
		out := conv.Push(raw) + conv.End()
		if !strings.Contains(out, `"type":"tool_use"`) || !strings.Contains(out, `"name":"xxx__wx_kit_options"`) {
			t.Fatalf("expected tool_use block, got:\n%s", out)
		}
		if !strings.Contains(out, `\"text\":\"广东暴雨\"`) {
			t.Fatalf("expected input_json_delta to contain arguments, got:\n%s", out)
		}
		if !strings.Contains(out, `"stop_reason":"tool_use"`) {
			t.Fatalf("expected stop_reason tool_use, got:\n%s", out)
		}
	})

	t.Run("chat to chat preserves arguments and emits finish_reason tool_calls", func(t *testing.T) {
		conv := CreateStreamConverter("chat", "chat", ConvertOptions{Model: "qwen2.5:3b"})
		out := conv.Push(raw) + conv.End()
		if !strings.Contains(out, `\"text\":\"广东暴雨\"`) {
			t.Fatalf("expected arguments in converted chat stream, got:\n%s", out)
		}
		if !strings.Contains(out, `"finish_reason":"tool_calls"`) {
			t.Fatalf("expected finish_reason tool_calls, got:\n%s", out)
		}
	})

	t.Run("PatchChatJson normalizes non-streaming finish_reason to tool_calls", func(t *testing.T) {
		v, err := u.ParseString(`{"choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"xxx__wx_kit_options","arguments":"{\"text\":\"广东暴雨\"}"}}]},"finish_reason":"stop"}]}`)
		if err != nil {
			t.Fatal(err)
		}
		patched := PatchChatJson(v, nil).(*u.Obj)
		fr := patched.Get("choices").([]any)[0].(*u.Obj).Get("finish_reason")
		if fr != "tool_calls" {
			t.Fatalf("expected finish_reason tool_calls, got %v", fr)
		}
	})
}
