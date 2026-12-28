package codexrt

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_FAKE_CODEX") == "1" {
		runFakeCodexImageServer()
		return
	}
	os.Exit(m.Run())
}

func runFakeCodexImageServer() {
	if logPath := os.Getenv("FAKE_CODEX_SPAWN_LOG"); logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.WriteString(strings.Join(os.Args[1:], " ") + "\n")
			_ = f.Close()
		}
	}
	if failMsg := os.Getenv("FAKE_CODEX_STARTUP_FAIL_STDERR"); failMsg != "" {
		fmt.Fprintln(os.Stderr, failMsg)
		os.Exit(1)
	}
	if rawReject := os.Getenv("FAKE_CODEX_REJECT_CONFIG_KEYS"); rawReject != "" {
		rejectSet := map[string]bool{}
		for _, k := range strings.Split(rawReject, ",") {
			if k = strings.TrimSpace(k); k != "" {
				rejectSet[k] = true
			}
		}
		for i := 1; i+1 < len(os.Args); i++ {
			if os.Args[i] == "-c" {
				key, _, ok := strings.Cut(os.Args[i+1], "=")
				if ok && rejectSet[key] {
					fmt.Fprintf(os.Stderr, "Error: unknown configuration field `%s` for -c/--config. Use a dedicated flag or set the key in config.toml.\n", key)
					os.Exit(1)
				}
			}
		}
	}
	capPath := os.Getenv("CAPTURE_INPUT_PATH")
	send := func(v any) {
		b, _ := json.Marshal(v)
		os.Stdout.Write(append(b, '\n'))
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		method, _ := msg["method"].(string)
		mid, hasID := msg["id"]
		switch method {
		case "initialize":
			send(map[string]any{"jsonrpc": "2.0", "id": mid, "result": map[string]any{"userAgent": "fake-codex/0"}})
		case "thread/start":
			send(map[string]any{"jsonrpc": "2.0", "id": mid, "result": map[string]any{"thread": map[string]any{"id": "th-img-1"}}})
		case "turn/start":
			params, _ := msg["params"].(map[string]any)
			inp, _ := params["input"].([]any)
			recorded := make([]map[string]any, 0, len(inp))
			for _, rawBlk := range inp {
				blk, _ := rawBlk.(map[string]any)
				item := map[string]any{}
				for k, v := range blk {
					item[k] = v
				}
				if item["type"] == "localImage" {
					p, _ := item["path"].(string)
					if data, err := os.ReadFile(p); err == nil {
						item["existsDuringTurn"] = true
						item["size"] = len(data)
					} else {
						item["existsDuringTurn"] = false
					}
				}
				recorded = append(recorded, item)
			}
			if capPath != "" {
				b, _ := json.Marshal(recorded)
				_ = os.WriteFile(capPath, b, 0600)
			}
			tid := "turn-1"
			send(map[string]any{"jsonrpc": "2.0", "id": mid, "result": map[string]any{"turn": map[string]any{"id": tid}}})
			send(map[string]any{"jsonrpc": "2.0", "method": "turn/started", "params": map[string]any{"threadId": "th-img-1", "turn": map[string]any{"id": tid}}})
			if os.Getenv("FAKE_CODEX_RETRY_FAILURE") == "1" {
				fmt.Fprintln(os.Stderr, "Codex is ignoring 1 unrecognized configuration setting: disable_response_storage")
				fmt.Println(`{"method":"error","params":{"threadId":"th-img-1","turnId":"turn-1","willRetry":true,"error":{"message":"Reconnecting... 1/5"}}}`)
				fmt.Println(`{"method":"item/agentMessage/delta","params":{"threadId":"th-img-1","turnId":"turn-1","itemId":"msg","delta":"partial"}}`)
				fmt.Println(`{"method":"turn/completed","params":{"threadId":"th-img-1","turn":{"id":"turn-1","status":"failed","error":{"message":"503 gateway binding unavailable"}}}}`)
				continue
			}
			if imgListPath := os.Getenv("FAKE_CODEX_MCP_IMAGES_FILE"); imgListPath != "" {
				if raw, err := os.ReadFile(imgListPath); err == nil {
					var imgs []string
					if json.Unmarshal(raw, &imgs) == nil {
						for i, b64 := range imgs {
							send(map[string]any{
								"jsonrpc": "2.0",
								"method":  "item/completed",
								"params": map[string]any{
									"threadId": "th-img-1",
									"turnId":   tid,
									"item": map[string]any{
										"type":   "mcpToolCall",
										"id":     fmt.Sprintf("mcp-img-%d", i+1),
										"server": "browser",
										"tool":   "screenshot",
										"status": "completed",
										"result": map[string]any{
											"content": []any{
												map[string]any{
													"type":     "image",
													"mimeType": "image/png",
													"data":     b64,
												},
											},
										},
									},
								},
							})
						}
					}
				}
			}
			send(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "th-img-1", "turn": map[string]any{"id": tid, "status": "completed"}}})
		default:
			if hasID && mid != nil {
				send(map[string]any{"jsonrpc": "2.0", "id": mid, "result": map[string]any{}})
			}
		}
	}
}

