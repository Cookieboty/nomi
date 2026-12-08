package igtools

import (
	"context"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	dparse "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const ConversationFilesRoot = "attachment:"

// ConversationFiles only resolves owned immutable files. It does not implement
// a second reader: fs_read_text/fs_summarize keep their parser, paging, provider
// checks, untrusted-data envelope and audit trail.
type ConversationFiles struct {
	List    func(context.Context, tools.ExecContext) ([]ConversationFile, error)
	Resolve func(context.Context, tools.ExecContext, string) (ReadFile, bool, error)
}

type ConversationFile struct {
	Path, Name, ID, Kind, MIME, Source, MessageID string
	Size, CreatedAt                               int64
}

type ReadFile struct {
	Path      string       // local parse input, never an authorization for its parent
	Reference string       // stable public path returned to the model
	Verify    func() error // recheck ownership/integrity after parsing or async work
}

func IsConversationFilesRoot(path string) bool {
	return path == ConversationFilesRoot || path == "attachment:/" || path == "attachment://"
}

func (k *deskKit) readFile(ctx context.Context, path string, ec tools.ExecContext) (ReadFile, error) {
	if err := ctx.Err(); err != nil {
		return ReadFile{}, err
	}
	if k.d.ConversationFiles != nil && k.d.ConversationFiles.Resolve != nil {
		f, handled, err := k.d.ConversationFiles.Resolve(ctx, ec, path)
		if handled {
			if err != nil {
				return ReadFile{}, err
			}
			if err = k.beforeSend(ctx, ec.Provider); err != nil {
				return ReadFile{}, err
			}
			k.markRead(ctx)
			return f, nil
		}
	}
	g, err := k.guard(ctx, path, "read", false, k.d.Broker.WorkspaceOf(k.project(ec)))
	if err != nil {
		return ReadFile{}, err
	}
	return ReadFile{Path: g.Real, Reference: g.Real, Verify: func() error { return ctx.Err() }}, nil
}

func (k *deskKit) conversationFiles(ctx context.Context, ec tools.ExecContext) ([]ConversationFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if k.d.ConversationFiles == nil || k.d.ConversationFiles.List == nil {
		return nil, toolErr("unavailable", "Conversation files are unavailable")
	}
	if err := k.beforeSend(ctx, ec.Provider); err != nil {
		return nil, err
	}
	files, err := k.d.ConversationFiles.List(ctx, ec)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(files, func(i, j int) bool {
		if files[i].Name == files[j].Name {
			return files[i].ID < files[j].ID
		}
		return files[i].Name < files[j].Name
	})
	k.markRead(ctx)
	return files, ctx.Err()
}

func (k *deskKit) listConversationFiles(ctx context.Context, i *u.Obj, ec tools.ExecContext) (any, string, error) {
	files, err := k.conversationFiles(ctx, ec)
	if err != nil {
		return nil, "", err
	}
	off, limit := num0(i, "offset"), num0(i, "limit")
	lo := min(off, len(files))
	hi := lo + min(limit, len(files)-lo)
	entries := []any{}
	for _, f := range files[lo:hi] {
		entries = append(entries, u.NewObj("name", f.Name, "path", f.Path, "type", "file", "size", float64(f.Size),
			"attachmentId", f.ID, "kind", f.Kind, "mime", f.MIME, "source", f.Source,
			"messageId", f.MessageID, "createdAt", float64(f.CreatedAt), "readable", f.Kind != "image" && dparse.IsSupported(f.Name)))
	}
	return u.NewObj("path", ConversationFilesRoot, "entries", entries, "total", float64(len(files)), "offset", float64(off), "truncated", hi < len(files)), "", nil
}

func (k *deskKit) searchConversationFiles(ctx context.Context, i *u.Obj, ec tools.ExecContext) (any, string, error) {
	files, err := k.conversationFiles(ctx, ec)
	if err != nil {
		return nil, "", err
	}
	match, err := desktop.GlobToRegExp(str0(i, "name"))
	if err != nil {
		return nil, "", err
	}
	results := []any{}
	limit := num0(i, "limit")
	for _, f := range files {
		if len(results) >= limit {
			break
		}
		if i.Has("name") && !match.MatchString(f.Name) {
			continue
		}
		if i.Has("contains") {
			if f.Kind == "image" || f.Size > 2*1024*1024 || !dparse.IsSupported(f.Name) || dparse.DocExts[dparse.ExtOf(f.Name)] {
				continue
			}
			rf, err := k.readFile(ctx, f.Path, ec)
			if err != nil {
				return nil, "", err
			}
			text, err := k.readExtracted(rf.Path)
			if err != nil {
				return nil, "", err
			}
			if err = rf.Verify(); err != nil {
				return nil, "", err
			}
			if !strings.Contains(strings.ToLower(text.Text), strings.ToLower(str0(i, "contains"))) {
				continue
			}
		}
		results = append(results, u.NewObj("path", f.Path, "name", f.Name, "size", float64(f.Size)))
	}
	return u.NewObj("results", results, "truncated", len(results) >= limit), "", ctx.Err()
}
