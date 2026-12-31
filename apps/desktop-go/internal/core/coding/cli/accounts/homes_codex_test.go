package accounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// Codex：config.toml 以净化副本写入账号目录；其中保留的相对路径（模型目录等）链进账号目录，凭据除外
func TestEnsureAccountHomeLinksCodexConfigRefs(t *testing.T) {
	root := t.TempDir()
	cx := filepath.Join(root, "user")
	acct := filepath.Join(root, "acct")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(cx, "prompts-x"), 0o700))
	must(os.WriteFile(filepath.Join(cx, "config.toml"), []byte(strings.Join([]string{
		`model_catalog_json = "cc-switch-model-catalog.json"`,
		`model_instructions_file = 'prompts-x/base.md' # 注释`,
		`experimental_auth_file = "auth.json"`,
		`model_instructions_path = "/abs/elsewhere.md"`,
		`missing_file = "nope.json"`,
		`model = "catalog.json"`,
	}, "\n")), 0o600))
	for _, f := range []string{"cc-switch-model-catalog.json", "prompts-x/base.md", "auth.json", "catalog.json"} {
		must(os.WriteFile(filepath.Join(cx, f), []byte("{}"), 0o600))
	}
	problems, err := EnsureAccountHome("codex", acct, cx, "darwin")
	must(err)
	if len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
	for _, n := range []string{"cc-switch-model-catalog.json", "prompts-x"} {
		st, err := os.Lstat(filepath.Join(acct, n))
		if err != nil {
			t.Fatalf("%s missing: %v", n, err)
		}
		isLink := st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
		if !isLink {
			srcSt, serr := os.Stat(filepath.Join(cx, n))
			if serr != nil || !os.SameFile(st, srcSt) {
				t.Fatalf("%s should be a symlink, junction, or hardlink (mode=%v err=%v)", n, st.Mode(), err)
			}
		}
	}
	cfgDest := filepath.Join(acct, "config.toml")
	cfgSt, err := os.Lstat(cfgDest)
	must(err)
	if cfgSt.Mode()&os.ModeSymlink != 0 || !cfgSt.Mode().IsRegular() {
		t.Fatalf("config.toml should be an independent regular file, got mode=%v", cfgSt.Mode())
	}
	srcCfgSt, err := os.Stat(filepath.Join(cx, "config.toml"))
	must(err)
	if os.SameFile(cfgSt, srcCfgSt) {
		t.Fatal("config.toml must not be the same file as user config.toml")
	}
	gotCfgBytes, err := os.ReadFile(cfgDest)
	must(err)
	gotCfg := string(gotCfgBytes)
	for _, want := range []string{`model_catalog_json = "cc-switch-model-catalog.json"`, `model_instructions_file = 'prompts-x/base.md'`, `model = "catalog.json"`} {
		if !strings.Contains(gotCfg, want) {
			t.Fatalf("sanitized config.toml missing %q:\n%s", want, gotCfg)
		}
	}
	for _, n := range []string{"auth.json", "catalog.json", "nope.json"} {
		if _, err := os.Lstat(filepath.Join(acct, n)); err == nil {
			t.Fatalf("%s must not be linked", n)
		}
	}
}

