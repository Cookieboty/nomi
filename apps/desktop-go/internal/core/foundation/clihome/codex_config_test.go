package clihome

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestSanitizeCodexConfigBoundaries(t *testing.T) {
	t.Run("multiline strings do not end section skip or trigger top-level strip", func(t *testing.T) {
		raw := strings.Join([]string{
			`developer_instructions = """`,
			`[model_providers.fake]`,
			`model_provider = "not-a-key"`,
			`"""`,
			`notes = '''`,
			`[other]`,
			`forced_login_method = "api"`,
			`'''`,
			`[model_providers.custom]`,
			`prompt = """`,
			`[features]`,
			`still_inside = true`,
			`"""`,
			`base_url = "https://relay.example.com/v1"`,
			``,
			`[features]`,
			`real_feature = true`,
			``,
		}, "\n")

		got := SanitizeCodexConfig(raw)
		var doc map[string]any
		if err := toml.Unmarshal([]byte(got), &doc); err != nil {
			t.Fatalf("invalid TOML after sanitize: %v\n%s", err, got)
		}
		if _, ok := doc["model_providers"]; ok {
			t.Fatalf("model_providers table should be stripped:\n%s", got)
		}
		dev, _ := doc["developer_instructions"].(string)
		if !strings.Contains(dev, `model_provider = "not-a-key"`) {
			t.Fatalf("multiline developer_instructions altered: %q", dev)
		}
		notes, _ := doc["notes"].(string)
		if !strings.Contains(notes, `forced_login_method = "api"`) {
			t.Fatalf("multiline notes altered: %q", notes)
		}
		feats, _ := doc["features"].(map[string]any)
		if feats == nil || feats["real_feature"] != true {
			t.Fatalf("features table missing real_feature: %#v\n%s", feats, got)
		}
		if _, leaked := feats["still_inside"]; leaked {
			t.Fatalf("multiline content inside skipped table leaked:\n%s", got)
		}
	})

	t.Run("multiline inline table and dotted keys and quoted subtable", func(t *testing.T) {
		raw := strings.Join([]string{
			`model_providers = {`,
			`  "a.b" = { name = "A", base_url = "https://a.example.com/v1" },`,
			`  "c" = {`,
			`    name = "C",`,
			`  }`,
			`}`,
			`model_providers.sub2xy.base_url = "https://relay.example.com/v1"`,
			`model_providers."x.y".http_headers = { Authorization = "Bearer foo" }`,
			`model_reasoning_effort = "high"`,
			``,
			`[model_providers."my.relay".http_headers]`,
			`X-Custom = "1"`,
			``,
			`[[model_providers]]`,
			`name = "arr"`,
			``,
			`[mcp_servers.keep]`,
			`command = "npx"`,
			``,
		}, "\n")

		got := SanitizeCodexConfig(raw)
		var doc map[string]any
		if err := toml.Unmarshal([]byte(got), &doc); err != nil {
			t.Fatalf("invalid TOML after sanitize: %v\n%s", err, got)
		}
		if _, ok := doc["model_providers"]; ok {
			t.Fatalf("all model_providers definitions should be stripped:\n%s", got)
		}
		if doc["model_reasoning_effort"] != "high" {
			t.Fatalf("model_reasoning_effort = %v, want high", doc["model_reasoning_effort"])
		}
		if _, ok := doc["mcp_servers"]; !ok {
			t.Fatalf("mcp_servers should be kept:\n%s", got)
		}
	})

	t.Run("official openai provider preserves model and model_catalog_json", func(t *testing.T) {
		raw := strings.Join([]string{
			`model_provider = "openai"`,
			`model = "gpt-5"`,
			`model_catalog_json = "custom.json"`,
			`cli_auth_credentials_store = "keyring"`,
			``,
		}, "\n")
		got := SanitizeCodexConfig(raw)
		var doc map[string]any
		if err := toml.Unmarshal([]byte(got), &doc); err != nil {
			t.Fatalf("invalid TOML: %v\n%s", err, got)
		}
		if _, ok := doc["model_provider"]; ok {
			t.Fatalf("model_provider should be stripped:\n%s", got)
		}
		if _, ok := doc["cli_auth_credentials_store"]; ok {
			t.Fatalf("cli_auth_credentials_store should be stripped:\n%s", got)
		}
		if doc["model"] != "gpt-5" || doc["model_catalog_json"] != "custom.json" {
			t.Fatalf("model / model_catalog_json should be preserved: %#v", doc)
		}
	})

	t.Run("malformed TOML falls back to line scan", func(t *testing.T) {
		raw := strings.Join([]string{
			`model_provider = "relay"`,
			`model = "custom-model"`,
			`model_catalog_json = "relay-catalog.json"`,
			`model_reasoning_effort = "low"`,
			`broken = [unclosed`,
		}, "\n")
		got := SanitizeCodexConfig(raw)
		for _, banned := range []string{`model_provider`, `custom-model`, `relay-catalog.json`} {
			if strings.Contains(got, banned) {
				t.Fatalf("expected %q stripped on malformed TOML:\n%s", banned, got)
			}
		}
		if !strings.Contains(got, `model_reasoning_effort = "low"`) {
			t.Fatalf("expected unrelated key preserved:\n%s", got)
		}
	})
}

func TestSyncCodexConfigSameDirNoop(t *testing.T) {
	dir := t.TempDir()
	orig := "model_provider = \"sub2xy\"\nmodel = \"gpt-6.3-astra\"\n"
	cfg := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfg, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syncCodexConfig(dir, dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != orig {
		t.Fatalf("syncCodexConfig modified user dir file: got %q, want %q", string(got), orig)
	}
}
