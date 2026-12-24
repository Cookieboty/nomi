// Package mainchat owns the application ingress for opted-in product chats.
// Factories are metadata-only; user turns run solely through leased Sessions.
package mainchat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

var ErrUnavailable = errors.New("managed runtime unavailable")
var ErrClosed = errors.New("main chat registry closed")
var ErrSwitchForbidden = errors.New("runtime switch forbidden for interactive-only backend")

type Factory func(conversationID string) (cr.Target, error)
type actor struct {
	admission sync.Mutex
	session   *cr.Session
	lease     *convstore.ManagedLease
	ctx       context.Context
	cancel    context.CancelFunc
}
type RuntimeConfig struct {
	// Only used to match a known gateway slot after process restart.
	RestoredConfigDir string   `json:"-"`
	Source            string   `json:"source,omitempty"`
	Model             string   `json:"model,omitempty"`
	AccountID         string   `json:"accountId,omitempty"`
	PermissionMode    string   `json:"permissionMode,omitempty"`
	Effort            string   `json:"effort,omitempty"`
	LongContext       *bool    `json:"longContext,omitempty"`
	ContextLimit      *float64 `json:"contextLimit,omitempty"`
}

type NativeTitleLookup func(ctx context.Context, backend, nativeSessionID, configDir string) string

type managedAutoTitle struct {
	Name   string
	Source string // "heuristic" | "smart" | "native"
}

type titleLookupEntry struct {
	seq    uint64
	cancel context.CancelFunc
}

type Registry struct {
	mu                     sync.Mutex
	store                  *convstore.Store
	factories              map[string]Factory
	actors                 map[string]*actor
	configs                map[string]map[string]RuntimeConfig
	autoTitles             map[string]managedAutoTitle
	titleGens              map[string]uint64
	titleLookups           map[string]titleLookupEntry
	lookupSeq              uint64
	nativeTitleLookup      NativeTitleLookup
	nativeTitleRetryDelays []time.Duration
	closed                 bool
	notify                 func(string)
	streamNotify           func(string)
	warmChecks             map[string]func(string) bool
	stages                 map[string]func(string) func(bool)
	releases               map[string]func(string)
	releasing              map[string]chan struct{}
	loading                map[string]chan struct{}
	probe                  func(string) []RuntimeChoice
	ensureFactory          func(string)
	externalChoices        func(string) []RuntimeChoice
	permModes              func(string) []string
	steerLookup            func(string) (bool, bool)
	bridgesLookup          func(string, string) *cr.CapabilityBridges
	localOnly              func() bool
	beforeTurnCapture      func(convID, turnID, cwd string)
	liveModes              map[string][]string
	lastActive             map[string]time.Time
	pendingExternal     map[string][]pendingExternalResult
	flushingExternal    map[string]bool
	memContinueHistory  map[string][]time.Time
	memoryContinueDelay time.Duration // 0 时默认 3s；测试可覆盖
	memoryContinuePoll  time.Duration // 0 时默认 1s；测试可覆盖
	memoryContinueWait  time.Duration // 0 时默认 30s；测试可覆盖
	trimSteerDelay      time.Duration // 0 时默认 300ms；负值表示不延迟
	nowFn               func() time.Time
	stopReclaim         chan struct{}
}

func New(s *convstore.Store, notify func(string)) *Registry {
	return &Registry{
		store:        s,
		factories:    map[string]Factory{},
		actors:       map[string]*actor{},
		configs:      map[string]map[string]RuntimeConfig{},
		autoTitles:   map[string]managedAutoTitle{},
		titleGens:    map[string]uint64{},
		titleLookups: map[string]titleLookupEntry{},
		notify:       notify,
		warmChecks:   map[string]func(string) bool{},
		stages:       map[string]func(string) func(bool){},
		releases:     map[string]func(string){},
		releasing:    map[string]chan struct{}{},
		loading:      map[string]chan struct{}{},
		lastActive:   map[string]time.Time{},
	}
}

