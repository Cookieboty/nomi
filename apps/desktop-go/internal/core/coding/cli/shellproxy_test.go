package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func resetShellProxy(t *testing.T, dir string) {
	t.Helper()
	ConfigureShellProxy(dir, nil)
	SetShellProxy(nil)
	SetSystemProxyReaderForTest(nil)
	t.Cleanup(func() {
		SetSystemProxyReaderForTest(nil)
		SetShellProxy(nil)
		ConfigureShellProxy("", nil)
	})
}

func TestParseShellEnv(t *testing.T) {
	out := "motd\n" + pathStart + "/usr/bin" + pathEnd + envStart +
		"HOME=/Users/x\nhttps_proxy=http://127.0.0.1:7890\nALL_PROXY=socks5://127.0.0.1:7891\n" +
		"no_proxy=corp.local\nhttp_proxy=\nOPENAI_API_KEY=sk-secret\n" + envEnd
	got := ParseShellEnv(out)
	want := map[string]string{
		"https_proxy": "http://127.0.0.1:7890",
		"ALL_PROXY":   "socks5://127.0.0.1:7891",
		"no_proxy":    "corp.local",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %q, want %q", k, got[k], v)
		}
	}
	if ParseShellPath(out) != "/usr/bin" {
		t.Fatalf("PATH parse broke: %q", ParseShellPath(out))
	}
	if len(ParseShellEnv("no markers")) != 0 {
		t.Fatal("expected empty")
	}
}

func TestWithShellProxyInjectsAndKeepsLoopbackDirect(t *testing.T) {
	resetShellProxy(t, t.TempDir())
	SetShellProxy(map[string]string{"https_proxy": "http://u:p@127.0.0.1:7890", "no_proxy": "corp.local"})
	env := WithShellProxy(util.NewObj("PATH", "/usr/bin"))
	if env.Get("https_proxy") != "http://u:p@127.0.0.1:7890" {
		t.Fatalf("https_proxy not injected: %v", env.Get("https_proxy"))
	}
	if env.Get("no_proxy") != "corp.local,localhost,127.0.0.1,::1" || env.Get("NO_PROXY") != env.Get("no_proxy") {
		t.Fatalf("no_proxy = %v / %v", env.Get("no_proxy"), env.Get("NO_PROXY"))
	}
	if DetectedShellProxy() != "http://127.0.0.1:7890" {
		t.Fatalf("credentials not redacted: %q", DetectedShellProxy())
	}
}

