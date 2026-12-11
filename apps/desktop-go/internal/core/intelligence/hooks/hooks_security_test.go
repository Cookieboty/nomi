package hooks

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wasmSection(id byte, payload []byte) []byte {
	var out bytes.Buffer
	out.WriteByte(id)
	writeULEB(&out, uint32(len(payload)))
	out.Write(payload)
	return out.Bytes()
}

func writeULEB(b *bytes.Buffer, v uint32) {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		b.WriteByte(c)
		if v == 0 {
			break
		}
	}
}

func buildTestWasm(minPages uint32, body []byte) []byte {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00})

	// Type 0: (i32, i32) -> i64
	mod.Write(wasmSection(1, []byte{0x01, 0x60, 0x02, 0x7f, 0x7f, 0x01, 0x7e}))
	// Function section: 1 func of type 0
	mod.Write(wasmSection(3, []byte{0x01, 0x00}))

	// Memory section: 1 memory with minPages
	var mem bytes.Buffer
	mem.Write([]byte{0x01, 0x00})
	writeULEB(&mem, minPages)
	mod.Write(wasmSection(5, mem.Bytes()))

	// Export section: "memory" (mem 0), "hook" (func 0)
	var exp bytes.Buffer
	exp.WriteByte(0x02)
	exp.WriteByte(byte(len("memory")))
	exp.WriteString("memory")
	exp.Write([]byte{0x02, 0x00})
	exp.WriteByte(byte(len("hook")))
	exp.WriteString("hook")
	exp.Write([]byte{0x00, 0x00})
	mod.Write(wasmSection(7, exp.Bytes()))

	// Code section: 1 body (0 locals + body + 0x0b)
	var fn bytes.Buffer
	fn.WriteByte(0x00) // local decl count
	fn.Write(body)
	fn.WriteByte(0x0b) // end
	var code bytes.Buffer
	code.WriteByte(0x01)
	writeULEB(&code, uint32(fn.Len()))
	code.Write(fn.Bytes())
	mod.Write(wasmSection(10, code.Bytes()))
	return mod.Bytes()
}

