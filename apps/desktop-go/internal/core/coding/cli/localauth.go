package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/rpc"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodepath"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

const (
	defaultLocalAuthTimeoutMs = 15 * 60_000
	defaultLocalAuthProbeMs   = 15_000
)

var (
	localAuthOsc8Re     = regexp.MustCompile("\x1b\\]8;;[^\x07\x1b]*(?:\x07|\x1b\\\\)")
	localAuthCsiRe      = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")
	localAuthOscRe      = regexp.MustCompile("\x1b\\][^\x07]*\x07")
	localAuthURLRe      = regexp.MustCompile(`https://[^\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}"'<>]+`)
	localAuthBlockedRe  = regexp.MustCompile(`(?i)status 403\b|403 Forbidden|unsupported_country`)
	localAuthRequiredRe = regexp.MustCompile(`(?i)auth_required|authentication\s+required|not\s+authenticated|unauthenticated|login\s+required|please\s+log\s+in|-32000`)
)

// LocalAuthDeps configures LocalAuthService for local-only CLIs that delegate sign-in/logout to the CLI itself.
type LocalAuthDeps struct {
	ResolveBin       func(kind string) string
	Emit             func(e *util.Obj)
	OnChanged        func(kind string)
	OnSessionCatalog func(kind string, catalog *util.Obj)
	TimeoutMs        int
	ProbeMs          int
}

type localAuthSession struct {
	id, kind string
	cwd      string
	child    *nodeproc.Child
	out      string
	lastURL  string
	last     *util.Obj
	timer    *time.Timer
	finished bool
}

type localAuthProbeCall struct {
	gen  int64
	done chan struct{}
	res  *util.Obj
	err  error
}

// LocalAuthService manages official CLI login/logout for supported local-only CLIs without touching keychains or secrets.
// All public methods are concurrency-safe and use native Go synchronization without a global lock.
type LocalAuthService struct {
	d        LocalAuthDeps
	mu       sync.Mutex
	disposed bool
	sessions map[string]*localAuthSession
	order    []string
	seq      int64
	probeGen map[string]int64
	inflight map[string]*localAuthProbeCall
}

// LocalAuthSupported reports whether kind supports in-app local official sign-in management.
// 按清单能力位 capabilities.localAuth 判断（与视图 cliCapability(kind, 'localAuth') 同一份清单），不按名字写死。
func LocalAuthSupported(kind string) bool {
	return builtin.Capability(kind, "localAuth")
}

// NewLocalAuthService constructs a LocalAuthService.
func NewLocalAuthService(d LocalAuthDeps) *LocalAuthService {
	return &LocalAuthService{
		d:        d,
		sessions: map[string]*localAuthSession{},
		probeGen: map[string]int64{},
		inflight: map[string]*localAuthProbeCall{},
	}
}

// Supported reports whether kind supports in-app local official sign-in management.
func (s *LocalAuthService) Supported(kind string) bool {
	return LocalAuthSupported(kind)
}

func (s *LocalAuthService) resolveBin(kind string) string {
	if s.d.ResolveBin != nil {
		return s.d.ResolveBin(kind)
	}
	if p := ResolveCliBinCached(kind); p != "" {
		return p
	}
	return ResolveLauncherBin(kind)
}

func (s *LocalAuthService) probeMs() int {
	if s.d.ProbeMs > 0 {
		return s.d.ProbeMs
	}
	return defaultLocalAuthProbeMs
}

func (s *LocalAuthService) loginTimeoutMs() int {
	if s.d.TimeoutMs > 0 {
		return s.d.TimeoutMs
	}
	return defaultLocalAuthTimeoutMs
}

func (s *LocalAuthService) bumpGen(kind string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.probeGen[kind] = s.probeGen[kind] + 1
	return s.probeGen[kind]
}

func (s *LocalAuthService) getGen(kind string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.probeGen[kind]
}

func (s *LocalAuthService) emit(e *util.Obj) {
	if s.d.Emit != nil {
		s.d.Emit(e)
	}
}

