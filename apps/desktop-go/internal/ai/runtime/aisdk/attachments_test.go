package aisdk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/llm"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestAttachmentToolResultReachesAllProtocolEncoders(t *testing.T) {
	for _, protocol := range []string{"openai-chat", "openai-responses", "anthropic"} {
		t.Run(protocol, func(t *testing.T) {
			var body string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				body = string(b)
				w.Header().Set("Content-Type", "application/json")
				switch protocol {
				case "anthropic":
					io.WriteString(w, anthropicJSON)
				case "openai-responses":
					io.WriteString(w, `{"id":"r","object":"response","created_at":1,"status":"completed","model":"m","output":[{"type":"message","id":"msg","role":"assistant","content":[{"type":"output_text","text":"ok","annotations":[]}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
				default:
					io.WriteString(w, `{"id":"r","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
				}
			}))
			defer server.Close()
			calls := 0
			model := attachmentModel{LanguageModel: BuildModelFactory(Options{ID: "test", Protocol: protocol, BaseURL: server.URL, APIKey: "fake"})("test-model"), conversation: "c", resolve: func(_ context.Context, c, id string) (string, []byte, error) {
				calls++
				if c != "c" || id != "image-id" {
					t.Fatal(c, id)
				}
				return "image/png", []byte{1, 2, 3}, nil
			}}
			logical := toolModelOutput(tools.ImageResult{AttachmentID: "image-id", MIME: "image/png", Description: "original"}, false)
			p := partToLLM(u.NewObj("type", "tool-result", "toolCallId", "call-1", "toolName", "view_image", "output", logical))
			prompt := []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "text", Text: "inspect"}}}, {Role: "assistant", Parts: []llm.Part{{Type: "tool-call", ToolCallID: "call-1", ToolName: "view_image", Input: u.NewObj("attachment_id", "image-id")}}}, {Role: "tool", Parts: []llm.Part{p}}}
			if _, err := model.DoGenerate(context.Background(), llm.CallOptions{Prompt: prompt}); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || !strings.Contains(body, "AQID") || !strings.Contains(body, "call-1") || strings.Contains(body, AttachmentPrefix) {
				t.Fatalf("calls=%d body=%s", calls, body)
			}
			if protocol == "openai-chat" {
				var wire struct {
					Messages []struct {
						Role string `json:"role"`
					}
				}
				_ = json.Unmarshal([]byte(body), &wire)
				n := len(wire.Messages)
				if n < 2 || wire.Messages[n-2].Role != "tool" || wire.Messages[n-1].Role != "user" {
					t.Fatal(body)
				}
			}
			// The adapter materializes a copy: persisted logical history remains an opaque ref.
			if !strings.Contains(u.Stringify(logical), AttachmentPrefix+"image-id") || strings.Contains(u.Stringify(logical), "AQID") {
				t.Fatal("mutated logical history")
			}
		})
	}
}

func TestAttachmentResolutionRejectsRevocationBeforeNetwork(t *testing.T) {
	model := attachmentModel{conversation: "c", resolve: func(context.Context, string, string) (string, []byte, error) { return "", nil, io.ErrClosedPipe }}
	_, err := model.prepare(context.Background(), llm.CallOptions{Prompt: []llm.Message{{Role: "user", Parts: []llm.Part{{Type: "file", Data: llm.FileData{Base64: AttachmentPrefix + "revoked"}}}}}})
	if err == nil {
		t.Fatal("revoked image was silently removed")
	}
}

// 加附件索引之前的历史会话只记了图片引用、没记原件：那一张降级成一行说明，其余照发。
func TestAttachmentMissingIsDowngradedNotFatal(t *testing.T) {
	model := attachmentModel{conversation: "c", resolve: func(_ context.Context, _ string, id string) (string, []byte, error) {
		if id == "old-history" {
			return "", nil, fmt.Errorf("%w", ErrAttachmentMissing)
		}
		return "image/png", []byte{1, 2, 3}, nil
	}}
	out, err := model.prepare(context.Background(), llm.CallOptions{Prompt: []llm.Message{{Role: "user", Parts: []llm.Part{
		{Type: "file", Data: llm.FileData{Base64: AttachmentPrefix + "old-history"}},
		{Type: "text", Text: "看下这两张"},
		{Type: "file", Data: llm.FileData{Base64: AttachmentPrefix + "live"}},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	parts := out.Prompt[0].Parts
	if len(parts) != 3 {
		t.Fatalf("parts=%d", len(parts))
	}
	if parts[0].Type != "text" || !strings.Contains(parts[0].Text, "old-history") {
		t.Fatalf("missing image not explained: %+v", parts[0])
	}
	if parts[1].Text != "看下这两张" || parts[2].Type != "file" || len(parts[2].Data.Bytes) != 3 {
		t.Fatalf("other parts disturbed: %+v", parts)
	}
}
