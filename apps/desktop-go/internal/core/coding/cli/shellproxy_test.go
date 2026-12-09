package cli

import (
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
		t.Fatal("switch should default to on")
	}
	if err := SetUseShellProxy(false); err != nil {
		t.Fatal(err)
	}
	if WithShellProxy(util.NewObj()).Has("https_proxy") {
		t.Fatal("switch off must not inject")
	}
	// 开关持久化
	ConfigureShellProxy(dir, nil)
	if UseShellProxy() {
		t.Fatal("switch off should persist")
	}
}

func TestParseDarwinScutilProxy(t *testing.T) {
	raw := `<dictionary> {
  ExceptionsList : <array> {
    0 : 127.0.0.1
    1 : 192.168.0.0/16
    2 : 10.0.0.0/8
    3 : 172.16.0.0/12
    4 : localhost
    5 : *.local
    6 : *.crashlytics.com
    7 : <local>
  }
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  ProxyAutoConfigEnable : 0
  ProxyAutoDiscoveryEnable : 0
  SOCKSEnable : 1
  SOCKSPort : 7890
  SOCKSProxy : 127.0.0.1
}`
	got := ParseDarwinScutilProxy(raw)
	if got["http_proxy"] != "http://127.0.0.1:7890" || got["HTTP_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected http proxy: %v", got)
	}
	if got["https_proxy"] != "http://127.0.0.1:7890" || got["HTTPS_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected https proxy: %v", got)
	}
	if _, hasAll := got["all_proxy"]; hasAll {
		t.Fatalf("must not set all_proxy when http/https are enabled: %v", got)
	}
	wantNoProxy := "127.0.0.1,192.168.0.0/16,10.0.0.0/8,172.16.0.0/12,localhost,.local,.crashlytics.com"
	if got["no_proxy"] != wantNoProxy {
		t.Fatalf("no_proxy = %q, want %q", got["no_proxy"], wantNoProxy)
	}

	socksOnly := ParseDarwinScutilProxy(`<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 0
  SOCKSEnable : 1
  SOCKSProxy : ::1
  SOCKSPort : 1080
}`)
	if socksOnly["all_proxy"] != "socks5://[::1]:1080" || socksOnly["ALL_PROXY"] != "socks5://[::1]:1080" {
		t.Fatalf("unexpected socks only proxy: %v", socksOnly)
	}

	disabled := ParseDarwinScutilProxy("<dictionary> {\n  HTTPEnable : 0\n  HTTPSEnable : 0\n  SOCKSEnable : 0\n}\n")
	if len(disabled) != 0 {
		t.Fatalf("expected empty map when disabled, got %v", disabled)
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

	// 关闭开关时不注入任何代理
	SetShellProxy(nil)
	if err := SetUseShellProxy(false); err != nil {
		t.Fatal(err)
	}
	if WithShellProxy(util.NewObj()).Has("https_proxy") {
		t.Fatal("must not inject system proxy when UseShellProxy is off")
	}
}