func (s *LocalAuthService) isDisposed() bool {
	s.mu.Lock()
	disposed := s.disposed
	s.mu.Unlock()
	return disposed
}

func (s *LocalAuthService) emitChanged(kind string) {
	if !s.isDisposed() && s.d.OnChanged != nil {
		s.d.OnChanged(kind)
	}
}

func (s *LocalAuthService) spawn(bin string, args []string, cwd string, setup func(*nodeproc.Child)) *nodeproc.Child {
	lower := strings.ToLower(bin)
	script := strings.HasSuffix(lower, ".mjs") || strings.HasSuffix(lower, ".js")
	extra := util.NewObj()
	file, argv := bin, append([]string(nil), args...)
	if script {
		extra.Set("ELECTRON_RUN_AS_NODE", "1")
		node := ResolveNodeBin()
		if node == "" {
			node = "node"
		}
		file, argv = node, append([]string{bin}, argv...)
	}
	base, _ := ScrubSecretEnv(WithCliPath(usage.ProcessEnv()), nil)
	env := BuildCliEnv(base, extra)
	launch := ResolveHarnessLaunch(file, argv, env, usage.Platform(), nil)
	return nodeproc.Spawn(launch.File, launch.Args, nodeproc.Options{
		Cwd:      cwd,
		Env:      usage.EnvSlice(launch.Env),
		Verbatim: launch.Verbatim,
		Setup:    setup,
	})
}

func localAuthRunWithTimeout[T any](s *LocalAuthService, bin string, args []string, cwd string, timeoutMs int, run func(child *nodeproc.Child, done func(T), fail func(error))) (T, error) {
	var mu sync.Mutex
	settled := false
	doneCh := make(chan struct{})
	var res T
	var resErr error
	var timer *time.Timer
	var childRef *nodeproc.Child

	finish := func(v T, err error) {
		mu.Lock()
		if settled {
			mu.Unlock()
			return
		}
		settled = true
		res = v
		resErr = err
		t := timer
		timer = nil
		c := childRef
		close(doneCh)
		mu.Unlock()
		if t != nil {
			t.Stop()
		}
		if c != nil {
			func() {
				defer func() { _ = recover() }()
				KillProcessTree(clisdk.ProcChild{Child: c})
			}()
		}
	}

	var zero T
	s.spawn(bin, args, cwd, func(child *nodeproc.Child) {
		mu.Lock()
		childRef = child
		if !settled {
			timer = time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
				finish(zero, fmt.Errorf("timed out after %dms", timeoutMs))
			})
		}
		mu.Unlock()
		child.OnError(func(e error) { finish(zero, e) })
		run(child, func(v T) { finish(v, nil) }, func(e error) { finish(zero, e) })
	})

	<-doneCh
	return res, resErr
}

func stripLocalAuthTerminal(s string) string {
	s = localAuthOsc8Re.ReplaceAllString(s, "")
	s = localAuthCsiRe.ReplaceAllString(s, "")
	return localAuthOscRe.ReplaceAllString(s, "")
}

func lastNonEmptyLines(raw string, limit int) string {
	lines := strings.Split(util.JSTrim(stripLocalAuthTerminal(raw)), "\n")
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return util.JSTrim(strings.Join(lines, "\n"))
}

func localAuthStatusObj(kind, state string, canLogin, canLogout bool, detail string) *util.Obj {
	out := util.NewObj(
		"kind", kind,
		"loggedIn", state == LocalAuthStateOfficial,
		"state", state,
		"canLogin", canLogin,
		"canLogout", canLogout,
	)
	if detail != "" {
		out.Set("detail", detail)
	}
	return out
}

func currentProcessEnvMap() map[string]string {
	envObj := usage.ProcessEnv()
	out := map[string]string{}
	for _, k := range envObj.Keys() {
		if s, ok := envObj.Get(k).(string); ok {
			out[k] = s
		}
	}
	return out
}

func isOfficialGoogleHost(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return false
	}
	return host == "googleapis.com" ||
		strings.HasSuffix(host, ".googleapis.com") ||
		host == "google.com" ||
		strings.HasSuffix(host, ".google.com") ||
		host == "antigravity.google"
}