func TestEnsureAccountHomeSanitizesCodexThirdPartyConfig(t *testing.T) {
	root := t.TempDir()
	cx := filepath.Join(root, "user")
	acct := filepath.Join(root, "acct")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(cx, "prompts-x"), 0o700))
	must(os.WriteFile(filepath.Join(cx, "cc-switch-model-catalog.json"), []byte("{}"), 0o600))
	must(os.WriteFile(filepath.Join(cx, "prompts-x", "base.md"), []byte("hi"), 0o600))
	orig := strings.Join([]string{
		`model_provider = "sub2xy"`,
		`model = "gpt-6.3-astra"`,
		`model_catalog_json = "cc-switch-model-catalog.json"`,
		`openai_base_url = "https://relay.example.com/v1"`,
		`chatgpt_base_url = "https://relay.example.com/backend-api"`,
		`forced_login_method = "api"`,
		`forced_chatgpt_workspace_id = "ws_123"`,
		`cli_auth_credentials_store = "keyring"`,
		`profile = "third"`,
		`model_reasoning_effort = "high"`,
		`model_instructions_file = "prompts-x/base.md"`,
		``,
		`[model_providers.sub2xy]`,
		`name = "Sub2xy"`,
		`base_url = "https://relay.example.com/v1"`,
		`wire_api = "responses"`,
		``,
		`[mcp_servers.demo]`,
		`command = "demo-mcp"`,
		``,
		`[features]`,
		`unified_exec = true`,
		``,
	}, "\n")
	must(os.WriteFile(filepath.Join(cx, "config.toml"), []byte(orig), 0o600))

	problems, err := EnsureAccountHome("codex", acct, cx, "darwin")
	must(err)
	if len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}

	gotBytes, err := os.ReadFile(filepath.Join(acct, "config.toml"))
	must(err)
	var doc map[string]any
	if err := toml.Unmarshal(gotBytes, &doc); err != nil {
		t.Fatalf("sanitized config.toml invalid TOML: %v\n%s", err, string(gotBytes))
	}
	for _, banned := range []string{
		"model_provider", "model_providers", "model", "model_catalog_json",
		"openai_base_url", "chatgpt_base_url", "forced_login_method",
		"forced_chatgpt_workspace_id", "cli_auth_credentials_store", "profile",
	} {
		if _, exists := doc[banned]; exists {
			t.Fatalf("sanitized config.toml still contains %q:\n%s", banned, string(gotBytes))
		}
	}
	if doc["model_reasoning_effort"] != "high" {
		t.Fatalf("model_reasoning_effort = %v, want high", doc["model_reasoning_effort"])
	}
	if doc["model_instructions_file"] != "prompts-x/base.md" {
		t.Fatalf("model_instructions_file = %v, want prompts-x/base.md", doc["model_instructions_file"])
	}
	if _, ok := doc["mcp_servers"]; !ok {
		t.Fatalf("mcp_servers missing:\n%s", string(gotBytes))
	}
	if _, ok := doc["features"]; !ok {
		t.Fatalf("features missing:\n%s", string(gotBytes))
	}
	if _, err := os.Lstat(filepath.Join(acct, "cc-switch-model-catalog.json")); err == nil {
		t.Fatal("stripped cc-switch-model-catalog.json must not be linked into official account")
	}
	if _, err := os.Lstat(filepath.Join(acct, "prompts-x")); err != nil {
		t.Fatalf("retained prompts-x should be linked: %v", err)
	}
	srcAfter, err := os.ReadFile(filepath.Join(cx, "config.toml"))
	must(err)
	if string(srcAfter) != orig {
		t.Fatal("user config.toml must remain untouched")
	}
}

func TestEnsureAccountHomeReplacesLegacyCodexConfigSymlink(t *testing.T) {
	root := t.TempDir()
	cx := filepath.Join(root, "user")
	acct := filepath.Join(root, "acct")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(cx, 0o700))
	must(os.MkdirAll(acct, 0o700))
	userCfg := filepath.Join(cx, "config.toml")
	acctCfg := filepath.Join(acct, "config.toml")
	orig := "model_provider = \"sub2xy\"\nmodel_reasoning_effort = \"medium\"\n\n[model_providers.sub2xy]\nbase_url = \"https://relay.example.com/v1\"\n"
	must(os.WriteFile(userCfg, []byte(orig), 0o600))
	must(os.Symlink(userCfg, acctCfg))

	if _, err := EnsureAccountHome("codex", acct, cx, "darwin"); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(acctCfg)
	must(err)
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		t.Fatalf("legacy symlink should be replaced with regular file, got mode=%v", st.Mode())
	}
	got, err := os.ReadFile(acctCfg)
	must(err)
	if strings.Contains(string(got), "sub2xy") || !strings.Contains(string(got), "model_reasoning_effort") {
		t.Fatalf("unexpected sanitized content:\n%s", string(got))
	}
	srcAfter, err := os.ReadFile(userCfg)
	must(err)
	if string(srcAfter) != orig {
		t.Fatal("source user config.toml must not be modified through legacy symlink")
	}

	// 删除源文件并重建断链后，EnsureAccountHome 应清理遗留断链
	must(os.Remove(userCfg))
	must(os.Remove(acctCfg))
	must(os.Symlink(userCfg, acctCfg))
	if _, err := EnsureAccountHome("codex", acct, cx, "darwin"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(acctCfg); !os.IsNotExist(err) {
		t.Fatalf("dangling legacy symlink should be removed, err=%v", err)
	}
}
