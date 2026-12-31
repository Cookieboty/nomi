package airouter

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

type steerableStubProvider struct {
	agentStubProvider
	mu      sync.Mutex
	steered []struct{ reqID, text string }
	accept  bool
}

func (p *steerableStubProvider) WithTools([]tools.Definition) blm.ToolRunner {
	return p
}

func (p *steerableStubProvider) Steer(reqID, text string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.accept {
		return false
	}
	p.steered = append(p.steered, struct{ reqID, text string }{reqID: reqID, text: text})
	return true
}

type steerableLLMRegistry struct{ p *steerableStubProvider }

func (r steerableLLMRegistry) Get(string) blm.LLMProvider                      { return r.p }
func (r steerableLLMRegistry) List() []blm.LLMProvider                         { return []blm.LLMProvider{r.p} }
func (r steerableLLMRegistry) Resolve(string) (blm.LLMProvider, *string, bool) { return r.p, nil, true }

func TestManagedAgentSteerCapabilities(t *testing.T) {
	chat := facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return steerableLLMRegistry{&steerableStubProvider{}} },
		Tools: func() tools.Registry { return tools.NewInMemory() },
	})
	for _, mode := range []string{"auto", "acceptEdits", "ask", "bypass"} {
		h := New(Options{
			Chat: chat,
			ManagedConfig: func(string) ManagedAPIConfig {
				return ManagedAPIConfig{PermissionMode: mode}
			},
		})
		target, err := h.ManagedAgentTarget("c-" + mode)
		if err != nil {
			t.Fatal(err)
		}
		if !target.Runtime.Capabilities().Steer {
			t.Fatalf("mode %q: expected Capabilities().Steer == true", mode)
		}
	}
	hDeny := New(Options{
		Chat: chat,
		ManagedConfig: func(string) ManagedAPIConfig {
			return ManagedAPIConfig{PermissionMode: "deny"}
		},
	})
	targetDeny, err := hDeny.ManagedAgentTarget("c-deny")
	if err != nil {
		t.Fatal(err)
	}
	if targetDeny.Runtime.Capabilities().Steer {
		t.Fatal("deny mode must report Capabilities().Steer == false")
	}
}

func TestManagedAgentSteerDuringStreamAndSilent(t *testing.T) {
	prov := &steerableStubProvider{accept: true}
	started := make(chan struct{})
	release := make(chan struct{})
	prov.onRun = func(ctx context.Context, _ *blm.ChatRequest, emit func(blm.ChatChunk)) error {
		emit(blm.ChatChunk{Type: "delta", Content: "你好ab"})
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	chat := facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return steerableLLMRegistry{prov} },
		Tools: func() tools.Registry { return tools.NewInMemory() },
	})
	h := New(Options{
		Chat: chat,
		ManagedConfig: func(string) ManagedAPIConfig {
			return ManagedAPIConfig{PermissionMode: "auto"}
		},
	})
	target, err := h.ManagedAgentTarget("c-steer")
	if err != nil {
		t.Fatal(err)
	}
	rt := target.Runtime.(*managedAgent)
	token := cr.AttemptToken{ConversationID: "c-steer", AttemptID: "att-steer-1", Generation: 1}
	var mu sync.Mutex
	var traces []cr.TraceEntry
	done := make(chan struct{})
	rt.Start(context.Background(), cr.RuntimeRequest{
		Token:           token,
		NativeSessionID: "api-steer-1",
		Plan:            cr.Plan{ID: "p-steer", Payload: "查一下日志"},
	}, func(e cr.Event) error {
		mu.Lock()
		if e.Kind == cr.EventTrace && e.Trace != nil {
			traces = append(traces, *e.Trace)
		}
		mu.Unlock()
		if e.Kind == cr.EventCompleted || e.Kind == cr.EventFailed {
			close(done)
		}
		return nil
	})
	<-started

	ok, err := rt.Steer(context.Background(), token, "补充查一下 dms")
	if err != nil || !ok {
		t.Fatalf("Steer = (%v, %v), want (true, nil)", ok, err)
	}
	okSilent, err := rt.SteerWithOptions(context.Background(), token, "静默提示", cr.SteerOptions{Silent: true})
	if err != nil || !okSilent {
		t.Fatalf("silent Steer = (%v, %v), want (true, nil)", okSilent, err)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for completion")
	}

	// 结束后再插入应返回 false
	okAfter, err := rt.Steer(context.Background(), token, "太晚了")
	if err != nil || okAfter {
		t.Fatalf("Steer after finish = (%v, %v), want (false, nil)", okAfter, err)
	}

	prov.mu.Lock()
	gotSteered := append([]struct{ reqID, text string }(nil), prov.steered...)
	prov.mu.Unlock()
	if len(gotSteered) != 2 || gotSteered[0].reqID != token.AttemptID || gotSteered[0].text != "补充查一下 dms" || gotSteered[1].text != "静默提示" {
		t.Fatalf("unexpected steered calls: %+v", gotSteered)
	}

	mu.Lock()
	gotTraces := append([]cr.TraceEntry(nil), traces...)
	mu.Unlock()
	if len(gotTraces) != 1 {
		t.Fatalf("expected exactly 1 interject trace (silent excluded), got %+v", gotTraces)
	}
	tr := gotTraces[0]
	if tr.Kind != "interject" || tr.Summary != "补充查一下 dms" || tr.TextAt == nil || *tr.TextAt != 4 {
		t.Fatalf("unexpected trace entry: %+v", tr)
	}
}

