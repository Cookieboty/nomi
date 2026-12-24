package harness

// Claude Code 长驻会话：runClaude … onClaudeLine、interruptClaudeTurn、
// onClaudeMeta / startAutoTurn / finishAutoTurn、dropRecycledClaude / teardownClaudeLive。

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/claude"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// terminalTaskStatus = TERMINAL_TASK_STATUS。
var terminalTaskStatus = map[string]bool{"completed": true, "failed": true, "stopped": true, "killed": true, "cancelled": true, "error": true}

// modeChange = ModeChange（done 只在最新一次切换失败时 reject）。
type modeChange struct {
	mode string
	done *util.Future[struct{}]
}

// claudeTurnWaiter = ClaudeTurnWaiter（resolve / reject 结算 HarnessSendResult）。
type claudeTurnWaiter struct {
	resolve   func(r *util.Obj)
	reject    func(e error)
	events    []*util.Obj
	text      string
	breaks    []float64
	sessionID any // string | null
	lastError *string
	settled   bool
	startedAt float64 // 仅自发轮次（auto）
	idleTimer *time.Timer
	idleGen   uint64
}

// claudeLiveSession = ClaudeLiveSession。
type claudeLiveSession struct {
	launchSig      string
	modelSig       string
	child          *gatedChild
	driver         *drivers.StreamJsonDriver
	parseLine      func(line string) []*util.Obj
	turn           *claudeTurnWaiter
	cwd            string
	permissionMode string
	// launchMode：实际传给 CLI 进程的权限档。普通会话会原样保留用户选择的档位。
	launchMode string
	// capKey：这个进程实际连的端点 + 模型（学 auto 能力用，见 cli.AutoModeTable）。
	capKey           string
	modeChange       *modeChange
	modelOverride    *string
	reasoningEffort  *string
	turnUUID         *string
	turnStarted      bool
	replaySeen       bool
	auto             *claudeTurnWaiter
	bgTasks          map[string]bool
	bgOrder          []string
	sessionToolAllow map[string]bool
	pendingQuestions map[string]bool
	permTools        map[string]string
	permInputs       map[string]any
	permSuggestions  map[string][]any
	lastActivityAt   float64
	recycleAfterTurn bool
	prewarmed        bool
}

func (l *claudeLiveSession) addBgLocked(id string) {
	if !l.bgTasks[id] {
		l.bgTasks[id] = true
		l.bgOrder = append(l.bgOrder, id)
	}
}
func (l *claudeLiveSession) delBgLocked(id string) {
	delete(l.bgTasks, id)
	l.bgOrder = delOrder(l.bgOrder, id)
}

// claudeBackgroundActive = claudeBackgroundActive(live)（调用方持 o.mu）。
func claudeBackgroundActive(live *claudeLiveSession) bool {
	return len(live.bgTasks) > 0 || live.auto != nil
}

/* ------------------------------------------------------------------ */

// gatedChild：child.removeAllListeners() 的等价物。Go 的 ChildLike 没有移除监听器，
// 所有监听器（驱动的与这里的）都经这层登记，off 之后一律不再派发。
type gatedChild struct {
	clisdk.ChildLike
	off atomic.Bool
}

func gate(c clisdk.ChildLike) *gatedChild { return &gatedChild{ChildLike: c} }

func (g *gatedChild) OnStdout(f func(string)) {
	g.ChildLike.OnStdout(func(s string) {
		if !g.off.Load() {
			f(s)
		}
	})
}
func (g *gatedChild) OnStderr(f func(string)) {
	g.ChildLike.OnStderr(func(s string) {
		if !g.off.Load() {
			f(s)
		}
	})
}
func (g *gatedChild) OnClose(f func(*int, string)) {
	g.ChildLike.OnClose(func(c *int, s string) {
		if !g.off.Load() {
			f(c, s)
		}
	})
}
func (g *gatedChild) OnError(f func(error)) {
	g.ChildLike.OnError(func(e error) {
		if !g.off.Load() {
			f(e)
		}
	})
}

// removeAllListeners = child.stdout/stderr/child.removeAllListeners()。
func (g *gatedChild) removeAllListeners() { g.off.Store(true) }

// signalCode = child.signalCode（"" = null）。
func signalCode(c clisdk.ChildLike) string {
	if g, ok := c.(*gatedChild); ok {
		c = g.ChildLike
	}
	if s, ok := c.(interface{ SignalCode() string }); ok {
		return s.SignalCode()
	}
	return ""
}

func killTree(c clisdk.ChildLike) { cli.KillProcessTree(c) }

func sp(s string) *string { return &s }