func hasThirdPartyEnvConfig(env map[string]string) bool {
	for _, k := range []string{
		"ANTIGRAVITY_API_KEY",
		"ANTIGRAVITY_BASE_URL",
		"ANTIGRAVITY_API_BASE",
		"ANTIGRAVITY_API_BASE_URL",
		"ANTIGRAVITY_ENDPOINT",
		"ANTIGRAVITY_API_URL",
	} {
		if strings.TrimSpace(env[k]) != "" {
			return true
		}
	}
	for _, k := range []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_BASE_URL"} {
		v := strings.TrimSpace(env[k])
		if v != "" && !isOfficialGoogleHost(v) {
			return true
		}
	}
	return false
}

func isThirdPartyAuthType(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch low {
	case "api_key", "api-key", "gemini-api-key", "custom", "third_party", "third-party", "openai", "anthropic", "proxy", "cc-switch":
		return true
	default:
		return false
	}
}

func inspectSettingsObjForThirdParty(obj map[string]any) bool {
	if len(obj) == 0 {
		return false
	}
	for _, key := range []string{"selectedType", "selectedAuthType", "authType", "authMode", "provider"} {
		if s, ok := obj[key].(string); ok && isThirdPartyAuthType(s) {
			return true
		}
	}
	for _, key := range []string{"apiKey", "api_key", "authToken", "auth_token"} {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return true
		}
	}
	for _, key := range []string{"baseUrl", "base_url", "apiBase", "api_base", "apiBaseUrl", "api_base_url", "apiUrl", "api_url", "endpoint"} {
		if s, ok := obj[key].(string); ok {
			v := strings.TrimSpace(s)
			if v != "" && !isOfficialGoogleHost(v) {
				return true
			}
		}
	}
	if envRaw, ok := obj["env"].(map[string]any); ok {
		envSub := map[string]string{}
		for k, v := range envRaw {
			if s, ok := v.(string); ok {
				envSub[k] = s
			}
		}
		if hasThirdPartyEnvConfig(envSub) {
			return true
		}
	}
	for _, subKey := range []string{"security", "auth", "api", "provider", "model"} {
		if sub, ok := obj[subKey].(map[string]any); ok {
			if inspectSettingsObjForThirdParty(sub) {
				return true
			}
		}
	}
	return false
}

// DetectAntigravityThirdPartyConfig reports whether public Antigravity settings files or
// process environment variables configure a third-party API endpoint or API key.
// Never reads jetski_state.pbtxt and never logs or returns any credential value.
func DetectAntigravityThirdPartyConfig(homeDir string, env map[string]string) bool {
	if env == nil {
		env = currentProcessEnvMap()
	}
	if hasThirdPartyEnvConfig(env) {
		return true
	}
	if strings.TrimSpace(homeDir) == "" {
		homeDir = usage.Homedir()
	}
	var paths []string
	if customHome := strings.TrimSpace(env["ANTIGRAVITY_CLI_HOME"]); customHome != "" {
		paths = append(paths, filepath.Join(customHome, "settings.json"))
	}
	if strings.TrimSpace(homeDir) != "" {
		paths = append(paths,
			filepath.Join(homeDir, ".gemini", "antigravity-cli", "settings.json"),
			filepath.Join(homeDir, ".gemini", "antigravity", "settings.json"),
		)
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(b, &doc) != nil {
			continue
		}
		if inspectSettingsObjForThirdParty(doc) {
			return true
		}
	}
	return false
}