func (r *Registry) target(id, name string) (cr.Target, error) {
	r.mu.Lock()
	f := r.factories[name]
	closed := r.closed
	ensure := r.ensureFactory
	r.mu.Unlock()
	if !closed && f == nil && ensure != nil {
		ensure(name)
		r.mu.Lock()
		f = r.factories[name]
		closed = r.closed
		r.mu.Unlock()
	}
	if closed {
		return cr.Target{}, ErrClosed
	}
	if f == nil {
		return cr.Target{}, ErrUnavailable
	}
	t, err := f(id)
	if err != nil {
		return t, err
	}
	if t.Identity.DriverID != name || t.Runtime == nil {
		return t, cr.ErrBadEdit
	}
	if src, ok := t.Runtime.(sessionTitleSource); ok {
		src.SetTitleHandler(func(title string) { r.ApplyNativeTitle(id, title) })
	}
	if src, ok := t.Runtime.(sessionModeSource); ok {
		src.SetModeHandler(func(mode string) { r.applyRuntimeMode(id, mode) })
	}
	if src, ok := t.Runtime.(sessionAvailModesSource); ok {
		src.SetAvailableModesHandler(func(modes []string) { r.applyRuntimeAvailableModes(id, modes) })
	}
	if src, ok := t.Runtime.(sessionCommandsSource); ok {
		src.SetCommandsHandler(func(cmds []cr.SlashCommandInfo) { r.applyRuntimeCommands(id, cmds) })
	}
	if src, ok := t.Runtime.(sessionModelSource); ok {
		src.SetModelHandler(func(model, effort string) { r.applyRuntimeModel(id, model, effort) })
	}
	var preparePayload func(string) (string, error)
	if name != "api" {
		preparePayload = func(text string) (string, error) { return r.store.Assets().DeliveryPayload(id, text) }
	}
	rawRuntime := t.Runtime
	t.Runtime = &observedRuntime{
		Runtime:        rawRuntime,
		preparePayload: preparePayload,
		prepareImages: func(images []string) ([]string, error) {
			if name == "api" {
				return images, nil
			}
			return resolveCLIImages(r.store.Assets(), id, images)
		},
		notify:       func() { r.changed(id) },
		streamNotify: func() { r.streamChanged(id) },
		onCompleted:  func(e cr.Event) { r.syncTurnCompletedMeta(id, rawRuntime, e) },
	}
	return t, nil
}
func (r *Registry) nowTime() time.Time {
	if r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

func (r *Registry) touchActive(id string) {
	r.mu.Lock()
	if r.lastActive == nil {
		r.lastActive = map[string]time.Time{}
	}
	r.lastActive[id] = r.nowTime()
	r.mu.Unlock()
}

func (r *Registry) changed(id string) {
	r.touchActive(id)
	if r.notify != nil {
		r.notify(id)
	}
	r.schedulePendingExternalFlush(id)
}
func (r *Registry) streamChanged(id string) {
	r.touchActive(id)
	r.mu.Lock()
	fn := r.streamNotify
	r.mu.Unlock()
	if fn != nil {
		fn(id)
		return
	}
	r.changed(id)
}
func (r *Registry) get(id string) (*actor, error) {
	var ready chan struct{}
	for {
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return nil, ErrClosed
		}
		if r.releasing[id] != nil {
			r.mu.Unlock()
			return nil, ErrUnavailable
		}
		if a := r.actors[id]; a != nil {
			if r.lastActive == nil {
				r.lastActive = map[string]time.Time{}
			}
			r.lastActive[id] = r.nowTime()
			r.mu.Unlock()
			return a, nil
		}
		if wait := r.loading[id]; wait != nil {
			r.mu.Unlock()
			<-wait
			continue
		}
		if !convstore.ManagedSupported() {
			r.mu.Unlock()
			return nil, convstore.ErrDurabilityUnsupported
		}
		ready = make(chan struct{})
		if r.loading == nil {
			r.loading = map[string]chan struct{}{}
		}
		r.loading[id] = ready
		store := r.store
		r.mu.Unlock()

		l, err := store.OpenManaged(id)
		var c *cr.Session
		if err == nil {
			c, err = l.Session()
			if err != nil {
				_ = l.Close()
				l = nil
			}
		}

		var defaultDriver string
		var defaultCfg RuntimeConfig
		var hasDefaultCfg bool
		if err == nil {
			cp := c.Checkpoint()
			if drv := cp.Selected.Identity.DriverID; drv != "" && drv != "api" {
				defaultDriver = drv
				src := cp.Selected.Identity.Source
				switch src {
				case "local", "official", "thirdParty":
				case "official-default-login-unverified":
					src = "local"
				default:
					src = ""
				}
				accID := cp.Selected.Identity.AccountID
				if src != "official" || accID == "local" || accID == "thirdParty" || accID == "default" || strings.HasPrefix(accID, "config-source:") {
					accID = ""
				}
				model := cp.Selected.EffectiveModel()
				if model == "cli-default" {
					model = ""
				}
				defaultCfg = RuntimeConfig{
					Source:         src,
					Model:          model,
					AccountID:      accID,
					PermissionMode: cp.Selected.Env.PermissionMode,
					Effort:         cp.Selected.Effort,
				}
				// 长上下文 / 上下文窗口也参与原生启动身份（LaunchFingerprint 里的 on/off 与上限）。
				// 不还原的话，重启后目标身份与持久化的绑定对不上，发送与重试都会被 fail-closed 拒绝。
				// 会话 meta 里本来存着 longContext（按模型绑定），同一模型就按它还原。
				if model != "" && store != nil {
					restoreLongContext(&defaultCfg, store, id, model)
				}
				if src == "thirdParty" {
					defaultCfg.RestoredConfigDir = cp.Selected.Identity.ConfigDir
				}
				hasDefaultCfg = true
			}
		}

		r.mu.Lock()
		if err != nil {
			delete(r.loading, id)
			close(ready)
			r.mu.Unlock()
			return nil, err
		}
		if r.closed || r.releasing[id] != nil || r.actors[id] != nil {
			existing := r.actors[id]
			closed := r.closed
			releasing := r.releasing[id] != nil
			r.mu.Unlock()
			if l != nil {
				_ = l.Close()
			}
			r.mu.Lock()
			delete(r.loading, id)
			close(ready)
			r.mu.Unlock()
			if closed {
				return nil, ErrClosed
			}
			if releasing {
				return nil, ErrUnavailable
			}
			return existing, nil
		}
		delete(r.loading, id)
		close(ready)
		ctx, cancel := context.WithCancel(context.Background())
		a := &actor{session: c, lease: l, ctx: ctx, cancel: cancel}
		r.actors[id] = a
		if r.lastActive == nil {
			r.lastActive = map[string]time.Time{}
		}
		r.lastActive[id] = r.nowTime()
		if hasDefaultCfg {
			if r.configs == nil {
				r.configs = map[string]map[string]RuntimeConfig{}
			}
			if r.configs[id] == nil {
				r.configs[id] = map[string]RuntimeConfig{}
			}
			if existing, exists := r.configs[id][defaultDriver]; exists {
				existing.RestoredConfigDir = defaultCfg.RestoredConfigDir
				r.configs[id][defaultDriver] = existing
			} else {
				r.configs[id][defaultDriver] = defaultCfg
			}
		}
		r.mu.Unlock()
		return a, nil
	}
}

