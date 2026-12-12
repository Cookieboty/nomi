package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestIsSecretFieldAndZeroAlloc(t *testing.T) {
	if !IsSecretField("Authorization") || !IsSecretField("x-api-key") || !IsSecretField("refresh_token") {
		t.Fatal("expected known secret field names to match")
	}
	if IsSecretField("content") || IsSecretField("密钥") || IsSecretField("authorization\u00e9") {
		t.Fatal("unexpected secret field match")
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = IsSecretField("Authorization")
		_ = IsSecretField("messages")
		_ = IsSecretField("非ASCII字段")
	}); allocs != 0 {
		t.Fatalf("IsSecretField allocated %v times, want 0", allocs)
	}
}

func TestRedactTextParityAndAllocs(t *testing.T) {
	secrets := []string{"my-custom-secret-value", "短", "秘密密钥ABCDEF"}
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"plain_ascii", "hello world normal json payload 12345", "hello world normal json payload 12345"},
		{"plain_unicode", "你好世界 🌍 test", "你好世界 🌍 test"},
		{"known_ascii_secret", "token=my-custom-secret-value!", "token=[REDACTED]!"},
		{"known_unicode_secret", "值=秘密密钥ABCDEF!", "值=[REDACTED]!"},
		{"bearer", "Authorization: Bearer abcdef123456", "Authorization: Bearer [REDACTED]"},
		{"sk_key", "use sk-1234567890abcdef here", "use [REDACTED] here"},
		{"query_key", "https://example.com/v1?api_key=secret123&x=1", "https://example.com/v1?api_key=[REDACTED]&x=1"},
		{"surrogate_pair_and_secret", u.JSConcat("hi \xed\xa0\xbd", "\xed\xb8\x80 sk-1234567890abcdef"), u.JSConcat("hi \xed\xa0\xbd", "\xed\xb8\x80 [REDACTED]")},
		{"lone_surrogate_no_secret", "bad \xed\xa0\x80 ok", "bad \xed\xa0\x80 ok"},
	}
	for _, tc := range cases {
		if got := RedactText(tc.in, secrets); got != tc.want {
			t.Errorf("%s: RedactText(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}

	plain := strings.Repeat("normal assistant output without secrets; ", 64)
	if allocs := testing.AllocsPerRun(50, func() {
		if got := RedactText(plain, nil); got != plain {
			t.Fatalf("unexpected mutation")
		}
	}); allocs != 0 {
		t.Fatalf("RedactText(plain, nil) allocs = %v, want 0", allocs)
	}

	cs := compileSecrets(secrets)
	if allocs := testing.AllocsPerRun(50, func() {
		if got := redactTextCompiled(plain, cs); got != plain {
			t.Fatalf("unexpected mutation")
		}
	}); allocs != 0 {
		t.Fatalf("redactTextCompiled(plain, cs) allocs = %v, want 0", allocs)
	}
}

func TestRedactJSONAndRequestTraceFinishReleasesBuffers(t *testing.T) {
	obj := u.NewObj(
		"apiKey", "raw-key",
		"__proto__", "ignored",
		"nested", []any{
			u.NewObj("text", "using sk-1234567890abcdef and my-secret-token"),
		},
	)
	redactedAny := RedactJSON(obj, []string{"my-secret-token"})
	ro, ok := redactedAny.(*u.Obj)
	if !ok {
		t.Fatalf("expected *u.Obj, got %T", redactedAny)
	}
	if ro.Get("apiKey") != redacted {
		t.Fatalf("apiKey = %v", ro.Get("apiKey"))
	}
	if ro.Has("__proto__") {
		t.Fatal("__proto__ must be skipped")
	}
	nested := ro.Get("nested").([]any)[0].(*u.Obj)
	if nested.Get("text") != "using [REDACTED] and [REDACTED]" {
		t.Fatalf("nested text = %v", nested.Get("text"))
	}

	dir := t.TempDir()
	now := 1_700_000_000_000.0
	tr := NewRequestTrace(dir, &config.GatewayConfig{}, TraceMeta{
		Client:    "claude",
		Ingress:   "anthropic",
		Path:      "/v1/messages",
		StartedAt: now,
	}, TraceOpts{
		Now: func() float64 { return now },
		ID:  "tr1",
	})
	tr.Request(u.NewObj("authorization", "Bearer secret-abc123"), obj, true)
	tr.Attempt(u.NewObj("provider", "p1", "wire", "anthropic", "url", "https://api.example.com?key=secret123", "body", obj))
	tr.Response(200, "hello sk-1234567890abcdef")
	tr.Client("hello sk-1234567890abcdef")

	file, err := tr.Finish(u.NewObj("status", float64(200), "ms", float64(12), "attempts", float64(1)))
	if err != nil {
		t.Fatalf("Finish error: %v", err)
	}
	if file == "" {
		t.Fatal("expected trace file to be written")
	}
	if tr.requestBody != nil || tr.hasBody || tr.requestHeaders != nil || tr.attempts != nil || tr.secrets != nil {
		t.Fatal("expected RequestTrace buffers to be released after Finish")
	}
	if tr.responseText.Len() != 0 || tr.clientText.Len() != 0 {
		t.Fatal("expected response/client builders to be reset after Finish")
	}
}

func TestMaybePruneTriggersOnWrittenByteThreshold(t *testing.T) {
	dir := t.TempDir()
	now := float64(time.Now().UnixMilli())
	tr := NewRequestTrace(dir, &config.GatewayConfig{}, TraceMeta{StartedAt: now}, TraceOpts{
		Now: func() float64 { return now },
	})
	// First call primes lastPrune[dir] = now
	tr.maybePrune(1024)

	stale := filepath.Join(dir, "stale.json")
	if err := os.WriteFile(stale, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	// Small write within pruneIntervalMs must NOT prune yet
	tr.maybePrune(1024)
	if _, err := os.Stat(stale); err != nil {
		t.Fatalf("stale should still exist before byte threshold: %v", err)
	}

	// Exceeding TraceMaxTotalBytes/4 within pruneIntervalMs must trigger PruneTraces immediately
	tr.maybePrune(TraceMaxTotalBytes / 4)
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("expected stale file to be pruned when written bytes reached threshold, stat err=%v", err)
	}
}