// Status reports official sign-in status for kind; when probe=true, runs ACP initialize + session/new to verify real auth state.
func (s *LocalAuthService) Status(kind string, probe bool) (*util.Obj, error) {
	if !LocalAuthSupported(kind) {
		return localAuthStatusObj(kind, LocalAuthStateNone, false, false, ""), nil
	}
	bin := s.resolveBin(kind)
	if bin == "" {
		return localAuthStatusObj(
			kind,
			LocalAuthStateUnknown,
			false,
			false,
			i18n.T("electron.common.isn-t-installed-yet-install-it-first", builtin.DisplayName(kind)),
		), nil
	}
	detectFallbackState := func() string {
		if st, ok := CachedLocalAuthState(kind); ok && st != "" {
			return st
		}
		if loggedIn, ok := CachedLocalAuth(kind); ok {
			if loggedIn {
				return LocalAuthStateOfficial
			}
			return LocalAuthStateNone
		}
		if kind == "antigravity" && DetectAntigravityThirdPartyConfig("", nil) {
			return LocalAuthStateThirdParty
		}
		return LocalAuthStateUnknown
	}
	if !probe {
		return localAuthStatusObj(kind, detectFallbackState(), true, true, ""), nil
	}

	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		return localAuthStatusObj(kind, detectFallbackState(), true, true, ""), nil
	}
	gen := s.probeGen[kind]
	if existing := s.inflight[kind]; existing != nil && existing.gen == gen {
		s.mu.Unlock()
		<-existing.done
		if existing.err != nil {
			return nil, existing.err
		}
		if existing.res != nil {
			return existing.res.Clone(), nil
		}
		return nil, nil
	}
	call := &localAuthProbeCall{
		gen:  gen,
		done: make(chan struct{}),
	}
	s.inflight[kind] = call
	s.mu.Unlock()

	var out *util.Obj
	var outErr error
	defer func() {
		call.res = out
		call.err = outErr
		s.mu.Lock()
		if s.inflight[kind] == call {
			delete(s.inflight, kind)
		}
		s.mu.Unlock()
		close(call.done)
	}()

	prevEffective := DetectLocalLogin(kind, "")
	hasThirdParty := kind == "antigravity" && DetectAntigravityThirdPartyConfig("", nil)

	probeRes, probeErr := s.probeACP(kind, bin)
	if probeErr == nil {
		state := LocalAuthStateNone
		if probeRes.loggedIn && !probeRes.interactiveOnly {
			if drivers.IsApiKeyAcpAuthMethod(probeRes.authMethod) || hasThirdParty {
				state = LocalAuthStateThirdParty
			} else {
				state = LocalAuthStateOfficial
			}
		} else if hasThirdParty {
			state = LocalAuthStateThirdParty
		}
		isOfficial := state == LocalAuthStateOfficial
		if s.getGen(kind) == gen {
			SetLocalAuthStateCache(kind, state)
			if isOfficial && probeRes.session != nil && s.d.OnSessionCatalog != nil && !s.isDisposed() {
				if cat := ParseAcpSessionCatalog(kind, probeRes.session); cat != nil {
					if models, _ := cat.Get("models").([]any); len(models) > 0 {
						s.d.OnSessionCatalog(kind, cat)
					}
				}
			}
			if prevEffective != isOfficial {
				s.emitChanged(kind)
			}
		}
		out = localAuthStatusObj(kind, state, true, true, "")
		return out, nil
	}

	if localAuthRequiredRe.MatchString(probeErr.Error()) {
		state := LocalAuthStateNone
		if hasThirdParty {
			state = LocalAuthStateThirdParty
		}
		if s.getGen(kind) == gen {
			SetLocalAuthStateCache(kind, state)
			if prevEffective {
				s.emitChanged(kind)
			}
		}
		out = localAuthStatusObj(kind, state, true, true, "")
		return out, nil
	}

	// Transient error (timeout / network / unexpected exit / upgrade incompatibility):
	// do not report stale official login or false not-signed-in; mark unknown instead.
	if s.getGen(kind) == gen {
		SetLocalAuthStateCache(kind, LocalAuthStateUnknown)
		if prevEffective {
			s.emitChanged(kind)
		}
	}
	out = localAuthStatusObj(kind, LocalAuthStateUnknown, true, true, rpc.InnermostMessage(probeErr.Error()))
	return out, nil
}

func acpInitializeParams(kind string) *util.Obj {
	return AcpInitializeParams(kind)
}

func localAuthAcpArgs(kind string) []string {
	if args := builtin.AcpArgs(kind); len(args) > 0 {
		return args
	}
	return []string{"acp"}
}