func (r *Registry) hasPriorMessages(id string) bool {
	r.mu.Lock()
	a := r.actors[id]
	r.mu.Unlock()
	if a != nil {
		return len(a.session.Messages()) > 0
	}
	if r.store == nil {
		return false
	}
	if msgs, err := r.store.Messages(id, 1); err == nil && len(msgs) > 0 {
		return true
	}
	if r.store.IsManaged(id) {
		if doc, err := r.store.ReadManaged(id); err == nil && len(doc.State.History) > 0 {
			return true
		}
	}
	return false
}

// BindProjectIfUnset 在托管会话尚未绑定项目时一次性写入 projectId，并通知运行时刷新。
func (r *Registry) BindProjectIfUnset(id, projectID string) error {
	a, err := r.get(id)
	if err != nil {
		return err
	}
	if a.lease == nil {
		return convstore.ErrNotFound
	}
	if err := a.lease.BindProjectIfUnset(projectID); err != nil {
		return err
	}
	r.changed(id)
	return nil
}

// SetProject 设置或解除托管会话的项目绑定，并在需要时刷新活跃运行时的工作目录。
func (r *Registry) SetProject(ctx context.Context, id, projectID string) error {
	projectID = strings.TrimSpace(projectID)
	a, err := r.get(id)
	if err != nil {
		return err
	}
	if a.lease == nil {
		return convstore.ErrNotFound
	}
	st := a.session.State()
	if st.Phase == cr.PhaseRunning || st.Phase == cr.PhasePreparing || st.Phase == cr.PhaseCanceling || st.Work.Running || len(st.Approvals) > 0 {
		return cr.ErrBusy
	}
	backend := strings.TrimSpace(a.session.Checkpoint().Selected.Identity.DriverID)
	if backend == "" {
		backend = "api"
	}
	curProj := ""
	if r.store != nil {
		if raw, ok, merr := r.store.ConversationMeta(id); merr == nil && ok {
			var meta struct {
				ProjectID string `json:"projectId"`
			}
			if json.Unmarshal(raw, &meta) == nil {
				curProj = strings.TrimSpace(meta.ProjectID)
			}
		}
	}
	if backend != "api" {
		if projectID == "" {
			return fmt.Errorf("%w: CLI runtime requires a project folder", ErrSwitchForbidden)
		}
		if curProj != "" && curProj != projectID && r.hasPriorMessages(id) {
			return fmt.Errorf("%w: 已有对话记录的 CLI 会话不能中途更换工作目录，请用新目录新建会话", ErrSwitchForbidden)
		}
	}
	if err := a.lease.SetProjectID(projectID); err != nil {
		return err
	}
	if curProj != projectID {
		gen := st.Generation
		if _, swErr := r.Switch(ctx, id, SwitchOptions{
			Backend:            backend,
			Confirm:            true,
			ConfirmUnsafe:      true,
			ExpectedGeneration: &gen,
		}); swErr != nil {
			r.changed(id)
		}
	} else {
		r.changed(id)
	}
	return nil
}

