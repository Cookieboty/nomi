package providers

import (
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestResolveRouterOneByPreset(t *testing.T) {
	p := &config.RuntimeProvider{Preset: "routerone", URLs: u.NewObj("chat", "https://gateway.routerone.ai/v1")}
	if s := SpecOf(p, ""); s.ID != "routerone" {
		t.Fatalf("spec = %q", s.ID)
	}
}

func TestResolveRouterOneByHost(t *testing.T) {
	p := &config.RuntimeProvider{URLs: u.NewObj("chat", "https://gateway.routerone.ai/v1")}
	s := SpecOf(p, "")
	if s.ID != "routerone" {
		t.Fatalf("spec = %q", s.ID)
	}
	if s.Resp == nil {
		t.Fatal("resp is nil")
	}
	want := []KeepAlive{{Field: "item_id", Equals: "SSE-Keep-Alive"}, {Field: "SSE-Keep-Alive", Equals: true}}
	if len(s.Resp.KeepAlive) != len(want) {
		t.Fatalf("keepAlive = %#v", s.Resp.KeepAlive)
	}
	for i := range want {
		if s.Resp.KeepAlive[i] != want[i] {
			t.Fatalf("keepAlive[%d] = %#v, want %#v", i, s.Resp.KeepAlive[i], want[i])
		}
	}
	if rule, ok := s.Resp.Events["response.metadata"]; !ok || !rule.Drop {
		t.Fatalf("events[response.metadata] = %#v, %v", rule, ok)
	}
}

func TestResolveAmuxUnchanged(t *testing.T) {
	for _, p := range []*config.RuntimeProvider{
		{Preset: "amux", URLs: u.NewObj("chat", "https://gateway.amux.ai/v1")},
		{URLs: u.NewObj("chat", "https://gateway.amux.ai/v1")},
	} {
		if s := SpecOf(p, ""); s.ID != "amux" {
			t.Fatalf("preset %q: spec = %q", p.Preset, s.ID)
		}
	}
	if len(Amux.Hosts) == 0 || Amux.Hosts[0] != "gateway.amux.ai" {
		t.Fatalf("amux hosts = %v", Amux.Hosts)
	}
}

func TestBuiltinSpecsIncludeOfficialAndBuiltinPlatforms(t *testing.T) {
	for _, id := range []string{"anthropic", "openai", "deepseek", "zhipu", "kimi", "minimax", "amux", "routerone"} {
		if ProviderSpecByID(id) == nil {
			t.Fatalf("expected built-in spec %q to be registered", id)
		}
	}
}

func TestDynamicPluginSpecRegisterAndUnregister(t *testing.T) {
	specID := "plugin:openrouter"
	t.Cleanup(func() { UnregisterProviderSpec(specID) })

	RegisterProviderSpec(&Spec{
		ID:      specID,
		Presets: []string{"openrouter"},
		Hosts:   []string{"openrouter.ai"},
		Resp: &Response{
			KeepAlive: []KeepAlive{{Field: "item_id", Equals: "SSE-Keep-Alive"}, {Field: "SSE-Keep-Alive", Equals: true}},
			Events:    map[string]EventRule{"response.metadata": {Drop: true}},
		},
	})

	pByPreset := &config.RuntimeProvider{Preset: "openrouter", URLs: u.NewObj("chat", "https://openrouter.ai/api/v1")}
	if s := SpecOf(pByPreset, ""); s.ID != specID {
		t.Fatalf("SpecOf by preset = %q, want %q", s.ID, specID)
	}

	pByHost := &config.RuntimeProvider{URLs: u.NewObj("chat", "https://openrouter.ai/api/v1")}
	s := SpecOf(pByHost, "")
	if s.ID != specID {
		t.Fatalf("SpecOf by host = %q, want %q", s.ID, specID)
	}
	if s.Resp == nil || len(s.Resp.KeepAlive) != 2 || !s.Resp.Events["response.metadata"].Drop {
		t.Fatalf("unexpected plugin resp rules: %#v", s.Resp)
	}

	UnregisterProviderSpec(specID)
	pFresh := &config.RuntimeProvider{URLs: u.NewObj("chat", "https://openrouter.ai/api/v1")}
	if got := SpecOf(pFresh, "").ID; got != Generic.ID {
		t.Fatalf("after unregister SpecOf = %q, want %q", got, Generic.ID)
	}

	// 内置官方 Spec 不可注销
	UnregisterProviderSpec("openai")
	if ProviderSpecByID("openai") == nil {
		t.Fatal("builtin openai spec must be protected from UnregisterProviderSpec")
	}
}