func supportsAcpLogout(initResult any) bool {
	res := util.AsObj(initResult)
	if res == nil {
		return true
	}
	ac := util.AsObj(res.Get("agentCapabilities"))
	if ac == nil || ac.Len() == 0 {
		return true
	}
	authObj := util.AsObj(ac.Get("auth"))
	if authObj == nil {
		return true
	}
	return authObj.Get("logout") != nil
}

type acpProbeResult struct {
	loggedIn        bool
	interactiveOnly bool
	authMethod      string
	session         *util.Obj
}

func (s *LocalAuthService) probeACP(kind, bin string) (acpProbeResult, error) {
	probeMs := s.probeMs()
	return localAuthRunWithTimeout[acpProbeResult](s, bin, localAuthAcpArgs(kind), os.TempDir(), probeMs, func(child *nodeproc.Child, done func(acpProbeResult), fail func(error)) {
		var tailMu sync.Mutex
		tail := ""
		child.OnStderr(func(c string) {
			tailMu.Lock()
			tail = clisdk.SliceFrom(tail+c, -600)
			tailMu.Unlock()
		})
		conn := rpc.NewConnection(clisdk.ProcChild{Child: child}, rpc.Handlers{
			OnNotification: func(string, rpc.Json) {},
			OnRequest: func(string, rpc.Json) *util.Future[any] {
				return util.RejectedFuture[any](errors.New("not supported"))
			},
		}, rpc.ConnectionOptions{TimeoutMessage: AcpTimeoutMessageFor(kind)})
		opts := rpc.RequestOptions{TimeoutMs: &probeMs}
		go func() {
			initV, err := conn.Request("initialize", acpInitializeParams(kind), opts).Wait()
			if err != nil {
				tailMu.Lock()
				t := lastNonEmptyLines(tail, 3)
				tailMu.Unlock()
				if msg := rpc.InnermostMessage(err.Error()); msg != "" {
					fail(err)
				} else if t != "" {
					fail(errors.New(t))
				} else {
					fail(err)
				}
				return
			}
			if drivers.IsInteractiveOnlyAcpAuth(initV) {
				done(acpProbeResult{loggedIn: false, interactiveOnly: true})
				return
			}
			methodID := drivers.SelectSilentAcpAuthMethod(initV)
			if err := drivers.AuthenticateSilent(conn, initV, opts); err != nil {
				fail(err)
				return
			}
			sv, err := conn.Request("session/new", util.NewObj("cwd", nodepath.Tmpdir(), "mcpServers", []any{}), opts).Wait()
			if err != nil {
				fail(err)
				return
			}
			session := util.AsObj(sv)
			if sid, ok := session.Get("sessionId").(string); ok && sid != "" {
				closeMs := 1_500
				_, _ = conn.Request("session/close", util.NewObj("sessionId", sid), rpc.RequestOptions{TimeoutMs: &closeMs}).Wait()
			}
			done(acpProbeResult{loggedIn: true, authMethod: methodID, session: session})
		}()
	})
}

func makeAuthEvent(sess *localAuthSession, e *util.Obj) *util.Obj {
	ev := util.NewObj("id", sess.id, "kind", sess.kind)
	for _, k := range e.Keys() {
		ev.Set(k, e.Get(k))
	}
	sess.last = ev
	return ev
}

func (s *LocalAuthService) delSessionLocked(id string) {
	delete(s.sessions, id)
	for i, x := range s.order {
		if x == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			return
		}
	}
}

func (s *LocalAuthService) cleanupLocked(sess *localAuthSession) (*time.Timer, string) {
	t := sess.timer
	sess.timer = nil
	s.delSessionLocked(sess.id)
	rmDir := ""
	if sess.cwd != os.TempDir() && strings.HasPrefix(filepath.Base(sess.cwd), "nomi-local-login-") {
		rmDir = sess.cwd
	}
	return t, rmDir
}

func removeLoginTempDir(child *nodeproc.Child, dir string) {
	if dir == "" {
		return
	}
	if child != nil && child.ExitCode() == nil && child.SignalCode() == "" {
		child.OnClose(func(*int, string) { _ = os.RemoveAll(dir) })
	} else {
		_ = os.RemoveAll(dir)
	}
}