// Adopt must be explicitly confirmed and must resolve a supported target BEFORE
// publishing ownership. In particular Windows and missing CLIs cannot adopt.
func (r *Registry) Adopt(id, name string, confirm bool) error {
	return r.AdoptWithOptions(id, name, confirm, SwitchOptions{})
}

func (r *Registry) AdoptWithOptions(id, name string, confirm bool, opts SwitchOptions) error {
	if !confirm {
		return cr.ErrPermission
	}
	if !convstore.ManagedSupported() {
		return convstore.ErrDurabilityUnsupported
	}
	if builtin.InteractiveOnly(name) && r.hasPriorMessages(id) {
		return fmt.Errorf("%w: %s", ErrSwitchForbidden, i18n.T("electron.common.cli-interactive-only-no-adopt-history", builtin.DisplayName(name)))
	}
	prevCfg := r.ConfigFor(id, name)
	baseCfg := prevCfg
	resetPerm := opts.PermissionMode == "" && prevCfg.PermissionMode != ""
	if resetPerm {
		baseCfg.PermissionMode = ""
	}
	hasCustom := resetPerm || opts.Source != "" || opts.Model != "" || opts.Effort != "" || opts.PermissionMode != "" || opts.AccountID != "" || opts.LongContext != "" || opts.ContextLimit != nil
	if hasCustom {
		r.SetConfig(id, name, mergeRuntimeConfig(baseCfg, opts))
	}
	rollback := func() {
		if hasCustom {
			r.SetConfig(id, name, prevCfg)
		}
	}
	t, err := r.target(id, name)
	if err != nil {
		rollback()
		return err
	}
	if hasCustom {
		applyConfigToTarget(&t, r.ConfigFor(id, name))
	}
	// Validate metadata/permissions without executing or migrating anything.
	probe, _ := cr.NewSession(id, nil)
	if err = probe.Select(t); err != nil {
		rollback()
		return err
	}
	if _, err = r.store.AdoptManaged(id); err != nil {
		rollback()
		return err
	}
	a, err := r.get(id)
	if err != nil {
		rollback()
		return err
	}
	t, err = r.target(id, name)
	if err != nil {
		rollback()
		return err
	}
	if hasCustom {
		applyConfigToTarget(&t, r.ConfigFor(id, name))
	}
	if err = a.session.Select(t); err != nil {
		rollback()
		return err
	}
	r.changed(id)
	return nil
}

