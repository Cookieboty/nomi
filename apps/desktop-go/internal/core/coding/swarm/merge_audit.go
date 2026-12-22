package swarm

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func normalizeRepoPath(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(abs)
}

func runGitReadOnly(ctx context.Context, dir string, args ...string) (string, error) {
	rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(rctx, "git", append([]string{"-C", dir}, args...)...)
	procbox.HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// scanUnmergedSubrepos 在主工作区及直接一级子目录中查找未跟踪的 git worktree 或未合入 HEAD 的分支，
// 用于在 worktree 降级为 inherit 时避免 swarm_merge 静默假成功。
func scanUnmergedSubrepos(ctx context.Context, mainCwd string, trackedWorktrees map[string]bool) []string {
	if strings.TrimSpace(mainCwd) == "" {
		return nil
	}
	normTracked := map[string]bool{}
	for p := range trackedWorktrees {
		if n := normalizeRepoPath(p); n != "" {
			normTracked[n] = true
		}
	}

	candidates := []string{mainCwd}
	if entries, err := os.ReadDir(mainCwd); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			name := ent.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "dist" || name == "build" {
				continue
			}
			candidates = append(candidates, filepath.Join(mainCwd, name))
		}
	}

	var hints []string
	seenRepo := map[string]bool{}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			continue
		}
		normDir := normalizeRepoPath(dir)
		if normDir == "" || seenRepo[normDir] {
			continue
		}
		seenRepo[normDir] = true
		label := "."
		if rel, err := filepath.Rel(mainCwd, dir); err == nil && rel != "." && rel != "" {
			label = filepath.ToSlash(rel) + "/"
		}

		if wtOut, err := runGitReadOnly(ctx, dir, "worktree", "list", "--porcelain"); err == nil {
			var extraWTs []string
			for _, line := range strings.Split(wtOut, "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(line, "worktree ") {
					continue
				}
				wt := normalizeRepoPath(strings.TrimSpace(strings.TrimPrefix(line, "worktree ")))
				if wt == "" || wt == normDir || normTracked[wt] {
					continue
				}
				extraWTs = append(extraWTs, filepath.Base(wt))
			}
			if len(extraWTs) > 0 {
				hints = append(hints, fmt.Sprintf("%s 存在未跟踪 worktree：%s", label, strings.Join(extraWTs, ", ")))
			}
		}

		if brOut, err := runGitReadOnly(ctx, dir, "branch", "--no-merged", "HEAD", "--format=%(refname:short)"); err == nil {
			var unmerged []string
			for _, line := range strings.Split(brOut, "\n") {
				b := strings.TrimSpace(line)
				if b != "" {
					unmerged = append(unmerged, b)
				}
			}
			if len(unmerged) > 0 {
				hints = append(hints, fmt.Sprintf("%s 存在未合并分支：%s", label, strings.Join(unmerged, ", ")))
			}
		}
	}
	return hints
}