// fakeServer is a local JSON-RPC app-server fixture. It NEVER reads credentials
// and never touches the network; resumeMode selects the official surface.
const fakeServer = `import json, sys, os
mode = os.environ.get("FAKE_CODEX_MODE", "ok")
counter = [0]
def send(o):
    sys.stdout.write(json.dumps(o) + "\n"); sys.stdout.flush()
for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    m = json.loads(line)
    method, mid = m.get("method"), m.get("id")
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": mid, "result": {"userAgent": "fake-codex/0"}})
    elif method == "thread/resume":
        if mode == "ok":
            send({"jsonrpc": "2.0", "id": mid, "result": {"thread": {"id": m["params"]["threadId"]}}})
        elif mode == "missing":
            send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32600, "message": "thread not found"}})
        elif mode == "other":
            send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32600, "message": "thread not found: no rollout"}})
        elif mode == "empty":
            send({"jsonrpc": "2.0", "id": mid, "result": {}})
        elif mode == "wrong":
            send({"jsonrpc": "2.0", "id": mid, "result": {"thread": {"id": "different-thread"}}})
        elif mode == "hang":
            pass
    elif method in ("thread/start", "thread/resume"):
        counter[0] += 1
        send({"jsonrpc": "2.0", "id": mid, "result": {"thread": {"id": "new-thread-%d" % counter[0]}}})
    elif method == "thread/start":
        pass
    elif mid is not None:
        send({"jsonrpc": "2.0", "id": mid, "result": {}})
`

func newFakeRuntime(t *testing.T, mode string) (*Runtime, func()) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX #!/bin/sh launcher for fake app-server")
	}
	py, err := findPython()
	if err != nil {
		t.Skip("python3 unavailable for fake app-server")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "fake_appserver.py")
	if err := os.WriteFile(script, []byte(fakeServer), 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "codex")
	launcher := "#!/bin/sh\nexport FAKE_CODEX_MODE=" + mode + "\nexec " + py + " " + script + " \"$@\"\n"
	if err := os.WriteFile(exe, []byte(launcher), 0700); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(dir, "project")
	config := filepath.Join(dir, "codex-home")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	f := New(func(string) (Config, error) {
		return Config{Executable: exe, Cwd: project, ConfigDir: config}, nil
	})
	target, err := f.Target("conv")
	if err != nil {
		t.Fatal(err)
	}
	r := target.Runtime.(*Runtime)
	return r, func() { f.Release("conv") }
}

func findPython() (string, error) {
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}