func (s *LocalAuthService) fail(sess *localAuthSession, message string) {
	s.mu.Lock()
	if sess.finished {
		s.mu.Unlock()
		return
	}
	sess.finished = true
	rawOut := sess.out
	child := sess.child
	ev := util.NewObj("state", "error", "message", message)
	if localAuthBlockedRe.MatchString(stripLocalAuthTerminal(rawOut)) || localAuthBlockedRe.MatchString(message) {
		ev.Set("hint", "network-blocked")
		ev.Set("useShellProxy", UseShellProxy())
		if p := DetectedShellProxy(); p != "" {
			ev.Set("shellProxy", p)
		}
	}
	outEv := makeAuthEvent(sess, ev)
	t, rmDir := s.cleanupLocked(sess)
	s.mu.Unlock()

	if t != nil {
		t.Stop()
	}
	if child != nil {
		KillProcessTree(clisdk.ProcChild{Child: child})
	}
	s.emit(outEv)
	removeLoginTempDir(child, rmDir)
}

// StartLogin starts `<bin> acp` in an isolated temp dir, runs ACP initialize + authenticate
// (browser loopback callback), verifies real sign-in state, and streams login events until done, cancelled, or error.
func (s *LocalAuthService) StartLogin(kind string) (*util.Obj, error) {
	if !LocalAuthSupported(kind) {
		return nil, errors.New(i18n.T("electron.common.cli-local-auth-not-supported", kind))
	}
	bin := s.resolveBin(kind)
	if bin == "" {
		return nil, errors.New(i18n.T("electron.common.isn-t-installed-yet-install-it-first", builtin.DisplayName(kind)))
	}
	s.mu.Lock()
	var existingIDs []string
	for _, id := range s.order {
		if existing := s.sessions[id]; existing != nil && existing.kind == kind {
			existingIDs = append(existingIDs, id)
		}
	}
	s.mu.Unlock()
	for _, id := range existingIDs {
		s.CancelLogin(id)
	}

	cwd := os.TempDir()
	if d, err := os.MkdirTemp("", "nomi-local-login-"); err == nil {
		cwd = d
	}
	s.mu.Lock()
	s.seq++
	id := fmt.Sprintf("local:%s:%d", kind, s.seq)
	initEv := util.NewObj("id", id, "kind", kind, "state", "starting")
	sess := &localAuthSession{
		id:   id,
		kind: kind,
		cwd:  cwd,
		last: initEv,
	}
	s.sessions[id] = sess
	s.order = append(s.order, id)
	s.mu.Unlock()

	onStderr := func(chunk string) {
		var emitEv *util.Obj
		s.mu.Lock()
		if sess.finished || sess.last.Get("state") == "verifying" {
			s.mu.Unlock()
			return
		}
		sess.out += chunk
		if len(sess.out) > 64*1024 {
			sess.out = sess.out[len(sess.out)-64*1024:]
		}
		text := stripLocalAuthTerminal(sess.out)
		if u := localAuthURLRe.FindString(text); u != "" && u != sess.lastURL {
			sess.lastURL = u
			emitEv = makeAuthEvent(sess, util.NewObj("state", "waiting", "url", u))
		}
		s.mu.Unlock()
		if emitEv != nil {
			s.emit(emitEv)
		}
	}

	failRPC := func(err error) {
		s.mu.Lock()
		fin := sess.finished
		rawOut := sess.out
		s.mu.Unlock()
		if fin {
			return
		}
		msg := rpc.InnermostMessage(err.Error())
		if msg == "" {
			msg = lastNonEmptyLines(rawOut, 3)
		}
		if msg == "" {
			msg = err.Error()
		}
		s.fail(sess, msg)
	}

	s.spawn(bin, localAuthAcpArgs(kind), cwd, func(child *nodeproc.Child) {
		s.mu.Lock()
		sess.child = child
		if !sess.finished {
			sess.timer = time.AfterFunc(time.Duration(s.loginTimeoutMs())*time.Millisecond, func() {
				s.fail(sess, i18n.T("electron.common.sign-in-timed-out-try-again"))
			})
		}
		s.mu.Unlock()

		// 在读取 pipe 前先发出 starting，保证事件顺序
		s.emit(initEv)

		child.OnStderr(onStderr)
		child.OnError(func(e error) { s.fail(sess, e.Error()) })
		child.OnClose(func(code *int, _ string) {
			s.mu.Lock()
			if sess.finished || sess.last.Get("state") == "verifying" {
				s.mu.Unlock()
				return
			}
			rawOut := sess.out
			s.mu.Unlock()
			c := "null"
			if code != nil {
				c = fmt.Sprint(*code)
			}
			msg := lastNonEmptyLines(rawOut, 3)
			if msg == "" {
				msg = i18n.T("electron.common.sign-in-didn-t-finish-exit-code", c)
			}
			s.fail(sess, msg)
		})

		conn := rpc.NewConnection(clisdk.ProcChild{Child: child}, rpc.Handlers{
			OnNotification: func(string, rpc.Json) {},
			OnRequest: func(string, rpc.Json) *util.Future[any] {
				return util.RejectedFuture[any](errors.New("not supported"))
			},
		}, rpc.ConnectionOptions{TimeoutMessage: AcpTimeoutMessageFor(kind)})

		go func() {
			probeMs := s.probeMs()
			initOpts := rpc.RequestOptions{TimeoutMs: &probeMs}
			initV, err := conn.Request("initialize", acpInitializeParams(kind), initOpts).Wait()
			if err != nil {
				failRPC(err)
				return
			}
			methodID := drivers.SelectInteractiveAcpAuthMethod(initV)
			if methodID == "" {
				s.fail(sess, "ACP agent does not advertise an interactive sign-in method")
				return
			}

			s.mu.Lock()
			if sess.finished {
				s.mu.Unlock()
				return
			}
			waitProps := util.NewObj("state", "waiting")
			if sess.lastURL != "" {
				waitProps.Set("url", sess.lastURL)
			}
			waitEv := makeAuthEvent(sess, waitProps)
			s.mu.Unlock()
			s.emit(waitEv)

			loginMs := s.loginTimeoutMs()
			authOpts := rpc.RequestOptions{TimeoutMs: &loginMs}
			if _, err := conn.Request("authenticate", util.NewObj("methodId", methodID), authOpts).Wait(); err != nil {
				failRPC(err)
				return
			}

			s.mu.Lock()
			if sess.finished {
				s.mu.Unlock()
				return
			}
			verifyEv := makeAuthEvent(sess, util.NewObj("state", "verifying"))
			c := sess.child
			s.mu.Unlock()
			s.emit(verifyEv)

			s.bumpGen(kind)
			if c != nil {
				func() {
					defer func() { _ = recover() }()
					KillProcessTree(clisdk.ProcChild{Child: c})
				}()
			}

			status, err := s.Status(kind, true)
			s.mu.Lock()
			if sess.finished {
				s.mu.Unlock()
				return
			}
			if err == nil && util.Truthy(status.Get("loggedIn")) {
				sess.finished = true
				doneEv := makeAuthEvent(sess, util.NewObj("state", "done"))
				t, rmDir := s.cleanupLocked(sess)
				s.mu.Unlock()
				if t != nil {
					t.Stop()
				}
				s.emitChanged(kind)
				s.emit(doneEv)
				removeLoginTempDir(c, rmDir)
				return
			}
			s.mu.Unlock()
			msg := i18n.T("electron.common.sign-in-finished-but-the-cli-still-reports")
			if err != nil {
				msg = err.Error()
			}
			s.fail(sess, msg)
		}()
	})
	return initEv, nil
}