func TestManagedAgentSteerDuringPrepareWindow(t *testing.T) {
	prov := &steerableStubProvider{accept: true}
	var gotMessages []blm.ChatMessage
	prov.onRun = func(_ context.Context, r *blm.ChatRequest, emit func(blm.ChatChunk)) error {
		gotMessages = append([]blm.ChatMessage(nil), r.Messages...)
		emit(blm.ChatChunk{Type: "delta", Content: "ok"})
		return nil
	}
	inPrepare := make(chan struct{})
	releasePrepare := make(chan struct{})
	chat := facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return steerableLLMRegistry{prov} },
		Tools: func() tools.Registry { return tools.NewInMemory() },
	})
	h := New(Options{
		Chat: chat,
		ManagedConfig: func(string) ManagedAPIConfig {
			return ManagedAPIConfig{PermissionMode: "auto"}
		},
		PrepareChat: func(_ map[string]any, _ string, _ <-chan struct{}) error {
			close(inPrepare)
			<-releasePrepare
			return nil
		},
	})
	target, err := h.ManagedAgentTarget("c-early")
	if err != nil {
		t.Fatal(err)
	}
	rt := target.Runtime.(*managedAgent)
	token := cr.AttemptToken{ConversationID: "c-early", AttemptID: "att-early-1", Generation: 1}
	var traces []cr.TraceEntry
	var mu sync.Mutex
	done := make(chan struct{})
	rt.Start(context.Background(), cr.RuntimeRequest{
		Token:           token,
		NativeSessionID: "api-early-1",
		Plan:            cr.Plan{ID: "p-early", Payload: "查数据"},
	}, func(e cr.Event) error {
		mu.Lock()
		if e.Kind == cr.EventTrace && e.Trace != nil {
			traces = append(traces, *e.Trace)
		}
		mu.Unlock()
		if e.Kind == cr.EventCompleted || e.Kind == cr.EventFailed {
			close(done)
		}
		return nil
	})
	<-inPrepare

	ok, err := rt.Steer(context.Background(), token, "顺便加上时间条件")
	if err != nil || !ok {
		t.Fatalf("early Steer = (%v, %v), want (true, nil)", ok, err)
	}
	close(releasePrepare)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for completion")
	}

	found := false
	for _, m := range gotMessages {
		if m.Role == "user" && strings.Contains(m.Content, "顺便加上时间条件") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected early steer merged into stream messages, got %+v", gotMessages)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(traces) != 1 || traces[0].Kind != "interject" || traces[0].Summary != "顺便加上时间条件" {
		t.Fatalf("unexpected traces: %+v", traces)
	}
}