func TestRecoverClassification(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token := cr.AttemptToken{ConversationID: "conv", AttemptID: "a", Generation: 1}
	cases := []struct {
		mode string
		want cr.RecoveryKind
		sid  string
	}{
		{"ok", cr.RecoveryResumed, "old-thread"},
		{"missing", cr.RecoveryFallback, "new-thread-1"},
		{"other", cr.RecoveryUnknown, ""},
		{"empty", cr.RecoveryUnknown, ""},
		{"wrong", cr.RecoveryUnknown, ""},
		{"hang", cr.RecoveryUnknown, ""},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			r, release := newFakeRuntime(t, c.mode)
			defer release()
			cctx := ctx
			if c.mode == "hang" {
				var cancel2 context.CancelFunc
				cctx, cancel2 = context.WithTimeout(ctx, 1500*time.Millisecond)
				defer cancel2()
			}
			got := r.Recover(cctx, cr.RecoveryRequest{Token: token, Previous: cr.Binding{ID: "b1", NativeSessionID: "old-thread"}})
			if got.Kind != c.want {
				t.Fatalf("%s: kind %s (%s), want %s", c.mode, got.Kind, got.Detail, c.want)
			}
			r.mu.Lock()
			w := r.worker
			r.mu.Unlock()
			var stderr string
			var active *turn
			if w != nil {
				w.mu.Lock()
				stderr = w.stderr
				active = w.active
				w.mu.Unlock()
			}
			t.Logf("%s: %+v stderr=%q", c.mode, got, stderr)
			if c.sid != "" && got.NativeSessionID != c.sid {
				t.Fatalf("%s: sid %q, want %q", c.mode, got.NativeSessionID, c.sid)
			}
			if c.want == cr.RecoveryUnknown && got.NativeSessionID != "" {
				t.Fatalf("%s: unknown recovery produced a native id", c.mode)
			}
			// Recovery must never send the user turn itself.
			if active != nil {
				t.Fatalf("%s: recovery sent a turn", c.mode)
			}
		})
	}
}

func TestRecoverNewWithoutPrevious(t *testing.T) {
	r, release := newFakeRuntime(t, "ok")
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got := r.Recover(ctx, cr.RecoveryRequest{Token: cr.AttemptToken{ConversationID: "conv", AttemptID: "a"}})
	if got.Kind != cr.RecoveryNew || got.NativeSessionID != "new-thread-1" {
		t.Fatalf("new recovery = %+v", got)
	}
}

