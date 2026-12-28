package net

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNewTransportUsesFallbackProxyEnvDynamically(t *testing.T) {
	for _, k := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "no_proxy", "NO_PROXY"} {
		t.Setenv(k, "")
	}

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok-from-target"))
	}))
	defer targetSrv.Close()

	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		if r.Method == http.MethodConnect {
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "no hijack", http.StatusInternalServerError)
				return
			}
			conn, buf, err := hj.Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			targetConn, err := net.Dial("tcp", r.Host)
			if err != nil {
				_, _ = buf.WriteString("HTTP/1.1 502 Bad Gateway\r\n\r\n")
				_ = buf.Flush()
				return
			}
			defer targetConn.Close()
			_, _ = buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
			_ = buf.Flush()
			done := make(chan struct{}, 2)
			go func() { _, _ = io.Copy(targetConn, buf); done <- struct{}{} }()
			go func() { _, _ = io.Copy(conn, targetConn); done <- struct{}{} }()
			<-done
			return
		}
		http.Error(w, "unexpected non-CONNECT request", http.StatusBadRequest)
	}))
	defer proxySrv.Close()

	origFallback := FallbackProxyEnv
	t.Cleanup(func() { FallbackProxyEnv = origFallback })

	FallbackProxyEnv = func() map[string]string {
		return map[string]string{
			"http_proxy":  proxySrv.URL,
			"HTTP_PROXY":  proxySrv.URL,
			"https_proxy": proxySrv.URL,
			"HTTPS_PROXY": proxySrv.URL,
		}
	}

	tr := NewTransport(FetchOptions{})
	defer tr.CloseIdleConnections()

	targetURL, _ := url.Parse(targetSrv.URL + "/ping")
	port, _ := strconv.Atoi(targetURL.Port())
	ctx := context.WithValue(context.Background(), targetKey{}, &target{scheme: targetURL.Scheme, host: targetURL.Hostname(), port: port})
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, targetURL.String(), nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip via FallbackProxyEnv failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if proxyHits.Load() == 0 || !strings.Contains(string(body), "ok-from-target") {
		t.Fatalf("request did not tunnel through FallbackProxyEnv (hits=%d, body=%q)", proxyHits.Load(), string(body))
	}

	// Explicit FetchOptions.Env must remain isolated from FallbackProxyEnv.
	staticHits := proxyHits.Load()
	staticTr := NewTransport(FetchOptions{
		Env:      func(string) (string, bool) { return "", false },
		GetGuard: func() GuardOpts { return GuardOpts{AllowedPrivateHosts: []string{"127.0.0.1:80", targetURL.Host}} },
	})
	defer staticTr.CloseIdleConnections()
	resp2, err := staticTr.RoundTrip(req)
	if err != nil {
		t.Fatalf("static direct RoundTrip failed: %v", err)
	}
	resp2.Body.Close()
	if proxyHits.Load() != staticHits {
		t.Fatal("explicit FetchOptions.Env must ignore FallbackProxyEnv")
	}
}

func clearProxyEnvForTest(t *testing.T) {
	t.Helper()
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
}

func TestProxyRulesAndEnvFallback(t *testing.T) {
	clearProxyEnvForTest(t)
	origFallback := FallbackProxyEnv
	t.Cleanup(func() { FallbackProxyEnv = origFallback })

	// CIDR (including macOS shorthand 169.254/16) and Windows wildcard prefix rules.
	noProxy := "localhost,127.*,169.254/16,192.168.0.0/16,.corp.local,api.internal:8443"
	cases := []struct {
		host string
		port int
		want bool
	}{
		{"localhost", 80, false},
		{"127.0.0.1", 8080, false},
		{"169.254.1.2", 80, false},
		{"192.168.10.20", 443, false},
		{"foo.corp.local", 443, false},
		{"api.internal", 8443, false},
		{"api.internal", 443, true},
		{"github.com", 443, true},
		{"10.0.0.5", 443, true},
	}
	for _, tc := range cases {
		if got := shouldProxy(noProxy, tc.host, tc.port); got != tc.want {
			t.Errorf("shouldProxy(%q, %d) = %v, want %v", tc.host, tc.port, got, tc.want)
		}
	}

	// ALL_PROXY fallback (including socks5h) and socks:// normalization.
	t.Setenv("ALL_PROXY", "socks5h://127.0.0.1:7891")
	req, _ := http.NewRequest(http.MethodGet, "https://github.com/nomi-agents/nomi", nil)
	got, err := ProxyFromEnvOrFallback(req)
	if err != nil || got == nil || got.String() != "socks5h://127.0.0.1:7891" {
		t.Fatalf("ALL_PROXY socks5h = %v, err=%v", got, err)
	}
	// When process env omits NO_PROXY, loopback must stay direct.
	lbReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:12345/health", nil)
	if lbProxy, err := ProxyFromEnvOrFallback(lbReq); err != nil || lbProxy != nil {
		t.Fatalf("loopback must bypass env proxy when NO_PROXY unset, got %v err=%v", lbProxy, err)
	}

	t.Setenv("ALL_PROXY", "socks://127.0.0.1:7892")
	gotSocks, err := ProxyFromEnvOrFallback(req)
	if err != nil || gotSocks == nil || gotSocks.String() != "socks5://127.0.0.1:7892" {
		t.Fatalf("socks normalization = %v, err=%v", gotSocks, err)
	}

	// FallbackProxyEnv kicks in when process env is empty.
	t.Setenv("ALL_PROXY", "")
	FallbackProxyEnv = func() map[string]string {
		return map[string]string{
			"https_proxy": "http://127.0.0.1:7890",
			"HTTPS_PROXY": "http://127.0.0.1:7890",
			"no_proxy":    "localhost,127.0.0.1,::1",
		}
	}
	gotFB, err := ProxyFromEnvOrFallback(req)
	if err != nil || gotFB == nil || gotFB.String() != "http://127.0.0.1:7890" {
		t.Fatalf("fallback proxy = %v, err=%v", gotFB, err)
	}
	if !HasActiveProxyForURL(req.URL) {
		t.Fatal("HasActiveProxyForURL should return true for github.com")
	}
	if HasActiveProxyForURL(lbReq.URL) {
		t.Fatal("HasActiveProxyForURL should return false for loopback")
	}
}