func eqStrP(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func ptrAny(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func evsAny(evs []*util.Obj) []any {
	out := make([]any, len(evs))
	for i, e := range evs {
		out[i] = e
	}
	return out
}

func breaksAny(b []float64) []any {
	out := make([]any, len(b))
	for i, x := range b {
		out[i] = x
	}
	return out
}

func errOf(e any) error {
	if err, ok := e.(error); ok {
		return err
	}
	return errors.New(util.JSString(e))
}

func errMsg(e error) string {
	if e == nil {
		return "undefined"
	}
	return e.Error()
}

func (o *Orchestrator) graceMs(p *float64, d float64) time.Duration {
	if p != nil {
		return time.Duration(*p * float64(time.Millisecond))
	}
	return time.Duration(d) * time.Millisecond
}

func (o *Orchestrator) claudeTurnIdleDuration() time.Duration {
	if o.d.ClaudeTurnIdleMs == nil {
		return claudeTurnIdleMs * time.Millisecond
	}
	if *o.d.ClaudeTurnIdleMs <= 0 {
		return 0
	}
	return time.Duration(*o.d.ClaudeTurnIdleMs * float64(time.Millisecond))
}

func (o *Orchestrator) stopClaudeTurnIdleLocked(turn *claudeTurnWaiter) {
	if turn == nil {
		return
	}
	turn.idleGen++
	if turn.idleTimer != nil {
		turn.idleTimer.Stop()
		turn.idleTimer = nil
	}
}

func (o *Orchestrator) armClaudeTurnIdleLocked(id string, live *claudeLiveSession) {
	if live == nil || live.turn == nil {
		return
	}
	o.stopClaudeTurnIdleLocked(live.turn)
	if live.turn.settled || o.disposed || len(o.pendingPerms.Get(id)) > 0 || len(live.pendingQuestions) > 0 {
		return
	}
	d := o.claudeTurnIdleDuration()
	if d <= 0 {
		return
	}
	turn := live.turn
	gen := turn.idleGen
	turn.idleTimer = time.AfterFunc(d, func() {
		o.onClaudeTurnIdleTimeout(id, live, turn, gen, d)
	})
}

func (o *Orchestrator) onClaudeTurnIdleTimeout(id string, live *claudeLiveSession, turn *claudeTurnWaiter, gen uint64, d time.Duration) {
	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	if o.disposed || o.live.claude[id] != live || live.turn != turn || turn.settled || turn.idleGen != gen ||
		len(o.pendingPerms.Get(id)) > 0 || len(live.pendingQuestions) > 0 {
		o.mu.Unlock()
		return
	}
	turn.settled = true
	o.stopClaudeTurnIdleLocked(turn)
	live.turn = nil
	live.turnUUID = nil
	o.children.Delete(id)
	var act teardownActions
	o.collectTeardownClaudeLiveLocked(id, &act, sbxStatus)
	o.mu.Unlock()

	o.d.Logger.Warn("harness claude turn idle timeout", util.NewObj("tabId", id, "idleMs", float64(d.Milliseconds())))
	act.run(o)
	secs := int(math.Round(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	turn.reject(errors.New(i18n.T("electron.common.cli-did-not-respond-for-seconds-so-the", "Claude Code", secs)))
}

/* ------------------------------------------------------------------ */

// runClaude = runClaude(tab, prompt, signal?, images?, uuid?)；uuid "" = undefined。
func (o *Orchestrator) runClaude(tab *util.Obj, prompt string, signal *util.AbortSignal, images []cli.NormalizedImage, uuid string) *util.Future[*util.Obj] {
	return util.AsyncFuture(func() (*util.Obj, error) {
		id := str(tab, "id")
		// 刚切过权限模式、后端还没确认：先等结果（#72）
		o.mu.Lock()
		var mc *modeChange
		if l := o.live.claude[id]; l != nil {
			mc = l.modeChange
		}
		o.mu.Unlock()
		if mc != nil {
			_, _ = mc.done.Wait()
		}
		if _, err := o.syncClaudeModel(tab).Wait(); err != nil {
			return nil, err
		}
		// 等待期间点了停止：不再拉起进程、不发送（#75）
		if signal.Aborted() {
			return nil, errors.New(i18n.T("electron.common.aborted"))
		}
		live, err := o.ensureClaudeLiveBound(tab).Wait()
		if err != nil {
			return nil, err
		}
		if _, err := o.syncTabBinding(tab).Wait(); err != nil {
			return nil, err
		}
		if signal.Aborted() {
			return nil, errors.New(i18n.T("electron.common.aborted"))
		}
		p := util.NewFuture[*util.Obj]()
		u := uuid
		if u == "" {
			u = clisdk.RandomUUID()
		}
		o.mu.Lock()
		if live.turn != nil {
			o.mu.Unlock()
			p.Reject(errors.New(i18n.T("electron.common.previous-turn-still-running")))
			return p.Wait()
		}
		var sid any
		if cur := o.tabLocked(id); cur != nil {
			sid = cur.Get("cliSessionId")
		} else {
			sid = tab.Get("cliSessionId")
		}
		turn := &claudeTurnWaiter{resolve: p.Resolve, reject: p.Reject, events: []*util.Obj{}, breaks: []float64{}, sessionID: sid}
		live.turn = turn
		live.prewarmed = false
		live.turnUUID = &u
		live.turnStarted = false
		live.lastActivityAt = nowMs()
		o.children.Set(id, live.child)
		o.armClaudeTurnIdleLocked(id, live)
		o.mu.Unlock()

		var writePanic any
		func() {
			defer func() {
				if r := recover(); r != nil {
					writePanic = r
				}
			}()
			o.writeClaudeUser(live, prompt, u, images)
		}()
		if writePanic != nil {
			o.mu.Lock()
			if live.turn == turn {
				o.stopClaudeTurnIdleLocked(turn)
				live.turn = nil
			}
			o.children.Delete(id)
			o.mu.Unlock()
			// 写失败：拆掉进程，下一轮重拉
			o.teardownClaudeLive(id)
			if je, ok := asJSError(writePanic); ok {
				p.Reject(je)
				return p.Wait()
			}
			panic(writePanic)
		}
		return p.Wait()
	})
}

// syncClaudeModel：只差模型时 set_model 原地切换；失败就拆进程。
func (o *Orchestrator) syncClaudeModel(tab *util.Obj) *util.Future[struct{}] {
	return util.AsyncFuture(func() (struct{}, error) {
		id := str(tab, "id")
		o.mu.Lock()
		live := o.live.claude[id]
		if live == nil || live.turn != nil || live.auto != nil {
			o.mu.Unlock()
			return struct{}{}, nil
		}
		liveModel := live.modelOverride
		liveEffort := live.reasoningEffort
		liveModelSig := live.modelSig
		o.mu.Unlock()

		ov := o.effectiveOverrides(tab)
		if eqStrP(liveModel, ov.model) || !eqStrP(liveEffort, ov.effort) {
			return struct{}{}, nil
		}
		var modelSig string
		ok := func() (ok bool) {
			defer func() {
				if r := recover(); r != nil {
					if _, js := asJSError(r); !js {
						panic(r)
					}
					ok = false
				}
			}()
			modelSig = o.launchFor(tab).modelSig
			return true
		}()
		if !ok || modelSig != liveModelSig {
			return struct{}{}, nil
		}
		model := "default"
		if ov.model != nil {
			model = *ov.model
		}
		_, err := o.requestClaudeControl(live, util.NewObj("subtype", "set_model", "model", model)).Wait()
		if err == nil {
			o.mu.Lock()
			if o.live.claude[id] == live {
				live.modelOverride = ov.model
			}
			o.mu.Unlock()
			return struct{}{}, nil
		}
		o.d.Logger.Warn("harness claude set_model failed", util.NewObj("tabId", id, "error", errMsg(err)))
		o.mu.Lock()
		shouldTeardown := o.live.claude[id] == live && live.turn == nil && !claudeBackgroundActive(live)
		o.mu.Unlock()
		if shouldTeardown {
			o.teardownClaudeLive(id)
		}
		return struct{}{}, nil
	})
}

// ensureClaudeLiveBound：第三方标签先登记绑定再启动；能复用就直接复用。
func (o *Orchestrator) ensureClaudeLiveBound(tab *util.Obj) *util.Future[*claudeLiveSession] {
	return util.AsyncFuture(func() (*claudeLiveSession, error) {
		if !o.needsTabBinding(tab) {
			return o.ensureClaudeLive(tab, nil), nil
		}
		id := str(tab, "id")
		launch := o.launchFor(tab)
		o.mu.Lock()
		reuse := o.reusableClaudeLocked(tab, launch)
		if reuse != nil {
			o.mu.Unlock()
			return reuse, nil
		}
		pending := o.live.claudeStarting[id]
		if pending != nil {
			o.mu.Unlock()
			return pending.Wait()
		}
		p := util.NewFuture[*claudeLiveSession]()
		o.live.claudeStarting[id] = p
		o.mu.Unlock()

		var res *claudeLiveSession
		var resErr error
		func() {
			defer func() {
				if r := recover(); r != nil {
					if je, ok := asJSError(r); ok {
						resErr = je
					} else {
						o.mu.Lock()
						if o.live.claudeStarting[id] == p {
							delete(o.live.claudeStarting, id)
						}
						o.mu.Unlock()
						p.Reject(errOf(r))
						panic(r)
					}
				}
				o.mu.Lock()
				if o.live.claudeStarting[id] == p {
					delete(o.live.claudeStarting, id)
				}
				o.mu.Unlock()
				p.Settle(res, resErr)
			}()
			bound, err := o.bindTabLaunch(tab, launch).Wait()
			if err != nil {
				resErr = err
				return
			}
			o.mu.Lock()
			has := o.tabs.Has(id)
			o.mu.Unlock()
			if !has {
				o.dropTabBinding(tab)
				resErr = errors.New(i18n.T("electron.common.tab-was-closed"))
				return
			}
			res = o.ensureClaudeLive(tab, bound)
		}()
		return p.Wait()
	})
}

func (o *Orchestrator) isManagedDelegatedTab(tab *util.Obj) bool {
	if tab == nil {
		return false
	}
	d, _ := tab.Get("delegation").(*util.Obj)
	return d != nil && d.Get("by") == "nomi" && !truthy(d.Get("takenOver"))
}

func (o *Orchestrator) hasManagedTask(tab *util.Obj) bool {
	if !o.isManagedDelegatedTab(tab) {
		return false
	}
	d, _ := tab.Get("delegation").(*util.Obj)
	return truthy(d.Get("taskId"))
}

// claudeLaunchModeLocked（须持 o.mu，或传入不会并发改动的 tab 快照）：Claude 实际要下发的权限档。
func (o *Orchestrator) claudeLaunchMode(tab *util.Obj, capKey string) string {
	mode := str(tab, "permissionMode")
	eff := mode
	// 普通交互会话始终按用户所选档位下发。只有无人值守的后台委派任务在
	// 该「端点 + 模型」已实测无法运行 Claude 服务端 auto 分类器时，才回退到
	// acceptEdits 避免死循环撞墙。
	if mode == "auto" && o.isManagedDelegatedTab(tab) && capKey != "" && o.autoMode != nil && o.autoMode.Unsupported(capKey) != "" {
		eff = "acceptEdits"
	}
	if eff != mode {
		tab.Set("permissionModeCli", eff)
	} else {
		tab.Delete("permissionModeCli")
	}
	return eff
}
func normalizeAutoModeEndpoint(ep string) string {
	t := strings.ToLower(strings.TrimSpace(ep))
	if strings.HasPrefix(t, "http://127.0.0.1:") ||
		strings.HasPrefix(t, "http://localhost:") ||
		strings.HasPrefix(t, "http://[::1]:") {
		return "nomi-gateway"
	}
	return strings.TrimSpace(ep)
}

// claudeCapKey：这个标签实际连的端点 + 模型（学 auto 能力用的键）。
func claudeCapKey(launch *tabLaunch, ov overrides) string {
	endpoint := ""
	if launch != nil && !launch.official {
		endpoint = normalizeAutoModeEndpoint(util.Str(launch.env.Get("ANTHROPIC_BASE_URL")))
	}
	return cli.AutoModeKey(endpoint, derefStr(ov.model))
}

// noteAutoModeBlockedLocked（须持 o.mu）：Claude 说「自动模式在这个会话里校验不了动作」时记下并收集通知。
func (o *Orchestrator) noteAutoModeBlockedLocked(tabID string, live *claudeLiveSession, ev *util.Obj) (notice *util.Obj, ctrl *util.Obj) {
	if ev == nil {
		return nil, nil
	}
	tag := jsStr(ev.Get("tag"))
	code := jsStr(ev.Get("code"))
	if tag != "auto_mode_no_server_check" && code != "auto_mode_no_check_in_session" {
		return nil, nil
	}
	if live != nil && live.capKey != "" && o.autoMode != nil && o.autoMode.Unsupported(live.capKey) == "" {
		reason := code
		if reason == "" {
			reason = tag
		}
		o.autoMode.NoteUnsupported(live.capKey, reason)
		notice = util.NewObj(
			"type", "notice", "tag", "auto_mode_unavailable", "text", i18n.T("electron.common.auto-mode-unavailable-here"),
		)
	}
	if live != nil && live.launchMode == "auto" && ev.Get("type") == "error" {
		// 记录本次会话无法完成自动检查，并回收这次失败的进程。
		// 不能把用户选择的 auto 静默改成 acceptEdits。下一次启动仍按 auto 下发，
		// 让用户可以继续使用与界面一致的权限档位。
		live.recycleAfterTurn = true
	}
	return notice, ctrl
}

// reusableClaudeLocked：已在运行、且能按这次的注入 / 档位 / 模型复用的 Claude 进程（须持 o.mu）。
func (o *Orchestrator) reusableClaudeLocked(tab *util.Obj, launch *tabLaunch) *claudeLiveSession {
	existing := o.live.claude[str(tab, "id")]
	ov := o.effectiveOverrides(tab)
	if existing != nil &&
		existing.cwd == str(tab, "cwd") &&
		existing.launchSig == launch.sig &&
		existing.permissionMode == str(tab, "permissionMode") &&
		existing.launchMode == o.claudeLaunchMode(tab, claudeCapKey(launch, ov)) &&
		existing.modeChange == nil &&
		((eqStrP(existing.modelOverride, ov.model) &&
			eqStrP(existing.reasoningEffort, ov.effort) &&
			existing.modelSig == launch.modelSig) ||
			claudeBackgroundActive(existing)) &&
		!existing.child.Killed() &&
		existing.child.ExitCode() == nil &&
		signalCode(existing.child) == "" {
		return existing
	}
	return nil
}

var resumeAtRe = regexp.MustCompile(`(?i)^[0-9a-f-]{8,64}$`)

// ensureClaudeLive(tab, spawnLaunch?)：可能 throw。不得持 o.mu 调用。
func (o *Orchestrator) ensureClaudeLive(tab *util.Obj, spawnLaunch *tabLaunch) *claudeLiveSession {
	id := str(tab, "id")
	o.mu.Lock()
	curTab := o.tabLocked(id)
	tabSnap := tab.Clone()
	if curTab != nil {
		tabSnap = curTab.Clone()
	}
	o.mu.Unlock()

	ov := o.effectiveOverrides(tabSnap)
	launch := o.launchFor(tabSnap)

	o.mu.Lock()
	if cur := o.tabLocked(id); cur != nil {
		tabSnap = cur.Clone()
	}
	if reuse := o.reusableClaudeLocked(tabSnap, launch); reuse != nil {
		o.mu.Unlock()
		return reuse
	}
	hasExisting := o.live.claude[id] != nil
	o.mu.Unlock()

	if hasExisting {
		o.teardownClaudeLive(id)
	}

	bin, prefix := resolveSessionBin("claude", launch.official)
	if bin == "" {
		throw(i18n.T("electron.common.claude-code-not-found-set-nomi-use-mock"))
	}
	useNode := IsScript(bin)
	capKey := claudeCapKey(launch, ov)
	launchMode := o.claudeLaunchMode(tabSnap, capKey)
	o.mu.Lock()
	if cur := o.tabLocked(id); cur != nil {
		if pmCli, has := tabSnap.Lookup("permissionModeCli"); has {
			cur.Set("permissionModeCli", pmCli)
		} else {
			cur.Delete("permissionModeCli")
		}
	}
	o.mu.Unlock()

	argv := []string{
		"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--verbose",
		"--include-partial-messages", "--forward-subagent-text", "--permission-prompt-tool", "stdio", "--replay-user-messages",
	}
	argv = append(argv, cli.PermissionLaunchFor("claude", launchMode, nil).Args...)
	argv = append(argv, cli.OverrideArgs("claude", ov.model, ptrAny(ov.effort))...)
	argv = append(argv, launch.args...)
	argv = append(argv, o.claudeSandboxArgs()...)
	argv = append(argv, o.claudeComputerArgs(tabSnap)...)
	// 项目的其余文件夹（进程常驻：项目改了由 ProjectChanged 断开，下一轮按新的文件夹重启）
	for _, d := range o.extraDirs(tabSnap) {
		argv = append(argv, "--add-dir", d)
	}
	if sid, _ := tabSnap.Get("cliSessionId").(string); sid != "" {
		argv = append(argv, "--resume", sid)
		if back := util.AsObj(tabSnap.Get("claudeResumeAt")); back != nil {
			at, _ := back.Get("at").(string)
			if s, _ := back.Get("sessionId").(string); s == sid && resumeAtRe.MatchString(at) {
				argv = append(argv, "--resume-session-at", at)
			}
		}
	}
	sl := launch
	if spawnLaunch != nil {
		sl = spawnLaunch
	}
	tabCwd := str(tabSnap, "cwd")
	o.checkCwd(tabCwd)
	cmd, args := bin, append(prefix, argv...)
	if useNode {
		cmd, args = nodeExecPath(), append([]string{bin}, args...)
	}
	child := gate(o.spawnCLI(tabSnap, cmd, args, tabCwd, o.taskEnv(tabSnap, o.childEnv(sl, nil))))
	if spawnLaunch != nil {
		o.watchTabRelease(tabSnap, child)
	}
	ctl := float64(claudeControlTimeoutMs)
	if o.d.ClaudeControlTimeoutMs != nil {
		ctl = *o.d.ClaudeControlTimeoutMs
	}
	live := &claudeLiveSession{
		child: child, parseLine: claude.NewParser(), cwd: tabCwd,
		permissionMode: str(tabSnap, "permissionMode"), launchMode: launchMode, capKey: capKey, modelOverride: ov.model, reasoningEffort: ov.effort,
		launchSig: sl.sig, modelSig: sl.modelSig, bgTasks: map[string]bool{},
		sessionToolAllow: map[string]bool{}, pendingQuestions: map[string]bool{}, permTools: map[string]string{}, permInputs: map[string]any{}, permSuggestions: map[string][]any{},
		lastActivityAt: nowMs(),
	}
	o.mu.Lock()
	o.live.setClaude(id, live)
	delete(o.dormant, id)
	o.startIdleSweepLocked()
	o.mu.Unlock()

	claudeTabSource := o.sourceOf(tabSnap)
	claudeLaunchEnv := o.childEnv(sl, nil)
	claudeCfgSettingsPath := filepath.Join(usage.ClaudeConfigDir(o.home, claudeLaunchEnv), "settings.json")
	var claudeEffortEnv *string
	if v, ok := claudeLaunchEnv.Get("CLAUDE_CODE_EFFORT_LEVEL").(string); ok {
		claudeEffortEnv = &v
	}

	driver := drivers.NewStreamJsonDriver(drivers.StreamJsonDriverOptions{
		Child:     child,
		ParseLine: func(string) []clisdk.Ev { return nil },
		OnLine: func(line string, final bool) bool {
			o.onClaudeLine(id, live, line, !final)
			return true
		},
		OnControlResponse: func(response *util.Obj) {
			if sl.official && o.d.ClaudeConfigDir != nil {
				if dir := claudeReportedConfigDir(response); dir != "" {
					o.d.ClaudeConfigDir(dir)
				}
			}
			if sl.official {
				o.cacheOfficialClaudeModels(id, claudeTabSource, claudeEffortEnv, claudeCfgSettingsPath, response)
			}
		},
		ControlTimeoutMs: int(ctl),
		Messages: drivers.StreamJsonMessages{
			Timeout:     sp(i18n.T("electron.common.timed-out")),
			NotWritable: sp(i18n.T("electron.common.claude-process-stdin-is-not-writable")),
			Exited:      sp(i18n.T("electron.common.process-ended")),
			Rejected:    sp(i18n.T("electron.common.the-backend-rejected-the-request")),
		},
		Kill: killTree,
	})
	o.mu.Lock()
	live.driver = driver
	o.mu.Unlock()
	// 让 CLI 把子代理（Task / Agent）自己说的话和思考也写到 stdout（官方 SDK 的 forwardSubagentText；
	// 不开时子代理只有工具步骤）。逐条消息转发：CLI 的 token 级 stream_event 只发主代理的，子代理的拿不到增量。
	// 不认这个字段的旧版本照常忽略；不等应答
	driver.NotifyControl(util.NewObj("subtype", "initialize", "forwardSubagentText", true))

	child.OnStderr(func(c string) {
		o.d.Logger.Warn("harness claude stderr", clisdk.Slice0(c, 500))
	})
	child.OnError(func(e error) {
		o.mu.Lock()
		turn := live.turn
		o.stopClaudeTurnIdleLocked(turn)
		live.turn = nil
		live.pendingQuestions = nil
		var rejectTurn *claudeTurnWaiter
		if turn != nil && !turn.settled {
			turn.settled = true
			rejectTurn = turn
		}
		o.children.Delete(id)
		if o.live.claude[id] == live {
			o.live.delClaude(id)
		}
		var act teardownActions
		o.collectClearPermissionTimeoutsLocked(id, &act)
		o.mu.Unlock()
		act.run(o)
		if rejectTurn != nil {
			rejectTurn.reject(e)
		}
	})
	// 驱动先处理 close（解析最后半行、让在途的 control_request 失败），再到这里结算这一轮
	child.OnClose(func(code *int, signal string) {
		o.mu.Lock()
		turn := live.turn
		o.stopClaudeTurnIdleLocked(turn)
		live.turn = nil
		live.pendingQuestions = nil
		o.children.Delete(id)
		if o.live.claude[id] == live {
			o.live.delClaude(id)
		}
		var act teardownActions
		o.collectClearPermissionTimeoutsLocked(id, &act)
		if turn == nil || turn.settled {
			o.mu.Unlock()
			act.run(o)
			return
		}
		turn.settled = true
		if !o.stopRequested[id] {
			o.turnExits[id] = true
		}
		turnText := turn.text
		turnLastErr := turn.lastError
		turnSID := turn.sessionID
		turnEvents := append([]*util.Obj{}, turn.events...)
		o.mu.Unlock()
		act.run(o)

		if signal != "" && turnText == "" {
			turn.reject(errors.New(i18n.T("electron.common.aborted")))
			return
		}
		if code != nil && *code != 0 && turnText == "" {
			if turnLastErr != nil {
				turn.reject(errors.New(*turnLastErr))
			} else {
				turn.reject(errors.New(i18n.T("electron.common.exit-code", "claude", float64(*code))))
			}
			return
		}
		text := turnText
		if text == "" {
			text = i18n.T("electron.common.no-text-output")
		}
		turn.resolve(util.NewObj("text", text, "sessionId", turnSID, "events", evsAny(turnEvents)))
	})
	return live
}

// nodeExecPath = process.execPath（脚本型 mock CLI 用 PATH 上的 node 跑）。
var nodeExecPath = func() string {
	if p := os.Getenv("NOMI_NODE_BIN"); p != "" {
		return p
	}
	return "node"
}

// writeClaudeUser：可能 throw。
func (o *Orchestrator) writeClaudeUser(live *claudeLiveSession, prompt, uuid string, images []cli.NormalizedImage) {
	if !live.child.Stdin().Writable() {
		throw(i18n.T("electron.common.claude-process-stdin-is-not-writable"))
	}
	var content any = prompt
	if len(images) > 0 {
		content = cli.ClaudeContentBlocks(prompt, images)
	}
	live.driver.WriteUser(content, uuid)
}

// writeClaudeControl：发 control_request 不等应答（如 stop_task）。
func (o *Orchestrator) writeClaudeControl(live *claudeLiveSession, request *util.Obj) bool {
	return live.driver.NotifyControl(request)
}

// writeClaudeControlResponse：直接向 Claude Code stdin 写一条 control_response。
// 不能调用 writeClaudeControl（其内部 NotifyControl 会在外层再包一层 control_request）。
func (o *Orchestrator) writeClaudeControlResponse(live *claudeLiveSession, payload *util.Obj) bool {
	if live == nil || live.child == nil {
		return false
	}
	stdin := live.child.Stdin()
	if stdin == nil || !stdin.Writable() {
		return false
	}
	ok := true
	func() {
		defer func() {
			if r := recover(); r != nil {
				o.d.Logger.Warn("harness claude control_response write failed", r)
				ok = false
			}
		}()
		ok = stdin.Write(util.Stringify(payload) + "\n")
	}()
	return ok
}

// requestClaudeControl：发 control_request 并等 control_response。
func (o *Orchestrator) requestClaudeControl(live *claudeLiveSession, request *util.Obj) *util.Future[*util.Obj] {
	return live.driver.Control(request)
}

// initialize reports this directory even when a wrapper changes CLAUDE_CONFIG_DIR in its child.
// Older CLIs can omit it; never infer a home from unrelated metadata or read login credentials.
func claudeReportedConfigDir(response *util.Obj) string {
	p, _ := response.Get("user_output_styles_dir").(string)
	if p == "" || strings.ContainsAny(p, "\x00\r\n") || !filepath.IsAbs(p) {
		return ""
	}
	p = filepath.Clean(p)
	if filepath.Base(p) != "output-styles" {
		return ""
	}
	return filepath.Dir(p)
}

func (o *Orchestrator) onClaudeLine(tabID string, live *claudeLiveSession, line string, liveEmit bool) {
	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	if o.live.claude[tabID] != live || o.tabLocked(tabID) == nil {
		o.mu.Unlock()
		return
	}
	// 会话 id 在下面 parseLine 的 session / error 事件里记（noteClaudeSession），不在这里再解析一遍 init
	live.lastActivityAt = nowMs()
	o.armClaudeTurnIdleLocked(tabID, live)
	metaDone, metaFinish, metaCh := o.onClaudeMetaLocked(tabID, live, line, sbxStatus)
	if metaDone {
		o.mu.Unlock()
		metaFinish.run(o)
		if metaCh != nil {
			o.flushChanged(*metaCh)
		}
		return
	}
	var userTurn *claudeTurnWaiter
	if live.turn != nil && (live.turnStarted || !live.replaySeen) {
		userTurn = live.turn
	}
	turn := userTurn
	if turn == nil {
		turn = live.auto
	}
	rawEvents := live.parseLine(line)
	permTimeoutMs := o.permissionTimeoutMsLocked(tabID)
	o.mu.Unlock()

	metaFinish.run(o)
	if metaCh != nil {
		o.flushChanged(*metaCh)
	}

	dropAfter := false
	for _, raw := range rawEvents {
		ev := WithPermissionExpiry(clisdk.StampEvent(raw, nowMs()), permTimeoutMs)
		if ev.Get("type") == "user-message" {
			o.receiveUserImages(tabID, ev)
			continue
		}
		if ev.Get("type") == "session" {
			if sid, _ := ev.Get("sessionId").(string); sid != "" {
				o.mu.Lock()
				if turn != nil {
					turn.sessionID = sid
				}
				noteFn, ch := o.noteLiveSessionLocked(tabID, "claude", live.cwd, sid, sbxStatus)
				o.mu.Unlock()
				if noteFn != nil {
					noteFn()
				}
				if ch != nil {
					o.flushChanged(*ch)
				}
			}
			continue
		}
		if ev.Get("type") == "session-info" {
			if title := util.JSTrim(jsStr(ev.Get("title"))); title != "" {
				o.applyTabNativeTitle(tabID, title)
			}
			continue
		}
		if ev.Get("type") == "error" {
			if sid, _ := ev.Get("sessionId").(string); sid != "" {
				o.mu.Lock()
				if turn != nil {
					turn.sessionID = sid
				}
				noteFn, ch := o.noteLiveSessionLocked(tabID, "claude", live.cwd, sid, sbxStatus)
				o.mu.Unlock()
				if noteFn != nil {
					noteFn()
				}
				if ch != nil {
					o.flushChanged(*ch)
				}
			}
		}
		ev = o.normalizeImageEvent(tabID, ev)

		o.mu.Lock()
		var autoStartCh *changedEffect
		if turn == nil && isTurnContent(ev) {
			turn, autoStartCh = o.startAutoTurnLocked(tabID, live, sbxStatus)
		}
		if turn != nil {
			turn.text, turn.breaks, ev = cli.FoldAssistantEvent(turn.text, turn.breaks, ev)
			if ev.Get("type") != "text-delta" {
				turn.events = append(turn.events, ev)
			}
			if ev.Get("type") == "error" {
				m := jsStr(ev.Get("message"))
				turn.lastError = &m
			}
			if ev.Get("type") == "done" && truthy(ev.Get("sessionId")) {
				turn.sessionID = ev.Get("sessionId")
			}
		}
		isQuestion := ev.Get("type") == "question"
		if isQuestion && o.QuestionHook == nil {
			// 没接问题卡时退回允许 / 拒绝，避免控制请求一直挂着
			ev.Set("type", "permission")
			ev.Delete("input")
			isQuestion = false
		}
		var autoAllowResp *util.Obj
		if ev.Get("type") == "permission" {
			ev = MarkApprovePlanIfExit(ev)
			reqID := jsStr(ev.Get("id"))
			toolName := jsStr(ev.Get("toolName"))
			toolInput := ev.Get("toolInput")
			var sugs []any
			if rawSugs, ok := ev.Get("permissionSuggestions").([]any); ok && len(rawSugs) > 0 {
				sugs = append([]any(nil), rawSugs...)
			}
			if reqID != "" && ev.Get("kind") != "approve-plan" && toolName != "" && live.sessionToolAllow[toolName] {
				resp := util.NewObj("behavior", "allow")
				if toolInput != nil {
					resp.Set("updatedInput", toolInput)
				}
				autoAllowResp = util.NewObj("type", "control_response", "response",
					util.NewObj("subtype", "success", "request_id", reqID, "response", resp))
				o.mu.Unlock()
				if autoStartCh != nil {
					o.flushChanged(*autoStartCh)
				}
				if !o.writeClaudeControlResponse(live, autoAllowResp) {
					o.d.Logger.Warn("harness claude session auto-allow write failed", util.NewObj("tabId", tabID, "requestId", reqID, "tool", toolName))
				}
				continue
			}
			if reqID != "" {
				if live.permTools == nil {
					live.permTools = map[string]string{}
				}
				if live.permInputs == nil {
					live.permInputs = map[string]any{}
				}
				if live.permSuggestions == nil {
					live.permSuggestions = map[string][]any{}
				}
				live.permTools[reqID] = toolName
				if toolInput != nil {
					live.permInputs[reqID] = toolInput
				}
				if len(sugs) > 0 {
					live.permSuggestions[reqID] = sugs
				}
			}
			if ev.Has("toolInput") || ev.Has("permissionSuggestions") {
				ev = ev.Clone()
				ev.Delete("toolInput")
				ev.Delete("permissionSuggestions")
			}
		}
		var modeCh *changedEffect
		if ev.Get("type") == "status" && truthy(ev.Get("permissionMode")) {
			modeCh = o.applyCliPermissionModeLocked(tabID, jsStr(ev.Get("permissionMode")), sbxStatus)
		}
		var autoNotice, autoCtrl *util.Obj
		if ev.Get("type") == "notice" || ev.Get("type") == "permission-denied" || ev.Get("code") == "auto_mode_no_check_in_session" {
			autoNotice, autoCtrl = o.noteAutoModeBlockedLocked(tabID, live, ev)
		}
		if isQuestion {
			if qID := jsStr(ev.Get("id")); qID != "" {
				if live.pendingQuestions == nil {
					live.pendingQuestions = map[string]bool{}
				}
				live.pendingQuestions[qID] = true
			}
			o.stopClaudeTurnIdleLocked(live.turn)
		}
		o.mu.Unlock()

		if autoStartCh != nil {
			o.flushChanged(*autoStartCh)
		}
		if modeCh != nil {
			o.flushChanged(*modeCh)
		}
		if autoNotice != nil {
			o.emitEvent(tabID, autoNotice)
		}
		if autoCtrl != nil {
			o.writeClaudeControl(live, autoCtrl)
		}
		if isQuestion {
			o.QuestionHook(tabID, ev)
			continue
		}
		var reqID string
		var tabSnap *util.Obj
		var active string
		var bypass, delegated bool
		isPerm := ev.Get("type") == "permission"
		if isPerm {
			reqID = jsStr(ev.Get("id"))
			o.mu.Lock()
			o.armPermissionTimeoutLocked(tabID, reqID)
			o.stopClaudeTurnIdleLocked(live.turn)
			if tab := o.tabLocked(tabID); tab != nil {
				tabSnap = tab.Clone()
			}
			active = o.activeTabID
			bypass = o.bypassInEffectLocked(tabID)
			delegated = o.isManagedDelegatedTab(tabSnap)
			o.mu.Unlock()
		}
		if liveEmit {
			o.emitEvent(tabID, ev)
		}
		if isPerm {
			pev := ev
			notify := func() {
				title := any("Claude Code")
				if tabSnap != nil && tabSnap.Get("title") != nil {
					title = tabSnap.Get("title")
				}
				var summary any
				if pev.Get("kind") == "approve-plan" {
					summary = i18n.T("electron.common.approve-plan", pev.Get("summary"))
				} else if truthy(pev.Get("agent")) {
					summary = i18n.T("electron.common.subagent", pev.Get("agent"), pev.Get("summary"))
				} else {
					summary = pev.Get("summary")
				}
				o.events.Emit("permission-needed", util.NewObj(
					"tabId", tabID, "title", title, "backend", "claude", "summary", summary,
					"background", active != tabID || !o.appFocused()))
			}
			if pev.Get("kind") == "approve-plan" {
				notify()
			} else if !bypass && delegated {
				time.AfterFunc(120*time.Millisecond, func() {
					o.mu.Lock()
					m := o.pendingPerms.Get(tabID)
					has := !o.disposed && m != nil && m[reqID] != nil
					o.mu.Unlock()
					if has {
						notify()
					}
				})
			} else {
				o.allowIfBypass(tabID, reqID, notify)
			}
		}

		typ := ev.Get("type")
		if (typ == "done" || typ == "error") && turn != nil {
			o.mu.Lock()
			isAuto := turn == live.auto
			if isAuto {
				var em *string
				if typ == "error" {
					em = sp(jsStr(ev.Get("message")))
				}
				ae := o.finishAutoTurnLocked(tabID, live, em, false, sbxStatus)
				turn = nil
				if live.recycleAfterTurn && live.turn == nil {
					dropAfter = true
				}
				o.mu.Unlock()
				ae.run(o)
				continue
			}
			isUserTurn := live.turn == turn
			if typ == "error" && isUserTurn {
				o.stopClaudeTurnIdleLocked(turn)
				live.turn = nil
				live.turnUUID = nil
				o.children.Delete(tabID)
				shouldReject := !turn.settled
				turn.settled = true
				if live.recycleAfterTurn {
					dropAfter = true
				}
				o.mu.Unlock()
				if shouldReject {
					turn.reject(errors.New(jsStr(ev.Get("message"))))
				}
				continue
			}
			if typ == "done" && isUserTurn {
				o.stopClaudeTurnIdleLocked(turn)
				live.turn = nil
				live.turnUUID = nil
				o.children.Delete(tabID)
				shouldResolve := !turn.settled
				turn.settled = true
				text := turn.text
				turnSID := turn.sessionID
				turnEvents := append([]*util.Obj{}, turn.events...)
				turnBreaks := append([]float64{}, turn.breaks...)
				if live.recycleAfterTurn {
					dropAfter = true
				}
				o.mu.Unlock()
				if shouldResolve {
					if text == "" {
						text = i18n.T("electron.common.no-text-output")
					}
					r := util.NewObj("text", text, "sessionId", turnSID, "events", evsAny(turnEvents))
					if len(turnBreaks) > 0 {
						r.Set("textBreaks", breaksAny(turnBreaks))
					}
					turn.resolve(r)
				}
				continue
			}
			o.mu.Unlock()
		}
	}
	if dropAfter {
		o.dropRecycledClaude(tabID, live)
	}
}

func (o *Orchestrator) noteLiveSessionLocked(tabID, backend, cwd, sid, sbxStatus string) (func(), *changedEffect) {
	tab := o.tabLocked(tabID)
	if tab == nil || sid == "" || str(tab, "backend") != backend || str(tab, "cwd") != cwd {
		return nil, nil
	}
	if tab.Get("cliSessionId") == sid {
		return nil, nil
	}
	noteFn := o.bindCliSessionLocked(tab, sid)
	eff := o.prepareChangedLocked(sbxStatus)
	return noteFn, &eff
}

// noteLiveSession：常驻 CLI 一拿到会话 id 就记到标签上，不等一轮成功结束——
// 否则第一轮出错（API 报错、限流）后，下一轮（如沙箱授权后重开进程的「请继续」）不带续接参数，成了空的新会话。
// 和 turnOk 一样只在后端与工作目录没变时记。
func (o *Orchestrator) noteLiveSession(tabID, backend, cwd, sid string) {
	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	noteFn, eff := o.noteLiveSessionLocked(tabID, backend, cwd, sid, sbxStatus)
	o.mu.Unlock()
	if noteFn != nil {
		noteFn()
	}
	if eff != nil {
		o.flushChanged(*eff)
	}
}

// onClaudeMetaLocked：回显与后台任务（须持 o.mu；返回 done=true 表示这一行已处理完）。
func (o *Orchestrator) onClaudeMetaLocked(tabID string, live *claudeLiveSession, line, sbxStatus string) (done bool, autoEnd *autoTurnEffect, ch *changedEffect) {
	replay := strings.Contains(line, `"isReplay"`)
	task := strings.Contains(line, `"subtype":"task_`)
	if !replay && !task {
		return false, nil, nil
	}
	v, err := util.ParseString(line)
	if err != nil {
		return false, nil, nil
	}
	j := util.AsObj(v)
	if j == nil {
		// JSON.parse 得到非对象：属性读都是 undefined
		j = util.NewObj()
	}
	if replay && j.Get("type") == "user" && j.Get("isReplay") == true {
		live.replaySeen = true
		if u, ok := j.Get("uuid").(string); ok && live.turnUUID != nil && u == *live.turnUUID && live.turn != nil {
			if live.auto != nil {
				autoEnd = o.finishAutoTurnLocked(tabID, live, nil, false, sbxStatus)
			}
			live.turnStarted = true
		}
		return true, autoEnd, nil
	}
	if task && j.Get("type") == "system" {
		id, _ := j.Get("task_id").(string)
		patch := util.AsObj(j.Get("patch"))
		if patch == nil {
			patch = util.NewObj()
		}
		st := j.Get("status")
		if st == nil {
			st = patch.Get("status")
		}
		status := ""
		if st != nil {
			status = util.JSString(st)
		}
		before := len(live.bgTasks)
		sub := j.Get("subtype")
		if id != "" && sub == "task_started" && j.Get("is_backgrounded") == true {
			live.addBgLocked(id)
		} else if id != "" && (sub == "task_notification" || (sub == "task_updated" && terminalTaskStatus[status])) {
			live.delBgLocked(id)
		}
		if len(live.bgTasks) != before {
			eff := o.prepareChangedLocked(sbxStatus)
			ch = &eff
		}
	}
	return false, autoEnd, ch
}

// startAutoTurnLocked：没有进行中的用户轮次时 CLI 自己开始输出（须持 o.mu）。
func (o *Orchestrator) startAutoTurnLocked(tabID string, live *claudeLiveSession, sbxStatus string) (*claudeTurnWaiter, *changedEffect) {
	tab := o.tabLocked(tabID)
	var sid any
	if tab != nil {
		sid = tab.Get("cliSessionId")
	}
	auto := &claudeTurnWaiter{resolve: func(*util.Obj) {}, reject: func(error) {}, events: []*util.Obj{}, breaks: []float64{}, sessionID: sid, startedAt: nowMs()}
	live.auto = auto
	var ch *changedEffect
	if tab != nil && tab.Get("status") != "running" {
		tab.Set("status", "running")
		eff := o.prepareChangedLocked(sbxStatus)
		ch = &eff
	}
	return auto, ch
}

// finishAutoTurnLocked(tabId, live, error?, stopped=false)（须持 o.mu）。
func (o *Orchestrator) finishAutoTurnLocked(tabID string, live *claudeLiveSession, errStr *string, stopped bool, sbxStatus string) *autoTurnEffect {
	auto := live.auto
	if auto == nil {
		return nil
	}
	live.auto = nil
	tab := o.tabLocked(tabID)
	if tab == nil {
		return nil
	}
	var noteFn func()
	if s, _ := auto.sessionID.(string); s != "" && tab.Get("backend") == "claude" {
		noteFn = o.bindCliSessionLocked(tab, s)
	}
	trace := clisdk.BuildTrace(auto.events)
	usage := clisdk.MergeUsage(auto.events)
	content := auto.text
	if errStr != nil && *errStr != "" && util.JSTrim(auto.text) == "" {
		content = *errStr
	}
	now := nowMs()
	msg := util.NewObj("id", clisdk.RandomUUID(), "role", "assistant", "content", content, "timestamp", now,
		"durationMs", nowMs()-auto.startedAt, "origin", "background")
	withModel(msg, o.turnModelResolverLocked(tab)(auto.events, usage))
	noteResponseModel(msg, tabID, auto.startedAt)
	if errStr != nil && *errStr != "" {
		msg.Set("error", true)
	}
	if stopped {
		msg.Set("stopped", true)
	}
	if usage != nil {
		msg.Set("usage", usage)
	}
	if len(trace) > 0 {
		msg.Set("trace", evsAny(trace))
	}
	if len(auto.breaks) > 0 {
		msg.Set("textBreaks", breaksAny(auto.breaks))
	}
	var postPayload *util.Obj
	if tabID == MainTabID {
		tab.Set("updatedAt", msg.Get("timestamp"))
		postPayload = util.NewObj("tabId", tabID, "message", msg.Clone())
	} else {
		postPayload = o.appendMessageLocked(tabID, msg)
	}
	if live.turn == nil && tab.Get("status") == "running" {
		tab.Set("status", "idle")
	}
	if stopped {
		fin := &finishEffect{}
		o.recordChangedLocked(&fin.changed, sbxStatus)
		return &autoTurnEffect{tabID: tabID, noteFn: noteFn, postPayload: postPayload, finish: fin}
	}
	var e *string
	if errStr != nil && *errStr != "" {
		e = errStr
	}
	fin := o.prepareFinishLocked(tab, true && e == nil, content, e, sbxStatus)
	return &autoTurnEffect{tabID: tabID, noteFn: noteFn, postPayload: postPayload, finish: fin}
}