// CancelLogin aborts an in-progress local login session and kills its child process tree.
func (s *LocalAuthService) CancelLogin(id string) bool {
	s.mu.Lock()
	sess := s.sessions[id]
	if sess == nil || sess.finished {
		s.mu.Unlock()
		return false
	}
	sess.finished = true
	child := sess.child
	cancelEv := makeAuthEvent(sess, util.NewObj("state", "cancelled"))
	t, rmDir := s.cleanupLocked(sess)
	s.mu.Unlock()

	if t != nil {
		t.Stop()
	}
	if child != nil {
		KillProcessTree(clisdk.ProcChild{Child: child})
	}
	s.emit(cancelEv)
	removeLoginTempDir(child, rmDir)
	return true
}

// Logout runs ACP initialize followed by `"logout"` on the local CLI, clears cache, and notifies listeners.
func (s *LocalAuthService) Logout(kind string) (*util.Obj, error) {
	if !LocalAuthSupported(kind) {
		return nil, errors.New(i18n.T("electron.common.cli-local-auth-not-supported", kind))
	}
	bin := s.resolveBin(kind)
	if bin == "" {
		return nil, errors.New(i18n.T("electron.common.isn-t-installed-yet-install-it-first", builtin.DisplayName(kind)))
	}
	s.bumpGen(kind)
	probeMs := s.probeMs()
	_, err := localAuthRunWithTimeout[struct{}](s, bin, localAuthAcpArgs(kind), os.TempDir(), probeMs, func(child *nodeproc.Child, done func(struct{}), fail func(error)) {
		var tailMu sync.Mutex
		tail := ""
		child.OnStderr(func(c string) {
			tailMu.Lock()
			tail = clisdk.SliceFrom(tail+c, -600)
			tailMu.Unlock()
		})
		conn := rpc.NewConnection(clisdk.ProcChild{Child: child}, rpc.Handlers{
			OnNotification: func(string, rpc.Json) {},
			OnRequest: func(string, rpc.Json) *util.Future[any] {
				return util.RejectedFuture[any](errors.New("not supported"))
			},
		}, rpc.ConnectionOptions{TimeoutMessage: AcpTimeoutMessageFor(kind)})
		opts := rpc.RequestOptions{TimeoutMs: &probeMs}
		go func() {
			initRes, err := conn.Request("initialize", acpInitializeParams(kind), opts).Wait()
			if err != nil {
				tailMu.Lock()
				t := lastNonEmptyLines(tail, 3)
				tailMu.Unlock()
				if msg := rpc.InnermostMessage(err.Error()); msg != "" {
					fail(err)
				} else if t != "" {
					fail(errors.New(t))
				} else {
					fail(err)
				}
				return
			}
			if !supportsAcpLogout(initRes) {
				fail(errors.New("ACP agent does not advertise auth.logout capability"))
				return
			}
			if _, err := conn.Request("logout", util.NewObj(), opts).Wait(); err != nil {
				fail(err)
				return
			}
			done(struct{}{})
		}()
	})
	if err != nil {
		return nil, err
	}
	s.bumpGen(kind)
	if kind == "antigravity" && DetectAntigravityThirdPartyConfig("", nil) {
		SetLocalAuthStateCache(kind, LocalAuthStateThirdParty)
	} else {
		SetLocalAuthStateCache(kind, LocalAuthStateNone)
	}
	s.emitChanged(kind)
	return util.NewObj("loggedIn", false), nil
}

// Prewarm probes installed localAuth-supported CLIs once in the background when no cached state exists yet.
func (s *LocalAuthService) Prewarm() {
	for _, kind := range builtin.Ordered {
		if !LocalAuthSupported(kind) {
			continue
		}
		s.mu.Lock()
		disposed := s.disposed
		s.mu.Unlock()
		if disposed {
			return
		}
		if _, ok := CachedLocalAuth(kind); ok {
			continue
		}
		if s.resolveBin(kind) == "" {
			continue
		}
		_, _ = s.Status(kind, true)
	}
}

// Dispose cancels all active local login sessions and stops future prewarm/change notifications.
func (s *LocalAuthService) Dispose() {
	s.mu.Lock()
	s.disposed = true
	ids := append([]string(nil), s.order...)
	s.mu.Unlock()
	for _, id := range ids {
		s.CancelLogin(id)
	}
}
