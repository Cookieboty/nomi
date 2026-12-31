package igtools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

func expandUserHome(raw string) string {
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if raw == "~" {
				return home
			}
			return filepath.Join(home, raw[2:])
		}
	}
	return raw
}

func findGitRootDir(start string) string {
	dir := canonicalForPrefix(start)
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		dir = filepath.Dir(dir)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func (k *deskKit) workspaceWithProvenance(ctx context.Context, proj any) desktop.Workspace {
	ws := k.d.Broker.WorkspaceOfContext(ctx, proj)
	prov, ok := desktop.ProvenanceFrom(ctx)
	if !ok || prov.ActiveWorktrees == nil {
		return ws
	}
	for _, wt := range prov.ActiveWorktrees() {
		wt = strings.TrimSpace(wt)
		if wt != "" && !slices.Contains(ws.Extra, wt) && !strings.EqualFold(ws.Primary, wt) {
			ws.Extra = append(ws.Extra, wt)
		}
	}
	return ws
}

func (k *deskKit) workspaceForProject(ctx context.Context, projectID string) desktop.Workspace {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return k.workspaceWithProvenance(ctx, nil)
	}
	ws := k.d.Broker.WorkspaceOfContext(ctx, projectID)
	if prov, ok := desktop.ProvenanceFrom(ctx); ok && prov.WorktreeFor != nil {
		if wt := strings.TrimSpace(prov.WorktreeFor(projectID)); wt != "" && !slices.Contains(ws.Extra, wt) && !strings.EqualFold(ws.Primary, wt) {
			ws.Extra = append(ws.Extra, wt)
		}
	}
	return ws
}

func workspaceContainsPath(ws desktop.Workspace, raw string) bool {
	if isSSHWorkspace(ws) {
		raw = strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
		if raw == "" {
			return false
		}
		target := raw
		if !sshremote.IsURI(raw) {
			if p, err := sshremote.ParseURI(ws.Primary); err == nil {
				if u, err := sshremote.FormatURI(p.Host, p.User, p.Port, raw); err == nil {
					target = u
				}
			}
		}
		for _, root := range ws.Roots() {
			if sshremote.InsideURI(target, root) {
				return true
			}
		}
		return false
	}
	raw = expandUserHome(strings.TrimSpace(raw))
	if raw == "" || ws.Empty() {
		return false
	}
	if !filepath.IsAbs(raw) && ws.Primary != "" {
		raw = filepath.Join(ws.Primary, raw)
	}
	clean := canonicalForPrefix(raw)
	plat := desktop.Platform()
	for _, root := range ws.Roots() {
		if root == "" {
			continue
		}
		if desktop.IsInside(clean, canonicalForPrefix(root), plat) {
			return true
		}
	}
	return false
}

func (k *deskKit) projectForCwd(ctx context.Context, cwd, fallback string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return strings.TrimSpace(fallback)
	}
	var candidates []string
	if fallback = strings.TrimSpace(fallback); fallback != "" {
		candidates = append(candidates, fallback)
	}
	if prov, ok := desktop.ProvenanceFrom(ctx); ok {
		for _, id := range prov.AllowedProjectIDs {
			id = strings.TrimSpace(id)
			if id != "" && !slices.Contains(candidates, id) {
				candidates = append(candidates, id)
			}
		}
	}
	for _, id := range candidates {
		if workspaceContainsPath(k.workspaceForProject(ctx, id), cwd) {
			return id
		}
	}
	return ""
}

func scratchDirFromContext(ctx context.Context) string {
	if prov, ok := desktop.ProvenanceFrom(ctx); ok && strings.TrimSpace(prov.ScratchDir) != "" {
		return strings.TrimSpace(prov.ScratchDir)
	}
	if bg := desktop.BackgroundFrom(ctx); bg != nil {
		return bg.TaskScratchDir()
	}
	return ""
}