type SwitchOptions struct {
	Backend            string
	Source             string
	Model              string
	Effort             string
	PermissionMode     string
	AccountID          string
	LongContext        string
	ContextLimit       *float64
	Confirm            bool
	ConfirmUnsafe      bool
	ExpectedGeneration *uint64
}

func (r *Registry) Resolve(id, decision string, confirm bool, expected *uint64) error {
	if !confirm {
		return cr.ErrPermission
	}
	a, err := r.get(id)
	if err != nil {
		return err
	}
	switch decision {
	case "new-native":
		if err := r.reattach(id, a); err != nil {
			return err
		}
		err = a.session.ResolveUnprovenResume(expected)
	case "rollback-switch":
		err = a.session.ResolveInterruptedSwitch(expected, decision)
	case "abandon":
		err = a.session.ResolveAbandon(expected)
	default:
		return cr.ErrPermission
	}
	r.changed(id)
	return err
}

func mergeRuntimeConfig(prev RuntimeConfig, opts SwitchOptions) RuntimeConfig {
	next := cloneRuntimeConfig(prev)
	sourceChanged := opts.Source != "" && opts.Source != prev.Source
	modelChanged := false
	if opts.Model == "cli-default" {
		modelChanged = prev.Model != ""
	} else if opts.Model != "" {
		modelChanged = opts.Model != prev.Model
	}
	if sourceChanged {
		next.Source = opts.Source
		next.Model = ""
		next.AccountID = ""
		next.Effort = ""
		next.LongContext = nil
		next.ContextLimit = nil
	}
	if opts.Model == "cli-default" {
		next.Model = ""
	} else if opts.Model != "" {
		next.Model = opts.Model
	}
	if modelChanged && opts.LongContext == "" && opts.ContextLimit == nil {
		next.LongContext = nil
		next.ContextLimit = nil
	}
	if opts.PermissionMode != "" {
		next.PermissionMode = opts.PermissionMode
	}
	if opts.AccountID == "default" {
		next.AccountID = ""
	} else if opts.AccountID != "" {
		next.AccountID = opts.AccountID
	}
	if opts.Effort == "default" {
		next.Effort = ""
	} else if opts.Effort != "" {
		next.Effort = opts.Effort
	}
	switch opts.LongContext {
	case "default":
		next.LongContext = nil
		next.ContextLimit = nil
	case "on":
		v := true
		next.LongContext = &v
	case "off":
		v := false
		next.LongContext = &v
	}
	if opts.ContextLimit != nil {
		if *opts.ContextLimit <= 0 {
			next.ContextLimit = nil
		} else {
			v := *opts.ContextLimit
			next.ContextLimit = &v
		}
	}
	return next
}

func applyConfigToTarget(t *cr.Target, cfg RuntimeConfig) {
	if t.Model == "" && t.Env.Model == "" && cfg.Model != "" {
		t.Env.Model = cfg.Model
	}
	if t.Env.PermissionMode == "" && cfg.PermissionMode != "" {
		t.Env.PermissionMode = cfg.PermissionMode
	}
	if t.Identity.AccountID == "" && cfg.AccountID != "" {
		t.Identity.AccountID = cfg.AccountID
	}
	if t.Effort == "" && cfg.Effort != "" {
		t.Effort = cfg.Effort
	}
}

func (r *Registry) beginSelection(id, name string) func(bool) {
	r.mu.Lock()
	begin, ensure := r.stages[name], r.ensureFactory
	missing := r.factories[name] == nil
	r.mu.Unlock()
	if missing && ensure != nil {
		ensure(name)
		r.mu.Lock()
		begin = r.stages[name]
		r.mu.Unlock()
	}
	if begin != nil {
		return begin(id)
	}
	return func(bool) {}
}

