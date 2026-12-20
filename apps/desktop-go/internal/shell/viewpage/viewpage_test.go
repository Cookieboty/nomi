package viewpage

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

const page = `<!doctype html>
<html><head>
<meta charset="UTF-8" />
<meta http-equiv="Content-Security-Policy" content="default-src 'self'; connect-src 'self' blob: data: character-pack:; media-src 'self'" />
<script type="module" crossorigin src="./assets/main.js"></script>
</head><body></body></html>`

func TestPatchWidensCSPAndAddsRuntime(t *testing.T) {
	got := string(Patch([]byte(page), false))
	if !strings.Contains(got, "connect-src 'self' blob: data: character-pack: ws://127.0.0.1:*; media-src") {
		t.Fatalf("connect-src not widened:\n%s", got)
	}
	if !strings.Contains(got, RuntimeTag+"\n</head>") {
		t.Fatalf("runtime not inserted:\n%s", got)
	}
	if strings.Contains(got, LogPrefix) {
		t.Fatal("console forwarding must be dev-only")
	}
	// 只改写一次
	if again := string(Patch([]byte(got), false)); again != got {
		t.Fatal("patch is not idempotent")
	}
}

func TestPatchDevAddsConsoleForwarding(t *testing.T) {
	got := string(Patch([]byte("<html><head></head></html>"), true))
	if !strings.Contains(got, LogPrefix) || !strings.Contains(got, RuntimeTag) {
		t.Fatalf("dev patch incomplete:\n%s", got)
	}
}

func TestPatchCSPAtEndOfContent(t *testing.T) {
	in := `<head><meta http-equiv="Content-Security-Policy" content="default-src 'self'; connect-src 'self'"/></head>`
	got := string(Patch([]byte(in), false))
	if !strings.Contains(got, `connect-src 'self' ws://127.0.0.1:*"`) {
		t.Fatalf("got %s", got)
	}
}

func TestMiddleware(t *testing.T) {
	assets := fstest.MapFS{"mascot/index.html": {Data: []byte(page)}}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("next")) })
	h := Middleware(assets, "/mascot/index.html")(next)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/mascot/index.html", nil))
	if !strings.Contains(rec.Body.String(), RuntimeTag) || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("page not patched or missing no-store: %q cache=%q", rec.Body.String(), rec.Header().Get("Cache-Control"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/mascot/assets/main.js", nil))
	if rec.Body.String() != "next" {
		t.Fatalf("other paths should fall through: %q", rec.Body.String())
	}

	// /chat/index.html 自动将旧 frame-src 'none' 放宽为 http: https:，而 /mascot/index.html 保持 'none'
	withFrameNone := strings.Replace(page, "media-src 'self'", "media-src 'self'; frame-src 'none'", 1)
	bothAssets := fstest.MapFS{
		"mascot/index.html": {Data: []byte(withFrameNone)},
		"chat/index.html":   {Data: []byte(withFrameNone)},
	}
	hBoth := Middleware(bothAssets, "/mascot/index.html", "/chat/index.html")(next)

	chatRec := httptest.NewRecorder()
	hBoth.ServeHTTP(chatRec, httptest.NewRequest("GET", "/chat/index.html", nil))
	if !strings.Contains(chatRec.Body.String(), "frame-src http: https:") || chatRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("chat frame-src or Cache-Control unexpected (cache=%q):\n%s", chatRec.Header().Get("Cache-Control"), chatRec.Body.String())
	}

	mascotRec := httptest.NewRecorder()
	hBoth.ServeHTTP(mascotRec, httptest.NewRequest("GET", "/mascot/index.html", nil))
	if !strings.Contains(mascotRec.Body.String(), "frame-src 'none'") || mascotRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("mascot frame-src or Cache-Control unexpected (cache=%q):\n%s", mascotRec.Header().Get("Cache-Control"), mascotRec.Body.String())
	}
}

