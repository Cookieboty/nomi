package providers

import (
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/cand"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func sampleChatToolsBody() *u.Obj {
	v, err := u.ParseString(`{
		"model": "qwen2.5:3b",
		"tools": [
			{
				"type": "function",
				"function": {
					"name": "srv__wx_kit",
					"parameters": {
						"type": "object",
						"properties": {
							"duration": {
								"type": "integer",
								"description": "视频时长",
								"enum": [8, 15, 30]
							},
							"flag": {
								"type": "boolean",
								"enum": [true, false]
							},
							"mode": {
								"type": "string",
								"description": "画面方向",
								"enum": ["portrait", "landscape"]
							}
						},
						"required": ["duration"]
					}
				}
			}
		]
	}`)
	if err != nil {
		panic(err)
	}
	return v.(*u.Obj)
}

func TestOllamaProviderStripsNonStringEnums(t *testing.T) {
	for _, tc := range []struct {
		name     string
		provider *config.RuntimeProvider
	}{
		{
			name:     "ollama preset",
			provider: &config.RuntimeProvider{ID: "ollama", Preset: "ollama", URLs: u.NewObj("chat", "http://localhost:11435/v1")},
		},
		{
			name:     "custom localhost 11434",
			provider: &config.RuntimeProvider{ID: "custom", URLs: u.NewObj("chat", "http://127.0.0.1:11434/v1")},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := sampleChatToolsBody()
			notes := []string{}
			ProviderRequest(&cand.Candidate{Provider: tc.provider, Wire: "chat"}, body, &notes)

			props := body.Get("tools").([]any)[0].(*u.Obj).Get("function").(*u.Obj).Get("parameters").(*u.Obj).Get("properties").(*u.Obj)

			dur := props.Get("duration").(*u.Obj)
			if dur.Has("enum") {
				t.Fatalf("expected numeric enum to be removed, got %s", u.Stringify(dur))
			}
			if dur.Get("type") != "integer" {
				t.Fatalf("expected type integer preserved, got %v", dur.Get("type"))
			}
			if desc, _ := dur.Get("description").(string); desc != "视频时长 (Allowed values: 8, 15, 30)" {
				t.Fatalf("unexpected duration description: %q", desc)
			}

			flag := props.Get("flag").(*u.Obj)
			if flag.Has("enum") {
				t.Fatalf("expected boolean enum to be removed, got %s", u.Stringify(flag))
			}
			if desc, _ := flag.Get("description").(string); desc != "Allowed values: true, false" {
				t.Fatalf("unexpected flag description: %q", desc)
			}

			mode := props.Get("mode").(*u.Obj)
			if !mode.Has("enum") {
				t.Fatalf("expected string enum to remain intact, got %s", u.Stringify(mode))
			}
			if len(notes) == 0 || !strings.Contains(strings.Join(notes, "\n"), "Ollama") {
				t.Fatalf("expected Ollama schema note, got %#v", notes)
			}
		})
	}
}

func TestNonOllamaProvidersKeepNumericEnums(t *testing.T) {
	for _, p := range []*config.RuntimeProvider{
		{ID: "openai", Preset: "openai", URLs: u.NewObj("chat", "https://api.openai.com/v1")},
		{ID: "generic", URLs: u.NewObj("chat", "https://example.com/v1")},
	} {
		body := sampleChatToolsBody()
		notes := []string{}
		ProviderRequest(&cand.Candidate{Provider: p, Wire: "chat"}, body, &notes)
		props := body.Get("tools").([]any)[0].(*u.Obj).Get("function").(*u.Obj).Get("parameters").(*u.Obj).Get("properties").(*u.Obj)
		if !props.Get("duration").(*u.Obj).Has("enum") {
			t.Fatalf("provider %s should not strip numeric enum", p.ID)
		}
	}
}

func TestBuiltinOllamaSpecProtected(t *testing.T) {
	if ProviderSpecByID("ollama") == nil {
		t.Fatal("expected built-in spec ollama to be registered")
	}
	UnregisterProviderSpec("ollama")
	if ProviderSpecByID("ollama") == nil {
		t.Fatal("builtin ollama spec must be protected from UnregisterProviderSpec")
	}
}
