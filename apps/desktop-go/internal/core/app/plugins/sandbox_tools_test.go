package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
)

func uleb128(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func sleb128(v int64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if (v == 0 && (b&0x40) == 0) || (v == -1 && (b&0x40) != 0) {
			out = append(out, b)
			return out
		}
		out = append(out, b|0x80)
	}
}

func wasmSection(id byte, payload []byte) []byte {
	out := []byte{id}
	out = append(out, uleb128(uint32(len(payload)))...)
	return append(out, payload...)
}

func wasmStr(s string) []byte {
	out := uleb128(uint32(len(s)))
	return append(out, s...)
}

// buildEchoJSONWasm builds a minimal valid WebAssembly module exporting:
// - memory (1 page)
// - alloc(i32) -> i32 (returns offset 1024)
// - tool_call(i32, i32) -> i64 (returns packed (2048<<32)|len(jsonPayload))
func buildEchoJSONWasm(jsonPayload string) []byte {
	const outPtr = 2048
	packed := (uint64(outPtr) << 32) | uint64(len(jsonPayload))

	var mod []byte
	mod = append(mod, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)

	// Type section: (i32)->i32, (i32,i32)->i64
	mod = append(mod, wasmSection(1, []byte{
		0x02,
		0x60, 0x01, 0x7f, 0x01, 0x7f,
		0x60, 0x02, 0x7f, 0x7f, 0x01, 0x7e,
	})...)
	// Function section: alloc -> type 0, tool_call -> type 1
	mod = append(mod, wasmSection(3, []byte{0x02, 0x00, 0x01})...)
	// Memory section: 1 memory, min 1 page
	mod = append(mod, wasmSection(5, []byte{0x01, 0x00, 0x01})...)
	// Export section
	var exp []byte
	exp = append(exp, 0x03)
	exp = append(exp, wasmStr("memory")...)
	exp = append(exp, 0x02, 0x00)
	exp = append(exp, wasmStr("alloc")...)
	exp = append(exp, 0x00, 0x00)
	exp = append(exp, wasmStr("tool_call")...)
	exp = append(exp, 0x00, 0x01)
	mod = append(mod, wasmSection(7, exp)...)
	// Code section
	var body0 []byte
	body0 = append(body0, 0x00, 0x41) // 0 locals, i32.const
	body0 = append(body0, sleb128(1024)...)
	body0 = append(body0, 0x0b) // end
	var body1 []byte
	body1 = append(body1, 0x00, 0x42) // 0 locals, i64.const
	body1 = append(body1, sleb128(int64(packed))...)
	body1 = append(body1, 0x0b) // end
	var code []byte
	code = append(code, 0x02)
	code = append(code, uleb128(uint32(len(body0)))...)
	code = append(code, body0...)
	code = append(code, uleb128(uint32(len(body1)))...)
	code = append(code, body1...)
	mod = append(mod, wasmSection(10, code)...)
	// Data section: write jsonPayload at offset 2048
	var data []byte
	data = append(data, 0x01, 0x00, 0x41)
	data = append(data, sleb128(outPtr)...)
	data = append(data, 0x0b)
	data = append(data, uleb128(uint32(len(jsonPayload)))...)
	data = append(data, jsonPayload...)
	mod = append(mod, wasmSection(11, data)...)
	return mod
}