func TestHostScript(t *testing.T) {
	if got := string(Patch([]byte(page), false)); !strings.Contains(got, hostTag) {
		t.Fatalf("host script tag missing:\n%s", got)
	}
	h := Middleware(fstest.MapFS{})(http.NotFoundHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", HostScriptPath, nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") ||
		rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(rec.Body.String(), OpenExternalPrefix) {
		t.Fatalf("host script not served: %d %q cache=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
	}
}

// 宿主脚本的点击处理在捕获阶段：视图自己打开的链接（data-resource-preview）不再转给宿主，
// 否则对话里点一个网址会打开两次；普通跨源链接照常转给宿主，同源链接不管
func TestHostScriptSkipsViewHandledLinks(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	harness := `
const posted = [];
let onClick;
globalThis.location = { href: 'http://127.0.0.1:1234/chat/index.html', origin: 'http://127.0.0.1:1234' };
globalThis.webkit = { messageHandlers: { external: { postMessage: (m) => posted.push(m) } } };
globalThis.window = globalThis;
globalThis.addEventListener = (type, fn, capture) => { if (type === 'click' && capture) onClick = fn; };
` + hostScript + `
const click = (href, attrs = {}) => {
  const a = { getAttribute: () => href, hasAttribute: (n) => n in attrs };
  const e = { target: { closest: () => a }, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
  onClick(e);
  return e.defaultPrevented;
};
const r = {
  handled: click('https://example.com/a', { 'data-resource-preview': 'true' }),
  plain: click('https://example.com/b'),
  same: click('/chat/other'),
};
console.log(JSON.stringify({ r, posted }));
`
	out, err := exec.Command(node, "-e", harness).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	want := `{"r":{"handled":false,"plain":true,"same":false},"posted":["` + OpenExternalPrefix + `https://example.com/b"]}`
	if got := strings.TrimSpace(string(out)); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestConsoleForwardingIncludesWebKitErrorMessage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	harness := `
const posted = [];
globalThis.webkit = { messageHandlers: { external: { postMessage: (m) => posted.push(m) } } };
globalThis.window = globalThis;
globalThis.addEventListener = () => {};
` + consoleScript + `
const err = new Error('managed authority corrupt');
err.name = 'ContractError';
err.code = 'INTERNAL';
err.stack = 'fromErrorPayload@wails://localhost/chat/index.js:66:26';
console.error('boot failed', err);
console.log(posted[0]);
`
	out, err := exec.Command(node, "-e", harness).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	got := string(out)
	if !strings.Contains(got, "ContractError [INTERNAL]: managed authority corrupt") {
		t.Fatalf("missing WebKit error name/code/message: %s", got)
	}
	if !strings.Contains(got, "fromErrorPayload@wails://localhost/chat/index.js:66:26") {
		t.Fatalf("missing stack frame: %s", got)
	}
}

func TestConsoleScriptCapturesResourceErrorsAndRetriesBoot(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	harness := `
const runScenario = ({ childCount, initialRetry }) => {
  const posted = [];
  const store = new Map();
  if (initialRetry !== undefined) store.set('__nomi_dev_boot_retry', String(initialRetry));
  let captureError;
  let reloaded = 0;
  const timers = [];
  const fakeWindow = {
    webkit: { messageHandlers: { external: { postMessage: (m) => posted.push(m) } } },
    addEventListener: (type, fn, capture) => {
      if (type === 'error' && capture) captureError = fn;
    },
    document: {
      getElementById: (id) => (id === 'root' ? { childNodes: new Array(childCount) } : null),
    },
    sessionStorage: {
      getItem: (k) => (store.has(k) ? store.get(k) : null),
      setItem: (k, v) => store.set(k, v),
      removeItem: (k) => store.delete(k),
    },
    location: { reload: () => { reloaded += 1; } },
    setTimeout: (fn, ms) => { timers.push({ fn, ms }); return timers.length; },
  };
  const fn = new Function(
    'window', 'document', 'sessionStorage', 'location', 'webkit', 'addEventListener', 'setTimeout', 'globalThis',
    ` + strconv.Quote(consoleScript) + `,
  );
  fn(
    fakeWindow,
    fakeWindow.document,
    fakeWindow.sessionStorage,
    fakeWindow.location,
    fakeWindow.webkit,
    fakeWindow.addEventListener,
    fakeWindow.setTimeout,
    fakeWindow,
  );
  captureError({ target: { tagName: 'SCRIPT', src: '/chat/src/main.tsx' } });
  for (const timer of timers) {
    if (timer.ms <= 3000 && timer.ms !== 2500) timer.fn();
  }
  return { posted, reloaded, nextRetry: store.get('__nomi_dev_boot_retry') ?? null };
};
console.log(JSON.stringify({
  emptyBoot: runScenario({ childCount: 0, initialRetry: undefined }),
  mounted: runScenario({ childCount: 1, initialRetry: undefined }),
  exhausted: runScenario({ childCount: 0, initialRetry: 5 }),
}));
`
	out, err := exec.Command(node, "-e", harness).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	got := string(out)
	if !strings.Contains(got, `"`+LogPrefix+`error [resource] failed to load <script> /chat/src/main.tsx"`) {
		t.Fatalf("missing capture-phase script error log: %s", got)
	}
	if !strings.Contains(got, `"emptyBoot":{"posted":["`+LogPrefix+`error [resource] failed to load <script> /chat/src/main.tsx","`+LogPrefix+`info [boot-retry] #root empty after boot error, reloading (1/5)"],"reloaded":1,"nextRetry":"1"}`) {
		t.Fatalf("unexpected emptyBoot outcome: %s", got)
	}
	if !strings.Contains(got, `"mounted":{"posted":["`+LogPrefix+`error [resource] failed to load <script> /chat/src/main.tsx"],"reloaded":0,"nextRetry":null}`) {
		t.Fatalf("should not reload when #root is mounted: %s", got)
	}
	if !strings.Contains(got, `"exhausted":{"posted":["`+LogPrefix+`error [resource] failed to load <script> /chat/src/main.tsx"],"reloaded":0,"nextRetry":"5"}`) {
		t.Fatalf("should stop retrying after max attempts: %s", got)
	}
}
