package igtools

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/reminders"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func isSSHWorkspace(ws desktop.Workspace) bool {
	return sshremote.IsURI(ws.Primary)
}

func (k *deskKit) resolveRemotePath(ws desktop.Workspace, raw string) (projectID, uri, posixPath string, err error) {
	if k.d.Remote == nil {
		return "", "", "", toolErr("unavailable", "SSH 远程管理器不可用")
	}
	projectID = ws.ProjectID
	prim, perr := sshremote.ParseURI(ws.Primary)
	if perr != nil {
		return "", "", "", toolErr("invalid_path", perr.Error())
	}
	s := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	var targetURI string
	switch {
	case s == "" || s == ".":
		targetURI = prim.Raw
	case sshremote.IsURI(s):
		targetURI = sshremote.CleanURI(s)
	case strings.HasPrefix(s, "/"):
		targetURI, err = sshremote.FormatURI(prim.Host, prim.User, prim.Port, s)
		if err != nil {
			return "", "", "", toolErr("invalid_path", err.Error())
		}
	default:
		targetURI, err = sshremote.JoinURI(prim.Raw, s)
		if err != nil {
			return "", "", "", toolErr("invalid_path", err.Error())
		}
	}
	allowed := false
	for _, r := range ws.Roots() {
		if sshremote.InsideURI(targetURI, r) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", "", "", toolErr("outside_scope", "路径超出当前 SSH 远程项目授权范围")
	}
	parsed, err := sshremote.ParseURI(targetURI)
	if err != nil {
		return "", "", "", toolErr("invalid_path", err.Error())
	}
	if reason := sshremote.IsSensitiveRemotePath(parsed.RemotePath); reason != "" {
		return "", "", "", toolErr("denied", "受保护的敏感路径："+reason)
	}
	return projectID, parsed.Raw, parsed.RemotePath, nil
}

func remoteISOFromMs(ms float64) string {
	if ms <= 0 {
		return ""
	}
	s, _ := u.ToISOString(ms)
	return s
}

func (k *deskKit) remoteList(ctx context.Context, i *u.Obj, ws desktop.Workspace) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	entries, err := k.d.Remote.ReadDir(ctx, pid, rp)
	if err != nil {
		return nil, "", err
	}
	off, lim := num0(i, "offset"), num0(i, "limit")
	lo, hi := min(off, len(entries)), min(off+lim, len(entries))
	out := make([]any, 0, max(0, hi-lo))
	for _, dd := range entries[lo:hi] {
		typ := "file"
		if dd.IsDir {
			typ = "dir"
		} else if dd.Symlink {
			typ = "symlink"
		}
		e := u.NewObj("name", dd.Name, "path", dd.Path, "type", typ)
		if dd.Size > 0 {
			e.Set("size", float64(dd.Size))
		}
		if dd.MtimeMs > 0 {
			e.Set("modified", remoteISOFromMs(dd.MtimeMs))
		}
		out = append(out, e)
	}
	return u.NewObj("path", uri, "total", float64(len(entries)), "offset", float64(off), "entries", out), "", nil
}

func (k *deskKit) remoteStat(ctx context.Context, i *u.Obj, ws desktop.Workspace) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	st, err := k.d.Remote.Stat(ctx, pid, rp)
	if err != nil {
		return nil, "", err
	}
	if !st.Exists {
		return nil, "", toolErr("not_found", "远程文件不存在："+rp)
	}
	typ := "file"
	if st.IsDir {
		typ = "dir"
	}
	return u.NewObj("path", uri, "type", typ, "size", float64(st.Size), "modified", remoteISOFromMs(st.MtimeMs), "readable", !st.IsDir), "", nil
}

func (k *deskKit) remoteSearch(ctx context.Context, i *u.Obj, ws desktop.Workspace) (any, string, error) {
	var roots []string
	pid := ws.ProjectID
	if i.Has("root") {
		p, _, rp, err := k.resolveRemotePath(ws, str0(i, "root"))
		if err != nil {
			return nil, "", err
		}
		pid = p
		roots = []string{rp}
	} else {
		for _, r := range ws.Roots() {
			if pr, err := sshremote.ParseURI(r); err == nil {
				roots = append(roots, pr.RemotePath)
			}
		}
	}
	hits, truncated, err := k.d.Remote.SearchFiles(ctx, pid, roots, str0(i, "name"), str0(i, "contains"), num0(i, "limit"))
	if err != nil {
		return nil, "", err
	}
	results := make([]any, 0, len(hits))
	for _, h := range hits {
		results = append(results, u.NewObj("path", h))
	}
	return u.NewObj("results", results, "truncated", truncated), "", nil
}

