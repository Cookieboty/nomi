package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func writeMockAgyBinary(t *testing.T) (binPath, stateFile, rpcLogFile string) {
	t.Helper()
	dir := t.TempDir()
	node := findNode(t)
	stateFile = filepath.Join(dir, "state.json")
	rpcLogFile = filepath.Join(dir, "rpc.log")
	jsFile := filepath.Join(dir, "mock-agy.js")
	binPath = filepath.Join(dir, "agy")

	jsSrc := `'use strict';
const fs = require('fs');
const readline = require('readline');

const stateFile = process.env.MOCK_AGY_STATE;
const rpcLog = process.env.MOCK_AGY_RPC_LOG;
const args = process.argv.slice(2);

function readState() {
  try {
    return JSON.parse(fs.readFileSync(stateFile, 'utf8'));
  } catch {
    return { loggedIn: false, loginMode: 'ok' };
  }
}
function writeState(next) {
  fs.writeFileSync(stateFile, JSON.stringify(next), 'utf8');
}

if (args.includes('--login')) {
  process.stderr.write('unexpected --login flag: OOB terminal flow should not be used\n');
  process.exit(2);
} else {
  if (rpcLog) fs.appendFileSync(rpcLog, JSON.stringify({ argv: args }) + '\n', 'utf8');
  const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
  rl.on('line', (line) => {
    const trimmed = line.trim();
    if (!trimmed) return;
    let msg;
    try { msg = JSON.parse(trimmed); } catch { return; }
    if (rpcLog) fs.appendFileSync(rpcLog, trimmed + '\n', 'utf8');
    if (msg.id === undefined || msg.id === null) return;
    const reply = (res) => process.stdout.write(JSON.stringify({ jsonrpc: '2.0', id: msg.id, result: res }) + '\n');
    const fail = (code, message) => process.stdout.write(JSON.stringify({ jsonrpc: '2.0', id: msg.id, error: { code, message } }) + '\n');
    if (msg.method === 'initialize') {
      reply({
        protocolVersion: 1,
        agentCapabilities: { auth: { logout: {} } },
        authMethods: [
          { id: 'oauth-personal', name: 'Log in with Google' },
          { id: 'oauth-business', name: 'Log in with Gemini Enterprise' },
          { id: 'gemini-api-key', name: 'Gemini API key' },
          { id: 'agent-platform', name: 'Gemini Enterprise Agent Platform' },
        ],
      });
    } else if (msg.method === 'authenticate') {
      const methodId = msg.params && msg.params.methodId;
      if (methodId !== 'oauth-personal') {
        fail(-32602, 'unexpected methodId: ' + methodId);
        return;
      }
      const st = readState();
      if (st.loginMode === 'blocked') {
        fail(-32000, 'request failed with status 403 Forbidden');
      } else if (st.loginMode === 'hang') {
        process.stderr.write('\x1b[32mOpen https://accounts.google.com/o/oauth2/auth?hang=1 to sign in\x1b[0m\n');
      } else {
        setTimeout(() => {
          st.loggedIn = true;
          writeState(st);
          reply({});
        }, 30);
      }
    } else if (msg.method === 'session/new') {
      const st = readState();
      if (!st.loggedIn) {
        fail(-32000, 'Authentication required');
      } else {
        reply({
          sessionId: 's-local-1',
          models: {
            currentModelId: 'gemini-4-neon-medium',
            availableModels: [
              { modelId: 'gemini-4-neon-medium', name: 'Gemini 4 Neon (Medium)' },
              { modelId: 'gemini-4-neon-high', name: 'Gemini 4 Neon (High)' },
            ],
          },
        });
      }
    } else if (msg.method === 'session/close') {
      reply({});
    } else if (msg.method === 'logout') {
      const st = readState();
      st.loggedIn = false;
      writeState(st);
      reply({});
    } else {
      fail(-32601, 'Method not found');
    }
  });
}
`
	if err := os.WriteFile(jsFile, []byte(jsSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\nexec \"" + node + "\" \"" + jsFile + "\" \"$@\"\n"
	if err := os.WriteFile(binPath, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	return binPath, stateFile, rpcLogFile
}

func waitUntil(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestLocalAuthServiceProbeLoginCancelLogoutAndCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell mock required")
	}
	ClearLocalAuthCache("")
	t.Cleanup(func() { ClearLocalAuthCache("") })

	binPath, stateFile, rpcLog := writeMockAgyBinary(t)
	t.Setenv("MOCK_AGY_STATE", stateFile)
	t.Setenv("MOCK_AGY_RPC_LOG", rpcLog)
	_ = os.WriteFile(stateFile, []byte(`{"loggedIn":false,"loginMode":"ok"}`), 0o600)

	var evMu sync.Mutex
	var events []*util.Obj
	var changed []string
	var binOverride string
	binOverride = binPath

	getEvents := func() []*util.Obj {
		evMu.Lock()
		defer evMu.Unlock()
		return append([]*util.Obj(nil), events...)
	}
	getChanged := func() []string {
		evMu.Lock()
		defer evMu.Unlock()
		return append([]string(nil), changed...)
	}

	svc := NewLocalAuthService(LocalAuthDeps{
		ResolveBin: func(kind string) string {
			if kind == "antigravity" {
				return binOverride
			}
			return ""
		},
		Emit: func(e *util.Obj) {
			evMu.Lock()
			events = append(events, e)
			evMu.Unlock()
		},
		OnChanged: func(kind string) {
			evMu.Lock()
			changed = append(changed, kind)
			evMu.Unlock()
		},
		TimeoutMs: 5_000,
		ProbeMs:   5_000,
	})
	defer svc.Dispose()

	// 1. Unsupported kind & missing binary
	unsupported, err := svc.Status("dsh", true)
	if err != nil || unsupported.Get("canLogin") != false || unsupported.Get("canLogout") != false {
		t.Fatalf("unsupported status = %s, err=%v", util.Stringify(unsupported), err)
	}
	binOverride = ""
	missing, err := svc.Status("antigravity", true)
	if err != nil || missing.Get("canLogin") != false || !util.Truthy(missing.Get("detail")) {
		t.Fatalf("missing bin status = %s, err=%v", util.Stringify(missing), err)
	}
	binOverride = binPath

	// 2. Real ACP probe detects signed-out (-32000 Authentication required) and populates cache
	st0, err := svc.Status("antigravity", true)
	if err != nil || st0.Get("loggedIn") != false || st0.Get("canLogin") != true || st0.Get("canLogout") != true {
		t.Fatalf("signed-out probe = %s, err=%v", util.Stringify(st0), err)
	}
	if probeRPC, _ := os.ReadFile(rpcLog); strings.Contains(string(probeRPC), `"method":"authenticate"`) || !strings.Contains(string(probeRPC), `"method":"session/new"`) {
		t.Fatalf("antigravity probe must skip silent authenticate and call session/new:\n%s", string(probeRPC))
	}
	if cached, ok := CachedLocalAuth("antigravity"); !ok || cached {
		t.Fatalf("CachedLocalAuth = (%v, %v), want (false, true)", cached, ok)
	}

	// 3. StartLogin launches `acp`, sends initialize + authenticate(oauth-personal), verifies, emits done & updates cache
	_ = os.WriteFile(rpcLog, nil, 0o600)
	evMu.Lock()
	events = nil
	changed = nil
	evMu.Unlock()
	initEv, err := svc.StartLogin("antigravity")
	if err != nil || initEv.Get("state") != "starting" {
		t.Fatalf("StartLogin initial = %s, err=%v", util.Stringify(initEv), err)
	}
	waitUntil(t, func() bool {
		evs := getEvents()
		return len(evs) > 0 && evs[len(evs)-1].Get("state") == "done"
	})
	var states []string
	for _, ev := range getEvents() {
		states = append(states, util.Str(ev.Get("state")))
	}
	for _, want := range []string{"starting", "waiting", "verifying", "done"} {
		if !slices.Contains(states, want) {
			t.Fatalf("missing login state %q in %v", want, states)
		}
	}
	loginRPC, _ := os.ReadFile(rpcLog)
	if strings.Contains(string(loginRPC), `"--login"`) ||
		!strings.Contains(string(loginRPC), `"method":"authenticate"`) ||
		!strings.Contains(string(loginRPC), `"methodId":"oauth-personal"`) {
		t.Fatalf("StartLogin must run ACP authenticate(oauth-personal) without --login:\n%s", string(loginRPC))
	}
	if !DetectLocalLogin("antigravity", "") {
		t.Fatal("DetectLocalLogin(\"antigravity\", \"\") = false after verified login")
	}
	if lv := LaunchersView()["antigravity"]; !lv.HasLocalLogin {
		t.Fatalf("LaunchersView()[antigravity].HasLocalLogin = false, want true")
	}
	if len(getChanged()) == 0 {
		t.Fatal("expected OnChanged after successful login")
	}

	// 4. Logout sends ACP "logout" (not "auth/logout") and clears cache to false
	_ = os.WriteFile(rpcLog, nil, 0o600)
	evMu.Lock()
	changed = nil
	evMu.Unlock()
	lo, err := svc.Logout("antigravity")
	if err != nil || lo.Get("loggedIn") != false {
		t.Fatalf("Logout = %s, err=%v", util.Stringify(lo), err)
	}
	rawRPC, _ := os.ReadFile(rpcLog)
	if !strings.Contains(string(rawRPC), `"method":"logout"`) || strings.Contains(string(rawRPC), `"auth/logout"`) {
		t.Fatalf("unexpected logout RPC payload:\n%s", string(rawRPC))
	}
	if !strings.Contains(string(rawRPC), `"clientInfo":{"name":"nomi"`) ||
		!strings.Contains(string(rawRPC), `"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false}`) {
		t.Fatalf("antigravity initialize must declare clientInfo and explicit false fs/terminal capabilities:\n%s", string(rawRPC))
	}
	if strings.Contains(string(rawRPC), "--disable-telemetry") {
		t.Fatalf("probe/logout must not force --disable-telemetry:\n%s", string(rawRPC))
	}
	if DetectLocalLogin("antigravity", "") {
		t.Fatal("DetectLocalLogin must return false after Logout")
	}
	if !slices.Contains(getChanged(), "antigravity") {
		t.Fatalf("OnChanged after Logout = %v", getChanged())
	}

	// 5. 403 error sets hint=network-blocked
	evMu.Lock()
	events = nil
	evMu.Unlock()
	_ = os.WriteFile(stateFile, []byte(`{"loggedIn":false,"loginMode":"blocked"}`), 0o600)
	if _, err := svc.StartLogin("antigravity"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		evs := getEvents()
		return len(evs) > 0 && evs[len(evs)-1].Get("state") == "error"
	})
	evs := getEvents()
	if last := evs[len(evs)-1]; last.Get("hint") != "network-blocked" {
		t.Fatalf("expected network-blocked hint on 403, got %s", util.Stringify(last))
	}

	// 6. CancelLogin aborts hanging session
	evMu.Lock()
	events = nil
	evMu.Unlock()
	_ = os.WriteFile(stateFile, []byte(`{"loggedIn":false,"loginMode":"hang"}`), 0o600)
	hangEv, err := svc.StartLogin("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	hangID := util.Str(hangEv.Get("id"))
	waitUntil(t, func() bool {
		evs := getEvents()
		for _, ev := range evs {
			if ev.Get("state") == "waiting" && strings.HasPrefix(util.Str(ev.Get("url")), "https://accounts.google.com/") {
				return true
			}
		}
		return false
	})
	if ok := svc.CancelLogin(hangID); !ok {
		t.Fatal("CancelLogin returned false")
	}
	evs = getEvents()
	if last := evs[len(evs)-1]; last.Get("state") != "cancelled" {
		t.Fatalf("expected cancelled state, got %s", util.Stringify(last))
	}
}

func TestAntigravityJetskiStateDetection(t *testing.T) {
	ClearLocalAuthCache("")
	t.Cleanup(func() { ClearLocalAuthCache("") })

	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity")
	if err := os.MkdirAll(agyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	pb := filepath.Join(agyDir, "jetski_state.pbtxt")
	if err := os.WriteFile(pb, []byte("   \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if DetectLocalLogin("antigravity", home) {
		t.Fatal("whitespace-only jetski_state.pbtxt must not count as logged in")
	}
	if err := os.WriteFile(pb, []byte("active_user: \"u@example.com\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if DetectLocalLogin("antigravity", home) {
		t.Fatal("non-empty jetski_state.pbtxt must not be read directly for antigravity login detection")
	}
	SetLocalAuthCache("antigravity", true)
	if !DetectLocalLogin("antigravity", "") {
		t.Fatal("verified session cache should mark antigravity as logged in")
	}
}

func TestLocalAuthServiceSingleflightAndPrewarm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell mock required")
	}
	ClearLocalAuthCache("")
	t.Cleanup(func() { ClearLocalAuthCache("") })

	binPath, stateFile, rpcLog := writeMockAgyBinary(t)
	t.Setenv("MOCK_AGY_STATE", stateFile)
	t.Setenv("MOCK_AGY_RPC_LOG", rpcLog)
	_ = os.WriteFile(stateFile, []byte(`{"loggedIn":true,"loginMode":"ok"}`), 0o600)

	var evMu sync.Mutex
	var changed []string
	svc := NewLocalAuthService(LocalAuthDeps{
		ResolveBin: func(kind string) string {
			if kind == "antigravity" {
				return binPath
			}
			return ""
		},
		OnChanged: func(kind string) {
			evMu.Lock()
			changed = append(changed, kind)
			evMu.Unlock()
		},
		TimeoutMs: 5_000,
		ProbeMs:   5_000,
	})
	defer svc.Dispose()

	// Concurrent Status(kind, true) calls must coalesce into a single ACP probe.
	const callers = 4
	results := make([]*util.Obj, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	wg.Add(callers)
	for i := 0; i < callers; i++ {
		i := i
		go func() {
			defer wg.Done()
			results[i], errs[i] = svc.Status("antigravity", true)
		}()
	}
	wg.Wait()
	for i := 0; i < callers; i++ {
		if errs[i] != nil || results[i] == nil || results[i].Get("loggedIn") != true {
			t.Fatalf("caller %d = (%v, %v), want loggedIn=true", i, results[i], errs[i])
		}
	}
	rawRPC, _ := os.ReadFile(rpcLog)
	if n := strings.Count(string(rawRPC), `"method":"initialize"`); n != 1 {
		t.Fatalf("expected 1 coalesced initialize probe, got %d:\n%s", n, string(rawRPC))
	}

	// Prewarm should populate empty cache and fire OnChanged.
	ClearLocalAuthCache("")
	evMu.Lock()
	changed = nil
	evMu.Unlock()
	svc.Prewarm()
	if cached, ok := CachedLocalAuth("antigravity"); !ok || !cached {
		t.Fatalf("CachedLocalAuth after Prewarm = (%v, %v), want (true, true)", cached, ok)
	}
	evMu.Lock()
	gotChanged := append([]string(nil), changed...)
	evMu.Unlock()
	if !slices.Contains(gotChanged, "antigravity") {
		t.Fatalf("OnChanged after Prewarm = %v, want antigravity", gotChanged)
	}
}

func TestLocalAuthServicePopulatesSessionCatalogOnProbe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell mock required")
	}
	ClearLocalAuthCache("")
	t.Cleanup(func() { ClearLocalAuthCache("") })

	binPath, stateFile, _ := writeMockAgyBinary(t)
	t.Setenv("MOCK_AGY_STATE", stateFile)
	_ = os.WriteFile(stateFile, []byte(`{"loggedIn":true,"loginMode":"ok"}`), 0o600)

	var (
		mu      sync.Mutex
		gotKind string
		gotCat  *util.Obj
	)
	svc := NewLocalAuthService(LocalAuthDeps{
		ResolveBin: func(kind string) string {
			if kind == "antigravity" {
				return binPath
			}
			return ""
		},
		OnSessionCatalog: func(kind string, cat *util.Obj) {
			mu.Lock()
			gotKind = kind
			gotCat = cat
			mu.Unlock()
		},
		TimeoutMs: 5_000,
		ProbeMs:   5_000,
	})
	defer svc.Dispose()

	res, err := svc.Status("antigravity", true)
	if err != nil || res == nil || res.Get("loggedIn") != true {
		t.Fatalf("Status = (%v, %v), want loggedIn=true", res, err)
	}
	mu.Lock()
	kindCopy, catCopy := gotKind, gotCat
	mu.Unlock()
	if kindCopy != "antigravity" || catCopy == nil {
		t.Fatalf("expected OnSessionCatalog for antigravity, got kind=%q cat=%v", kindCopy, catCopy)
	}
	str := util.Stringify(catCopy)
	if !strings.Contains(str, `"gemini-4-neon"`) || !strings.Contains(str, `"high"`) {
		t.Fatalf("expected aggregated antigravity model catalog, got %s", str)
	}
}

func TestDetectAntigravityThirdPartyConfig(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity")
	if err := os.MkdirAll(agyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// jetski_state.pbtxt 绝不能触发判定
	_ = os.WriteFile(filepath.Join(agyDir, "jetski_state.pbtxt"), []byte("active_user: \"u@example.com\"\n"), 0o600)
	if DetectAntigravityThirdPartyConfig(home, map[string]string{}) {
		t.Fatal("jetski_state.pbtxt alone must not be detected as third-party config")
	}

	// 官方地址不算第三方
	settingsPath := filepath.Join(agyDir, "settings.json")
	_ = os.WriteFile(settingsPath, []byte(`{"api":{"baseUrl":"https://generativelanguage.googleapis.com"}}`), 0o600)
	if DetectAntigravityThirdPartyConfig(home, map[string]string{}) {
		t.Fatal("official googleapis host must not be marked as third_party")
	}

	// 第三方代理地址应命中
	_ = os.WriteFile(settingsPath, []byte(`{"security":{"auth":{"selectedType":"gemini-api-key"}},"api":{"baseUrl":"https://proxy.example.com/v1"}}`), 0o600)
	if !DetectAntigravityThirdPartyConfig(home, map[string]string{}) {
		t.Fatal("third-party settings.json should be detected")
	}

	// 环境变量命中
	if !DetectAntigravityThirdPartyConfig(t.TempDir(), map[string]string{"ANTIGRAVITY_API_KEY": "sk-test"}) {
		t.Fatal("ANTIGRAVITY_API_KEY should be detected as third-party config")
	}
	if DetectAntigravityThirdPartyConfig(t.TempDir(), map[string]string{"GOOGLE_GEMINI_BASE_URL": "https://generativelanguage.googleapis.com"}) {
		t.Fatal("official GOOGLE_GEMINI_BASE_URL should not be treated as third-party")
	}
}

func TestLocalAuthServiceFourStates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell mock required")
	}
	ClearLocalAuthCache("")
	t.Cleanup(func() { ClearLocalAuthCache("") })

	binPath, stateFile, _ := writeMockAgyBinary(t)
	t.Setenv("MOCK_AGY_STATE", stateFile)

	home := t.TempDir()
	t.Setenv("HOME", home)
	cliHome := filepath.Join(home, "agy-cli-home")
	if err := os.MkdirAll(cliHome, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTIGRAVITY_CLI_HOME", cliHome)

	svc := NewLocalAuthService(LocalAuthDeps{
		ResolveBin: func(kind string) string {
			if kind == "antigravity" {
				return binPath
			}
			return ""
		},
		TimeoutMs: 5_000,
		ProbeMs:   2_500,
	})
	defer svc.Dispose()

	// 1. 无缓存且未探测时：Status(_, false) 返回 unknown
	st0, err := svc.Status("antigravity", false)
	if err != nil {
		t.Fatal(err)
	}
	if st0.Get("state") != LocalAuthStateUnknown || st0.Get("loggedIn") != false {
		t.Fatalf("unprobed status = %s, want state=unknown loggedIn=false", util.Stringify(st0))
	}

	// 2. 配置第三方 API（如 CC Switch settings.json）时，即便 session/new 返回成功也不能判 official
	_ = os.WriteFile(stateFile, []byte(`{"loggedIn":true,"loginMode":"ok"}`), 0o600)
	_ = os.WriteFile(filepath.Join(cliHome, "settings.json"), []byte(`{"baseUrl":"https://relay.example.com","apiKey":"sk-abc"}`), 0o600)
	stTP, err := svc.Status("antigravity", true)
	if err != nil {
		t.Fatal(err)
	}
	if stTP.Get("state") != LocalAuthStateThirdParty || stTP.Get("loggedIn") != false {
		t.Fatalf("third-party status = %s, want state=third_party loggedIn=false", util.Stringify(stTP))
	}

	// 3. 移除第三方配置且官方 session/new 成功 -> official
	_ = os.Remove(filepath.Join(cliHome, "settings.json"))
	stOfficial, err := svc.Status("antigravity", true)
	if err != nil {
		t.Fatal(err)
	}
	if stOfficial.Get("state") != LocalAuthStateOfficial || stOfficial.Get("loggedIn") != true {
		t.Fatalf("official status = %s, want state=official loggedIn=true", util.Stringify(stOfficial))
	}

	// 4. 即使此前缓存为 official，若探针遇到非 auth_required 的异常错误（如二进制作废/退出/超时）-> unknown
	svcBroken := NewLocalAuthService(LocalAuthDeps{
		ResolveBin: func(kind string) string {
			if kind == "antigravity" {
				return "/nonexistent/agy-broken-bin"
			}
			return ""
		},
		TimeoutMs: 5_000,
		ProbeMs:   400,
	})
	defer svcBroken.Dispose()
	stErr, err := svcBroken.Status("antigravity", true)
	if err != nil {
		t.Fatal(err)
	}
	if stErr.Get("state") != LocalAuthStateUnknown || stErr.Get("loggedIn") != false {
		t.Fatalf("transient probe error status = %s, want state=unknown loggedIn=false", util.Stringify(stErr))
	}

	// 5. 未登录（session/new 返回 auth_required 且无第三方配置）-> none
	_ = os.WriteFile(stateFile, []byte(`{"loggedIn":false,"loginMode":"ok"}`), 0o600)
	stNone, err := svc.Status("antigravity", true)
	if err != nil {
		t.Fatal(err)
	}
	if stNone.Get("state") != LocalAuthStateNone || stNone.Get("loggedIn") != false {
		t.Fatalf("none status = %s, want state=none loggedIn=false", util.Stringify(stNone))
	}
}
