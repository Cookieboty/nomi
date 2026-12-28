package security_test

import (
	"os"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

func TestAssertPublicHttpUrlResolvedRespectsActiveProxy(t *testing.T) {
	keys := []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "no_proxy", "NO_PROXY"}
	type prev struct {
		val string
		ok  bool
	}
	saved := make(map[string]prev, len(keys))
	for _, k := range keys {
		v, ok := os.LookupEnv(k)
		saved[k] = prev{v, ok}
		_ = os.Unsetenv(k)
	}
	t.Cleanup(func() {
		for k, p := range saved {
			if p.ok {
				_ = os.Setenv(k, p.val)
			} else {
				_ = os.Unsetenv(k)
			}
		}
	})

	origFallback := gwnet.FallbackProxyEnv
	t.Cleanup(func() { gwnet.FallbackProxyEnv = origFallback })
	gwnet.FallbackProxyEnv = func() map[string]string {
		return map[string]string{
			"http_proxy":  "http://127.0.0.1:7890",
			"https_proxy": "http://127.0.0.1:7890",
			"no_proxy":    "localhost,127.0.0.1,::1",
		}
	}

	if _, err := security.AssertPublicHttpUrlResolved("https://unresolvable.invalid/a.png", nil); err != nil {
		t.Fatalf("expected proxied public domain to pass without local DNS, got %v", err)
	}
	for _, raw := range []string{"http://127.0.0.1/a.png", "http://10.0.0.1/a.png"} {
		if _, err := security.AssertPublicHttpUrlResolved(raw, nil); err == nil {
			t.Fatalf("expected private literal %s to be blocked even with active proxy", raw)
		}
	}
}
