package acprt

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/rpc"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (r *Runtime) initializeWorker(ctx context.Context) (*worker, bool, bool, error) {
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return nil, false, false, errors.New("owner closed")
	}
	w := r.spawn()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		_ = stop(context.Background(), w)
		return nil, false, false, errors.New("owner closed")
	}
	r.worker = w
	r.mu.Unlock()
	w.mu.Lock()
	drv := w.driver
	w.mu.Unlock()
	if drv == nil {
		return w, false, false, errors.New("owner closed")
	}
	p := drv.Initialize(nil)
	if p == nil {
		return w, false, false, errors.New("owner closed")
	}
	if _, err := awaitFuture(ctx, p); err != nil {
		return w, false, false, err
	}
	w.mu.Lock()
	failure := w.failure
	w.mu.Unlock()
	var loadSupported, resumeSupported bool
	if drv.AgentCapabilities != nil {
		loadSupported = drv.AgentCapabilities.Get("loadSession") == true
		if !loadSupported {
			if sc := util.AsObj(drv.AgentCapabilities.Get("sessionCapabilities")); sc != nil && sc.Get("load") != nil {
				b, ok := sc.Get("load").(bool)
				loadSupported = !ok || b
			}
		}
		resumeSupported = drv.SupportsResumeSession()
	}
	if failure != "" {
		return w, false, false, errors.New("native protocol invalid")
	}
	return w, loadSupported, resumeSupported, nil
}

func isMethodNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	var re *rpc.Error
	return errors.As(err, &re) && util.JSString(re.Code) == "-32601"
}

func isAcpAuthError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "authentication required") ||
		strings.Contains(lower, "auth_required") ||
		strings.Contains(lower, "not authenticated") ||
		strings.Contains(lower, "-32000")
}

func (r *Runtime) mcpServerObjs() []any {
	if builtin.InteractiveOnly(r.config.BackendID) || len(r.config.McpServers) == 0 {
		return []any{}
	}
	out := make([]any, 0, len(r.config.McpServers))
	for _, m := range r.config.McpServers {
		if m.Name == "" || m.Command == "" {
			continue
		}
		args := make([]any, len(m.Args))
		for i, a := range m.Args {
			args[i] = a
		}
		out = append(out, util.NewObj("name", m.Name, "command", m.Command, "args", args, "env", []any{}))
	}
	if len(out) == 0 {
		return []any{}
	}
	return out
}

func (r *Runtime) loadExisting(ctx context.Context, w *worker, previous string) error {
	mcpServers := r.mcpServerObjs()
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed || w == nil {
		return errors.New("owner closed")
	}
	w.mu.Lock()
	drv := w.driver
	w.mu.Unlock()
	if drv == nil {
		return errors.New("owner closed")
	}
	p := drv.LoadSession(previous, r.config.Cwd, mcpServers, r.config.ExtraDirs, nil)
	if p == nil {
		return errors.New("owner closed")
	}
	if _, err := awaitFuture(ctx, p); err != nil {
		if cli.LocalAuthSupported(r.config.BackendID) && isAcpAuthError(err) {
			cli.SetLocalAuthCache(r.config.BackendID, false)
		}
		return err
	}
	var ok bool
	var initTitle string
	var initCmds []cr.SlashCommandInfo
	var initAvailModes []string
	w.mu.Lock()
	failed := w.failure != ""
	w.mu.Unlock()
	if ctx.Err() == nil && !failed {
		sid := drv.SessionID()
		if sid != nil && *sid == previous {
			w.mu.Lock()
			w.sid = *sid
			w.mu.Unlock()
			initTitle = strings.TrimSpace(drv.SessionTitle)
			if len(drv.AvailableCommands) > 0 {
				initCmds = parseSlashCommands(drv.AvailableCommands)
			}
			if len(drv.AvailableModes) > 0 {
				initAvailModes = append([]string(nil), drv.AvailableModes...)
			}
			ok = true
		}
	}
	if !ok {
		return errors.New("ACP session/load did not confirm exact session id")
	}
	if cli.LocalAuthSupported(r.config.BackendID) {
		cli.SetLocalAuthCache(r.config.BackendID, true)
	}
	r.emitSessionCatalog(drv)
	if initTitle != "" {
		r.emitTitle(initTitle)
	}
	if len(initCmds) > 0 {
		r.emitCommands(initCmds)
	}
	if len(initAvailModes) > 0 {
		r.emitAvailableModes(initAvailModes)
	}
	return nil
}