func (r *Registry) Switch(ctx context.Context, id string, opts SwitchOptions) (cr.SwitchOutcome, error) {
	if !opts.Confirm {
		return cr.SwitchOutcome{}, cr.ErrPermission
	}
	a, err := r.get(id)
	if err != nil {
		return cr.SwitchOutcome{}, err
	}
	if ctx == nil || ctx.Err() != nil {
		return cr.SwitchOutcome{}, cr.ErrBadEdit
	}
	if !a.admission.TryLock() {
		return cr.SwitchOutcome{}, cr.ErrBusy
	}
	defer a.admission.Unlock()
	if err := a.session.CheckSwitch(opts.ExpectedGeneration); err != nil {
		return cr.SwitchOutcome{}, err
	}
	currentBackend := a.session.Checkpoint().Selected.Identity.DriverID
	if opts.Backend != currentBackend {
		hasHistory := len(a.session.Messages()) > 0
		if builtin.InteractiveOnly(currentBackend) && hasHistory {
			return cr.SwitchOutcome{}, fmt.Errorf("%w: %s", ErrSwitchForbidden, i18n.T("electron.common.cli-interactive-only-locked", builtin.DisplayName(currentBackend)))
		}
		if builtin.InteractiveOnly(opts.Backend) && hasHistory {
			return cr.SwitchOutcome{}, fmt.Errorf("%w: %s", ErrSwitchForbidden, i18n.T("electron.common.cli-interactive-only-no-switch-in", builtin.DisplayName(opts.Backend)))
		}
	}
	prevCfg := r.ConfigFor(id, opts.Backend)
	baseCfg := prevCfg
	// Cross-backend switch resets any stale PermissionMode on the target backend
	// unless the caller explicitly specifies a mode (same-backend updates keep it).
	if opts.Backend != currentBackend && opts.PermissionMode == "" {
		baseCfg.PermissionMode = ""
	}
	nextCfg := mergeRuntimeConfig(baseCfg, opts)
	r.SetConfig(id, opts.Backend, nextCfg)
	finish := r.beginSelection(id, opts.Backend)
	t, err := r.target(id, opts.Backend)
	if err != nil {
		finish(false)
		r.SetConfig(id, opts.Backend, prevCfg)
		return cr.SwitchOutcome{}, err
	}
	applyConfigToTarget(&t, nextCfg)
	if opts.ConfirmUnsafe {
		t.ConfirmUnsafe = true
	}
	outcome, err := a.session.Switch(ctx, t, opts.ExpectedGeneration)
	finish(err == nil)
	if err != nil {
		r.SetConfig(id, opts.Backend, prevCfg)
	} else {
		r.afterSelection(id, currentBackend, opts.Backend)
	}
	r.changed(id)
	return outcome, err
}

func (r *Registry) afterSelection(id, previous, current string) {
	r.cancelTitleLookup(id)
	r.mu.Lock()
	delete(r.liveModes, id)
	release, keepWarm := r.releases[previous], r.warmChecks[previous]
	r.mu.Unlock()
	// Legacy registrations cannot prove cold resume is safe. Keep them until Release.
	if previous != "" && previous != current && release != nil && keepWarm != nil && !keepWarm(id) {
		release(id)
	}
}

