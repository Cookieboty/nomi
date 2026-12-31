package harness

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sandboxrules"
)

// linkedWorktreeGitDirs resolves the gitdir and common .git directory for a linked
// git worktree (e.g. .nomi-delegate/bot-xxx where .git is a regular pointer file).
// Only verified worktree layouts outside protected, broad, and never-grantable paths are returned.
func linkedWorktreeGitDirs(cwd string, protected []string, home string) []string {
	dotGit := filepath.Join(cwd, ".git")
	st, err := os.Lstat(dotGit)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return nil
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return nil
	}
	line := strings.TrimSpace(string(raw))
	if strings.ContainsAny(line, "\r\n") || !strings.HasPrefix(line, "gitdir:") {
		return nil
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return nil
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	gitDir, err := filepath.EvalSymlinks(filepath.Clean(target))
	if err != nil {
		return nil
	}
	if filepath.Base(filepath.Dir(gitDir)) != "worktrees" {
		return nil
	}
	commonDir := filepath.Dir(filepath.Dir(gitDir))
	if headStat, err := os.Lstat(filepath.Join(commonDir, "HEAD")); err != nil || !headStat.Mode().IsRegular() {
		return nil
	}
	if objStat, err := os.Stat(filepath.Join(commonDir, "objects")); err != nil || !objStat.IsDir() {
		return nil
	}
	for _, p := range []string{gitDir, commonDir} {
		if sandboxrules.IsBroad(p, home) || sandboxrules.NeverGrantable(p, home) {
			return nil
		}
		for _, prot := range protected {
			if prot != "" && sandboxrules.IsInside(p, realDir(prot)) {
				return nil
			}
		}
	}
	return []string{gitDir, commonDir}
}
