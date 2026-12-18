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
	var proj any = k.project(ec)
	projStr := strings.TrimSpace(ec.ProjectID)
	if reqProj = strings.TrimSpace(reqProj); reqProj != "" {
		if prov, ok := desktop.ProvenanceFrom(ctx); ok && !prov.AllowsProject(reqProj) {
			return desktop.Workspace{}, "", toolErr("outside_scope", fmt.Sprintf("项目 %q 不在当前允许的项目范围内", reqProj))
		}
		proj = reqProj
		projStr = reqProj
	}
	ws := k.workspaceWithProvenance(ctx, proj)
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
	if prov, ok := desktop.ProvenanceFrom(ctx); ok && prov.WorktreeFor != nil {
		if wt := strings.TrimSpace(prov.WorktreeFor(projStr)); wt != "" {
			runCwd = wt
		}
	}
	if reqCwd = strings.TrimSpace(reqCwd); reqCwd != "" {
		g, err := k.guard(ctx, reqCwd, "read", false, ws)
		if err != nil {
			return desktop.Workspace{}, "", err
		}
		runCwd = g.Real
		if prov, ok := desktop.ProvenanceFrom(ctx); ok && prov.WorktreeFor != nil {
			if wt := strings.TrimSpace(prov.WorktreeFor(projStr)); wt != "" {
				rebased := rebasePathIntoWorktree(runCwd, &ws, wt)
				if rebased != "" {
					runCwd = rebased
				}
			}
		}
	}
	return ws, runCwd, nil
}