func TestWithShellProxyRespectsExistingEnvAndSwitch(t *testing.T) {
	dir := t.TempDir()
	resetShellProxy(t, dir)
	SetShellProxy(map[string]string{"https_proxy": "http://127.0.0.1:7890"})

	own := WithShellProxy(util.NewObj("HTTPS_PROXY", "http://corp:3128"))
	if own.Has("https_proxy") || own.Has("no_proxy") {
		t.Fatal("must not override a proxy the environment already has")
	}

	if !UseShellProxy() {
		t.Fatal("auto proxy should always be on")
	}
	// Legacy cli-network.json with useShellProxy=false must no longer disable proxy injection.
	if err := os.WriteFile(filepath.Join(dir, "cli-network.json"), []byte(`{"useShellProxy":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ConfigureShellProxy(dir, nil)
	if !UseShellProxy() {
		t.Fatal("legacy off file must be ignored")
	}
	if err := SetUseShellProxy(false); err != nil {
		t.Fatal(err)
	}
	if !UseShellProxy() || WithShellProxy(util.NewObj()).Get("HTTPS_PROXY") != "http://127.0.0.1:7890" {
		t.Fatal("proxy injection must remain enabled")
	}
}

func TestParseWindowsSystemProxy(t *testing.T) {
	single := ParseWindowsSystemProxy(1, "127.0.0.1:7890", "*.corp.com;<local>;localhost")
	if single["http_proxy"] != "http://127.0.0.1:7890" || single["https_proxy"] != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected single proxy: %v", single)
	}
	if single["no_proxy"] != ".corp.com,localhost" {
		t.Fatalf("unexpected no_proxy: %q", single["no_proxy"])
	}

	perProto := ParseWindowsSystemProxy(1, "http=127.0.0.1:8080;https=127.0.0.1:8443;socks=127.0.0.1:1080", "")
	if perProto["http_proxy"] != "http://127.0.0.1:8080" || perProto["https_proxy"] != "http://127.0.0.1:8443" {
		t.Fatalf("unexpected per-proto proxy: %v", perProto)
	}
	if _, hasAll := perProto["all_proxy"]; hasAll {
		t.Fatalf("must not set all_proxy when http/https present: %v", perProto)
	}

	if off := ParseWindowsSystemProxy(0, "127.0.0.1:7890", ""); len(off) != 0 {
		t.Fatalf("expected empty when ProxyEnable=0, got %v", off)
	}
}

func TestWithShellProxyFallsBackToSystemProxy(t *testing.T) {
	resetShellProxy(t, t.TempDir())
	SetSystemProxyReaderForTest(func() map[string]string {
		return map[string]string{
			"http_proxy":  "http://127.0.0.1:7890",
			"https_proxy": "http://127.0.0.1:7890",
			"no_proxy":    ".local",
		}
	})

	if got := DetectedShellProxy(); got != "http://127.0.0.1:7890" {
		t.Fatalf("DetectedShellProxy = %q, want system proxy", got)
	}
	env := WithShellProxy(util.NewObj("PATH", "/usr/bin"))
	if env.Get("https_proxy") != "http://127.0.0.1:7890" || env.Get("http_proxy") != "http://127.0.0.1:7890" {
		t.Fatalf("system proxy not injected: %v", util.Stringify(env))
	}
	if env.Get("no_proxy") != ".local,localhost,127.0.0.1,::1" {
		t.Fatalf("no_proxy = %v", env.Get("no_proxy"))
	}

	// 登录 shell 代理优先于系统代理
	SetShellProxy(map[string]string{"https_proxy": "http://127.0.0.1:9999"})
	if got := DetectedShellProxy(); got != "http://127.0.0.1:9999" {
		t.Fatalf("shell proxy should take precedence, got %q", got)
	}

	// Auto-detect proxy stays enabled even if SetUseShellProxy(false) is called (no UI toggle).
	SetShellProxy(nil)
	if err := SetUseShellProxy(false); err != nil {
		t.Fatal(err)
	}
	if !UseShellProxy() {
		t.Fatal("UseShellProxy should remain true when UI toggle is removed")
	}
	SetSystemProxyReaderForTest(func() map[string]string {
		return map[string]string{"https_proxy": "http://127.0.0.1:7890"}
	})
	if WithShellProxy(util.NewObj()).Get("https_proxy") != "http://127.0.0.1:7890" {
		t.Fatal("must continue injecting system proxy when SetUseShellProxy(false) is called")
	}
}

func TestParseAndInjectShellToolEnv(t *testing.T) {
	t.Cleanup(func() { SetShellToolEnv(nil) })
	out := envStart +
		"HOME=/Users/x\n" +
		"BROWSER_USE_ACCESS_EXECUTOR_ID=exec-1\n" +
		"BROWSER_USE_ACCESS_PIPE_PATH=/tmp/pipe\n" +
		"BROWSER_USE_ACCESS_VERIFYING_IDENTITY=id-1\n" +
		"OPENAI_API_KEY=sk-secret\n" +
		envEnd
	parsed := ParseShellToolEnv(out)
	if len(parsed) != 3 || parsed["BROWSER_USE_ACCESS_EXECUTOR_ID"] != "exec-1" {
		t.Fatalf("unexpected parsed tool env: %v", parsed)
	}
	SetShellToolEnv(parsed)
	env := WithCliPath(util.NewObj("PATH", "/usr/bin", "BROWSER_USE_ACCESS_EXECUTOR_ID", "override"))
	if env.Get("BROWSER_USE_ACCESS_EXECUTOR_ID") != "override" {
		t.Fatalf("must not override preset tool env: %v", env.Get("BROWSER_USE_ACCESS_EXECUTOR_ID"))
	}
	if env.Get("BROWSER_USE_ACCESS_PIPE_PATH") != "/tmp/pipe" || env.Get("BROWSER_USE_ACCESS_VERIFYING_IDENTITY") != "id-1" {
		t.Fatalf("missing injected tool env: %s", util.Stringify(env))
	}
}
