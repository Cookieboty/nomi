package providers

import (
	"testing"
	"time"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestFindPresetRouterOne(t *testing.T) {
	p := FindPreset("routerone")
	if p == nil {
		t.Fatal("routerone preset not found")
	}
	if got := p.Get("id"); got != "routerone" {
		t.Fatalf("id = %v", got)
	}
	if got := p.Get("protocol"); got != "openai-chat" {
		t.Fatalf("protocol = %v", got)
	}
	if got := p.Get("baseURL"); got != "https://gateway.routerone.ai/v1" {
		t.Fatalf("baseURL = %v", got)
	}
	urls, ok := p.Get("urls").(*u.Obj)
	if !ok {
		t.Fatalf("urls = %T", p.Get("urls"))
	}
	if got := urls.Get("chat"); got != "https://gateway.routerone.ai/v1" {
		t.Fatalf("urls.chat = %v", got)
	}
	if got := urls.Get("responses"); got != "https://gateway.routerone.ai/v1" {
		t.Fatalf("urls.responses = %v", got)
	}
	if got := urls.Get("messages"); got != "https://gateway.routerone.ai" {
		t.Fatalf("urls.messages = %v", got)
	}
	if got := p.Get("modelsEndpoint"); got != true {
		t.Fatalf("modelsEndpoint = %v", got)
	}
	if got := p.Get("icon"); got != "routerone" {
		t.Fatalf("icon = %v", got)
	}
	if got := p.Get("requiresApiKey"); got != true {
		t.Fatalf("requiresApiKey = %v", got)
	}
}

func TestRouterOnePresetKeywords(t *testing.T) {
	p := FindPreset("routerone")
	if p == nil {
		t.Fatal("routerone preset not found")
	}
	raw, ok := p.Get("keywords").([]any)
	if !ok {
		t.Fatalf("keywords = %T", p.Get("keywords"))
	}
	keywords := make(map[string]bool, len(raw))
	for _, k := range raw {
		if s, ok := k.(string); ok {
			keywords[s] = true
		}
	}
	for _, q := range []string{"routerone", "router one"} {
		if !keywords[q] {
			t.Fatalf("routerone keywords %v do not contain %q", raw, q)
		}
	}
}

func TestFindPresetAmuxUnchanged(t *testing.T) {
	p := FindPreset("amux")
	if p == nil {
		t.Fatal("amux preset not found")
	}
	if got := p.Get("baseURL"); got != "https://gateway.amux.ai/v1" {
		t.Fatalf("baseURL = %v", got)
	}
	urls, ok := p.Get("urls").(*u.Obj)
	if !ok {
		t.Fatalf("urls = %T", p.Get("urls"))
	}
	for _, w := range []string{"chat", "responses", "messages"} {
		if got := urls.Get(w); got != "https://gateway.amux.ai/v1" {
			t.Fatalf("urls.%s = %v", w, got)
		}
	}
}

func TestBuiltinPresetsExcludeThirdPartyPlatforms(t *testing.T) {
	movedOut := map[string]bool{
		"openrouter":  true,
		"siliconflow": true,
		"opencode-go": true,
	}
	for _, p := range BuiltinPresets() {
		id, _ := p.Get("id").(string)
		if movedOut[id] {
			t.Fatalf("builtin presets must not contain third-party marketplace preset %q", id)
		}
		if p.Get("tier") != "builtin" {
			t.Fatalf("builtin preset %q tier = %v, want builtin", id, p.Get("tier"))
		}
	}
	for _, official := range []string{"custom", "openai", "anthropic", "gemini", "deepseek", "amux", "routerone", "ollama", "lmstudio"} {
		if FindPreset(official) == nil {
			t.Fatalf("expected built-in preset %q to remain", official)
		}
	}
}

func TestParseSponsoredPresetsExpiryAndBadges(t *testing.T) {
	raw := []byte(`[
		{"id":"sponsor-active","name":"Active Sponsor","category":"platform","protocol":"openai-chat","baseURL":"https://active.example.com/v1","sponsorExpiresAt":"2026-12-31"},
		{"id":"sponsor-expired","name":"Expired Sponsor","category":"platform","protocol":"openai-chat","baseURL":"https://expired.example.com/v1","sponsorExpiresAt":"2026-01-01"}
	]`)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	got, err := ParseSponsoredPresets(raw, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Get("id") != "sponsor-active" {
		t.Fatalf("unexpected sponsored list: %v", got)
	}
	if got[0].Get("tier") != "sponsored" || got[0].Get("sponsored") != true {
		t.Fatalf("sponsored tags missing: %s", u.Stringify(got[0]))
	}
}

func TestDynamicPluginPresetsRegistration(t *testing.T) {
	t.Cleanup(func() { SetPluginPresets(nil) })

	if FindPreset("openrouter") != nil {
		t.Fatal("expected openrouter to be absent before plugin registration")
	}

	SetPluginPresets([]*u.Obj{
		u.NewObj(
			"id", "openrouter",
			"name", "OpenRouter",
			"tier", "plugin",
			"pluginId", "openrouter",
			"category", "platform",
			"protocol", "openai-chat",
			"baseURL", "https://openrouter.ai/api/v1",
		),
	})

	p := FindPreset("openrouter")
	if p == nil || p.Get("baseURL") != "https://openrouter.ai/api/v1" {
		t.Fatalf("expected dynamic plugin preset openrouter, got %v", p)
	}

	// 内置预设优先：插件不能覆盖已内置的 amux
	SetPluginPresets([]*u.Obj{
		u.NewObj("id", "amux", "name", "Plugin Amux", "tier", "plugin"),
	})
	if got := FindPreset("amux"); got == nil || got.Get("tier") != "builtin" {
		t.Fatalf("expected built-in amux to take precedence over plugin preset, got %v", got)
	}

	SetPluginPresets(nil)
	if FindPreset("openrouter") != nil {
		t.Fatal("expected openrouter to disappear after clearing plugin presets")
	}
}