func (r *Registry) Select(id, name string) error {
	a, err := r.get(id)
	if err != nil {
		return err
	}
	if !a.admission.TryLock() {
		return cr.ErrBusy
	}
	defer a.admission.Unlock()
	if err := a.session.CheckSwitch(nil); err != nil {
		return err
	}
	currentBackend := a.session.Checkpoint().Selected.Identity.DriverID
	if currentBackend != "" && name != currentBackend {
		hasHistory := len(a.session.Messages()) > 0
		if builtin.InteractiveOnly(currentBackend) && hasHistory {
			return fmt.Errorf("%w: %s", ErrSwitchForbidden, i18n.T("electron.common.cli-interactive-only-locked", builtin.DisplayName(currentBackend)))
		}
		if builtin.InteractiveOnly(name) && hasHistory {
			return fmt.Errorf("%w: %s", ErrSwitchForbidden, i18n.T("electron.common.cli-interactive-only-no-switch-in", builtin.DisplayName(name)))
		}
	}
	finish := r.beginSelection(id, name)
	t, err := r.target(id, name)
	if err != nil {
		finish(false)
		return err
	}
	err = a.session.Select(t)
	finish(err == nil)
	if err == nil {
		r.afterSelection(id, currentBackend, name)
	}
	r.changed(id)
	return err
}
func (r *Registry) State(id string) (cr.SessionState, error) {
	a, err := r.get(id)
	if err != nil {
		return cr.SessionState{}, err
	}
	st := a.session.State()
	r.mu.Lock()
	lookup := r.permModes
	steerLookup := r.steerLookup
	bridgesLookup := r.bridgesLookup
	var live []string
	if m := r.liveModes[id]; len(m) > 0 {
		live = append([]string(nil), m...)
	}
	r.mu.Unlock()
	if len(live) > 0 {
		if st.PermissionMode != "" {
			hasCur := false
			for _, m := range live {
				if m == st.PermissionMode {
					hasCur = true
					break
				}
			}
			if !hasCur {
				live = append(live, st.PermissionMode)
			}
		}
		st.Capabilities.PermissionModes = live
	} else if lookup != nil && st.Backend != "" {
		if modes := lookup(st.Backend); len(modes) > 0 {
			st.Capabilities.PermissionModes = append([]string(nil), modes...)
		}
	}
	if steerLookup != nil && st.Backend != "" {
		if canSteer, ok := steerLookup(st.Backend); ok {
			st.Capabilities.Steer = canSteer
		}
	}
	if bridgesLookup != nil && st.Backend != "" {
		if b := bridgesLookup(st.Backend, id); b != nil {
			st.Capabilities.Bridges = b
			if b.Attachments.Status != "" {
				st.Capabilities.Attachments = b.Attachments.Status == "bridged" || b.Attachments.Status == "native"
			}
		}
	}
	return st, nil
}

// selectedTarget is called under the actor admission lock. A stale launch
// must not evict the current process or its credentials during validation.
func (r *Registry) selectedTarget(id string, a *actor) (cr.Target, error) {
	selected := a.session.Checkpoint().Selected
	name := selected.Identity.DriverID
	finish := r.beginSelection(id, name)
	t, err := r.target(id, name)
	if err == nil {
		if a.session.NeedsRuntime() {
			err = a.session.Reattach(t)
		} else if selected.Identity.Key(selected.Env) != t.Identity.Key(t.Env) {
			err = cr.ErrStaleBinding
		}
	}
	finish(err == nil)
	return t, err
}

func (r *Registry) reattach(id string, a *actor) error {
	if !a.session.NeedsRuntime() {
		return nil
	}
	if !a.admission.TryLock() {
		return cr.ErrBusy
	}
	defer a.admission.Unlock()
	_, err := r.selectedTarget(id, a)
	return err
}

func (r *Registry) Send(ctx context.Context, id string, request cr.Request, expected uint64) (cr.AttemptToken, error) {
	if ctx == nil || ctx.Err() != nil {
		return cr.AttemptToken{}, cr.ErrBadEdit
	}
	a, err := r.get(id)
	if err != nil {
		return cr.AttemptToken{}, err
	}
	if !a.admission.TryLock() {
		return cr.AttemptToken{}, cr.ErrBusy
	}
	defer a.admission.Unlock()
	// A response finishing does not cancel an accepted asynchronous turn.
	t, e := r.selectedTarget(id, a)
	if e != nil {
		return cr.AttemptToken{}, e
	}

	r.mu.Lock()
	captureFn := r.beforeTurnCapture
	localOnly := r.localOnly
	r.mu.Unlock()
	// CLI 与外部 agent 的最终上游无法由内核验证。API 在每次请求（含回退）时按实际接收者判断。
	request.WithholdAgentOutput = t.Identity.DriverID != "api" && localOnly != nil && localOnly()
	if captureFn != nil && request.MessageID != "" && t.Identity.Cwd != "" {
		st := a.session.State()
		if st.PermissionMode != "deny" && st.PermissionMode != "plan" {
			captureFn(id, request.MessageID, t.Identity.Cwd)
		}
	}

	if len(request.Images) > 0 {
		if !a.session.State().Capabilities.Attachments {
			return cr.AttemptToken{}, cr.ErrBadEdit
		}
		images, notes, err := r.snapshotImages(id, request.Images)
		if err != nil {
			return cr.AttemptToken{}, err
		}
		request.Images = images
		if !request.Retry && !strings.Contains(request.Text, "[Original image attachments") {
			request.Text += "\n\n[Original image attachments — use view_image with attachment_id: " + strings.Join(notes, "; ") + "]"
		}
	}
	token, err := a.session.StartAt(a.ctx, request, expected)
	if err == nil {
		r.syncTurnStartedMeta(id, a, request.Text)
	}
	r.changed(id)
	return token, err
}