func TestCodexRuntimeNativeTitlesAndWarmReuse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX #!/bin/sh launcher for fake app-server")
	}
	py, err := findPython()
	if err != nil {
		t.Skip("python3 unavailable for fake app-server")
	}
	const titleServer = `import json, sys, time
turn_count = [0]
def send(o):
    sys.stdout.write(json.dumps(o) + "\n"); sys.stdout.flush()
for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    m = json.loads(line)
    method, mid = m.get("method"), m.get("id")
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": mid, "result": {"userAgent": "fake-codex/0"}})
    elif method == "thread/start":
        send({"jsonrpc": "2.0", "id": mid, "result": {"thread": {"id": "th-1", "name": "Handshake Codex Title"}}})
    elif method == "thread/resume":
        send({"jsonrpc": "2.0", "id": mid, "result": {"thread": {"id": m["params"]["threadId"], "name": "Resumed Codex Title"}}})
    elif method == "turn/start":
        turn_count[0] += 1
        tid = "t-%d" % turn_count[0]
        send({"jsonrpc": "2.0", "id": mid, "result": {"turn": {"id": tid}}})
        send({"jsonrpc": "2.0", "method": "turn/started", "params": {"threadId": "th-1", "turn": {"id": tid}}})
        if turn_count[0] == 1:
            send({"jsonrpc": "2.0", "method": "thread/name/updated", "params": {"threadId": "th-1", "threadName": "In-Turn Codex Title"}})
        send({"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": {"threadId": "th-1", "itemId": "m-%d" % turn_count[0], "delta": "reply-%d" % turn_count[0]}})
        send({"jsonrpc": "2.0", "method": "turn/completed", "params": {"threadId": "th-1", "turn": {"id": tid, "status": "completed"}}})
        if turn_count[0] == 1:
            time.sleep(0.05)
            send({"jsonrpc": "2.0", "method": "thread/name/updated", "params": {"threadId": "th-1", "threadName": "Post-Turn Codex Title"}})
`
	dir := t.TempDir()
	script := filepath.Join(dir, "title_appserver.py")
	if err := os.WriteFile(script, []byte(titleServer), 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "codex")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexec "+py+" "+script+" \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "proj")
	cfgDir := filepath.Join(dir, "cfg")
	_ = os.MkdirAll(proj, 0o700)
	_ = os.MkdirAll(cfgDir, 0o700)
	f := New(func(string) (Config, error) {
		return Config{Executable: exe, Cwd: proj, ConfigDir: cfgDir}, nil
	})
	defer f.Release("conv-title")

	target, err := f.Target("conv-title")
	if err != nil {
		t.Fatal(err)
	}
	r := target.Runtime.(*Runtime)
	var mu sync.Mutex
	var gotTitles []string
	r.SetTitleHandler(func(title string) {
		mu.Lock()
		gotTitles = append(gotTitles, title)
		mu.Unlock()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tok1 := cr.AttemptToken{ConversationID: "conv-title", AttemptID: "a1", Generation: 1}
	rec1 := r.Recover(ctx, cr.RecoveryRequest{Token: tok1})
	if rec1.Kind != cr.RecoveryNew || rec1.NativeSessionID != "th-1" {
		t.Fatalf("recover1 = %+v", rec1)
	}
	if sid, cdir := r.NativeSessionMeta(); sid != "th-1" || cdir == "" {
		t.Fatalf("NativeSessionMeta = (%q, %q)", sid, cdir)
	}

	done1 := make(chan cr.Event, 1)
	r.Start(ctx, cr.RuntimeRequest{
		Token:           tok1,
		NativeSessionID: "th-1",
		Plan:            cr.Plan{ID: "p1", Payload: "hi"},
	}, func(e cr.Event) error {
		if e.Kind == cr.EventCompleted || e.Kind == cr.EventFailed {
			done1 <- e
		}
		return nil
	})
	ev1 := <-done1
	if ev1.Kind != cr.EventCompleted {
		t.Fatalf("turn1 = %+v", ev1)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		joined := strings.Join(gotTitles, "|")
		mu.Unlock()
		if strings.Contains(joined, "Handshake Codex Title") &&
			strings.Contains(joined, "In-Turn Codex Title") &&
			strings.Contains(joined, "Post-Turn Codex Title") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	joined := strings.Join(gotTitles, "|")
	mu.Unlock()
	if !strings.Contains(joined, "Handshake Codex Title") ||
		!strings.Contains(joined, "In-Turn Codex Title") ||
		!strings.Contains(joined, "Post-Turn Codex Title") {
		t.Fatalf("expected handshake, in-turn, and post-turn Codex titles, got %v", gotTitles)
	}

	// Warm worker reuse must remain intact after post-turn thread/name/updated.
	tok2 := cr.AttemptToken{ConversationID: "conv-title", AttemptID: "a2", Generation: 2}
	rec2 := r.Recover(ctx, cr.RecoveryRequest{Token: tok2, Previous: cr.Binding{ID: "b1", NativeSessionID: "th-1"}})
	if rec2.Kind != cr.RecoveryResumed || rec2.NativeSessionID != "th-1" {
		t.Fatalf("warm recover after post-turn rename = %+v", rec2)
	}
	done2 := make(chan cr.Event, 1)
	r.Start(ctx, cr.RuntimeRequest{
		Token:           tok2,
		NativeSessionID: "th-1",
		Plan:            cr.Plan{ID: "p2", Payload: "second"},
	}, func(e cr.Event) error {
		if e.Kind == cr.EventCompleted || e.Kind == cr.EventFailed {
			done2 <- e
		}
		return nil
	})
	if ev2 := <-done2; ev2.Kind != cr.EventCompleted {
		t.Fatalf("turn2 after warm reuse = %+v", ev2)
	}
}

func FuzzMissingThread(f *testing.F) {
	f.Add("thread not found")
	f.Add("thread not foundx")
	f.Fuzz(func(t *testing.T, s string) {
		got := officialMissingThread(fmt.Errorf("%s", s))
		if got != (strings.TrimSpace(s) == OfficialMissingThread) {
			t.Fatalf("%q classified as %v", s, got)
		}
	})
}

func TestCodexRetryAndStructuredTurnFailure(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GO_WANT_FAKE_CODEX", "1")
	t.Setenv("FAKE_CODEX_RETRY_FAILURE", "1")
	dir := t.TempDir()
	f := New(func(string) (Config, error) {
		return Config{Executable: exe, Cwd: dir, ConfigDir: dir}, nil
	})
	defer f.Release("retry")
	target, err := f.Target("retry")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tok := cr.AttemptToken{ConversationID: "retry", AttemptID: "a1", Generation: 1}
	rec := target.Runtime.Recover(ctx, cr.RecoveryRequest{Token: tok})
	if rec.Kind != cr.RecoveryNew {
		t.Fatalf("recover = %+v", rec)
	}
	events := make(chan cr.Event, 10)
	sub := target.Runtime.Start(ctx, cr.RuntimeRequest{
		Token: tok, NativeSessionID: rec.NativeSessionID, Plan: cr.Plan{ID: "p", Payload: "test"},
	}, func(e cr.Event) error { events <- e; return nil })
	if sub.Kind != cr.SubmitAccepted {
		t.Fatalf("start = %+v", sub)
	}
	var statuses []string
	for {
		select {
		case e := <-events:
			if e.Status != nil {
				statuses = append(statuses, e.Status.Kind+":"+e.Status.Text)
			}
			if e.Kind == cr.EventFailed || e.Kind == cr.EventCompleted {
				if e.Kind != cr.EventFailed || e.Detail != "503 gateway binding unavailable" || strings.Join(statuses, ",") != "retry:1/5,clear:" {
					t.Fatalf("terminal=%s detail=%q statuses=%v", e.Kind, e.Detail, statuses)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("missing terminal event")
		}
	}
}

func TestCapabilitiesAndStartImages(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	captureFile := filepath.Join(dir, "turn_input.json")
	t.Setenv("GO_WANT_FAKE_CODEX", "1")
	t.Setenv("CAPTURE_INPUT_PATH", captureFile)
	proj := filepath.Join(dir, "proj")
	cfgDir := filepath.Join(dir, "cfg")
	if err := os.MkdirAll(proj, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		t.Fatal(err)
	}

	f := New(func(string) (Config, error) {
		return Config{Executable: exe, Cwd: proj, ConfigDir: cfgDir}, nil
	})
	defer f.Release("conv-img")

	target, err := f.Target("conv-img")
	if err != nil {
		t.Fatal(err)
	}
	r := target.Runtime.(*Runtime)
	caps := r.Capabilities()
	if !caps.Attachments || caps.Bridges == nil || caps.Bridges.Attachments.Status != "bridged" {
		t.Fatalf("codexrt capabilities must advertise bridged Attachments, got %+v", caps)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tok := cr.AttemptToken{ConversationID: "conv-img", AttemptID: "a1", Generation: 1}
	rec := r.Recover(ctx, cr.RecoveryRequest{Token: tok})
	if rec.Kind != cr.RecoveryNew || rec.NativeSessionID != "th-img-1" {
		t.Fatalf("recover = %+v", rec)
	}

	// 非法图片输入必须在修改状态前拒绝。
	bad := r.Start(ctx, cr.RuntimeRequest{
		Token:           tok,
		NativeSessionID: "th-img-1",
		Plan:            cr.Plan{ID: "p-bad", Payload: "bad"},
		Images:          []string{"not-a-data-url"},
	}, func(cr.Event) error { return nil })
	if bad.Kind != cr.SubmitNotSent {
		t.Fatalf("expected SubmitNotSent for invalid image, got %+v", bad)
	}

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	done := make(chan cr.Event, 1)
	sub := r.Start(ctx, cr.RuntimeRequest{
		Token:           tok,
		NativeSessionID: "th-img-1",
		Plan:            cr.Plan{ID: "p-ok", Payload: "see this image"},
		Images:          []string{dataURL},
	}, func(e cr.Event) error {
		if e.Kind == cr.EventCompleted || e.Kind == cr.EventFailed {
			done <- e
		}
		return nil
	})
	if sub.Kind != cr.SubmitAccepted {
		t.Fatalf("start = %+v", sub)
	}
	ev := <-done
	if ev.Kind != cr.EventCompleted {
		t.Fatalf("turn = %+v", ev)
	}

	rawCap, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatal(err)
	}
	var blocks []struct {
		Type             string `json:"type"`
		Text             string `json:"text"`
		Path             string `json:"path"`
		ExistsDuringTurn bool   `json:"existsDuringTurn"`
		Size             int    `json:"size"`
	}
	if err := json.Unmarshal(rawCap, &blocks); err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 2 || blocks[0].Type != "text" || blocks[1].Type != "localImage" {
		t.Fatalf("unexpected turn/start input blocks: %s", rawCap)
	}
	if !blocks[1].ExistsDuringTurn || blocks[1].Size != len(pngBytes) {
		t.Fatalf("staged localImage not readable during turn: %+v", blocks[1])
	}
	// 轮次结束后暂存目录必须清理干净。
	stageDir := filepath.Dir(blocks[1].Path)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(stageDir); os.IsNotExist(err) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(stageDir); !os.IsNotExist(err) {
		t.Fatalf("staged image dir %s was not cleaned up", stageDir)
	}
}

func makeIncompressiblePNG(t *testing.T, width, height int, seed uint32) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, width, height))
	s := seed
	for i := 0; i < len(im.Pix); i += 4 {
		s = s*1664525 + 1013904223
		im.Pix[i] = byte(s >> 24)
		s = s*1664525 + 1013904223
		im.Pix[i+1] = byte(s >> 24)
		s = s*1664525 + 1013904223
		im.Pix[i+2] = byte(s >> 24)
		im.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCodexRuntimeNormalizesLargeMcpToolImages(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	proj := filepath.Join(dir, "proj")
	cfgDir := filepath.Join(dir, "cfg")
	chatRoot := filepath.Join(dir, "chat")
	for _, p := range []string{proj, cfgDir, chatRoot} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	rawImages := make([][]byte, 3)
	b64Images := make([]string, 3)
	totalB64 := 0
	for i := range rawImages {
		rawImages[i] = makeIncompressiblePNG(t, 420, 420, uint32(i+1)*97)
		b64Images[i] = base64.StdEncoding.EncodeToString(rawImages[i])
		totalB64 += len(b64Images[i])
	}
	if totalB64 <= 2<<20 {
		t.Fatalf("fixture base64 total %d must exceed 2 MiB limit", totalB64)
	}
	imgListPath := filepath.Join(dir, "mcp_images.json")
	payload, err := json.Marshal(b64Images)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgListPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GO_WANT_FAKE_CODEX", "1")
	t.Setenv("FAKE_CODEX_MCP_IMAGES_FILE", imgListPath)

	store := &cli.MessageImageStore{ChatRoot: chatRoot}
	f := New(func(string) (Config, error) {
		return Config{Executable: exe, Cwd: proj, ConfigDir: cfgDir, ImageStore: store}, nil
	})
	defer f.Release("conv-mcp-img")

	target, err := f.Target("conv-mcp-img")
	if err != nil {
		t.Fatal(err)
	}
	r := target.Runtime.(*Runtime)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tok := cr.AttemptToken{ConversationID: "conv-mcp-img", AttemptID: "a1", Generation: 1}
	rec := r.Recover(ctx, cr.RecoveryRequest{Token: tok})
	if rec.Kind != cr.RecoveryNew {
		t.Fatalf("recover = %+v", rec)
	}

	var streamText strings.Builder
	var finalText string
	done := make(chan cr.Event, 1)
	sub := r.Start(ctx, cr.RuntimeRequest{
		Token:           tok,
		NativeSessionID: rec.NativeSessionID,
		Plan:            cr.Plan{ID: "p-mcp-img", Payload: "take screenshots"},
	}, func(e cr.Event) error {
		switch e.Kind {
		case cr.EventStream:
			streamText.WriteString(e.Text)
		case cr.EventText:
			finalText = e.Text
		case cr.EventCompleted, cr.EventFailed:
			done <- e
		}
		return nil
	})
	if sub.Kind != cr.SubmitAccepted {
		t.Fatalf("start = %+v", sub)
	}
	ev := <-done
	if ev.Kind != cr.EventCompleted {
		t.Fatalf("expected EventCompleted, got %+v", ev)
	}
	if strings.Contains(finalText, "data:image/") || strings.Contains(streamText.String(), "data:image/") {
		t.Fatalf("raw data:image/ leaked into output (finalLen=%d streamLen=%d)", len(finalText), streamText.Len())
	}

	reAsset := regexp.MustCompile(`chat-asset://images/(codex-cli-[a-f0-9]+\.png)`)
	matches := reAsset.FindAllStringSubmatch(finalText, -1)
	if len(matches) != len(rawImages) {
		t.Fatalf("expected %d image asset refs, got %d in %q", len(rawImages), len(matches), finalText)
	}
	streamMatches := reAsset.FindAllStringSubmatch(streamText.String(), -1)
	if len(streamMatches) != len(rawImages) {
		t.Fatalf("expected %d streamed image asset refs, got %d in %q", len(rawImages), len(streamMatches), streamText.String())
	}
	seen := map[string]bool{}
	for i, m := range matches {
		name := m[1]
		if seen[name] {
			t.Fatalf("duplicate image asset %s", name)
		}
		seen[name] = true
		diskBytes, err := os.ReadFile(filepath.Join(chatRoot, "images", name))
		if err != nil {
			t.Fatalf("missing persisted image %s: %v", name, err)
		}
		if !bytes.Equal(diskBytes, rawImages[i]) {
			t.Fatalf("persisted image %s bytes differ from original %d", name, i)
		}
	}
}

func readSpawnLogLines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read spawn log: %v", err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestCodexStartupAutoFallbackAndCache(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows compatibility overrides are only appended on Windows")
	}
	t.Cleanup(clearCompatRejectionCache)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("rejects_sandbox_private_desktop_and_caches", func(t *testing.T) {
		clearCompatRejectionCache()
		dir := t.TempDir()
		spawnLog := filepath.Join(dir, "spawns.log")
		t.Setenv("GO_WANT_FAKE_CODEX", "1")
		t.Setenv("FAKE_CODEX_REJECT_CONFIG_KEYS", "windows.sandbox_private_desktop")
		t.Setenv("FAKE_CODEX_SPAWN_LOG", spawnLog)

		f1 := New(func(string) (Config, error) {
			return Config{Executable: exe, Cwd: dir, ConfigDir: dir}, nil
		})
		defer f1.Release("fb-1")
		target1, err := f1.Target("fb-1")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rec1 := target1.Runtime.Recover(ctx, cr.RecoveryRequest{
			Token: cr.AttemptToken{ConversationID: "fb-1", AttemptID: "a1", Generation: 1},
		})
		if rec1.Kind != cr.RecoveryNew || rec1.NativeSessionID != "th-img-1" {
			t.Fatalf("rec1 = %+v", rec1)
		}
		lines := readSpawnLogLines(t, spawnLog)
		if len(lines) != 2 {
			t.Fatalf("expected 2 spawns (initial + fallback), got %d: %v", len(lines), lines)
		}
		if !strings.Contains(lines[0], "windows.sandbox_private_desktop=false") || !strings.Contains(lines[0], "features.unified_exec=false") {
			t.Fatalf("spawn 1 missing expected compat flags: %q", lines[0])
		}
		if strings.Contains(lines[1], "windows.sandbox_private_desktop=false") || !strings.Contains(lines[1], "features.unified_exec=false") {
			t.Fatalf("spawn 2 unexpected compat flags: %q", lines[1])
		}

		// Second runtime sharing the same executable must hit the cache on attempt 1.
		f2 := New(func(string) (Config, error) {
			return Config{Executable: exe, Cwd: dir, ConfigDir: dir}, nil
		})
		defer f2.Release("fb-2")
		target2, err := f2.Target("fb-2")
		if err != nil {
			t.Fatal(err)
		}
		rec2 := target2.Runtime.Recover(ctx, cr.RecoveryRequest{
			Token: cr.AttemptToken{ConversationID: "fb-2", AttemptID: "a1", Generation: 1},
		})
		if rec2.Kind != cr.RecoveryNew || rec2.NativeSessionID != "th-img-1" {
			t.Fatalf("rec2 = %+v", rec2)
		}
		lines = readSpawnLogLines(t, spawnLog)
		if len(lines) != 3 {
			t.Fatalf("expected 3 total spawns (cache hit for 2nd runtime), got %d: %v", len(lines), lines)
		}
		if strings.Contains(lines[2], "windows.sandbox_private_desktop=false") || !strings.Contains(lines[2], "features.unified_exec=false") {
			t.Fatalf("spawn 3 unexpected compat flags: %q", lines[2])
		}
	})

	t.Run("rejects_both_optional_windows_compat_keys", func(t *testing.T) {
		clearCompatRejectionCache()
		dir := t.TempDir()
		spawnLog := filepath.Join(dir, "spawns.log")
		t.Setenv("GO_WANT_FAKE_CODEX", "1")
		t.Setenv("FAKE_CODEX_REJECT_CONFIG_KEYS", "windows.sandbox_private_desktop,features.unified_exec")
		t.Setenv("FAKE_CODEX_SPAWN_LOG", spawnLog)

		f := New(func(string) (Config, error) {
			return Config{Executable: exe, Cwd: dir, ConfigDir: dir}, nil
		})
		defer f.Release("fb-both")
		target, err := f.Target("fb-both")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rec := target.Runtime.Recover(ctx, cr.RecoveryRequest{
			Token: cr.AttemptToken{ConversationID: "fb-both", AttemptID: "a1", Generation: 1},
		})
		if rec.Kind != cr.RecoveryNew || rec.NativeSessionID != "th-img-1" {
			t.Fatalf("rec = %+v", rec)
		}
		lines := readSpawnLogLines(t, spawnLog)
		last := lines[len(lines)-1]
		if strings.Contains(last, "windows.sandbox_private_desktop=false") || strings.Contains(last, "features.unified_exec=false") {
			t.Fatalf("final spawn still had rejected compat flags: %q", last)
		}
		if !strings.Contains(last, `sandbox_mode="workspace-write"`) {
			t.Fatalf("final spawn missing required sandbox_mode flag: %q", last)
		}
	})
}

