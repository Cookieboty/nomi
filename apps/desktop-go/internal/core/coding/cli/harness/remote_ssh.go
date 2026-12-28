package harness

import (
	"context"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func isSSHDir(dir string) bool {
	return sshremote.IsURI(dir)
}

func remotePOSIXPath(dir string) string {
	if p, err := sshremote.ParseURI(dir); err == nil {
		return p.RemotePath
	}
	return dir
}

func remotePOSIXDirs(dirs []string) []string {
	if len(dirs) == 0 {
		return dirs
	}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		out = append(out, remotePOSIXPath(d))
	}
	return out
}

func remoteCliBin(backend string) string {
	if bins := builtin.Binaries(backend); len(bins) > 0 && bins[0] != "" {
		return bins[0]
	}
	return backend
}

func (o *Orchestrator) remoteForURI(uri string) (pid string, remotePath string, rm *sshremote.Manager, ok bool) {
	if !sshremote.IsURI(uri) || o.d.Remote == nil {
		return "", "", nil, false
	}
	id, parsed, found := o.d.Remote.ProjectIDForURI(uri)
	if !found {
		return "", "", nil, false
	}
	return id, parsed.RemotePath, o.d.Remote, true
}

func (o *Orchestrator) spawnRemoteCLI(tab *util.Obj, command string, args []string, cwdURI string, env *util.Obj) clisdk.ChildLike {
	id := str(tab, "id")
	pid, remotePath, rm, ok := o.remoteForURI(cwdURI)
	if !ok {
		throw("SSH project not available for " + cwdURI)
	}
	envMap := map[string]string{}
	if env != nil {
		for _, k := range env.Keys() {
			if s, ok := env.Get(k).(string); ok {
				envMap[k] = s
			}
		}
	}
	if id != "" {
		envMap["NOMI_TAB_ID"] = id
	}
	envMap["NOMI_WORKSPACE_CWD"] = remotePath
	// Use bare binary name on remote host if a local Windows/macOS path was passed accidentally.
	if strings.ContainsAny(command, `\/`) && sshremote.IsURI(cwdURI) {
		if b := remoteCliBin(str(tab, "backend")); b != "" {
			command = b
		}
	}
	ch, err := rm.SpawnChild(context.Background(), sshremote.SpawnChildOptions{
		ProjectID: pid,
		RemoteCwd: remotePath,
		Command:   command,
		Args:      args,
		Env:       envMap,
		TabID:     id,
	})
	if err != nil {
		throw(err.Error())
	}
	o.trackProc(id, ch)
	return ch
}

// ── Remote Workspace Operations ──

func (o *Orchestrator) remoteWorkspaceList(cwd string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return util.NewObj("ok", false, "code", "unavailable", "error", "SSH unavailable")
	}
	files, truncated, err := rm.ListWorkspaceTree(context.Background(), pid, root, 5000)
	if err != nil {
		return util.NewObj("ok", false, "code", "io", "error", err.Error())
	}
	arr := make([]any, len(files))
	for i, f := range files {
		arr[i] = f
	}
	return util.NewObj("ok", true, "root", cwd, "files", arr, "truncated", truncated)
}

