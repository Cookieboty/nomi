package bots

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
)

func execAgent(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	if d.Agent == nil {
		return NodeExecResult{}, fmt.Errorf("agent runner not configured")
	}
	cfg := nctx.Node.Config
	agentID, _ := configString(cfg, "agentId")
	if len(nctx.Bot.Capabilities.AllowedCustomAgents) > 0 && agentID != "" && !slices.Contains(nctx.Bot.Capabilities.AllowedCustomAgents, agentID) {
		return NodeExecResult{}, fmt.Errorf("%w: agent %q not in allowedCustomAgents", ErrActionDenied, agentID)
	}
	briefTpl, _ := configString(cfg, "brief")
	cwdTpl, _ := configString(cfg, "cwd")
	source, _ := configString(cfg, "source")
	accountID, _ := configString(cfg, "accountId")
	model, _ := configString(cfg, "model")
	reasoningEffort, _ := configString(cfg, "reasoningEffort")
	resolvedCwd := strings.TrimSpace(EvalTemplate(cwdTpl, nctx.Env))
	renderedBrief := EvalTemplate(briefTpl, nctx.Env)

	isManualClean := nctx.Run != nil && nctx.Run.TriggerKind == "manual" && !nctx.Run.TaintedFromExternal
	var triggerUserText string
	if nctx.Run != nil {
		triggerUserText = extractTriggerUserText(nctx.Run.TriggerPayload)
	}
	hasAttachments := HasAttachmentReference(triggerUserText) || HasAttachmentReference(renderedBrief)
	isoReady := d.ComputerIsolationReady != nil && d.ComputerIsolationReady()
	_, explicitNodeTools := cfg["tools"]
	tools, err := agentToolsForCapsWithIsolation(cfg, nctx.Bot.Capabilities, isManualClean, isoReady, hasAttachments)
	if err != nil {
		return NodeExecResult{}, err
	}
	botRT := nctx.Bot.EffectiveRuntime()
	effectiveRT := botRT
	driver, _ := configString(cfg, "driver")
	driver = strings.ToLower(strings.TrimSpace(driver))
	if driver == "" && isManualClean && nctx.Bot.Capabilities.DelegationEnabled() {
		if cand := strings.ToLower(strings.TrimSpace(agentID)); builtin.IsBuiltinCliID(cand) && !builtin.InteractiveOnly(cand) {
			driver = cand
		} else if botRT != nil && botRT.Kind == "cli" && builtin.IsBuiltinCliID(botRT.Cli) && !builtin.InteractiveOnly(botRT.Cli) {
			driver = botRT.Cli
		}
	}
	if builtin.IsBuiltinCliID(driver) && botRT != nil && botRT.Kind == "cli" && botRT.Cli == driver {
		if strings.TrimSpace(source) == "" {
			source = botRT.Source
		}
		if strings.TrimSpace(accountID) == "" {
			accountID = botRT.AccountID
		}
		if strings.TrimSpace(model) == "" {
			model = botRT.Model
		}
		if strings.TrimSpace(reasoningEffort) == "" {
			reasoningEffort = botRT.ReasoningEffort
		}
	}
	if driver != "" && driver != "builtin" && driver != "nomi" && !builtin.IsBuiltinCliID(driver) {
		return NodeExecResult{}, fmt.Errorf("%w: unsupported agent driver %q", ErrValidation, driver)
	}
	if driver != "" && driver != "builtin" && !isManualClean {
		if builtin.IsBuiltinCliID(driver) && !builtin.InteractiveOnly(driver) {
			if effectiveRT == nil || effectiveRT.Kind != "cli" {
				src := strings.TrimSpace(source)
				if src == "" {
					src = "official"
				}
				effectiveRT = &BotRuntimeSpec{
					Kind:            "cli",
					Cli:             driver,
					Source:          src,
					AccountID:       strings.TrimSpace(accountID),
					Model:           strings.TrimSpace(model),
					ReasoningEffort: strings.TrimSpace(reasoningEffort),
				}
			}
			// Never execute workspace delegate_to_cli on non-manual or tainted runs;
			// clear driver so AgentRunner falls back to headless read-only CLI or builtin model.
			driver = ""
		} else {
			return NodeExecResult{}, fmt.Errorf("%w: delegated driver %q denied on non-manual or tainted run", ErrActionDenied, driver)
		}
	}
	if (driver == "nomi" || (driver != "" && driver != "builtin")) && !nctx.Bot.Capabilities.DelegationEnabled() {
		return NodeExecResult{}, fmt.Errorf("%w: delegation capability disabled for driver %q", ErrActionDenied, driver)
	}
	var history []DialogueTurnSummary
	if isManualClean && isManualReplyNode(nctx.Bot, nctx.Node) {
		history = LoadRecentManualHistory(d.Store, nctx.Bot.ID, nctx.Run.ID, 6)
	}

	// S7: Resolve projectId via host core/projects when specified, validate cwd against non-empty AllowedPaths,
	// or auto-discover Nomi workspace projects only for clean manual interactive Bot turns.
	projectID, _ := configString(cfg, "projectId")
	projectID = strings.TrimSpace(projectID)
	capProjectID := strings.TrimSpace(nctx.Bot.Capabilities.ProjectID)
	if capProjectID != "" {
		if projectID != "" && projectID != capProjectID {
			return NodeExecResult{}, fmt.Errorf("%w: node projectId %q exceeds capability grant %q", ErrActionDenied, projectID, capProjectID)
		}
		projectID = capProjectID
	}

	var allowedPaths []string
	var projectsList []ProjectSummary
	var activeProj *ProjectSummary
	projectBound := false

	var computerPolicy *ComputerPolicy
	if nctx.Run != nil && !nctx.Run.TaintedFromExternal && nctx.Bot.Capabilities.ComputerAllowedForRun(isManualClean, isoReady) {
		computerPolicy = cloneComputerPolicy(nctx.Bot.Capabilities.Computer)
	}
	if (driver == "" || driver == "builtin") && projectID == "" && len(nctx.Bot.Capabilities.AllowedPaths) == 0 && resolvedCwd == "" && ((isManualClean || computerPolicy != nil) && personalOrComputerToolsOnly(tools) || (isManualClean && hasAttachments)) {
		allowedPaths = []string{}
	} else if !isManualClean && (driver == "" || driver == "builtin") && effectiveRT != nil && effectiveRT.Kind == "cli" && projectID == "" && len(nctx.Bot.Capabilities.AllowedPaths) == 0 && resolvedCwd == "" {
		allowedPaths = []string{}
	} else if projectID != "" {
		projectBound = true
		if d.ResolveProjectRoot == nil {
			return NodeExecResult{}, fmt.Errorf("%w: project root resolver unavailable for project %q", ErrActionDenied, projectID)
		}
		projRoot := strings.TrimSpace(d.ResolveProjectRoot(projectID))
		if projRoot == "" || isBroadOrSensitiveRoot(projRoot) {
			return NodeExecResult{}, fmt.Errorf("%w: unresolved or unsafe project root for %q", ErrActionDenied, projectID)
		}
		allowedPaths = []string{projRoot}
		if d.ListProjects != nil {
			for _, p := range d.ListProjects() {
				if p.ID != projectID {
					continue
				}
				cp := p
				activeProj = &cp
				for _, extra := range p.Folders {
					if extra != "" && !isBroadOrSensitiveRoot(extra) && !slices.Contains(allowedPaths, extra) {
						allowedPaths = append(allowedPaths, extra)
					}
				}
				break
			}
		}
		if resolvedCwd == "" {
			resolvedCwd = projRoot
		} else if !isPathWithinAllowed(resolvedCwd, allowedPaths) {
			return NodeExecResult{}, fmt.Errorf("%w: cwd %q outside project root", ErrActionDenied, resolvedCwd)
		}
		if len(nctx.Bot.Capabilities.AllowedPaths) > 0 && !isPathWithinAllowed(resolvedCwd, nctx.Bot.Capabilities.AllowedPaths) {
			return NodeExecResult{}, fmt.Errorf("%w: cwd %q outside capability allowedPaths", ErrActionDenied, resolvedCwd)
		}
	} else if len(nctx.Bot.Capabilities.AllowedPaths) > 0 {
		if resolvedCwd == "" {
			resolvedCwd = strings.TrimSpace(nctx.Bot.Capabilities.AllowedPaths[0])
		}
		if resolvedCwd == "" || !isPathWithinAllowed(resolvedCwd, nctx.Bot.Capabilities.AllowedPaths) {
			return NodeExecResult{}, fmt.Errorf("%w: cwd %q outside allowedPaths", ErrActionDenied, resolvedCwd)
		}
		allowedPaths = slices.Clone(nctx.Bot.Capabilities.AllowedPaths)
	} else if isManualClean && d.ListProjects != nil {
		currentText := extractTriggerUserText(nctx.Run.TriggerPayload)
		if currentText == "" && strings.TrimSpace(renderedBrief) != "" {
			currentText = renderedBrief
		}
		allowSingleFallback := driver != "" && driver != "builtin"
		scope := resolveManualProjectScopeWithOpts(nctx.Bot, cfg, currentText, history, resolvedCwd, d, allowSingleFallback)
		if len(scope.AllowedPaths) == 0 {
			if builtin.IsBuiltinCliID(driver) {
				allowedPaths = []string{}
			} else {
				return NodeExecResult{}, fmt.Errorf("%w: agent requires non-empty projectId or allowedPaths", ErrActionDenied)
			}
		} else {
			if resolvedCwd != "" && !isPathWithinAllowed(resolvedCwd, scope.AllowedPaths) {
				return NodeExecResult{}, fmt.Errorf("%w: cwd %q outside discovered projects", ErrActionDenied, resolvedCwd)
			}
			allowedPaths = scope.AllowedPaths
			projectsList = scope.Projects
			activeProj = scope.Active
			projectID = scope.ProjectID
			resolvedCwd = scope.Cwd
		}
	} else {
		return NodeExecResult{}, fmt.Errorf("%w: agent requires non-empty projectId or allowedPaths", ErrActionDenied)
	}

	if resolvedCwd != "" && isBroadOrSensitiveRoot(resolvedCwd) {
		return NodeExecResult{}, fmt.Errorf("%w: unsafe cwd root %q", ErrActionDenied, resolvedCwd)
	}

	// Step-level allowedPaths narrowing: must remain strictly inside parent authorized paths.
	nodeDeclaredPaths := configStringSlice(cfg, "allowedPaths")
	var relAllowedPaths []string
	if len(nodeDeclaredPaths) > 0 {
		narrowBase := resolvedCwd
		if narrowBase == "" && len(allowedPaths) > 0 {
			narrowBase = allowedPaths[0]
		}
		var nErr error
		allowedPaths, relAllowedPaths, nErr = narrowNodeAllowedPaths(narrowBase, allowedPaths, nodeDeclaredPaths)
		if nErr != nil {
			return NodeExecResult{}, nErr
		}
	}

	// Cross-agent review_of context injection.
	if reviewTargets := configStringSlice(cfg, "reviewOf"); len(reviewTargets) > 0 {
		if ctxBlock := buildReviewOfContext(reviewTargets, nctx.Env); ctxBlock != "" {
			renderedBrief = strings.TrimSpace(renderedBrief) + ctxBlock
		}
	}

	// Optional isolated Git worktree for this workflow agent step.
	useWorktree, _ := cfg["worktree"].(bool)
	var wtHandle *WorktreeHandle
	if useWorktree && d.WorktreeIsolator != nil && resolvedCwd != "" {
		h, wtErr := d.WorktreeIsolator.Create(nctx.Run.ID, nctx.Node.ID, resolvedCwd)
		if wtErr != nil {
			return NodeExecResult{}, fmt.Errorf("create workflow worktree: %w", wtErr)
		}
		wtHandle = &h
		resolvedCwd = h.Path
		if len(relAllowedPaths) > 0 {
			remapped := make([]string, 0, len(relAllowedPaths))
			for _, rel := range relAllowedPaths {
				remapped = append(remapped, filepath.Join(h.Path, filepath.FromSlash(rel)))
			}
			allowedPaths = remapped
		} else {
			allowedPaths = []string{h.Path}
		}
	}

	triggerKind := ""
	if nctx.Run != nil {
		triggerKind = nctx.Run.TriggerKind
	}
	var defaultBrowserTools []string
	if isManualClean && !explicitNodeTools {
		for _, name := range BuiltinBrowserToolNames {
			if nctx.Bot.Capabilities.BrowserToolGranted(name) {
				defaultBrowserTools = append(defaultBrowserTools, name)
			}
		}
	}
	hasScope := len(allowedPaths) > 0 || len(projectsList) > 0
	resp, err := d.Agent(ctx, AgentRequest{
		BotID:                 nctx.Bot.ID,
		BotName:               nctx.Bot.Name,
		RunID:                 nctx.Run.ID,
		NodeID:                nctx.Node.ID,
		Attempt:               nctx.Attempt,
		PriorTrace:            nctx.PriorTrace,
		TriggerKind:           triggerKind,
		Runtime:               effectiveRT,
		AgentID:               agentID,
		Driver:                driver,
		Source:                strings.TrimSpace(source),
		AccountID:             strings.TrimSpace(accountID),
		Model:                 model,
		ReasoningEffort:       strings.TrimSpace(reasoningEffort),
		Brief:                 renderedBrief,
		ProjectID:             projectID,
		Cwd:                   resolvedCwd,
		Tools:                 tools,
		DefaultBrowserTools:   defaultBrowserTools,
		ExplicitNodeTools:     explicitNodeTools,
		AllowedPaths:          allowedPaths,
		Projects:              projectsList,
		ActiveProject:         activeProj,
		ProjectBound:          projectBound,
		History:               history,
		EnableProjectTools:    hasScope && nctx.Bot.Capabilities.ProjectOpsEnabled(),
		EnableDelegationTools: isManualClean && hasScope && nctx.Bot.Capabilities.DelegationEnabled(),
		Computer:              computerPolicy,
		Tainted:               nctx.Run.TaintedFromExternal,
		HasAttachments:        hasAttachments,
	})
	if err != nil {
		var partialOut any
		if strings.TrimSpace(resp.Summary) != "" {
			partialOut = map[string]any{"summary": resp.Summary}
		}
		return NodeExecResult{Output: partialOut, Trace: resp.Trace, Usage: resp.Usage}, err
	}
	outMap := map[string]any{
		"summary":   resp.Summary,
		"artifacts": resp.Artifacts,
		"data":      resp.Data,
	}
	if wtHandle != nil && d.WorktreeIsolator != nil {
		if wtSum, iErr := d.WorktreeIsolator.Inspect(*wtHandle); iErr == nil {
			if pErr := checkChangedFilesWithin(wtSum.ChangedFiles, relAllowedPaths); pErr != nil {
				_ = d.WorktreeIsolator.Cleanup(*wtHandle)
				return NodeExecResult{}, pErr
			}
			outMap["worktree"] = wtSum
		}
	}
	return NodeExecResult{
		Output: outMap,
		Trace:  resp.Trace,
		Usage:  resp.Usage,
	}, nil
}

