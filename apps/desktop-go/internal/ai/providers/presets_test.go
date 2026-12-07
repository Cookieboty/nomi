package providers

import (
	"testing"
	"time"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestBuiltinPresetsExcludeThirdPartyPlatforms(t *testing.T) {
	movedOut := map[string]bool{
		"openrouter":  true,
		"siliconflow": true,
		"opencode-go": true,
		"amux":        true,
		"routerone":   true,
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
	for _, official := range []string{"custom", "openai", "anthropic", "gemini", "deepseek", "ollama", "lmstudio"} {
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

	if FindPreset("routerone") != nil {
		t.Fatal("expected routerone to be absent before plugin registration")
	}

	SetPluginPresets([]*u.Obj{
		u.NewObj(
			"id", "routerone",
			"name", "RouterOne",
			"tier", "plugin",
			"pluginId", "routerone",
			"category", "platform",
			"protocol", "openai-chat",
			"baseURL", "https://gateway.routerone.ai/v1",
		),
	})

	p := FindPreset("routerone")
	if p == nil || p.Get("baseURL") != "https://gateway.routerone.ai/v1" {
		t.Fatalf("expected dynamic plugin preset routerone, got %v", p)
	}

	SetPluginPresets(nil)
	if FindPreset("routerone") != nil {
		t.Fatal("expected routerone to disappear after clearing plugin presets")
	}
}