func TestCreateUpstreamFetchSkipsLocalDNSWhenProxiedAndBlocksLiteralPrivate(t *testing.T) {
	for _, k := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "no_proxy", "NO_PROXY"} {
		t.Setenv(k, "")
	}
	var connectHost atomic.Value
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "expected CONNECT", http.StatusBadRequest)
			return
		}
		connectHost.Store(r.Host)
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = buf.Flush()
		line := make([]byte, 512)
		_, _ = buf.Read(line)
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 10\r\nConnection: close\r\n\r\nvia-tunnel")
		_ = buf.Flush()
	}))
	defer proxySrv.Close()

	origFallback := FallbackProxyEnv
	t.Cleanup(func() { FallbackProxyEnv = origFallback })
	FallbackProxyEnv = func() map[string]string {
		return map[string]string{
			"http_proxy":  proxySrv.URL,
			"https_proxy": proxySrv.URL,
			"no_proxy":    "localhost,127.0.0.1,::1",
		}
	}

	fetch := CreateUpstreamFetch(FetchOptions{})
	req, _ := http.NewRequest(http.MethodGet, "http://nonexistent.invalid/test", nil)
	resp, err := fetch(req)
	if err != nil {
		t.Fatalf("proxied domain request failed (likely attempted local DNS): %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "via-tunnel" {
		t.Fatalf("unexpected body %q", string(b))
	}
	if got, _ := connectHost.Load().(string); got != "nonexistent.invalid:80" {
		t.Fatalf("CONNECT target = %q, want nonexistent.invalid:80", got)
	}

	// Literal private/loopback targets must stay blocked even with an active proxy.
	for _, raw := range []string{"http://127.0.0.1:80/", "http://10.0.0.1/secret", "http://192.168.1.1/"} {
		privReq, _ := http.NewRequest(http.MethodGet, raw, nil)
		if _, err := fetch(privReq); err == nil {
			t.Fatalf("expected literal private target %s to be blocked", raw)
		}
	}
}

func newKeepAliveConnectProxy(t *testing.T, label string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodConnect {
			http.Error(w, "expected CONNECT", http.StatusBadRequest)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = buf.Flush()
		tmp := make([]byte, 1024)
		for {
			n, rerr := buf.Read(tmp)
			if n == 0 || rerr != nil {
				return
			}
			resp := "HTTP/1.1 200 OK\r\nContent-Length: " + strconv.Itoa(len(label)) + "\r\nConnection: keep-alive\r\n\r\n" + label
			if _, werr := buf.WriteString(resp); werr != nil {
				return
			}
			if ferr := buf.Flush(); ferr != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCreateUpstreamFetchSwitchesProxyAcrossKeepAlive(t *testing.T) {
	clearProxyEnvForTest(t)
	var hitsA, hitsB atomic.Int32
	proxyA := newKeepAliveConnectProxy(t, "proxyA", &hitsA)
	proxyB := newKeepAliveConnectProxy(t, "proxyB", &hitsB)

	var activeURL atomic.Value
	activeURL.Store(proxyA.URL)

	origFallback := FallbackProxyEnv
	t.Cleanup(func() { FallbackProxyEnv = origFallback })
	FallbackProxyEnv = func() map[string]string {
		u := activeURL.Load().(string)
		return map[string]string{
			"http_proxy":  u,
			"https_proxy": u,
			"no_proxy":    "localhost,127.0.0.1,::1",
		}
	}

	fetch := CreateUpstreamFetch(FetchOptions{})
	callOnce := func() string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, "http://keepalive.invalid/ping", nil)
		resp, err := fetch(req)
		if err != nil {
			t.Fatalf("fetch failed: %v", err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("read body failed: %v", err)
		}
		return string(b)
	}

	if got := callOnce(); got != "proxyA" || hitsA.Load() != 1 || hitsB.Load() != 0 {
		t.Fatalf("first call got=%q hitsA=%d hitsB=%d", got, hitsA.Load(), hitsB.Load())
	}

	// Switch proxy while proxyA's keep-alive connection sits idle in the pool.
	activeURL.Store(proxyB.URL)
	if got := callOnce(); got != "proxyB" || hitsB.Load() != 1 {
		t.Fatalf("second call after proxy switch got=%q hitsA=%d hitsB=%d", got, hitsA.Load(), hitsB.Load())
	}
}
