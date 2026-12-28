package igtools

// Shared filesystem readers. Workspace paths and conversation-owned references
// differ only in resolution; parsing, paging, policy and output stay identical.
import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	dparse "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/reminders"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (k *deskKit) statFile(ctx context.Context, i *u.Obj, ec tools.ExecContext) (any, string, error) {
	if IsConversationFilesRoot(str0(i, "path")) {
		if _, err := k.conversationFiles(ctx, ec); err != nil {
			return nil, "", err
		}
		return u.NewObj("path", ConversationFilesRoot, "type", "dir", "readable", false), "", nil
	}
	if ws := k.workspace(ctx, ec); isSSHWorkspace(ws) {
		return k.remoteStat(ctx, i, ws)
	}
	file, err := k.readFile(ctx, str0(i, "path"), ec)
	if err != nil {
		return nil, "", err
	}
	st, err := os.Stat(file.Path)
	if err != nil {
		return nil, "", nodeFSErr(err, "stat", file.Path)
	}
	typ := "file"
	if st.IsDir() {
		typ = "dir"
	}
	if err := file.Verify(); err != nil {
		return nil, "", err
	}
	return u.NewObj("path", file.Reference, "type", typ, "size", float64(st.Size()), "modified", isoOf(st.ModTime()),
		"readable", st.Mode().IsRegular() && dparse.IsSupported(file.Path)), "", nil
}

func (k *deskKit) readText(ctx context.Context, i *u.Obj, ec tools.ExecContext) (any, string, error) {
	if ws := k.workspace(ctx, ec); isSSHWorkspace(ws) {
		return k.remoteReadText(ctx, i, ec, ws)
	}
	file, err := k.readFile(ctx, str0(i, "path"), ec)
	if err != nil {
		return nil, "", err
	}
	r, err := k.readExtracted(file.Path)
	if err != nil {
		return nil, "", err
	}
	if err := k.beforeSend(ctx, ec.Provider); err != nil {
		return nil, "", err
	}
	if err := file.Verify(); err != nil {
		return nil, "", err
	}
	text := r.Text
	if r.PageTexts != nil {
		if pages := parsePages(str0(i, "pages"), len(r.PageTexts)); pages != nil {
			parts := make([]string, len(pages))
			for j, n := range pages {
				parts[j] = fmt.Sprintf("--- 第 %d 页 ---\n%s", n, r.PageTexts[n-1])
			}
			text = strings.Join(parts, "\n\n")
		}
	}
	off := num0(i, "offset")
	slice := u16slice(text, off, off+num0(i, "maxChars"))
	// 工作区与授权过的文件夹里的文件不算外部内容：读了之后改文件、委派不再因此每次都问
	// （网页、MCP、剪贴板、命令输出、委派结果仍然算，见 docs/features/privacy-security.md）
	meta := u.NewObj()
	if r.Pages != nil {
		meta.Set("pages", float64(*r.Pages))
	}
	total := u.UTF16Len(text)
	return u.NewObj("path", file.Reference, "mime", r.Mime, "text", desktop.WrapUntrusted(file.Reference, slice), "offset", float64(off),
		"totalChars", float64(total), "truncated", off+u.UTF16Len(slice) < total, "meta", meta), "", nil
}

func (k *deskKit) summarizeFile(ctx context.Context, i *u.Obj, ec tools.ExecContext) (any, string, error) {
	if ws := k.workspace(ctx, ec); isSSHWorkspace(ws) {
		return k.remoteSummarize(ctx, i, ec, ws)
	}
	file, err := k.readFile(ctx, str0(i, "path"), ec)
	if err != nil {
		return nil, "", err
	}
	r, err := k.readExtracted(file.Path)
	if err != nil {
		return nil, "", err
	}
	if reminders.TrimJS(r.Text) == "" {
		return nil, "", toolErr("empty", "没有提取到文本（可能是扫描版 PDF）")
	}
	if err := k.beforeSend(ctx, ec.Provider, "summary"); err != nil {
		return nil, "", err
	}
	sum, err := desktop.SummarizeText(k.d.Summarize, r.Text, str0(i, "style"), str0(i, "language"), num0(i, "maxWords"), basename(file.Path))
	if err != nil {
		return nil, "", err
	}
	if err := file.Verify(); err != nil {
		return nil, "", err
	}
	o := u.NewObj("path", file.Reference, "summary", desktop.WrapUntrusted(file.Reference, sum), "totalChars", float64(u.UTF16Len(r.Text)))
	if r.Pages != nil {
		o.Set("pages", float64(*r.Pages))
	}
	o.Set("truncated", u.UTF16Len(r.Text) > desktop.SummaryChunk*desktop.SummaryMaxChunks)
	return o, "", nil
}