func (k *deskKit) remoteReadText(ctx context.Context, i *u.Obj, ec tools.ExecContext, ws desktop.Workspace) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	data, _, err := k.d.Remote.ReadFile(ctx, pid, rp, 2*1024*1024)
	if err != nil {
		return nil, "", err
	}
	if err := k.beforeSend(ctx, ec.Provider); err != nil {
		return nil, "", err
	}
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	off := num0(i, "offset")
	slice := u16slice(text, off, off+num0(i, "maxChars"))
	total := u.UTF16Len(text)
	return u.NewObj("path", uri, "mime", "text/plain", "text", desktop.WrapUntrusted(uri, slice),
		"offset", float64(off), "totalChars", float64(total), "truncated", off+u.UTF16Len(slice) < total, "meta", u.NewObj()), "", nil
}

func (k *deskKit) remoteSummarize(ctx context.Context, i *u.Obj, ec tools.ExecContext, ws desktop.Workspace) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	data, _, err := k.d.Remote.ReadFile(ctx, pid, rp, 2*1024*1024)
	if err != nil {
		return nil, "", err
	}
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	if reminders.TrimJS(text) == "" {
		return nil, "", toolErr("empty", "远程文件为空")
	}
	if err := k.beforeSend(ctx, ec.Provider, "summary"); err != nil {
		return nil, "", err
	}
	sum, err := desktop.SummarizeText(k.d.Summarize, text, str0(i, "style"), str0(i, "language"), num0(i, "maxWords"), path.Base(rp))
	if err != nil {
		return nil, "", err
	}
	return u.NewObj("path", uri, "summary", desktop.WrapUntrusted(uri, sum), "totalChars", float64(u.UTF16Len(text)), "truncated", u.UTF16Len(text) > desktop.SummaryChunk*desktop.SummaryMaxChunks), "", nil
}

func (k *deskKit) remoteWrite(ctx context.Context, i *u.Obj, ws desktop.Workspace) (any, string, error) {
	mode, text := str0(i, "mode"), str0(i, "text")
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	st, err := k.d.Remote.Stat(ctx, pid, rp)
	if err != nil {
		return nil, "", err
	}
	if st.Exists && mode == "create" {
		return nil, "", toolErr("exists", "文件已存在；如需覆盖请使用 overwrite")
	}
	if !st.Exists && mode != "create" {
		return nil, "", toolErr("not_found", "文件不存在；新建请使用 create")
	}
	n := u.UTF16Len(text)
	preview := fmt.Sprintf("[SSH 远程] %s %s\n%d 个字符：\n\n%s", mode, uri, n, u.UTF16Slice0(text, 600))
	if i.Get("dryRun") == true {
		return u.NewObj("dryRun", true, "plan", preview), "", nil
	}
	tool := "fs_write_text"
	if mode == "overwrite" {
		tool = "fs_trash"
	}
	dec, err := k.confirm(ctx, tool, mode+" 远程文件「"+path.Base(rp)+"」？", u.NewObj("path", uri, "mode", mode, "chars", float64(n)), strp(preview), nil, ws)
	if err != nil {
		return nil, "", err
	}
	switch mode {
	case "create":
		err = k.d.Remote.WriteFileAtomic(ctx, pid, rp, []byte(text), 0o644, true, true)
	case "append":
		err = k.d.Remote.AppendFile(ctx, pid, rp, []byte(text))
	default:
		err = k.d.Remote.WriteFileAtomic(ctx, pid, rp, []byte(text), st.Mode, true, false)
	}
	if err != nil {
		return nil, "", err
	}
	return u.NewObj("path", uri, "mode", mode), dec, nil
}

func (k *deskKit) remoteEdit(ctx context.Context, i *u.Obj, ws desktop.Workspace) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	raw, st, err := k.d.Remote.ReadFile(ctx, pid, rp, maxEditBytes)
	if err != nil {
		return nil, "", err
	}
	cur := string(raw)
	next := cur
	edits := u.AsArr(i.Get("edits"))
	for idx, rawEdit := range edits {
		oldText, newText := str0(rawEdit, "oldText"), str0(rawEdit, "newText")
		replaceAll := rawEdit.Get("replaceAll") == true
		cnt := strings.Count(next, oldText)
		if cnt == 0 {
			return nil, "", toolErr("not_found", fmt.Sprintf("第 %d 处编辑未找到匹配文本", idx+1))
		}
		if !replaceAll && cnt > 1 {
			return nil, "", toolErr("ambiguous", fmt.Sprintf("第 %d 处编辑匹配到 %d 处，请提供更多上下文或设 replaceAll=true", idx+1, cnt))
		}
		if replaceAll {
			next = strings.ReplaceAll(next, oldText, newText)
		} else {
			next = strings.Replace(next, oldText, newText, 1)
		}
	}
	preview := fmt.Sprintf("[SSH 远程] 修改 %s（%d 处）", uri, len(edits))
	if i.Get("dryRun") == true {
		return u.NewObj("dryRun", true, "plan", preview), "", nil
	}
	dec, err := k.confirm(ctx, "fs_edit", "修改远程文件「"+path.Base(rp)+"」？", u.NewObj("path", uri, "edits", float64(len(edits))), strp(preview), nil, ws)
	if err != nil {
		return nil, "", err
	}
	if err := k.d.Remote.WriteFileAtomic(ctx, pid, rp, []byte(next), st.Mode, false, false); err != nil {
		return nil, "", err
	}
	return u.NewObj("path", uri, "edits", float64(len(edits))), dec, nil
}