// resolveRealPath resolves symlinks even when trailing segments of candidate do not exist yet.
func resolveRealPath(p string) (string, bool) {
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return "", false
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, true
	}
	// Walk upward until an existing ancestor can be symlink-resolved, then rejoin remaining suffix.
	cur := abs
	var suffix []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		if realParent, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{realParent}, suffix...)
			return filepath.Join(parts...), true
		}
		cur = parent
	}
}

func isBroadOrSensitiveRoot(p string) bool {
	realP, ok := resolveRealPath(p)
	if !ok {
		return true
	}
	clean := filepath.Clean(realP)
	if clean == "/" || clean == "." {
		return true
	}
	if vol := filepath.VolumeName(clean); vol != "" && clean == vol+string(filepath.Separator) {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if realHome, ok := resolveRealPath(home); ok {
			rh := filepath.Clean(realHome)
			if strings.EqualFold(clean, rh) {
				return true
			}
			for _, sub := range []string{"Desktop", "Documents", "Downloads", "Library", "OneDrive", "Pictures"} {
				if strings.EqualFold(clean, filepath.Join(rh, sub)) {
					return true
				}
			}
			sep := string(filepath.Separator)
			for _, sens := range []string{".ssh", ".gnupg", ".aws", ".kube"} {
				sb := filepath.Join(rh, sens)
				if strings.EqualFold(clean, sb) || strings.HasPrefix(strings.ToLower(clean), strings.ToLower(sb+sep)) {
					return true
				}
			}
		}
	}
	exactBlocked := []string{"/var", "/private/var", "/tmp", "/private/tmp", "/Users", "/home", "/Applications", "/Volumes", "/opt", "/root"}
	if runtime.GOOS == "windows" {
		exactBlocked = append(exactBlocked, `C:\Users`, `C:\ProgramData`)
	}
	for _, b := range exactBlocked {
		if strings.EqualFold(clean, filepath.Clean(b)) {
			return true
		}
	}
	treeBlocked := []string{"/etc", "/private/etc", "/usr", "/bin", "/sbin", "/System", "/Library", "/proc", "/sys", "/dev"}
	if runtime.GOOS == "windows" {
		treeBlocked = append(treeBlocked, `C:\Windows`, `C:\Program Files`, `C:\Program Files (x86)`)
	}
	sep := string(filepath.Separator)
	for _, b := range treeBlocked {
		nb := filepath.Clean(b)
		if strings.EqualFold(clean, nb) || strings.HasPrefix(strings.ToLower(clean), strings.ToLower(nb+sep)) {
			return true
		}
	}
	return false
}