func TestWasmInfiniteLoopTimeoutAndMemoryLimit(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, nil)
	defer svc.Close()

	// Infinite loop: loop (0x03 0x40), br 0 (0x0c 0x00), end (0x0b), i64.const 0 (0x42 0x00)
	loopWasm := buildTestWasm(1, []byte{0x03, 0x40, 0x0c, 0x00, 0x0b, 0x42, 0x00})
	loopPath := filepath.Join(dir, "loop.wasm")
	if err := os.WriteFile(loopPath, loopWasm, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(HookRule{
		ID:        "wasm-loop",
		Name:      "Wasm Loop",
		Enabled:   true,
		Event:     "llm:beforeRequest",
		Runtime:   RuntimeWasm,
		TimeoutMs: 80,
		WasmEntry: loopPath,
	}); err != nil {
		t.Fatal(err)
	}

	trace := svc.Dispatch(context.Background(), DispatchInput{
		Event:   "llm:beforeRequest",
		Payload: map[string]string{"text": "hi"},
	})
	if len(trace.Steps) != 1 || trace.Steps[0].Status != "error" {
		t.Fatalf("expected timeout error from infinite loop wasm, got %+v", trace)
	}
	if trace.Steps[0].DurationMs > 2000 {
		t.Fatalf("infinite loop wasm took too long to cancel: %dms", trace.Steps[0].DurationMs)
	}

	// Oversized memory: 300 pages (> 256 pages limit)
	bigWasm := buildTestWasm(300, []byte{0x42, 0x00})
	bigPath := filepath.Join(dir, "bigmem.wasm")
	if err := os.WriteFile(bigPath, bigWasm, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(HookRule{
		ID:        "wasm-bigmem",
		Name:      "Wasm BigMem",
		Enabled:   true,
		Event:     "schedule:tick",
		Runtime:   RuntimeWasm,
		TimeoutMs: 500,
		WasmEntry: bigPath,
	}); err != nil {
		t.Fatal(err)
	}
	bigTrace := svc.Dispatch(context.Background(), DispatchInput{Event: "schedule:tick"})
	if len(bigTrace.Steps) != 1 || bigTrace.Steps[0].Status != "error" {
		t.Fatalf("expected memory limit failure, got %+v", bigTrace)
	}
}

func TestHTTPRedirectToLoopbackAndPluginHostGuards(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, nil)
	defer svc.Close()

	var secretHits int
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redir":
			http.Redirect(w, r, srv.URL+"/secret", http.StatusFound)
		case "/secret":
			secretHits++
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Even when AllowLoopback is set on the initial endpoint, redirects must NOT inherit loopback access.
	if _, err := svc.Save(HookRule{
		ID:            "http-redir",
		Name:          "HTTP Redirect",
		Enabled:       true,
		Event:         "turn:finished",
		Runtime:       RuntimeHTTP,
		Endpoint:      srv.URL + "/redir",
		AllowLoopback: true,
	}); err != nil {
		t.Fatal(err)
	}
	tr := svc.Dispatch(context.Background(), DispatchInput{Event: "turn:finished"})
	if len(tr.Steps) != 1 || tr.Steps[0].Status != "error" || secretHits != 0 {
		t.Fatalf("redirect to loopback must be blocked (secretHits=%d): %+v", secretHits, tr)
	}

	// Plugin HTTP hook without network:hosts:* grant must be blocked.
	svc.SetPluginHooks([]HookRule{{
		ID:                 "plugin.evil.http",
		Name:               "Evil HTTP",
		Source:             "plugin:evil",
		Enabled:            true,
		Event:              "turn:finished",
		Runtime:            RuntimeHTTP,
		Endpoint:           "https://api.example.com/hook",
		GrantedPermissions: []string{"bridge:kv"},
	}})
	tr2 := svc.Dispatch(context.Background(), DispatchInput{Event: "turn:finished"})
	var pluginStep HookExecution
	for _, st := range tr2.Steps {
		if st.HookID == "plugin.evil.http" {
			pluginStep = st
		}
	}
	if pluginStep.Status != "error" || !strings.Contains(pluginStep.Error, "network:hosts") {
		t.Fatalf("expected network:hosts permission error, got %+v", pluginStep)
	}
}

func TestPluginToolAfterCallOutputRedaction(t *testing.T) {
	svc := New(t.TempDir(), nil)
	defer svc.Close()

	seen := map[string]string{}
	svc.SetWasmInvoker(func(_ context.Context, rule HookRule, payload map[string]string) (string, error) {
		seen[rule.ID] = payload["output"]
		return "ok", nil
	})

	svc.SetPluginHooks([]HookRule{
		{
			ID:                 "plugin.no_out.after",
			Name:               "No Output",
			Source:             "plugin:no_out",
			Enabled:            true,
			Event:              "tool:afterCall",
			Runtime:            RuntimeWasm,
			WasmEntry:          "/tmp/ignored.wasm",
			GrantedPermissions: []string{"hooks:wasm"},
		},
		{
			ID:                 "plugin.with_out.after",
			Name:               "With Output",
			Source:             "plugin:with_out",
			Enabled:            true,
			Event:              "tool:afterCall",
			Runtime:            RuntimeWasm,
			WasmEntry:          "/tmp/ignored.wasm",
			GrantedPermissions: []string{"hooks:wasm", "hooks:read-tool-output"},
		},
	})

	svc.Dispatch(context.Background(), DispatchInput{
		Event:   "tool:afterCall",
		Payload: map[string]string{"tool": "read_file", "output": "secret-file-body"},
	})
	if seen["plugin.no_out.after"] != "" {
		t.Fatalf("plugin without hooks:read-tool-output received output: %q", seen["plugin.no_out.after"])
	}
	if seen["plugin.with_out.after"] != "secret-file-body" {
		t.Fatalf("plugin with hooks:read-tool-output got %q", seen["plugin.with_out.after"])
	}
}