func (r *Registry) Cancel(ctx context.Context, id string) (cr.CancelResult, error) {
	a, err := r.get(id)
	if err != nil {
		return cr.CancelResult{}, err
	}
	if err := r.reattach(id, a); err != nil {
		return cr.CancelResult{}, err
	}
	result, err := a.session.Cancel(ctx)
	r.changed(id)
	return result, err
}
func (r *Registry) Approve(ctx context.Context, id string, token cr.AttemptToken, approval string, allow bool) error {
	return r.ApproveOption(ctx, id, token, approval, allow, "")
}

func (r *Registry) ApproveOption(ctx context.Context, id string, token cr.AttemptToken, approval string, allow bool, optionID string) error {
	return r.ApproveDetail(ctx, id, token, approval, allow, optionID, "")
}

func (r *Registry) ApproveDetail(ctx context.Context, id string, token cr.AttemptToken, approval string, allow bool, optionID, feedback string) error {
	a, err := r.get(id)
	if err != nil {
		return err
	}
	err = a.session.ApproveDetail(ctx, token, approval, allow, optionID, feedback)
	r.changed(id)
	return err
}

// Steer injects one user message into the attempt that is running right now
// (Enter /「插入」). Accepted=false means the message must be queued instead:
// the backend does not advertise steer, the attempt already ended, or the
// native protocol refused it. The trail (interject) and the runtime push are
// produced by the observed runtime, exactly like other runtime mutations.
func (r *Registry) Steer(ctx context.Context, id string, token cr.AttemptToken, text string) (bool, error) {
	return r.SteerWithOptions(ctx, id, token, text, cr.SteerOptions{})
}

// SteerWithOptions is Steer with intent (silent injections are not interjects).
func (r *Registry) SteerWithOptions(ctx context.Context, id string, token cr.AttemptToken, text string, opts cr.SteerOptions) (bool, error) {
	if ctx == nil || ctx.Err() != nil || strings.TrimSpace(text) == "" {
		return false, cr.ErrBadEdit
	}
	a, err := r.get(id)
	if err != nil {
		return false, err
	}
	if !a.session.State().Capabilities.Steer {
		return false, cr.ErrPermission
	}
	if opts.Silent {
		r.mu.Lock()
		localOnly := r.localOnly
		r.mu.Unlock()
		if localOnly != nil && localOnly() {
			return false, cr.ErrPermission
		}
	}
	accepted, err := a.session.SteerWithOptions(ctx, token, text, opts)
	if err != nil {
		return false, err
	}
	r.changed(id)
	return accepted, nil
}

func (r *Registry) Edit(id, message, text string) error {
	a, err := r.get(id)
	if err != nil {
		return err
	}
	err = a.session.Edit(message, text)
	r.changed(id)
	return err
}
func (r *Registry) Rewind(id, message string, expected *uint64) error {
	a, err := r.get(id)
	if err != nil {
		return err
	}
	if err = a.session.Rewind(message, expected); err != nil {
		return err
	}
	r.changed(id)
	return nil
}
func (r *Registry) CancelTurn(ctx context.Context, id, turn string, before uint64) (cr.CancelResult, error) {
	a, err := r.get(id)
	if err != nil {
		return cr.CancelResult{}, err
	}
	result, err := a.session.CancelTurn(ctx, turn, before)
	r.changed(id)
	return result, err
}