func isPathWithinAllowed(candidate string, allowed []string) bool {
	realCand, ok := resolveRealPath(candidate)
	if !ok || isBroadOrSensitiveRoot(realCand) {
		return false
	}
	for _, base := range allowed {
		realBase, ok := resolveRealPath(base)
		if !ok || isBroadOrSensitiveRoot(realBase) {
			continue
		}
		rel, err := filepath.Rel(realBase, realCand)
		if err != nil {
			continue
		}
		if rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)) {
			return true
		}
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			if strings.EqualFold(realCand, realBase) || strings.HasPrefix(strings.ToLower(realCand), strings.ToLower(realBase+string(filepath.Separator))) {
				return true
			}
		}
	}
	return false
}

// IsPersonalTool identifies tools requiring explicit grants on clean manual runs.
func IsPersonalTool(name string) bool {
	switch name {
	case "office_create", "kb_search", "memory_search", "reminder_list", "reminder_create", "reminder_cancel", "reminder_snooze", "browser_open", "browser_read", "browser_scroll", "browser_click", "browser_type", "browser_close":
		return true
	}
	return false
}
func personalOrComputerToolsOnly(names []string) bool {
	for _, name := range names {
		if !IsPersonalTool(name) && !IsComputerTool(name) {
			return false
		}
	}
	return len(names) > 0
}
func agentTools(cfg map[string]any, grants []string) ([]string, error) {
	return agentToolsForCapsWithIsolation(cfg, CapabilityGrant{AllowedTools: grants}, true, false)
}

