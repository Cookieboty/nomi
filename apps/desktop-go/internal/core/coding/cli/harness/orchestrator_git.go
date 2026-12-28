package harness

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (o *Orchestrator) GitDiffIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitDiff(d)
	}
	return cli.GitDiff(d)
}
func (o *Orchestrator) GitReposIn(cwd any) []any {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return nil
	}
	var out []any
	for _, r := range cli.GitRepos(d) {
		out = append(out, r)
	}
	return out
}
func (o *Orchestrator) GitSummaryIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitSummary(d)
	}
	return cli.GitSummary(d)
}
func (o *Orchestrator) GitBranchIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitBranch(d)
	}
	return cli.GitBranch(d)
}
func (o *Orchestrator) GitSyncStatusIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitSyncStatus(d)
	}
	return cli.GitSyncStatus(d)
}
func (o *Orchestrator) GitStageIn(cwd, paths any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitStage(d, paths)
	}
	return cli.GitStage(d, paths)
}
func (o *Orchestrator) GitUnstageIn(cwd, paths any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitUnstage(d, paths)
	}
	return cli.GitUnstage(d, paths)
}

// GitCommitIn：paths 为 null / 缺省 = 只提交已暂存的（界面有已暂存内容时传 null），原样交给 GitCommit
func (o *Orchestrator) GitCommitIn(cwd, message, paths any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitCommit(d, message, paths)
	}
	return cli.GitCommit(d, message, paths)
}
func (o *Orchestrator) GitCommitUndoIn(cwd, sha any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitOp(d, []string{"reset", "--soft", "HEAD~1"})
	}
	return cli.GitCommitUndo(d, sha)
}
func (o *Orchestrator) GitFetchIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitOp(d, []string{"fetch"})
	}
	return cli.GitFetch(d)
}
func (o *Orchestrator) GitPullIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitOp(d, []string{"pull"})
	}
	return cli.GitPull(d)
}
func (o *Orchestrator) GitPushIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitOp(d, []string{"push"})
	}
	return cli.GitPush(d)
}
func (o *Orchestrator) GitBranchesIn(cwd any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitBranches(d)
	}
	return cli.GitBranches(d)
}
func (o *Orchestrator) GitCheckoutIn(cwd, branch, create any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		b := util.JSString(branch)
		if create == true {
			return o.remoteGitOp(d, []string{"checkout", "-b", b})
		}
		return o.remoteGitOp(d, []string{"checkout", b})
	}
	return cli.GitCheckout(d, branch, create)
}
func (o *Orchestrator) GitDiscardIn(cwd, paths any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return o.remoteGitDiscard(d, paths)
	}
	return cli.GitDiscard(d, paths)
}
func (o *Orchestrator) GitDiscardUndoIn(cwd, stashes any) *util.Obj {
	d := o.KnownDir(cwd)
	if isSSHDir(d) {
		return util.NewObj("ok", false, "code", "unsupported")
	}
	return cli.GitDiscardUndo(d, stashes)
}