func (r *Runtime) resumeExisting(ctx context.Context, w *worker, previous string) error {
	mcpServers := r.mcpServerObjs()
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed || w == nil {
		return errors.New("owner closed")
	}
	w.mu.Lock()
	drv := w.driver
	w.mu.Unlock()
	if drv == nil {
		return errors.New("owner closed")
	}
	p := drv.ResumeSession(previous, r.config.Cwd, mcpServers, r.config.ExtraDirs, nil)
	if p == nil {
		return errors.New("owner closed")
	}
	if _, err := awaitFuture(ctx, p); err != nil {
		if cli.LocalAuthSupported(r.config.BackendID) && isAcpAuthError(err) {
			cli.SetLocalAuthCache(r.config.BackendID, false)
		}
		return err
	}
	var ok bool
	var initTitle string
	var initCmds []cr.SlashCommandInfo
	var initAvailModes []string
	w.mu.Lock()
	failed := w.failure != ""
	w.mu.Unlock()
	if ctx.Err() == nil && !failed {
		sid := drv.SessionID()
		if sid != nil && *sid == previous {
			w.mu.Lock()
			w.sid = *sid
			w.mu.Unlock()
			initTitle = strings.TrimSpace(drv.SessionTitle)
			if len(drv.AvailableCommands) > 0 {
				initCmds = parseSlashCommands(drv.AvailableCommands)
			}
			if len(drv.AvailableModes) > 0 {
				initAvailModes = append([]string(nil), drv.AvailableModes...)
			}
			ok = true
		}
	}
	if !ok {
		return errors.New("ACP session/resume did not confirm exact session id")
	}
	if cli.LocalAuthSupported(r.config.BackendID) {
		cli.SetLocalAuthCache(r.config.BackendID, true)
	}
	r.emitSessionCatalog(drv)
	if initTitle != "" {
		r.emitTitle(initTitle)
	}
	if len(initCmds) > 0 {
		r.emitCommands(initCmds)
	}
	if len(initAvailModes) > 0 {
		r.emitAvailableModes(initAvailModes)
	}
	return nil
}

func (r *Runtime) startNewSession(ctx context.Context, w *worker) (string, error) {
	mcpServers := r.mcpServerObjs()
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed || w == nil {
		return "", errors.New("owner closed")
	}
	w.mu.Lock()
	drv := w.driver
	w.mu.Unlock()
	if drv == nil {
		return "", errors.New("owner closed")
	}
	p := drv.NewSession(r.config.Cwd, mcpServers, r.config.ExtraDirs, nil)
	if p == nil {
		return "", errors.New("owner closed")
	}
	if _, err := awaitFuture(ctx, p); err != nil {
		if cli.LocalAuthSupported(r.config.BackendID) && isAcpAuthError(err) {
			cli.SetLocalAuthCache(r.config.BackendID, false)
		}
		return "", err
	}
	var sid, initTitle string
	var initCmds []cr.SlashCommandInfo
	var initAvailModes []string
	w.mu.Lock()
	failed := w.failure != ""
	w.mu.Unlock()
	if ctx.Err() == nil && !failed {
		if id := drv.SessionID(); id != nil && *id != "" {
			sid = *id
			w.mu.Lock()
			w.sid = sid
			w.mu.Unlock()
			initTitle = strings.TrimSpace(drv.SessionTitle)
			if len(drv.AvailableCommands) > 0 {
				initCmds = parseSlashCommands(drv.AvailableCommands)
			}
			if len(drv.AvailableModes) > 0 {
				initAvailModes = append([]string(nil), drv.AvailableModes...)
			}
		}
	}
	if sid == "" {
		return "", errors.New("ACP agent returned no session")
	}
	if cli.LocalAuthSupported(r.config.BackendID) {
		cli.SetLocalAuthCache(r.config.BackendID, true)
	}
	r.emitSessionCatalog(drv)
	if initTitle != "" {
		r.emitTitle(initTitle)
	}
	if len(initCmds) > 0 {
		r.emitCommands(initCmds)
	}
	if len(initAvailModes) > 0 {
		r.emitAvailableModes(initAvailModes)
	}
	return sid, nil
}

// isUnsupportedAcpModeError 判断 ACP 对端是否明确拒绝目标权限模式 ID。
func isUnsupportedAcpModeError(err error) bool {
	if err == nil {
		return false
	}
	var re *rpc.Error
	if errors.As(err, &re) && util.JSString(re.Code) == "-32602" {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "unknown mode id") ||
		strings.Contains(lower, "unsupported mode") ||
		strings.Contains(lower, "invalid mode") ||
		strings.Contains(lower, "not available")
}

