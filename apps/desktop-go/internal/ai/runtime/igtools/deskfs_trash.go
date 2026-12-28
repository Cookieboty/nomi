package igtools

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// writeFile(p, text, { flag: 'wx' })
func writeExcl(p, text string) error {
	fh, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return nodeFSErr(err, "open", p)
	}
	_, werr := fh.WriteString(text)
	cerr := fh.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

func (k *deskKit) trash(ctx context.Context, i *u.Obj, ec tools.ExecContext) (any, string, error) {
	ws := k.workspace(ctx, ec)
	if isSSHWorkspace(ws) {
		return k.remoteTrash(ctx, i, ws)
	}
	g, err := k.guard(ctx, i.Get("path"), "write", false, ws)
	if err != nil {
		return nil, "", err
	}
	st, err := os.Stat(g.Real)
	if err != nil {
		return nil, "", nodeFSErr(err, "stat", g.Real)
	}
	if err := k.assertNotRoot(g.Real, ws, "删除"); err != nil {
		return nil, "", err
	}
	count := 1
	if st.IsDir() {
		count = 0
		_ = filepath.WalkDir(g.Real, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if p != g.Real {
				count++
			}
			return nil
		})
	}
	kind := fmt.Sprintf("文件（%d 字节）", st.Size())
	if st.IsDir() {
		kind = fmt.Sprintf("文件夹（%d 项）", count)
	}
	preview := "移到回收站：" + g.Real + "\n类型：" + kind + "\n可以在「桌面能力 → 操作记录」或气泡里撤销。"
	if i.Get("dryRun") == true {
		return u.NewObj("dryRun", true, "plan", preview), "", nil
	}
	dec, err := k.confirm(ctx, "fs_trash", "要把「"+basename(g.Real)+"」移到回收站吗？", u.NewObj("path", g.Real), strp(preview), nil, wsFor(ws, g))
	if err != nil {
		return nil, "", err
	}
	rec, err := k.d.Trash.Trash(g.Real)
	if err != nil {
		return nil, "", err
	}
	e := k.d.Journal.Record("fs_trash", "trash "+basename(g.Real), []desktop.InverseOp{{Op: "restore", Stored: rec.Stored, Original: rec.Original}})
	return u.NewObj("path", g.Real, "trashed", true, "undoId", e.ID), dec, nil
}
