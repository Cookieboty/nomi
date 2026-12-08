package airouter

import (
	"context"
	"strings"
	"testing"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
)

type stubOllamaEnvProvider struct {
	calls int
}

func (p *stubOllamaEnvProvider) ProviderID() string { return "ollama" }
func (p *stubOllamaEnvProvider) Chat(context.Context, *blm.ChatRequest) (*blm.ChatResponse, error) {
	p.calls++
	return &blm.ChatResponse{Content: "should not fallback to ollama"}, nil
}
func (p *stubOllamaEnvProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	p.calls++
	return nil
}
func (*stubOllamaEnvProvider) Abort(string) {}

type failingGatewayRoute struct{ reason string }

func (g failingGatewayRoute) Resolve(string) *providers.GatewayResolution { return nil }
func (g failingGatewayRoute) ResolveWithReason(string) (*providers.GatewayResolution, string) {
	return nil, g.reason
}

func TestGatewayFailureDoesNotFallbackToEnvOllama(t *testing.T) {
	ollama := &stubOllamaEnvProvider{}
	reg := providers.NewRoutedLLMRegistry(providers.RoutedRegistryOptions{
		EnvProviders: []blm.LLMProvider{ollama},
		Gateway:      failingGatewayRoute{reason: "Nomi 网关：供应商「Amux AI」已停用"},
	})
	chat := facade.NewChat(facade.Deps{
		LLM: func() facade.Registry { return Routed{R: reg} },
	})

	_, err := chat.SendMessage(context.Background(), &facade.ChatStreamOptions{
		Messages: []blm.ChatMessage{{Role: "user", Content: "hi"}},
	})
	if err == nil || !strings.Contains(err.Error(), "供应商「Amux AI」已停用") {
		t.Fatalf("expected gateway reason error, got %v", err)
	}
	if ollama.calls != 0 {
		t.Fatalf("must not fall back to env ollama provider, calls=%d", ollama.calls)
	}

	if err := chat.Stream(context.Background(), &facade.ChatStreamOptions{
		Messages: []blm.ChatMessage{{Role: "user", Content: "hi"}},
	}, func(blm.ChatChunk) {}); err == nil || !strings.Contains(err.Error(), "供应商「Amux AI」已停用") {
		t.Fatalf("expected stream gateway reason error, got %v", err)
	}
	if ollama.calls != 0 {
		t.Fatalf("stream must not fall back to env ollama provider, calls=%d", ollama.calls)
	}
}