func (r *Runtime) applySessionMode(ctx context.Context, w *worker) error {
	if w == nil {
		return nil
	}
	cliMode := toCliPermissionMode(r.config.PermissionMode)
	w.mu.Lock()
	drv := w.driver
	var unsupported map[string]bool
	if w.unsupportedModes != nil {
		unsupported = make(map[string]bool, len(w.unsupportedModes))
		for k, v := range w.unsupportedModes {
			unsupported[k] = v
		}
	}
	w.mu.Unlock()
	if drv == nil || drv.Closed() {
		return nil
	}
	impl := builtin.Impl(r.config.BackendID)
	if impl == nil || impl.Permissions == nil || impl.Permissions.ModeID == nil {
		return nil
	}
	wantMode := impl.Permissions.ModeID(cliMode)
	if acpCap := builtin.Acp(r.config.BackendID); acpCap != nil && acpCap.AcpSetModeID != nil {
		wantMode = acpCap.AcpSetModeID(cliMode)
	}
	if wantMode == "" {
		return nil
	}
	var editMode string
	if cliMode == "auto" && slices.Contains(impl.Permissions.Supported, "acceptEdits") {
		editMode = impl.Permissions.ModeID("acceptEdits")
	}
	var modeNow string
	if drv.ModeID != nil {
		modeNow = *drv.ModeID
	}
	availModes := append([]string(nil), drv.AvailableModes...)
	trySetMode := func(targetModeID string) (ok bool, err error) {
		if targetModeID == "" {
			return false, nil
		}
		if modeNow == targetModeID {
			return true, nil
		}
		if unsupported[targetModeID] || (len(availModes) > 0 && !slices.Contains(availModes, targetModeID)) {
			return false, nil
		}
		if drv.Closed() {
			return true, nil
		}
		modeFuture := drv.SetPermissionMode(targetModeID)
		if modeFuture == nil {
			return true, nil
		}
		if _, err := awaitFuture(ctx, modeFuture); err != nil {
			if cliMode == "plan" && targetModeID == wantMode {
				return false, err
			}
			if acpCap := builtin.Acp(r.config.BackendID); acpCap != nil && acpCap.IsUntrustedModeError != nil && acpCap.IsUntrustedModeError(err.Error()) {
				return false, err
			}
			if !isUnsupportedAcpModeError(err) {
				return false, err
			}
			w.mu.Lock()
			if w.unsupportedModes == nil {
				w.unsupportedModes = map[string]bool{}
			}
			w.unsupportedModes[targetModeID] = true
			w.mu.Unlock()
			return false, nil
		}
		return true, nil
	}
	ok, err := trySetMode(wantMode)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	// 只读计划（plan）与默认模式（default）不做权限放宽或越级回退。
	if cliMode == "plan" || wantMode == "default" {
		return nil
	}
	// 当 auto 模式不可用或未在对端放行时，优先回退到最接近自动的 acceptEdits，其次才回退到 default。
	type fallbackCandidate struct {
		modeID      string
		managedMode string
	}
	var candidates []fallbackCandidate
	if editMode != "" && editMode != wantMode && editMode != "default" {
		candidates = append(candidates, fallbackCandidate{modeID: editMode, managedMode: "acceptEdits"})
	}
	candidates = append(candidates, fallbackCandidate{modeID: "default", managedMode: "ask"})
	for _, cand := range candidates {
		ok, err := trySetMode(cand.modeID)
		if err != nil {
			return err
		}
		if ok {
			r.emitMode(cand.managedMode)
			return nil
		}
	}
	return nil
}

