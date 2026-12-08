package providers

import (
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestBuiltinSpecsOnlyOfficial(t *testing.T) {
	for _, s := range BuiltinSpecs {
		if s.ID == "amux" || s.ID == "routerone" {
			t.Fatalf("BuiltinSpecs must not include marketplace provider %q", s.ID)
		}
	}
	if ProviderSpecByID("amux") != nil || ProviderSpecByID("routerone") != nil {
		t.Fatal("amux and routerone must not be registered at startup without plugins")
	}
	for _, id := range []string{"anthropic", "openai", "deepseek", "zhipu", "kimi", "minimax"} {
		if ProviderSpecByID(id) == nil {
			t.Fatalf("expected official spec %q to be registered", id)
		}
	}
}

func TestDynamicPluginSpecRegisterAndUnregister(t *testing.T) {
	specID := "plugin:routerone"
	t.Cleanup(func() { UnregisterProviderSpec(specID) })

	RegisterProviderSpec(&Spec{
		ID:      specID,
		Presets: []string{"routerone"},
		Hosts:   []string{"gateway.routerone.ai"},
		Resp: &Response{
			KeepAlive: []KeepAlive{{Field: "item_id", Equals: "SSE-Keep-Alive"}, {Field: "SSE-Keep-Alive", Equals: true}},
			Events:    map[string]EventRule{"response.metadata": {Drop: true}},
		},
	})

	pByPreset := &config.RuntimeProvider{Preset: "routerone", URLs: u.NewObj("chat", "https://gateway.routerone.ai/v1")}
	if s := SpecOf(pByPreset, ""); s.ID != specID {
		t.Fatalf("SpecOf by preset = %q, want %q", s.ID, specID)
	}

	pByHost := &config.RuntimeProvider{URLs: u.NewObj("chat", "https://gateway.routerone.ai/v1")}
	s := SpecOf(pByHost, "")
	if s.ID != specID {
		t.Fatalf("SpecOf by host = %q, want %q", s.ID, specID)
	}
	if s.Resp == nil || len(s.Resp.KeepAlive) != 2 || !s.Resp.Events["response.metadata"].Drop {
		t.Fatalf("unexpected plugin resp rules: %#v", s.Resp)
	}

	UnregisterProviderSpec(specID)
	pFresh := &config.RuntimeProvider{URLs: u.NewObj("chat", "https://gateway.routerone.ai/v1")}
	if got := SpecOf(pFresh, "").ID; got != Generic.ID {
		t.Fatalf("after unregister SpecOf = %q, want %q", got, Generic.ID)
	}

	// 内置官方 Spec 不可注销
	UnregisterProviderSpec("openai")
	if ProviderSpecByID("openai") == nil {
		t.Fatal("builtin openai spec must be protected from UnregisterProviderSpec")
	}
}
