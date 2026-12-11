package bots

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
	resolvedCwd := strings.TrimSpace(EvalTemplate(cwdTpl, nctx.Env))

	// S7: Resolve projectId via host core/projects when specified, or validate cwd against non-empty AllowedPaths.
	projectID, _ := configString(cfg, "projectId")
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		projectID = strings.TrimSpace(nctx.Bot.Capabilities.ProjectID)
	}

	var allowedPaths []string
	if projectID != "" {
		if d.ResolveProjectRoot == nil {
			return NodeExecResult{}, fmt.Errorf("%w: project root resolver unavailable for project %q", ErrActionDenied, projectID)
		}
		projRoot := strings.TrimSpace(d.ResolveProjectRoot(projectID))
		if projRoot == "" || isBroadOrSensitiveRoot(projRoot) {
			return NodeExecResult{}, fmt.Errorf("%w: unresolved or unsafe project root for %q", ErrActionDenied, projectID)
		}
		if resolvedCwd == "" {
			resolvedCwd = projRoot
		} else if !isPathWithinAllowed(resolvedCwd, []string{projRoot}) {
			return NodeExecResult{}, fmt.Errorf("%w: cwd %q outside project root", ErrActionDenied, resolvedCwd)
		}
		allowedPaths = []string{projRoot}
	} else if len(nctx.Bot.Capabilities.AllowedPaths) == 0 {
		return NodeExecResult{}, fmt.Errorf("%w: agent requires non-empty projectId or allowedPaths", ErrActionDenied)
	} else {
		if resolvedCwd == "" {
			resolvedCwd = strings.TrimSpace(nctx.Bot.Capabilities.AllowedPaths[0])
		}
		if resolvedCwd == "" || !isPathWithinAllowed(resolvedCwd, nctx.Bot.Capabilities.AllowedPaths) {
			return NodeExecResult{}, fmt.Errorf("%w: cwd %q outside allowedPaths", ErrActionDenied, resolvedCwd)
		}
		allowedPaths = slices.Clone(nctx.Bot.Capabilities.AllowedPaths)
	}

	if resolvedCwd != "" && isBroadOrSensitiveRoot(resolvedCwd) {
		return NodeExecResult{}, fmt.Errorf("%w: unsafe cwd root %q", ErrActionDenied, resolvedCwd)
	}

	var tools []string
	if rawTools, ok := cfg["tools"].([]any); ok {
		tools = make([]string, 0, len(rawTools))
		for _, t := range rawTools {
			ts := fmt.Sprint(t)
			if len(nctx.Bot.Capabilities.AllowedTools) > 0 && !slices.Contains(nctx.Bot.Capabilities.AllowedTools, ts) {
				return NodeExecResult{}, fmt.Errorf("%w: tool %q not in allowedTools", ErrActionDenied, ts)
			}
			tools = append(tools, ts)
		}
	} else if len(nctx.Bot.Capabilities.AllowedTools) > 0 {
		tools = slices.Clone(nctx.Bot.Capabilities.AllowedTools)
	}

	resp, err := d.Agent(ctx, AgentRequest{
		BotID:        nctx.Bot.ID,
		RunID:        nctx.Run.ID,
		NodeID:       nctx.Node.ID,
		AgentID:      agentID,
		Brief:        EvalTemplate(briefTpl, nctx.Env),
		Cwd:          resolvedCwd,
		Tools:        tools,
		AllowedPaths: allowedPaths,
		Tainted:      nctx.Run.TaintedFromExternal,
	})
	if err != nil {
		return NodeExecResult{}, err
	}
	return NodeExecResult{
		Output: map[string]any{
			"summary":   resp.Summary,
			"artifacts": resp.Artifacts,
			"data":      resp.Data,
		},
		Usage: resp.Usage,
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
		if realHome, ok := resolveRealPath(home); ok && clean == filepath.Clean(realHome) {
			return true
		}
	}
	exactBlocked := []string{"/var", "/private/var", "/tmp", "/private/tmp"}
	for _, b := range exactBlocked {
		if clean == b {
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
	}
	return false
}