func (r *Runtime) applySessionSettings(ctx context.Context, w *worker) error {
	if err := r.applySessionMode(ctx, w); err != nil {
		return err
	}
	if w == nil {
		return nil
	}
	defer func() {
		w.mu.Lock()
		w.modeSyncReady = true
		w.mu.Unlock()
	}()
	r.mu.Lock()
	cfgModel := r.config.Model
	cfgEffort := r.config.Effort
	r.mu.Unlock()

	w.mu.Lock()
	drv := w.driver
	prevAppliedModel := w.appliedModel
	w.mu.Unlock()

	if r.config.Source == "thirdParty" {
		eff := currentSessionModel(drv)
		w.mu.Lock()
		w.appliedModel = cfgModel
		w.appliedEffort = cfgEffort
		if eff != "" {
			w.effectiveModel = eff
		}
		w.mu.Unlock()
		return nil
	}
	model := cfgModel
	if model == "cli-default" {
		model = ""
	}
	if prevAppliedModel == "cli-default" {
		prevAppliedModel = ""
	}
	effort := cfgEffort
	if model == "" && effort == "" && prevAppliedModel == "" {
		eff := currentSessionModel(drv)
		if eff == "" && drv != nil && drv.SessionRaw != nil {
			eff = catalogDefaultModel(cli.ParseAcpSessionCatalog(r.config.BackendID, drv.SessionRaw))
		}
		w.mu.Lock()
		w.appliedModel = cfgModel
		w.appliedEffort = cfgEffort
		if eff != "" {
			w.effectiveModel = eff
		}
		w.mu.Unlock()
		return nil
	}
	if drv == nil || drv.Closed() {
		w.mu.Lock()
		w.appliedModel = cfgModel
		w.appliedEffort = cfgEffort
		if model != "" && model != "cli-default" {
			w.effectiveModel = model
		}
		w.mu.Unlock()
		return nil
	}
	var parsedCatalog *util.Obj
	if drv.SessionRaw != nil {
		if c := cli.ParseAcpSessionCatalog(r.config.BackendID, drv.SessionRaw); c != nil {
			if ms, ok := c.Get("models").([]any); ok && len(ms) > 0 {
				parsedCatalog = c
			}
		}
	}
	resolveModel := model
	resettingToDefault := resolveModel == "" && prevAppliedModel != ""
	if resettingToDefault {
		resolveModel = catalogDefaultModel(parsedCatalog)
	}
	ov, hasCustom := cli.ResolveAcpOverride(r.config.BackendID, parsedCatalog, resolveModel, effort)
	if !hasCustom && effort == "" {
		// 标准 ACP 未显式指定 effort 时不额外触发 session/set_config_option
		ov.Effort = ""
	}
	if ov.ModelID == "" && resolveModel != "" {
		ov.ModelID = resolveModel
	}
	if resettingToDefault && ov.ModelID == "" {
		return errors.New("cannot reset model to cli-default on warm ACP session without catalog default")
	}
	fallbackEff := currentSessionModel(drv)
	if fallbackEff == "" {
		fallbackEff = catalogDefaultModel(parsedCatalog)
	}
	if ov.ModelID != "" {
		if modelFuture := drv.SetSessionModel(ov.ModelID); modelFuture != nil {
			if _, err := awaitFuture(ctx, modelFuture); err != nil {
				return err
			}
		}
	}
	if ov.Effort != "" {
		cfgID := ov.EffortConfigID
		if cfgID == "" {
			cfgID = "reasoning_effort"
		}
		if !drv.Closed() {
			if effortFuture := drv.SetConfigOption(cfgID, ov.Effort); effortFuture != nil {
				if _, err := awaitFuture(ctx, effortFuture); err != nil {
					return err
				}
			}
		}
	}
	eff := ov.ModelID
	if eff == "" {
		eff = currentSessionModel(drv)
	}
	if eff == "" {
		eff = fallbackEff
	}
	if eff == "" {
		eff = model
	}
	w.mu.Lock()
	w.appliedModel = cfgModel
	w.appliedEffort = cfgEffort
	if eff != "" && eff != "cli-default" {
		w.effectiveModel = eff
	}
	w.mu.Unlock()
	return nil
}

func currentSessionModel(drv *drivers.AcpDriver) string {
	if drv == nil || drv.SessionRaw == nil {
		return ""
	}
	if ms := util.AsObj(drv.SessionRaw.Get("models")); ms != nil {
		if cur, ok := ms.Get("currentModelId").(string); ok && cur != "" && cur != "cli-default" {
			return cur
		}
	}
	if opts, ok := drv.SessionRaw.Get("configOptions").([]any); ok {
		for _, item := range opts {
			o := util.AsObj(item)
			if o == nil {
				continue
			}
			if util.Str(o.Get("id")) == "model" || strings.EqualFold(util.Str(o.Get("category")), "model") {
				for _, key := range []string{"currentValue", "current_value"} {
					if cur, ok := o.Get(key).(string); ok && cur != "" && cur != "cli-default" {
						return cur
					}
				}
			}
		}
	}
	return ""
}

func extractAcpResponseModel(res *util.Obj) string {
	if res == nil {
		return ""
	}
	pickModel := func(o *util.Obj) string {
		if o == nil {
			return ""
		}
		if m, ok := o.Get("model").(string); ok {
			m = strings.TrimSpace(m)
			if m != "" && m != "cli-default" {
				return m
			}
		}
		if meta := util.AsObj(o.Get("_meta")); meta != nil {
			if m, ok := meta.Get("model").(string); ok {
				m = strings.TrimSpace(m)
				if m != "" && m != "cli-default" {
					return m
				}
			}
		}
		if u := util.AsObj(o.Get("usage")); u != nil {
			if m, ok := u.Get("model").(string); ok {
				m = strings.TrimSpace(m)
				if m != "" && m != "cli-default" {
					return m
				}
			}
		}
		return ""
	}
	if raw := util.AsObj(res.Get("raw")); raw != nil {
		if m := pickModel(raw); m != "" {
			return m
		}
	}
	return pickModel(res)
}

func catalogDefaultModel(catalog *util.Obj) string {
	if catalog == nil {
		return ""
	}
	if dm := util.AsObj(catalog.Get("defaultModel")); dm != nil {
		if id, ok := dm.Get("id").(string); ok && id != "" && id != "cli-default" {
			return id
		}
	}
	return ""
}
