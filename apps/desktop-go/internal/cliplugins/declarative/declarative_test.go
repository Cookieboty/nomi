package declarative

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestCompileMinimalValidACPPlugin(t *testing.T) {
	raw := `{
		"id": "opencode-ext",
		"displayName": "OpenCode",
		"fullName": "OpenCode ACP",
		"binary": {
			"names": ["opencode"],
			"install": {"npm": "opencode-ai"}
		},
		"host": {
			"acpArgs": ["acp"],
			"homeEnv": "OPENCODE_HOME",
			"homeDirs": [".config/opencode"]
		},
		"capabilities": {
			"thirdParty": true,
			"terminalCommand": true,
			"images": "path",
			"permissionModes": [
				{"mode": "plan", "modeId": "plan"},
				{"mode": "manual", "modeId": "ask"},
				{"mode": "auto", "modeId": "allow"}
			]
		},
		"modelFlag": "--model",
		"resumeFlag": "--session",
		"thirdParty": {
			"baseUrlEnv": "OPENAI_BASE_URL",
			"baseUrlSuffix": "/v1",
			"apiKeyEnv": "OPENAI_API_KEY",
			"modelEnv": "OPENCODE_MODEL",
			"privateHomeEnv": "OPENCODE_HOME",
			"keepPrivate": ["^config\\.json$"],
			"configFiles": [
				{"path": "config.json", "content": "{\"url\":\"{{gatewayUrl}}\",\"model\":\"{{model}}\"}"}
			]
		}
	}`
	var spec Spec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	manifest, createMain, err := Compile(spec)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if errs := clisdk.ValidateManifest(manifest); len(errs) > 0 {
		t.Fatalf("manifest validation failed: %v", errs)
	}
	impl := createMain()
	if impl == nil || impl.Permissions == nil {
		t.Fatalf("expected permissions capability")
	}
	if got := impl.Permissions.ModeID("auto"); got != "allow" {
		t.Fatalf("ModeID(auto) = %q, want allow", got)
	}
	if got := impl.Permissions.FromModeID("plan"); got != "plan" {
		t.Fatalf("FromModeID(plan) = %q, want plan", got)
	}
	model := "gpt-5"
	tp := impl.Launch.ThirdParty(clisdk.ThirdPartyLaunchContext{
		GatewayURL: "http://127.0.0.1:18731",
		Token:      "tok-123",
		Model:      &model,
	})
	if util.Str(tp.Env.Get("OPENAI_BASE_URL")) != "http://127.0.0.1:18731/v1" {
		t.Fatalf("unexpected base URL: %v", tp.Env.Get("OPENAI_BASE_URL"))
	}
	if util.Str(tp.Env.Get("OPENAI_API_KEY")) != "tok-123" {
		t.Fatalf("unexpected api key: %v", tp.Env.Get("OPENAI_API_KEY"))
	}
	if len(tp.Files) != 1 || !strings.Contains(tp.Files[0].Content, "gpt-5") {
		t.Fatalf("unexpected rendered config files: %+v", tp.Files)
	}
	if impl.Launch.ModelArgs == nil {
		t.Fatalf("expected ModelArgs")
	}
	if args := impl.Launch.ModelArgs(clisdk.ModelArgsOpts{Model: &model}); len(args) != 2 || args[0] != "--model" || args[1] != "gpt-5" {
		t.Fatalf("unexpected ModelArgs: %v", args)
	}
	if impl.Terminal == nil {
		t.Fatalf("expected Terminal capability")
	}
	rid := "sess-1"
	cmd := impl.Terminal.Command("", &rid, nil)
	if cmd.Command != "opencode" || len(cmd.Args) != 2 || cmd.Args[0] != "--session" || cmd.Args[1] != "sess-1" {
		t.Fatalf("unexpected terminal command: %+v", cmd)
	}
}

func TestCompileRejectsInvalidSpecs(t *testing.T) {
	if _, _, err := Compile(Spec{ID: "BAD_ID", DisplayName: "Bad", Binary: BinarySpec{Names: []string{"bad"}}}); err == nil {
		t.Fatalf("expected error for invalid id")
	}
	if _, _, err := Compile(Spec{ID: "good-id", DisplayName: "Good"}); err == nil {
		t.Fatalf("expected error for empty binary.names")
	}
	if _, _, err := Compile(Spec{
		ID:           "tp-missing",
		DisplayName:  "TP Missing",
		Binary:       BinarySpec{Names: []string{"tp"}},
		Capabilities: CapabilitiesSpec{ThirdParty: true},
	}); err == nil {
		t.Fatalf("expected error when thirdParty enabled without config")
	}
	for _, bad := range []string{"/etc/passwd", "../evil.json", "a/../../b.json", `C:\win\a.json`} {
		if _, _, err := Compile(Spec{
			ID:           "bad-path",
			DisplayName:  "Bad Path",
			Binary:       BinarySpec{Names: []string{"bp"}},
			Capabilities: CapabilitiesSpec{ThirdParty: true},
			ThirdParty:   &ThirdPartySpec{ConfigFiles: []ConfigFileTemplate{{Path: bad, Content: "{}"}}},
		}); err == nil {
			t.Fatalf("expected error for unsafe configFile path %q", bad)
		}
		if _, _, err := Compile(Spec{
			ID:           "bad-slash",
			DisplayName:  "Bad Slash",
			Binary:       BinarySpec{Names: []string{"bs"}},
			SlashSources: []SlashSourceSpec{{Kind: "prompt", Scope: "project", RelPath: bad}},
		}); err == nil {
			t.Fatalf("expected error for unsafe slashSource relPath %q", bad)
		}
	}
}

func TestRenderTemplateEscapesJSONValues(t *testing.T) {
	_, createMain, err := Compile(Spec{
		ID:           "json-esc",
		DisplayName:  "JSON Esc",
		Binary:       BinarySpec{Names: []string{"je"}},
		Capabilities: CapabilitiesSpec{ThirdParty: true},
		ThirdParty: &ThirdPartySpec{
			ConfigFiles: []ConfigFileTemplate{
				{Path: "config.json", Content: `{"url":"{{gatewayUrl}}","token":"{{token}}","model":"{{model}}"}`},
			},
		},
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	model := "gpt-5\"injected\nline"
	tp := createMain().Launch.ThirdParty(clisdk.ThirdPartyLaunchContext{
		GatewayURL: "http://127.0.0.1:8080",
		Token:      "tok\"\\",
		Model:      &model,
	})
	var parsed map[string]string
	if err := json.Unmarshal([]byte(tp.Files[0].Content), &parsed); err != nil {
		t.Fatalf("rendered JSON invalid: %v (%s)", err, tp.Files[0].Content)
	}
	if parsed["model"] != model || parsed["token"] != "tok\"\\" {
		t.Fatalf("unexpected decoded values: %+v", parsed)
	}
}
