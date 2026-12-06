package airouter

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
)

func TestActiveChats(t *testing.T) {
	t0 := time.Unix(100, 0)
	h := &Handlers{aborts: map[string]*aborter{
		"r1": {ch: make(chan struct{}), conv: "c1", started: t0.Add(time.Second)},
		"r2": {ch: make(chan struct{}), conv: "c1", started: t0},                  // 同一个对话更早的一条
		"r3": {ch: make(chan struct{}), conv: "", started: t0},                    // 标题生成等辅助调用
		"r4": {ch: make(chan struct{}), conv: "c2", started: t0.Add(time.Minute)}, // 已经停了
	}}
	h.aborts["r4"].abort()
	got := h.ActiveChats()
	if len(got) != 1 || got[0].ConversationID != "c1" || !got[0].StartedAt.Equal(t0) {
		t.Fatalf("ActiveChats = %+v, want only c1 started at t0", got)
	}
	if conversationOf(map[string]any{"extra": map[string]any{"conversationId": "c9"}}) != "c9" ||
		conversationOf(map[string]any{"messages": []any{}}) != "" {
		t.Fatal("conversationOf")
	}
}

// 紧急停止：只中止这个对话的流，别的对话不动
func TestAbortConversation(t *testing.T) {
	h := &Handlers{o: Options{Chat: &facade.Chat{}}, aborts: map[string]*aborter{
		"r1": {ch: make(chan struct{}), conv: "c1"},
		"r2": {ch: make(chan struct{}), conv: "c1"},
		"r3": {ch: make(chan struct{}), conv: "c2"},
	}}
	h.AbortConversation("c1")
	if !h.aborts["r1"].aborted() || !h.aborts["r2"].aborted() || h.aborts["r3"].aborted() {
		t.Fatal("only c1's streams are aborted")
	}
	h.AbortConversation("") // 没有对话 id：什么都不做
	if h.aborts["r3"].aborted() {
		t.Fatal("empty conversation must not abort anything")
	}
}

func TestOnStreamEventAgentStreamAndFiltering(t *testing.T) {
	p := &textProvider{
		chunks: []blm.ChatChunk{
			{Type: "reasoning", Content: "plan", Phase: "start"},
			{Type: "delta", Content: "hello"},
			{Type: "done", FinishReason: "stop"},
		},
	}
	h := textHandlers(p)
	var mu sync.Mutex
	var got []StreamEvent
	h.OnStreamEvent(func(ev StreamEvent) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})

	// 1. 普通 Nomi 主对话（agentStream + role="chat"）应依次触发 start -> chunk... -> done
	rawMain, _ := json.Marshal(map[string]any{
		"role":     "chat",
		"reqId":    "req-main",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
		"extra":    map[string]any{"conversationId": "c_unmanaged"},
	})
	if err := h.chatStream(context.Background(), "agentStream", rawMain, func(any) error { return nil }); err != nil {
		t.Fatalf("main chatStream error: %v", err)
	}

	// 2. sideChat: true 与 role="summary" 不得触发事件
	rawSide, _ := json.Marshal(map[string]any{
		"role":     "chat",
		"reqId":    "req-side",
		"messages": []any{map[string]any{"role": "user", "content": "side"}},
		"extra":    map[string]any{"conversationId": "c_unmanaged", "sideChat": true},
	})
	if err := h.chatStream(context.Background(), "agentStream", rawSide, func(any) error { return nil }); err != nil {
		t.Fatalf("side chatStream error: %v", err)
	}
	rawSummary, _ := json.Marshal(map[string]any{
		"role":     "summary",
		"reqId":    "req-sum",
		"messages": []any{map[string]any{"role": "user", "content": "sum"}},
		"extra":    map[string]any{"conversationId": "c_unmanaged"},
	})
	if err := h.chatStream(context.Background(), "stream", rawSummary, func(any) error { return nil }); err != nil {
		t.Fatalf("summary chatStream error: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 5 {
		t.Fatalf("got %d stream events, want 5 (start + 3 chunks + done): %+v", len(got), got)
	}
	if got[0].Kind != "start" || got[0].ConversationID != "c_unmanaged" || got[0].ReqID != "req-main" {
		t.Fatalf("unexpected first event: %+v", got[0])
	}
	if got[1].Kind != "chunk" || got[1].Chunk.Type != "reasoning" ||
		got[2].Kind != "chunk" || got[2].Chunk.Type != "delta" ||
		got[3].Kind != "chunk" || got[3].Chunk.Type != "done" {
		t.Fatalf("unexpected chunk events: %+v", got[1:4])
	}
	if got[4].Kind != "done" || got[4].ReqID != "req-main" {
		t.Fatalf("unexpected terminal event: %+v", got[4])
	}
}