func agentToolsForCaps(cfg map[string]any, caps CapabilityGrant, isManualClean bool) ([]string, error) {
	return agentToolsForCapsWithIsolation(cfg, caps, isManualClean, false)
}

func agentToolsForCapsWithIsolation(cfg map[string]any, caps CapabilityGrant, isManualClean, isoReady bool, allowAttachments ...bool) ([]string, error) {
	canReadAttachments := isManualClean && len(allowAttachments) > 0 && allowAttachments[0]
	personalGrants, nonPersonalGrants := SplitCapabilityTools(caps.AllowedTools)
	computerGrants := caps.AllowedComputerTools(isManualClean, isoReady)
	raw, ok := cfg["tools"]
	if !ok {
		out := append([]string(nil), nonPersonalGrants...)
		if isManualClean {
			for _, p := range personalGrants {
				out = append(out, p)
			}
		}
		for _, name := range computerGrants {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
		return out, nil
	}
	names := []string{}
	switch values := raw.(type) {
	case []string:
		names = append(names, values...)
	case []any:
		for _, v := range values {
			name, ok := v.(string)
			if !ok {
				return nil, ErrActionDenied
			}
			names = append(names, name)
		}
	default:
		return nil, ErrActionDenied
	}
	for _, name := range names {
		if IsComputerTool(name) {
			if !slices.Contains(computerGrants, name) {
				return nil, fmt.Errorf("%w: computer tool %q not enabled", ErrActionDenied, name)
			}
			continue
		}
		if IsPersonalTool(name) {
			if !isManualClean || !slices.Contains(personalGrants, name) {
				return nil, fmt.Errorf("%w: tool %q not in allowedTools", ErrActionDenied, name)
			}
			continue
		}
		if IsDelegationTool(name) && (!isManualClean || !caps.DelegationEnabled()) {
			return nil, fmt.Errorf("%w: delegation tool %q disabled", ErrActionDenied, name)
		}
		if IsProjectTool(name) && !caps.ProjectOpsEnabled() && !(canReadAttachments && IsAttachmentReadTool(name)) {
			return nil, fmt.Errorf("%w: project tool %q disabled", ErrActionDenied, name)
		}
		if len(nonPersonalGrants) > 0 && !slices.Contains(nonPersonalGrants, name) {
			return nil, fmt.Errorf("%w: tool %q not in allowedTools", ErrActionDenied, name)
		}
	}
	return names, nil
}
