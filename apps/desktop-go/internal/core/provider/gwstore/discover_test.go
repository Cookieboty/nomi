package gwstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestDiscoverProvidersAndImport(t *testing.T) {
	home := t.TempDir()
	dataDir := t.TempDir()

	// 1. Claude settings.json（有效第三方地址：open.bigmodel.cn）
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeBody := `{
		"env": {
			"ANTHROPIC_BASE_URL": "https://open.bigmodel.cn/api/anthropic",
			"ANTHROPIC_AUTH_TOKEN": "sk-zhipu-secret-998877",
			"ANTHROPIC_MODEL": "glm-5.3"
		}
	}`
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(claudeBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Claude settings.local.json（指向本机转发 127.0.0.1：必须被过滤掉）
	localBody := `{"env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:18721/claude","ANTHROPIC_AUTH_TOKEN":"nomi-gw-claude-abc"}}`
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.local.json"), []byte(localBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. Codex config.toml + auth.json
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexToml := `
model_provider = "deepseek"

[model_providers.deepseek]
name = "DeepSeek"
base_url = "https://api.deepseek.com"
wire_api = "chat"
env_key = "DEEPSEEK_API_KEY"
`
	if err := os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(codexToml), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "auth.json"), []byte(`{"DEEPSEEK_API_KEY":"sk-ds-secret-112233"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewServiceForUserData(dataDir, nil, nil)
	s.Store.SetPresetDeps(FindPresetDeps())
	port := 0
	s.AttachRuntime(RuntimeDeps{
		Root: dataDir,
		Home: home,
		Lazy: true,
		Port: &port,
		Env:  map[string]string{},
	})
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}

	items := s.DiscoverProviders()
	if len(items) != 2 {
		t.Fatalf("expected 2 discovered providers, got %d: %+v", len(items), items)
	}

	var claudeItem, codexItem *DiscoveredProvider
	for i := range items {
		it := &items[i]
		// 明文 key 绝不能出现在返回的字段里
		if strings.Contains(it.KeyMasked, "998877") || strings.Contains(it.KeyMasked, "112233") {
			t.Fatalf("raw key exposed in KeyMasked: %s", it.KeyMasked)
		}
		switch it.Client {
		case "claude":
			claudeItem = it
		case "codex":
			codexItem = it
		}
	}
	if claudeItem == nil || claudeItem.MatchedPreset != "zhipu" {
		t.Fatalf("expected claude item matched to zhipu, got %+v", claudeItem)
	}
	if codexItem == nil || codexItem.MatchedPreset != "deepseek" {
		t.Fatalf("expected codex item matched to deepseek, got %+v", codexItem)
	}

	// 导入其中一项（Claude → 智谱）
	imported, err := s.ImportDiscovered(claudeItem.ID)
	if err != nil {
		t.Fatal(err)
	}
	if imported == nil || imported.Get("presetId") != "zhipu" {
		t.Fatalf("unexpected imported provider: %s", u.Stringify(imported))
	}

	// 原配置文件完好无损
	afterClaude, _ := os.ReadFile(filepath.Join(claudeDir, "settings.json"))
	if string(afterClaude) != claudeBody {
		t.Fatal("original claude settings.json was modified")
	}

	// 再次扫描时已导入项不再出现
	afterItems := s.DiscoverProviders()
	if len(afterItems) != 1 || afterItems[0].Client != "codex" {
		t.Fatalf("expected only codex left after import, got %+v", afterItems)
	}
}
