package cli

import (
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestParseWindowsProxySettings(t *testing.T) {
	if got := ParseWindowsProxySettings(0, "127.0.0.1:7890", ""); got != nil {
		t.Fatalf("disabled proxy should return nil, got %v", got)
	}
	if got := ParseWindowsProxySettings(1, "   ", ""); got != nil {
		t.Fatalf("empty server should return nil, got %v", got)
	}

	single := ParseWindowsProxySettings(1, "127.0.0.1:7890", "localhost;127.*;*.corp.local;<local>")
	for _, k := range []string{"http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY"} {
		if single[k] != "http://127.0.0.1:7890" {
			t.Fatalf("single[%s] = %q, want http://127.0.0.1:7890", k, single[k])
		}
	}
	if single["no_proxy"] != "localhost,127.*,.corp.local" || single["NO_PROXY"] != single["no_proxy"] {
		t.Fatalf("single no_proxy = %q / %q", single["no_proxy"], single["NO_PROXY"])
	}

	explicit := ParseWindowsProxySettings(1, "http://127.0.0.1:8888", "")
	if explicit["https_proxy"] != "http://127.0.0.1:8888" {
		t.Fatalf("explicit scheme not preserved: %q", explicit["https_proxy"])
	}

	perProto := ParseWindowsProxySettings(1, "http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:7892", "")
	if perProto["http_proxy"] != "http://127.0.0.1:7890" || perProto["HTTP_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("perProto http = %q", perProto["http_proxy"])
	}
	// Windows WinINet "https=" uses an HTTP CONNECT proxy, never TLS-to-proxy.
	if perProto["https_proxy"] != "http://127.0.0.1:7891" || perProto["HTTPS_PROXY"] != "http://127.0.0.1:7891" {
		t.Fatalf("perProto https = %q, want http://127.0.0.1:7891", perProto["https_proxy"])
	}
	if _, hasAll := perProto["all_proxy"]; hasAll {
		t.Fatalf("must not set all_proxy when http/https are present: %v", perProto)
	}

	socksOnly := ParseWindowsProxySettings(1, "socks=127.0.0.1:7892", "")
	for _, k := range []string{"all_proxy", "ALL_PROXY", "http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY"} {
		if socksOnly[k] != "socks5://127.0.0.1:7892" {
			t.Fatalf("socksOnly[%s] = %q, want socks5://127.0.0.1:7892", k, socksOnly[k])
		}
	}
}

func TestParseDarwinScutilProxy(t *testing.T) {
	if got := ParseDarwinScutilProxy("<dictionary> {\n  HTTPEnable : 0\n  HTTPSEnable : 0\n}\n"); got != nil {
		t.Fatalf("disabled scutil should return nil, got %v", got)
	}

	scutilOut := `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
    2 : <local>
  }
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7891
  SOCKSProxy : ::1
}`
	got := ParseDarwinScutilProxy(scutilOut)
	if got["http_proxy"] != "http://127.0.0.1:7890" || got["https_proxy"] != "http://127.0.0.1:7890" {
		t.Fatalf("scutil http/https = %v", got)
	}
	if _, hasAll := got["all_proxy"]; hasAll {
		t.Fatalf("must not set all_proxy when http/https are enabled: %v", got)
	}
	if got["no_proxy"] != ".local,169.254/16" || got["NO_PROXY"] != ".local,169.254/16" {
		t.Fatalf("scutil no_proxy = %q", got["no_proxy"])
	}

	socksOnly := ParseDarwinScutilProxy("<dictionary> {\n  SOCKSEnable : 1\n  SOCKSPort : 7891\n  SOCKSProxy : ::1\n}\n")
	if socksOnly["all_proxy"] != "socks5://[::1]:7891" || socksOnly["ALL_PROXY"] != "socks5://[::1]:7891" ||
		socksOnly["https_proxy"] != "socks5://[::1]:7891" || socksOnly["http_proxy"] != "socks5://[::1]:7891" {
		t.Fatalf("scutil socks-only mirror failed: %v", socksOnly)
	}
}

func TestWithShellProxySystemProxyFallbackAndSocksMirror(t *testing.T) {
	dir := t.TempDir()
	resetShellProxy(t, dir)

	origReader := systemProxyReader
	origTTL := systemProxyTTL
	t.Cleanup(func() {
		proxyMu.Lock()
		systemProxyReader = origReader
		systemProxyTTL = origTTL
		systemProxyActive = false
		systemProxyCache = nil
		systemProxyAt = time.Time{}
		proxyMu.Unlock()
	})

	calls := 0
	current := map[string]string{
		"http_proxy":  "http://127.0.0.1:7890",
		"HTTP_PROXY":  "http://127.0.0.1:7890",
		"https_proxy": "http://127.0.0.1:7890",
		"HTTPS_PROXY": "http://127.0.0.1:7890",
		"no_proxy":    ".corp.local",
		"NO_PROXY":    ".corp.local",
	}
	proxyMu.Lock()
	systemProxyReader = func() map[string]string {
		calls++
		return current
	}
	systemProxyTTL = 10 * time.Millisecond
	proxyMu.Unlock()

	// Must stay hermetic before EnableSystemProxyFallback is called.
	if env := WithShellProxy(util.NewObj()); env.Has("https_proxy") || calls != 0 {
		t.Fatalf("system proxy should not be read before fallback is enabled (calls=%d)", calls)
	}

	EnableSystemProxyFallback()
	env1 := WithShellProxy(util.NewObj("PATH", "/usr/bin"))
	if env1.Get("HTTPS_PROXY") != "http://127.0.0.1:7890" || env1.Get("https_proxy") != "http://127.0.0.1:7890" {
		t.Fatalf("system proxy not injected: %v", util.Stringify(env1))
	}
	if env1.Get("no_proxy") != ".corp.local,localhost,127.0.0.1,::1" {
		t.Fatalf("system no_proxy = %v", env1.Get("no_proxy"))
	}
	if DetectedShellProxy() != "http://127.0.0.1:7890" {
		t.Fatalf("DetectedShellProxy = %q", DetectedShellProxy())
	}
	if calls != 1 {
		t.Fatalf("expected 1 cached read within TTL, got %d", calls)
	}

	// Ignores SetUseShellProxy(false) — proxy fallback stays active.
	if err := SetUseShellProxy(false); err != nil {
		t.Fatal(err)
	}
	if WithShellProxy(util.NewObj()).Get("HTTPS_PROXY") != "http://127.0.0.1:7890" {
		t.Fatal("system proxy fallback must remain active even if SetUseShellProxy(false) is called")
	}

	// Respects existing proxy env in subprocess.
	own := WithShellProxy(util.NewObj("HTTPS_PROXY", "http://corp:3128"))
	if own.Has("https_proxy") || own.Get("HTTPS_PROXY") != "http://corp:3128" {
		t.Fatalf("must not override existing proxy env: %v", util.Stringify(own))
	}

	// Refreshes after TTL expires.
	time.Sleep(25 * time.Millisecond)
	current = map[string]string{
		"http_proxy":  "http://127.0.0.1:9999",
		"https_proxy": "http://127.0.0.1:9999",
	}
	env2 := WithShellProxy(util.NewObj())
	if env2.Get("https_proxy") != "http://127.0.0.1:9999" || calls < 2 {
		t.Fatalf("expected TTL refresh to 9999 (calls=%d), got %v", calls, env2.Get("https_proxy"))
	}

	// SetShellProxy(nil) disables system proxy fallback again.
	SetShellProxy(nil)
	if WithShellProxy(util.NewObj()).Has("https_proxy") {
		t.Fatal("SetShellProxy(nil) should keep fallback disabled")
	}

	// SOCKS-only shell proxy mirrors into HTTP_PROXY/HTTPS_PROXY for Go CLIs.
	SetShellProxy(map[string]string{"all_proxy": "socks5://127.0.0.1:7891"})
	socksEnv := WithShellProxy(util.NewObj())
	if socksEnv.Get("HTTPS_PROXY") != "socks5://127.0.0.1:7891" || socksEnv.Get("http_proxy") != "socks5://127.0.0.1:7891" {
		t.Fatalf("SOCKS-only proxy not mirrored: %v", util.Stringify(socksEnv))
	}
}

func TestParsePACProxy(t *testing.T) {
	if got := ParsePACProxy(`function FindProxyForURL(url, host) { return "DIRECT"; }`); got != nil {
		t.Fatalf("DIRECT-only PAC should return nil, got %v", got)
	}
	pacHTTP := `function FindProxyForURL(url, host) { return "PROXY 127.0.0.1:7890; SOCKS5 127.0.0.1:7891; DIRECT"; }`
	gotHTTP := ParsePACProxy(pacHTTP)
	if gotHTTP["http_proxy"] != "http://127.0.0.1:7890" || gotHTTP["HTTPS_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("PAC PROXY parse = %v", gotHTTP)
	}
	if gotHTTP["all_proxy"] != "socks5://127.0.0.1:7891" {
		t.Fatalf("PAC SOCKS5 parse = %v", gotHTTP)
	}

	pacSocks := `function FindProxyForURL(url, host) { return "SOCKS5 [::1]:1080"; }`
	gotSocks := ParsePACProxy(pacSocks)
	if gotSocks["all_proxy"] != "socks5://[::1]:1080" || gotSocks["HTTPS_PROXY"] != "socks5://[::1]:1080" {
		t.Fatalf("PAC SOCKS5-only parse = %v", gotSocks)
	}
}

func TestParseDarwinScutilProxyWithPAC(t *testing.T) {
	scutilPAC := `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 10.0.0.0/8
    2 : <local>
  }
  HTTPEnable : 0
  HTTPSEnable : 0
  ProxyAutoConfigEnable : 1
  ProxyAutoConfigURLString : http://127.0.0.1:7890/proxy.pac
  SOCKSEnable : 0
}`
	var fetchedURL string
	got := ParseDarwinScutilProxyWithPAC(scutilPAC, func(u string) string {
		fetchedURL = u
		return `function FindProxyForURL(url, host) { return "PROXY 127.0.0.1:7890; DIRECT"; }`
	})
	if fetchedURL != "http://127.0.0.1:7890/proxy.pac" {
		t.Fatalf("fetchedURL = %q", fetchedURL)
	}
	if got["https_proxy"] != "http://127.0.0.1:7890" || got["HTTP_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("darwin PAC proxy = %v", got)
	}
	if got["no_proxy"] != ".local,10.0.0.0/8" || got["NO_PROXY"] != ".local,10.0.0.0/8" {
		t.Fatalf("darwin PAC no_proxy = %q", got["no_proxy"])
	}
}

func TestIsLoopbackPACURL(t *testing.T) {
	for _, good := range []string{
		"http://127.0.0.1:7890/proxy.pac",
		"http://localhost:1089/pac",
		"http://[::1]:7890/pac",
	} {
		if _, ok := isLoopbackPACURL(good); !ok {
			t.Fatalf("expected loopback PAC URL allowed: %s", good)
		}
	}
	for _, bad := range []string{
		"https://127.0.0.1:7890/proxy.pac",
		"http://example.com/proxy.pac",
		"http://192.168.1.1:7890/proxy.pac",
		"file:///tmp/proxy.pac",
	} {
		if _, ok := isLoopbackPACURL(bad); ok {
			t.Fatalf("expected non-loopback/non-http PAC URL rejected: %s", bad)
		}
	}
}

func TestWithShellProxyCaseMirroringAndNoProxyFallback(t *testing.T) {
	dir := t.TempDir()
	resetShellProxy(t, dir)

	origReader := systemProxyReader
	t.Cleanup(func() {
		proxyMu.Lock()
		systemProxyReader = origReader
		systemProxyActive = false
		systemProxyCache = nil
		systemProxyAt = time.Time{}
		proxyMu.Unlock()
	})

	// Lowercase https_proxy mirrors to HTTPS_PROXY; lowercase http_proxy fills both http and https.
	SetShellProxy(map[string]string{"https_proxy": "http://127.0.0.1:7890"})
	env := WithShellProxy(util.NewObj())
	if env.Get("HTTPS_PROXY") != "http://127.0.0.1:7890" || env.Get("https_proxy") != "http://127.0.0.1:7890" {
		t.Fatalf("https_proxy not mirrored to HTTPS_PROXY: %v", util.Stringify(env))
	}

	SetShellProxy(map[string]string{"http_proxy": "http://127.0.0.1:8080"})
	envHTTP := WithShellProxy(util.NewObj())
	if envHTTP.Get("HTTP_PROXY") != "http://127.0.0.1:8080" || envHTTP.Get("HTTPS_PROXY") != "http://127.0.0.1:8080" {
		t.Fatalf("http_proxy not mirrored to HTTP_PROXY/HTTPS_PROXY: %v", util.Stringify(envHTTP))
	}

	// socks5h:// in all_proxy normalizes to socks5:// for Go HTTP clients.
	SetShellProxy(map[string]string{"all_proxy": "socks5h://127.0.0.1:7891"})
	envSocks5h := WithShellProxy(util.NewObj())
	if envSocks5h.Get("HTTPS_PROXY") != "socks5://127.0.0.1:7891" || envSocks5h.Get("ALL_PROXY") != "socks5h://127.0.0.1:7891" {
		t.Fatalf("socks5h normalization unexpected: %v", util.Stringify(envSocks5h))
	}

	// no_proxy-only shell env must still fall back to OS system proxy.
	proxyMu.Lock()
	systemProxyReader = func() map[string]string {
		return map[string]string{
			"http_proxy":  "http://127.0.0.1:7890",
			"https_proxy": "http://127.0.0.1:7890",
			"no_proxy":    ".corp.local",
		}
	}
	proxyMu.Unlock()
	setShellProxyNoURLOnly(map[string]string{"no_proxy": "intranet.local"})
	EnableSystemProxyFallback()
	fallbackEnv := WithShellProxy(util.NewObj())
	if fallbackEnv.Get("HTTPS_PROXY") != "http://127.0.0.1:7890" {
		t.Fatalf("no_proxy-only shell env blocked system proxy fallback: %v", util.Stringify(fallbackEnv))
	}
	np, _ := fallbackEnv.Get("no_proxy").(string)
	if np != ".corp.local,intranet.local,localhost,127.0.0.1,::1" {
		t.Fatalf("merged no_proxy = %q", np)
	}
}

func TestEffectiveCliProxyEnv(t *testing.T) {
	dir := t.TempDir()
	resetShellProxy(t, dir)

	if got := EffectiveCliProxyEnv(); got != nil {
		t.Fatalf("expected nil before any proxy is set, got %v", got)
	}
	SetShellProxy(map[string]string{"https_proxy": "http://127.0.0.1:7890"})
	got := EffectiveCliProxyEnv()
	if got["HTTPS_PROXY"] != "http://127.0.0.1:7890" || got["https_proxy"] != "http://127.0.0.1:7890" {
		t.Fatalf("EffectiveCliProxyEnv = %v", got)
	}
	if got["no_proxy"] != "localhost,127.0.0.1,::1" {
		t.Fatalf("EffectiveCliProxyEnv no_proxy = %q", got["no_proxy"])
	}
	if err := SetUseShellProxy(false); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveCliProxyEnv(); got == nil || got["HTTPS_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("EffectiveCliProxyEnv must stay active even after SetUseShellProxy(false), got %v", got)
	}
}

func TestParseGSettingsProxy(t *testing.T) {
	if got := ParseGSettingsProxy("'none'", "", "", "", "", "", "", "", "", nil); got != nil {
		t.Fatalf("none mode should return nil, got %v", got)
	}
	manual := ParseGSettingsProxy(
		"'manual'",
		"'127.0.0.1'", "7890",
		"'127.0.0.1'", "7891",
		"", "0",
		"['localhost', '127.0.0.0/8', '*.local']",
		"",
		nil,
	)
	if manual["http_proxy"] != "http://127.0.0.1:7890" || manual["https_proxy"] != "http://127.0.0.1:7891" {
		t.Fatalf("gsettings manual = %v", manual)
	}
	if manual["no_proxy"] != "localhost,127.0.0.0/8,.local" {
		t.Fatalf("gsettings no_proxy = %q", manual["no_proxy"])
	}
	socksOnly := ParseGSettingsProxy("'manual'", "", "0", "", "0", "'::1'", "1080", "", "", nil)
	if socksOnly["all_proxy"] != "socks5://[::1]:1080" || socksOnly["https_proxy"] != "socks5://[::1]:1080" {
		t.Fatalf("gsettings socks-only = %v", socksOnly)
	}
	auto := ParseGSettingsProxy("'auto'", "", "", "", "", "", "", "['10.0.0.0/8']", "'http://127.0.0.1:9999/p.pac'", func(string) string {
		return `function FindProxyForURL(u, h) { return "PROXY 127.0.0.1:7892; DIRECT"; }`
	})
	if auto["https_proxy"] != "http://127.0.0.1:7892" || auto["no_proxy"] != "10.0.0.0/8" {
		t.Fatalf("gsettings auto = %v", auto)
	}
}

func TestParseKDEKioslavercProxy(t *testing.T) {
	if got := ParseKDEKioslavercProxy("[Proxy Settings]\nProxyType=0\n", nil); got != nil {
		t.Fatalf("ProxyType=0 should return nil, got %v", got)
	}
	kdeManual := `
[General]
Foo=bar

[Proxy Settings]
ProxyType=1
httpProxy=http://127.0.0.1 7890
httpsProxy=http://127.0.0.1 7891
NoProxyFor=localhost,127.0.0.1,*.corp.local
`
	got := ParseKDEKioslavercProxy(kdeManual, nil)
	if got["http_proxy"] != "http://127.0.0.1:7890" || got["https_proxy"] != "http://127.0.0.1:7891" {
		t.Fatalf("kde manual = %v", got)
	}
	if got["no_proxy"] != "localhost,127.0.0.1,.corp.local" {
		t.Fatalf("kde no_proxy = %q", got["no_proxy"])
	}
	kdePAC := "[Proxy Settings]\nProxyType=2\nProxy Config Script=http://127.0.0.1:8888/proxy.pac\n"
	pacGot := ParseKDEKioslavercProxy(kdePAC, func(string) string {
		return `function FindProxyForURL(u, h) { return "SOCKS5 127.0.0.1:1080"; }`
	})
	if pacGot["all_proxy"] != "socks5://127.0.0.1:1080" || pacGot["https_proxy"] != "socks5://127.0.0.1:1080" {
		t.Fatalf("kde pac = %v", pacGot)
	}
}

func TestGitEnvInheritsShellProxy(t *testing.T) {
	resetShellProxy(t, t.TempDir())
	for _, k := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		t.Setenv(k, "")
	}
	SetShellProxy(map[string]string{"https_proxy": "http://127.0.0.1:7890"})
	env := GitEnv()
	if env.Get("HTTPS_PROXY") != "http://127.0.0.1:7890" || env.Get("https_proxy") != "http://127.0.0.1:7890" {
		t.Fatalf("GitEnv missing proxy: %v", util.Stringify(env))
	}
	np, _ := env.Get("no_proxy").(string)
	if np != "localhost,127.0.0.1,::1" {
		t.Fatalf("GitEnv no_proxy = %q", np)
	}
}