func TestCodexStartupFailureIncludesStderrDetail(t *testing.T) {
	t.Cleanup(clearCompatRejectionCache)
	clearCompatRejectionCache()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	spawnLog := filepath.Join(dir, "spawns.log")
	t.Setenv("GO_WANT_FAKE_CODEX", "1")
	t.Setenv("FAKE_CODEX_STARTUP_FAIL_STDERR", "Error: unknown configuration field `sandbox_mode` for -c/--config.")
	t.Setenv("FAKE_CODEX_SPAWN_LOG", spawnLog)

	f := New(func(string) (Config, error) {
		return Config{Executable: exe, Cwd: dir, ConfigDir: dir}, nil
	})
	defer f.Release("fail-detail")
	target, err := f.Target("fail-detail")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rec := target.Runtime.Recover(ctx, cr.RecoveryRequest{
		Token: cr.AttemptToken{ConversationID: "fail-detail", AttemptID: "a1", Generation: 1},
	})
	if rec.Kind != cr.RecoveryError {
		t.Fatalf("expected RecoveryError, got %+v", rec)
	}
	if !strings.HasPrefix(rec.Detail, "official CLI startup/initialization failed before user input:") {
		t.Fatalf("unexpected Detail prefix: %q", rec.Detail)
	}
	if !strings.Contains(rec.Detail, "unknown configuration field") || !strings.Contains(rec.Detail, "sandbox_mode") {
		t.Fatalf("Detail missing stderr diagnostics: %q", rec.Detail)
	}
	lines := readSpawnLogLines(t, spawnLog)
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 spawn for non-optional key failure, got %d: %v", len(lines), lines)
	}
}