func (k *deskKit) prepareWritePath(ctx context.Context, p any, need string, ws *desktop.Workspace) (any, error) {
	if need != "write" {
		return p, nil
	}
	prov, ok := desktop.ProvenanceFrom(ctx)
	if !ok {
		return p, nil
	}
	rawStr := ""
	if s, ok := p.(string); ok {
		rawStr = expandUserHome(strings.TrimSpace(s))
	}
	if scratch := scratchDirFromContext(ctx); scratch != "" && rawStr != "" {
		candidate := rawStr
		if !filepath.IsAbs(candidate) && ws != nil && ws.Primary != "" {
			candidate = filepath.Join(ws.Primary, candidate)
		}
		if desktop.IsInside(canonicalForPrefix(candidate), canonicalForPrefix(scratch), desktop.Platform()) {
			return candidate, nil
		}
	}
	if prov.EnsureWriteScope != nil {
		projID := ""
		if ws != nil {
			projID = ws.ProjectID
		}
		wt, err := prov.EnsureWriteScope(ctx, "fs_write", projID, rawStr)
		if err != nil {
			return nil, toolErr("outside_scope", err.Error())
		}
		if wt != "" {
			if ws != nil && !slices.Contains(ws.Extra, wt) && !strings.EqualFold(ws.Primary, wt) {
				ws.Extra = append(ws.Extra, wt)
			}
			if rawStr != "" {
				rebased := rebasePathIntoWorktree(rawStr, ws, wt)
				if rebased == "" || !desktop.IsInside(canonicalForPrefix(rebased), canonicalForPrefix(wt), desktop.Platform()) {
					return nil, toolErr("outside_scope", "无法将写入路径重定位到隔离工作树")
				}
				return rebased, nil
			}
		}
	}
	return p, nil
}

func canonicalForPrefix(raw string) string {
	clean := filepath.Clean(raw)
	if eval, err := filepath.EvalSymlinks(clean); err == nil {
		return eval
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if eval, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{eval}, tail...)
			return filepath.Join(parts...)
		}
	}
}

func rebasePathIntoWorktree(rawPath string, ws *desktop.Workspace, wt string) string {
	rawPath = expandUserHome(strings.TrimSpace(rawPath))
	if rawPath == "" || wt == "" {
		return rawPath
	}
	if !filepath.IsAbs(rawPath) {
		if ws != nil && ws.Primary != "" {
			rawPath = filepath.Join(ws.Primary, rawPath)
		} else {
			return filepath.Join(wt, rawPath)
		}
	}
	cleanRaw := canonicalForPrefix(rawPath)
	cleanWT := canonicalForPrefix(wt)
	plat := desktop.Platform()
	if desktop.IsInside(cleanRaw, cleanWT, plat) {
		return rawPath
	}
	// Worktrees always check out the git root, so rebase relative to the target file's
	// git root first (handles both monorepo subdirectories and multi-project writes
	// where ws.Primary points at another allowed repo).
	if ws != nil && ws.Primary != "" {
		if gitRoot := findGitRootDir(ws.Primary); gitRoot != "" && desktop.IsInside(cleanRaw, gitRoot, plat) {
			if rel, err := filepath.Rel(gitRoot, cleanRaw); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
				return filepath.Join(wt, rel)
			}
		}
		cleanRoot := canonicalForPrefix(ws.Primary)
		if desktop.IsInside(cleanRaw, cleanRoot, plat) {
			if rel, err := filepath.Rel(cleanRoot, cleanRaw); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
				return filepath.Join(wt, rel)
			}
		}
	}
	if gitRoot := findGitRootDir(cleanRaw); gitRoot != "" && desktop.IsInside(cleanRaw, gitRoot, plat) {
		if rel, err := filepath.Rel(gitRoot, cleanRaw); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			return filepath.Join(wt, rel)
		}
	}
	return rawPath
}

func withinActiveWorktrees(ctx context.Context, real string) bool {
	prov, ok := desktop.ProvenanceFrom(ctx)
	if !ok || prov.ActiveWorktrees == nil {
		return false
	}
	cleanReal := canonicalForPrefix(real)
	plat := desktop.Platform()
	for _, wt := range prov.ActiveWorktrees() {
		if wt == "" {
			continue
		}
		if desktop.IsInside(cleanReal, canonicalForPrefix(wt), plat) {
			return true
		}
	}
	return false
}

func (k *deskKit) resolveWorkspaceRunTarget(ctx context.Context, reqProj, reqCwd string, ec tools.ExecContext) (desktop.Workspace, string, error) {
	return k.resolveWorkspaceRunTargetForCmd(ctx, reqProj, reqCwd, "", ec)
}