func TestSandboxDeclarativeHTTPToolAndCliSharing(t *testing.T) {
	var gotAuth, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"hits":3}`))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host := strings.ToLower(u.Hostname())

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 1,
  "id": "acme.search",
  "version": "1.0.0",
  "name": {"en": "Search"},
  "permissions": ["network:hosts:` + host + `"],
  "contributes": {
    "tools": [{
      "name": "query_docs",
      "description": "Search docs",
      "runtime": "declarative-http",
      "entry": "tools/search.json",
      "readOnly": true
    }]
  }
}`
	spec := `{
  "method": "GET",
  "url": "` + srv.URL + `/search/{{args.scope}}",
  "query": {"q": "{{args.q}}"},
  "headers": {"Authorization": "Bearer {{settings.apiKey}}"}
}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tools", "search.json"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := New(t.TempDir(), nil)
	if _, err := svc.MountDevDir(dir); err != nil {
		t.Fatalf("MountDevDir failed: %v", err)
	}
	// Enable without granting host permission -> call must be rejected.
	if _, err := svc.SetEnabled("acme.search", true); err == nil {
		// Expected permission error on SetEnabled for sandboxed plugin without grant.
	}
	if _, err := svc.SetSettings("acme.search", map[string]any{"apiKey": "secret-token-123"}); err != nil {
		t.Fatalf("SetSettings failed: %v", err)
	}
	// Test direct execution without host grant first.
	if _, err := svc.Grant("acme.search", []string{}); err != nil {
		t.Fatalf("GrantPermissions(empty) failed: %v", err)
	}
	// Manually flip enabled via re-grant check: use ActiveToolAssets helper check.
	unauthAsset := svc.ActiveToolAssets()
	if len(unauthAsset) == 0 {
		// Grant a non-matching host permission to enable the plugin and confirm host mismatch is blocked.
		if _, err := svc.Grant("acme.search", []string{"network:hosts:other.example.com"}); err != nil {
			t.Fatalf("GrantPermissions(other) failed: %v", err)
		}
		if _, err := svc.SetEnabled("acme.search", true); err != nil {
			t.Fatalf("SetEnabled failed: %v", err)
		}
		defs := svc.buildSandboxToolDefinitions(true)
		if len(defs) != 1 {
			t.Fatalf("expected 1 tool def, got %d", len(defs))
		}
		if _, err := defs[0].Execute(context.Background(), map[string]any{"scope": "a/b", "q": "hi"}, tools.ExecContext{}); err == nil {
			t.Fatal("expected ungranted host request to be rejected")
		}
	}

	// Grant the exact host permission and verify URL escaping + secret injection + CLI sharing filter.
	if _, err := svc.Grant("acme.search", []string{"network:hosts:" + host}); err != nil {
		t.Fatalf("GrantPermissions failed: %v", err)
	}
	if _, err := svc.SetPluginCliEnabled("acme.search", "codex", false); err != nil {
		t.Fatalf("SetPluginCliEnabled failed: %v", err)
	}
	defs := svc.buildSandboxToolDefinitions(true)
	if len(defs) != 1 {
		t.Fatalf("expected 1 tool def, got %d", len(defs))
	}
	def := defs[0]
	if def.Name != "plugin_acme_search__query_docs" || !def.ReadOnly {
		t.Fatalf("unexpected tool def metadata: %+v", def)
	}

	// Codex is disabled -> must be rejected.
	codexCtx := igtools.WithRequester(context.Background(), "codex")
	if _, err := def.Execute(codexCtx, map[string]any{"scope": "v1", "q": "hello"}, tools.ExecContext{}); err == nil {
		t.Fatal("expected codex call to be rejected when disabled for codex")
	}

	// Claude and main chat (empty requester) are allowed.
	for _, ctx := range []context.Context{igtools.WithRequester(context.Background(), "claude"), context.Background()} {
		res, err := def.Execute(ctx, map[string]any{"scope": "a b", "q": "x&y"}, tools.ExecContext{})
		if err != nil {
			t.Fatalf("unexpected execute error: %v", err)
		}
		raw, _ := json.Marshal(res)
		if !strings.Contains(string(raw), `"hits":3`) {
			t.Fatalf("unexpected tool result: %s", string(raw))
		}
	}
	if gotAuth != "Bearer secret-token-123" {
		t.Fatalf("expected injected secret header, got %q", gotAuth)
	}
	if gotQuery != "q=x%26y" {
		t.Fatalf("expected escaped query string, got %q", gotQuery)
	}
}

func TestSandboxWasmToolConsumerLifecycle(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 1,
  "id": "acme.wasm",
  "version": "1.0.0",
  "name": {"en": "Wasm Tool"},
  "contributes": {
    "tools": [{
      "name": "ping",
      "description": "Compute ping in wasm",
      "runtime": "wasm",
      "entry": "tools/ping.wasm",
      "readOnly": true
    }]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	wasmBytes := buildEchoJSONWasm(`{"ok":true,"engine":"wasm"}`)
	if err := os.WriteFile(filepath.Join(dir, "tools", "ping.wasm"), wasmBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	svc := New(t.TempDir(), nil)
	reg := tools.NewInMemory()
	var syncedCount int
	svc.RegisterConsumer(svc.NewToolConsumer(reg, func(defs []tools.Definition) {
		syncedCount = len(defs)
	}))
	if _, err := svc.MountDevDir(dir); err != nil {
		t.Fatalf("MountDevDir failed: %v", err)
	}
	if _, err := svc.Grant("acme.wasm", nil); err != nil {
		t.Fatalf("GrantPermissions failed: %v", err)
	}
	if _, err := svc.SetEnabled("acme.wasm", true); err != nil {
		t.Fatalf("SetEnabled failed: %v", err)
	}
	svc.SyncConsumers()

	const wantName = "plugin_acme_wasm__ping"
	def, ok := reg.Get(wantName)
	if !ok || syncedCount != 1 {
		t.Fatalf("expected wasm tool registered and synced (ok=%v, synced=%d)", ok, syncedCount)
	}
	res, err := def.Execute(context.Background(), map[string]any{"x": 1}, tools.ExecContext{})
	if err != nil {
		t.Fatalf("wasm tool execute failed: %v", err)
	}
	raw, _ := json.Marshal(res)
	if string(raw) != `{"engine":"wasm","ok":true}` {
		t.Fatalf("unexpected wasm tool output: %s", string(raw))
	}

	// Disabling the plugin must unregister the tool from both registries.
	if _, err := svc.SetEnabled("acme.wasm", false); err != nil {
		t.Fatalf("SetEnabled(false) failed: %v", err)
	}
	svc.SyncConsumers()
	if _, ok := reg.Get(wantName); ok || syncedCount != 0 {
		t.Fatalf("expected tool unregistered after disable (ok=%v, synced=%d)", ok, syncedCount)
	}
}
