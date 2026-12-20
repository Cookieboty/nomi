package delegate

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
)

// GitHead returns the current HEAD commit SHA for cwd, or "" if unavailable/unborn.
func GitHead(cwd string) string {
	out, err := git(cwd, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return ""
	}
	return trim(out)
}

// GitCurrentBranch returns the short branch name of HEAD in cwd, or "" if detached.
func GitCurrentBranch(cwd string) string {
	out, err := git(cwd, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return trim(out)
}

// IsMainPathClean reports whether rel has no modified or untracked changes in gitRoot.
func IsMainPathClean(gitRoot, rel string) bool {
	return isMainPathClean(gitRoot, rel)
}

// GitChangedSince returns deduplicated relative paths changed in worktreePath
// relative to baseCommit (when provided) unioned with uncommitted/untracked files.
func GitChangedSince(worktreePath, baseCommit string) []string {
	out := []string{}
	add := func(rel string) {
		rel = trim(strings.ReplaceAll(rel, "\\", "/"))
		if rel != "" && !slices.Contains(out, rel) {
			out = append(out, rel)
		}
	}
	if trim(baseCommit) != "" {
		if diffOut, err := git(worktreePath, "diff", "--name-only", trim(baseCommit)); err == nil {
			for _, line := range strings.Split(diffOut, "\n") {
				add(line)
			}
		}
	}
	for _, rel := range GitChanged(worktreePath) {
		add(rel)
	}
	return out
}

// GitIsAncestor reports whether ancestor is an ancestor commit of descendant in gitRoot.
func GitIsAncestor(gitRoot, ancestor, descendant string) bool {
	ancestor = trim(ancestor)
	descendant = trim(descendant)
	if gitRoot == "" || ancestor == "" || descendant == "" {
		return false
	}
	_, err := git(gitRoot, "merge-base", "--is-ancestor", ancestor, descendant)
	return err == nil
}

// GitChangedOverlapBetween returns candidatePaths modified between baseCommit and
// targetCommit in gitRoot without passing path lists on the CLI.
func GitChangedOverlapBetween(gitRoot, baseCommit, targetCommit string, candidatePaths []string) []string {
	baseCommit = trim(baseCommit)
	targetCommit = trim(targetCommit)
	if gitRoot == "" || baseCommit == "" || targetCommit == "" || len(candidatePaths) == 0 {
		return nil
	}
	diffOut, err := git(gitRoot, "diff", "--name-only", baseCommit, targetCommit)
	if err != nil {
		// Fail closed by reporting all candidates as potentially overlapping if diff fails.
		return slices.Clone(candidatePaths)
	}
	changedSet := make(map[string]bool)
	for _, line := range strings.Split(diffOut, "\n") {
		rel := trim(strings.ReplaceAll(line, "\\", "/"))
		if rel != "" {
			changedSet[rel] = true
		}
	}
	var overlap []string
	for _, raw := range candidatePaths {
		rel := trim(strings.ReplaceAll(raw, "\\", "/"))
		if rel != "" && changedSet[rel] && !slices.Contains(overlap, rel) {
			overlap = append(overlap, rel)
		}
	}
	return overlap
}

// DeleteBotPreservedBranch removes a Bot-created preserved branch (bot/* only).
func DeleteBotPreservedBranch(gitRoot, branchName string) {
	branchName = trim(branchName)
	if gitRoot == "" || !strings.HasPrefix(branchName, "bot/") {
		return
	}
	_, _ = git(gitRoot, "branch", "-D", branchName)
}

// PrepareBotWorktree creates an isolated detached worktree for a Bot run under
// <sourceCwd>/.nomi-delegate/bot-<runShortID>-<projectSlug>.
func PrepareBotWorktree(sourceCwd, runShortID, projectSlug string) (*IsolationHandle, error) {
	root := ResolveGitRoot(sourceCwd)
	if root == "" {
		return nil, fmt.Errorf("not a git repository: %s", sourceCwd)
	}
	commit := GitHead(root)
	if commit == "" {
		return nil, fmt.Errorf("repository %s has unborn HEAD", root)
	}
	branch := GitCurrentBranch(root)
	if branch == "" {
		branch = "HEAD"
	}
	taskKey := fmt.Sprintf("bot-%s-%s", safeID(runShortID), safeID(projectSlug))
	h, err := createDetachedWorktree(sourceCwd, root, taskKey, branch, commit, "Bot 隔离 worktree：")
	if err != nil {
		return nil, err
	}
	// If sourceCwd != root, map sub-path Cwd cleanly while keeping WorktreePath at worktree root.
	h.WorktreePath = pth.Join(pth.Resolve(sourceCwd), hostports.DelegateWorktreeDir, safeID(taskKey))
	return h, nil
}

// PreserveBotConflictBranch commits uncommitted changes inside h.WorktreePath onto
// branch bot/<runShortID>/<projectSlug> without deleting the worktree directory.
func PreserveBotConflictBranch(h *IsolationHandle, runShortID, projectSlug, summary string) (string, error) {
	if h == nil || h.WorktreePath == "" || h.GitRoot == "" {
		return "", fmt.Errorf("missing isolation handle")
	}
	if _, err := os.Stat(h.WorktreePath); err != nil {
		return "", err
	}
	changed := GitChanged(h.WorktreePath)
	if len(changed) > 0 {
		if _, err := git(h.WorktreePath, "add", "-A"); err != nil {
			return "", err
		}
		msg := "bot: " + slice(trim(strings.SplitN(summary, "\n", 2)[0]), 80)
		if trim(summary) == "" {
			msg = "bot: preserved conflict changes"
		}
		args := []string{"-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", msg}
		if _, err := git(h.WorktreePath, args...); err != nil {
			id := []string{"-c", "user.name=Nomi Bot", "-c", "user.email=bot@localhost"}
			if _, err2 := git(h.WorktreePath, append(id, args...)...); err2 != nil {
				return "", err2
			}
		}
	}
	slug := branchPart(projectSlug)
	if slug == "" {
		slug = "repo"
	}
	short := branchPart(runShortID)
	if short == "" {
		short = "run"
	}
	name := fmt.Sprintf("bot/%s/%s", short, slug)
	for i := 2; ; i++ {
		if _, err := git(h.GitRoot, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err != nil {
			break
		}
		name = fmt.Sprintf("bot/%s/%s-%d", short, slug, i)
	}
	if _, err := git(h.WorktreePath, "branch", name, "HEAD"); err != nil {
		return "", err
	}
	return name, nil
}