func (k *deskKit) resolveWorkspaceRunTargetForCmd(ctx context.Context, reqProj, reqCwd, cmd string, ec tools.ExecContext) (desktop.Workspace, string, error) {
	reqProj = strings.TrimSpace(reqProj)
	reqCwd = strings.TrimSpace(reqCwd)
	defaultProj := strings.TrimSpace(ec.ProjectID)
	scratch := scratchDirFromContext(ctx)
	if reqProj == "" && scratch != "" {
		if reqCwd != "" {
			exp := expandUserHome(reqCwd)
			candidateCwd := exp
			if !filepath.IsAbs(candidateCwd) {
				candidateCwd = filepath.Join(scratch, candidateCwd)
			}
			if desktop.IsInside(canonicalForPrefix(candidateCwd), canonicalForPrefix(scratch), desktop.Platform()) {
				g, err := k.guard(ctx, candidateCwd, "read", false, desktop.Workspace{Primary: scratch})
				if err != nil {
					return desktop.Workspace{}, "", err
				}
				return desktop.Workspace{Primary: scratch}, g.Real, nil
			}
		} else if defaultProj == "" {
			g, err := k.guard(ctx, scratch, "read", false, desktop.Workspace{Primary: scratch})
			if err != nil {
				return desktop.Workspace{}, "", err
			}
			return desktop.Workspace{Primary: scratch}, g.Real, nil
		}
	}
	projStr := reqProj
	if projStr == "" && reqCwd != "" {
		projStr = k.projectForCwd(ctx, reqCwd, defaultProj)
		if projStr == "" {
			exp := expandUserHome(reqCwd)
			if filepath.IsAbs(exp) && k.d.Broker != nil {
				if g := k.d.Broker.Guard(exp, "read", false); g.OK && k.d.Broker.WithinTaskPaths(ctx, g.Real) {
					return desktop.Workspace{Primary: g.Real}, g.Real, nil
				}
			}
			if prov, ok := desktop.ProvenanceFrom(ctx); ok && prov.AllowedProjectIDs != nil {
				return desktop.Workspace{}, "", toolErr("cwd_outside_workspace", "工作目录不属于当前允许的任何项目")
			}
			ws := k.workspaceWithProvenance(ctx, nil)
			if ws.Empty() || !workspaceContainsPath(ws, reqCwd) {
				return desktop.Workspace{}, "", toolErr("cwd_outside_workspace", "工作目录不属于当前允许的任何项目")
			}
			projStr = ws.ProjectID
		}
	}
	if projStr == "" {
		projStr = defaultProj
	}
	if prov, ok := desktop.ProvenanceFrom(ctx); ok && !prov.AllowsProject(projStr) {
		return desktop.Workspace{}, "", toolErr("outside_scope", fmt.Sprintf("项目 %q 不在当前允许的项目范围内", projStr))
	}
	ws := k.workspaceForProject(ctx, projStr)
	if ws.Empty() {
		return ws, "", toolErr("no_workspace", "这次对话没有可用的项目（没选，或者项目的主文件夹不在了 / 不再被允许），不能执行命令")
	}
	if projStr == "" {
		projStr = ws.ProjectID
	}
	if prov, ok := desktop.ProvenanceFrom(ctx); ok && prov.EnsureWriteScope != nil {
		hasExistingWT := prov.WorktreeFor != nil && strings.TrimSpace(prov.WorktreeFor(projStr)) != ""
		if !desktop.IsWeakCommand(cmd) || hasExistingWT {
			wt, err := prov.EnsureWriteScope(ctx, "workspace_run", projStr, reqCwd)
			if err != nil {
				return desktop.Workspace{}, "", toolErr("outside_scope", err.Error())
			}
			if wt != "" && !slices.Contains(ws.Extra, wt) && !strings.EqualFold(ws.Primary, wt) {
				ws.Extra = append(ws.Extra, wt)
			}
		}
	}
	runCwd := ws.Primary
	if isSSHWorkspace(ws) {
		if reqCwd != "" {
			_, uri, _, err := k.resolveRemotePath(ws, reqCwd)
			if err != nil {
				return desktop.Workspace{}, "", err
			}
			runCwd = uri
		}
		return ws, runCwd, nil
	}
	if reqCwd != "" {
		g, err := k.guard(ctx, reqCwd, "read", false, ws)
		if err != nil {
			return desktop.Workspace{}, "", err
		}
		runCwd = g.Real
	}
	if prov, ok := desktop.ProvenanceFrom(ctx); ok && prov.WorktreeFor != nil {
		if wt := strings.TrimSpace(prov.WorktreeFor(projStr)); wt != "" {
			runCwd = rebasePathIntoWorktree(runCwd, &ws, wt)
		}
	}
	return ws, runCwd, nil
}
