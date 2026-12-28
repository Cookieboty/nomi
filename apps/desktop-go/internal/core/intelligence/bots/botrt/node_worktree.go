package botrt

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

const maxWorktreeDiffBytes = 32 << 10

type gitWorktreeIsolator struct {
	baseDir string
	store   *bots.Store
}

// NewWorktreeIsolator builds a Git worktree isolator rooted under userData/bot-worktrees.
func NewWorktreeIsolator(userData string, store *bots.Store) bots.WorktreeIsolator {
	return &gitWorktreeIsolator{
		baseDir: filepath.Join(userData, "bot-worktrees"),
		store:   store,
	}
}

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

func (g *gitWorktreeIsolator) Create(runID, nodeID, repoDir string) (bots.WorktreeHandle, error) {
	top, err := runGit(repoDir, "rev-parse", "--show-toplevel")
	if err != nil {
		return bots.WorktreeHandle{}, err
	}
	repoRoot := filepath.Clean(strings.TrimSpace(top))
	safeRun := sanitizeBranchPart(runID)
	safeNode := sanitizeBranchPart(nodeID)
	branch := fmt.Sprintf("nomi/wf-%s-%s", safeRun, safeNode)
	wtPath := filepath.Join(g.baseDir, safeRun, safeNode)
	if err := os.MkdirAll(filepath.Dir(wtPath), 0o700); err != nil {
		return bots.WorktreeHandle{}, err
	}
	_ = os.RemoveAll(wtPath)
	if _, err := runGit(repoRoot, "worktree", "add", "-B", branch, wtPath, "HEAD"); err != nil {
		return bots.WorktreeHandle{}, err
	}
	if g.store != nil {
		_, _ = g.store.AcquireResourceLease(runID, nodeID, bots.LeaseKindWorktree, wtPath, map[string]any{
			"repo":   repoRoot,
			"branch": branch,
		})
	}
	return bots.WorktreeHandle{Path: wtPath, Branch: branch, Repo: repoRoot}, nil
}

func (g *gitWorktreeIsolator) Inspect(h bots.WorktreeHandle) (bots.WorktreeSummary, error) {
	statusOut, err := runGit(h.Path, "status", "--porcelain")
	if err != nil {
		return bots.WorktreeSummary{}, err
	}
	var changed []string
	for _, line := range strings.Split(statusOut, "\n") {
		if len(line) < 4 {
			continue
		}
		f := strings.TrimSpace(line[3:])
		if idx := strings.Index(f, " -> "); idx >= 0 {
			f = strings.TrimSpace(f[idx+4:])
		}
		if f != "" {
			changed = append(changed, filepath.ToSlash(f))
		}
	}
	stat, _ := runGit(h.Path, "diff", "--stat", "HEAD")
	diff, _ := runGit(h.Path, "diff", "HEAD")
	if len(diff) > maxWorktreeDiffBytes {
		diff = diff[:maxWorktreeDiffBytes] + "\n... (truncated)"
	}
	return bots.WorktreeSummary{
		WorktreePath: h.Path,
		Branch:       h.Branch,
		ChangedFiles: changed,
		DiffStat:     strings.TrimSpace(stat),
		DiffPreview:  strings.TrimSpace(diff),
	}, nil
}

func (g *gitWorktreeIsolator) Cleanup(h bots.WorktreeHandle) error {
	if h.Repo != "" && h.Path != "" {
		_, _ = runGit(h.Repo, "worktree", "remove", "--force", h.Path)
	}
	if h.Path != "" {
		_ = os.RemoveAll(h.Path)
	}
	if h.Repo != "" && h.Branch != "" {
		_, _ = runGit(h.Repo, "branch", "-D", h.Branch)
	}
	return nil
}

func sanitizeBranchPart(s string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r - 'A' + 'a'
		default:
			return '-'
		}
	}, strings.TrimSpace(s))
	if len(cleaned) > 24 {
		cleaned = cleaned[:24]
	}
	if cleaned == "" {
		return "step"
	}
	return cleaned
}
