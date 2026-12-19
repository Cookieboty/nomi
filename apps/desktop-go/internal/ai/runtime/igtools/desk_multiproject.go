package igtools

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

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
	raw = strings.TrimSpace(raw)
	if raw == "" || ws.Empty() {
		return false
	}
	if !filepath.IsAbs(raw) && !strings.HasPrefix(raw, "~") && ws.Primary != "" {
		raw = filepath.Join(ws.Primary, raw)
	}
	clean := canonicalForPrefix(raw)
	for _, root := range ws.Roots() {
		if root == "" {
			continue
		}
		base := canonicalForPrefix(root)
		rel, err := filepath.Rel(base, clean)
		if err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))) {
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
		rawStr = strings.TrimSpace(s)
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
				if rebased != "" {
					return rebased, nil
				}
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
	if rawPath == "" || wt == "" {
		return rawPath
	}
	if !filepath.IsAbs(rawPath) && !strings.HasPrefix(rawPath, "~") {
		return filepath.Join(wt, rawPath)
	}
	if ws == nil || ws.Primary == "" {
		return rawPath
	}
	cleanRaw := canonicalForPrefix(rawPath)
	cleanWT := canonicalForPrefix(wt)
	if strings.EqualFold(cleanRaw, cleanWT) || strings.HasPrefix(strings.ToLower(cleanRaw), strings.ToLower(cleanWT+string(filepath.Separator))) {
		return rawPath
	}
	for _, root := range ws.Roots() {
		if root == "" {
			continue
		}
		cleanRoot := canonicalForPrefix(root)
		rel, err := filepath.Rel(cleanRoot, cleanRaw)
		if err != nil && !strings.EqualFold(cleanRoot, root) {
			rel, err = filepath.Rel(filepath.Clean(root), filepath.Clean(rawPath))
		}
		if err == nil && rel != "" && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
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
	cleanReal := filepath.Clean(real)
	for _, wt := range prov.ActiveWorktrees() {
		if wt == "" {
			continue
		}
		cleanWT := filepath.Clean(wt)
		if rel, err := filepath.Rel(cleanWT, cleanReal); err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))) {
			return true
		}
	}
	return false
}

func (k *deskKit) resolveWorkspaceRunTarget(ctx context.Context, reqProj, reqCwd string, ec tools.ExecContext) (desktop.Workspace, string, error) {
	reqProj = strings.TrimSpace(reqProj)
	reqCwd = strings.TrimSpace(reqCwd)
	defaultProj := strings.TrimSpace(ec.ProjectID)
	projStr := reqProj
	if projStr == "" && reqCwd != "" {
		projStr = k.projectForCwd(ctx, reqCwd, defaultProj)
		if projStr == "" {
			if prov, ok := desktop.ProvenanceFrom(ctx); ok && len(prov.AllowedProjectIDs) > 0 {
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
		wt, err := prov.EnsureWriteScope(ctx, "workspace_run", projStr, reqCwd)
		if err != nil {
			return desktop.Workspace{}, "", toolErr("outside_scope", err.Error())
		}
		if wt != "" && !slices.Contains(ws.Extra, wt) && !strings.EqualFold(ws.Primary, wt) {
			ws.Extra = append(ws.Extra, wt)
		}
	}
	runCwd := ws.Primary
	if reqCwd != "" {
		g, err := k.guard(ctx, reqCwd, "read", false, ws)
		if err != nil {
			return desktop.Workspace{}, "", err
		}
		runCwd = g.Real
	}
	if prov, ok := desktop.ProvenanceFrom(ctx); ok && prov.WorktreeFor != nil {
		if wt := strings.TrimSpace(prov.WorktreeFor(projStr)); wt != "" {
			if reqCwd == "" {
				runCwd = wt
			} else {
				runCwd = rebasePathIntoWorktree(runCwd, &ws, wt)
			}
		}
	}
	return ws, runCwd, nil
}