func (o *Orchestrator) remoteWorkspaceRead(cwd, rel string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return util.NewObj("ok", false, "code", "unavailable", "error", "SSH unavailable")
	}
	target := sshremote.CleanRemotePath(path.Join(root, strings.TrimPrefix(strings.ReplaceAll(rel, `\`, "/"), "/")))
	if !sshremote.InsidePOSIX(target, root) {
		return util.NewObj("ok", false, "code", "outside", "error", "path outside workspace")
	}
	if reason := sshremote.IsSensitiveRemotePath(target); reason != "" {
		return util.NewObj("ok", false, "code", "denied", "error", reason)
	}
	data, st, err := rm.ReadFile(context.Background(), pid, target, cli.WorkspaceTextMax)
	if err != nil {
		return util.NewObj("ok", false, "code", "io", "error", err.Error())
	}
	bin := false
	n := len(data)
	if n > 8000 {
		n = 8000
	}
	for i := 0; i < n; i++ {
		if data[i] == 0 {
			bin = true
			break
		}
	}
	uri := cwd
	if p, err := sshremote.ParseURI(cwd); err == nil {
		if u, err := sshremote.FormatURI(p.Host, p.User, p.Port, target); err == nil {
			uri = u
		}
	}
	if bin {
		return util.NewObj("ok", true, "path", uri, "rel", rel, "binary", true, "size", float64(st.Size), "mtimeMs", st.MtimeMs, "content", "")
	}
	content := strings.ToValidUTF8(string(data), "\uFFFD")
	return util.NewObj("ok", true, "path", uri, "rel", rel, "content", content, "truncated", false, "size", float64(st.Size), "mtimeMs", st.MtimeMs)
}

func (o *Orchestrator) remoteWorkspaceWrite(cwd, rel, content string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return util.NewObj("ok", false, "code", "unavailable", "error", "SSH unavailable")
	}
	target := sshremote.CleanRemotePath(path.Join(root, strings.TrimPrefix(strings.ReplaceAll(rel, `\`, "/"), "/")))
	if !sshremote.InsidePOSIX(target, root) {
		return util.NewObj("ok", false, "code", "outside", "error", "path outside workspace")
	}
	if reason := sshremote.IsSensitiveRemotePath(target); reason != "" {
		return util.NewObj("ok", false, "code", "denied", "error", reason)
	}
	if err := rm.WriteFileAtomic(context.Background(), pid, target, []byte(content), 0o644, true, false); err != nil {
		return util.NewObj("ok", false, "code", "io", "error", err.Error())
	}
	return util.NewObj("ok", true, "rel", rel)
}

func (o *Orchestrator) remoteWorkspaceRemove(cwd, rel string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return util.NewObj("ok", false, "code", "unavailable", "error", "SSH unavailable")
	}
	target := sshremote.CleanRemotePath(path.Join(root, strings.TrimPrefix(strings.ReplaceAll(rel, `\`, "/"), "/")))
	if !sshremote.InsidePOSIX(target, root) || target == root {
		return util.NewObj("ok", false, "code", "outside", "error", "invalid path")
	}
	if reason := sshremote.IsSensitiveRemotePath(target); reason != "" {
		return util.NewObj("ok", false, "code", "denied", "error", reason)
	}
	if err := rm.Remove(context.Background(), pid, target, true); err != nil {
		return util.NewObj("ok", false, "code", "io", "error", err.Error())
	}
	return util.NewObj("ok", true, "path", target)
}

// ── Remote Git Operations ──

func (o *Orchestrator) remoteGitOp(cwd string, args []string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return util.NewObj("ok", false, "code", "unavailable")
	}
	_, stderr, code, err := rm.RunGit(context.Background(), pid, root, args, nil)
	if err != nil || code != 0 {
		return util.NewObj("ok", false, "code", "error", "output", strings.TrimSpace(stderr))
	}
	return util.NewObj("ok", true)
}

func (o *Orchestrator) remoteGitDiff(cwd string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return util.NewObj("ok", false, "status", "", "stat", "", "diff", "", "truncated", false)
	}
	ctx := context.Background()
	status, _, code, err := rm.RunGit(ctx, pid, root, []string{"status", "--porcelain=v1", "-uall"}, nil)
	if err != nil || code != 0 {
		return util.NewObj("ok", false, "status", "", "stat", "", "diff", "", "truncated", false)
	}
	stat, _, _, _ := rm.RunGit(ctx, pid, root, []string{"diff", "HEAD", "--stat"}, nil)
	diff, _, _, _ := rm.RunGit(ctx, pid, root, []string{"diff", "HEAD"}, nil)
	gitRoot, _, _, _ := rm.RunGit(ctx, pid, root, []string{"rev-parse", "--show-toplevel"}, nil)
	const maxDiff = 200_000
	truncated := len(diff) > maxDiff
	if truncated {
		diff = diff[:maxDiff]
	}
	out := util.NewObj("ok", true, "status", status, "stat", stat, "diff", diff, "truncated", truncated)
	if gr := strings.TrimSpace(gitRoot); gr != "" {
		out.Set("gitRoot", gr)
	}
	return out
}

var reNumstat = regexp.MustCompile(`^(\d+|-)\t(\d+|-)\t`)

func (o *Orchestrator) remoteGitSummary(cwd string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return util.NewObj("ok", false, "status", "", "added", 0.0, "removed", 0.0)
	}
	ctx := context.Background()
	status, stderr, code, err := rm.RunGit(ctx, pid, root, []string{"status", "--porcelain=v1", "-uall"}, nil)
	if err != nil || code != 0 {
		return util.NewObj("ok", false, "status", "", "added", 0.0, "removed", 0.0, "error", strings.TrimSpace(stderr))
	}
	numstat, _, _, _ := rm.RunGit(ctx, pid, root, []string{"diff", "HEAD", "--numstat"}, nil)
	added, removed := 0, 0
	for _, line := range strings.Split(numstat, "\n") {
		m := reNumstat.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if a, err := strconv.Atoi(m[1]); err == nil {
			added += a
		}
		if r, err := strconv.Atoi(m[2]); err == nil {
			removed += r
		}
	}
	return util.NewObj("ok", true, "status", status, "added", float64(added), "removed", float64(removed))
}

func (o *Orchestrator) remoteGitBranch(cwd string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return nil
	}
	ctx := context.Background()
	out, _, code, err := rm.RunGit(ctx, pid, root, []string{"symbolic-ref", "--short", "HEAD"}, nil)
	gitRoot, _, _, _ := rm.RunGit(ctx, pid, root, []string{"rev-parse", "--show-toplevel"}, nil)
	if err == nil && code == 0 && strings.TrimSpace(out) != "" {
		res := util.NewObj("branch", strings.TrimSpace(out))
		if gr := strings.TrimSpace(gitRoot); gr != "" {
			res.Set("gitRoot", gr)
		}
		return res
	}
	sha, _, scode, serr := rm.RunGit(ctx, pid, root, []string{"rev-parse", "--short", "HEAD"}, nil)
	if serr != nil || scode != 0 {
		return nil
	}
	res := util.NewObj("branch", nil, "detached", strings.TrimSpace(sha))
	if gr := strings.TrimSpace(gitRoot); gr != "" {
		res.Set("gitRoot", gr)
	}
	return res
}

func (o *Orchestrator) remoteGitBranches(cwd string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return nil
	}
	ctx := context.Background()
	out, _, code, err := rm.RunGit(ctx, pid, root, []string{"for-each-ref", "--sort=-committerdate", "--format=%(refname:short)", "refs/heads"}, nil)
	if err != nil || code != 0 {
		return nil
	}
	branches := []any{}
	for _, line := range strings.Split(out, "\n") {
		if b := strings.TrimSpace(line); b != "" {
			branches = append(branches, b)
			if len(branches) >= 200 {
				break
			}
		}
	}
	cur := o.remoteGitBranch(cwd)
	res := util.NewObj("current", nil, "branches", branches)
	if cur != nil {
		res.Set("current", cur.Get("branch"))
		if d := cur.Get("detached"); d != nil {
			res.Set("detached", d)
		}
	}
	return res
}

func (o *Orchestrator) remoteGitSyncStatus(cwd string) *util.Obj {
	pid, root, rm, ok := o.remoteForURI(cwd)
	if !ok {
		return nil
	}
	ctx := context.Background()
	cur := o.remoteGitBranch(cwd)
	if cur == nil {
		return nil
	}
	ahead, behind := 0, 0
	if ab, _, code, err := rm.RunGit(ctx, pid, root, []string{"rev-list", "--left-right", "--count", "@{u}...HEAD"}, nil); err == nil && code == 0 {
		fields := strings.Fields(ab)
		if len(fields) == 2 {
			behind, _ = strconv.Atoi(fields[0])
			ahead, _ = strconv.Atoi(fields[1])
		}
	}
	remOut, _, _, _ := rm.RunGit(ctx, pid, root, []string{"remote"}, nil)
	remotes := []any{}
	for _, line := range strings.Split(remOut, "\n") {
		if r := strings.TrimSpace(line); r != "" {
			remotes = append(remotes, r)
		}
	}
	return util.NewObj("branch", cur.Get("branch"), "ahead", float64(ahead), "behind", float64(behind), "remotes", remotes)
}

func remotePathsArgs(paths any) []string {
	out := []string{}
	switch xs := paths.(type) {
	case []any:
		for _, x := range xs {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case []string:
		for _, s := range xs {
			if s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func (o *Orchestrator) remoteGitStage(cwd string, paths any) *util.Obj {
	ps := remotePathsArgs(paths)
	if len(ps) == 0 {
		return o.remoteGitOp(cwd, []string{"add", "-A"})
	}
	return o.remoteGitOp(cwd, append([]string{"add", "--"}, ps...))
}

func (o *Orchestrator) remoteGitUnstage(cwd string, paths any) *util.Obj {
	ps := remotePathsArgs(paths)
	if len(ps) == 0 {
		return o.remoteGitOp(cwd, []string{"reset", "HEAD"})
	}
	return o.remoteGitOp(cwd, append([]string{"reset", "HEAD", "--"}, ps...))
}

func (o *Orchestrator) remoteGitCommit(cwd string, message, paths any) *util.Obj {
	msg := util.JSString(message)
	if strings.TrimSpace(msg) == "" {
		return util.NewObj("ok", false, "code", "empty")
	}
	if ps := remotePathsArgs(paths); len(ps) > 0 {
		if res := o.remoteGitStage(cwd, ps); res.Get("ok") != true {
			return res
		}
	}
	return o.remoteGitOp(cwd, []string{"commit", "-m", msg})
}

func (o *Orchestrator) remoteGitDiscard(cwd string, paths any) *util.Obj {
	ps := remotePathsArgs(paths)
	if len(ps) == 0 {
		return util.NewObj("ok", false, "code", "empty")
	}
	return o.remoteGitOp(cwd, append([]string{"checkout", "--"}, ps...))
}