func (k *deskKit) remoteMkdir(ctx context.Context, i *u.Obj, ws desktop.Workspace) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	if i.Get("dryRun") == true {
		return u.NewObj("dryRun", true, "plan", "[SSH 远程] 新建文件夹："+uri), "", nil
	}
	dec, err := k.confirm(ctx, "fs_mkdir", "新建远程文件夹「"+path.Base(rp)+"」？", u.NewObj("path", uri), strp("[SSH 远程] 新建文件夹："+uri), nil, ws)
	if err != nil {
		return nil, "", err
	}
	if err := k.d.Remote.MkdirAll(ctx, pid, rp); err != nil {
		return nil, "", err
	}
	return u.NewObj("path", uri, "created", true), dec, nil
}

func (k *deskKit) remoteMoveOrCopy(ctx context.Context, i *u.Obj, ws desktop.Workspace, isMove bool) (any, string, error) {
	pid, fromURI, fromRP, err := k.resolveRemotePath(ws, str0(i, "from"))
	if err != nil {
		return nil, "", err
	}
	_, toURI, toRP, err := k.resolveRemotePath(ws, str0(i, "to"))
	if err != nil {
		return nil, "", err
	}
	verb, tool := "复制", "fs_copy"
	if isMove {
		verb, tool = "移动", "fs_move"
	}
	preview := fmt.Sprintf("[SSH 远程] %s %s → %s", verb, fromURI, toURI)
	if i.Get("dryRun") == true {
		return u.NewObj("dryRun", true, "plan", preview), "", nil
	}
	dec, err := k.confirm(ctx, tool, verb+"远程路径「"+path.Base(fromRP)+"」？", u.NewObj("from", fromURI, "to", toURI), strp(preview), nil, ws)
	if err != nil {
		return nil, "", err
	}
	if isMove {
		err = k.d.Remote.Move(ctx, pid, fromRP, toRP)
	} else {
		err = k.d.Remote.Copy(ctx, pid, fromRP, toRP)
	}
	if err != nil {
		return nil, "", err
	}
	return u.NewObj("from", fromURI, "to", toURI), dec, nil
}

func (k *deskKit) remoteTrash(ctx context.Context, i *u.Obj, ws desktop.Workspace) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, str0(i, "path"))
	if err != nil {
		return nil, "", err
	}
	for _, r := range ws.Roots() {
		if pr, perr := sshremote.ParseURI(r); perr == nil && pr.RemotePath == rp {
			return nil, "", toolErr("denied", "不能删除已授权的远程根文件夹本身")
		}
	}
	preview := "[SSH 远程] 永久删除（SSH 环境无本地回收站）：" + uri
	if i.Get("dryRun") == true {
		return u.NewObj("dryRun", true, "plan", preview), "", nil
	}
	dec, err := k.confirm(ctx, "fs_trash", "确定删除远程路径「"+path.Base(rp)+"」？", u.NewObj("path", uri), strp(preview), nil, ws)
	if err != nil {
		return nil, "", err
	}
	if err := k.d.Remote.Remove(ctx, pid, rp, true); err != nil {
		return nil, "", err
	}
	return u.NewObj("path", uri, "trashed", true), dec, nil
}

func (k *deskKit) remoteWorkspaceRun(ctx context.Context, cmd string, timeoutSec int, ws desktop.Workspace, runCwd string, ec tools.ExecContext) (any, string, error) {
	pid, uri, rp, err := k.resolveRemotePath(ws, runCwd)
	if err != nil {
		return nil, "", err
	}
	dec, err := k.confirmFor(ctx, "workspace_run", "在远程 "+uri+" 里执行命令？", u.NewObj("cwd", uri, "command", cmd),
		strp("$ "+cmd+"\n（远程工作目录："+uri+"）"), runConfirm(), ws, ec.UserText)
	if err != nil {
		return nil, "", err
	}
	runCtx := ctx
	if runCtx == nil {
		runCtx = context.Background()
	}
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	r := k.d.Remote.RunShell(runCtx, pid, rp, cmd, int((time.Duration(timeoutSec)*time.Second)/time.Millisecond), RunOutputCap)
	if r.Aborted {
		return nil, "", toolErr("aborted", "远程命令已随对话停止而结束")
	}
	if err := k.beforeSend(ctx, ec.Provider); err != nil {
		return nil, "", err
	}
	k.markRead(ctx)
	var exit any
	if r.ExitCode != nil {
		exit = float64(*r.ExitCode)
	}
	o := u.NewObj("cwd", ws, "resolvedCwd", uri, "exitCode", exit)
	if r.Signal != "" {
		o.Set("signal", r.Signal)
	}
	o.Set("timedOut", r.TimedOut)
	o.Set("truncated", r.Truncated)
	o.Set("ms", float64(r.Ms))
	o.Set("stdout", WrapCommandOutput(r.Stdout))
	o.Set("stderr", WrapCommandOutput(r.Stderr))
	return o, dec, nil
}
