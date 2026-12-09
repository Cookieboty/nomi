package net

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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
