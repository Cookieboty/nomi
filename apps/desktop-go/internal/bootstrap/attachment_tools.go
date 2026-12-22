package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

// Attachment paths use the same live project/granted-directory policy as fs_read_text.
// Never derive filesystem authority from message text, exports or a model's cwd.
func attachmentToolOptions(userData string, d *desktop.Service, sharedConv ...*convstore.Store) convassets.ToolOptions {
	conv := func() *convstore.Store {
		if len(sharedConv) > 0 && sharedConv[0] != nil {
			return sharedConv[0]
		}
		return convstore.New(userData)
	}
	return convassets.ToolOptions{ReadPath: func(ctx context.Context, ec tools.ExecContext, path string) (string, []byte, error) {
		if d == nil || d.Broker == nil {
			return "", nil, errors.New("permission_denied")
		}
		meta, ok, err := conv().ConversationMeta(ec.ConversationID)
		if err != nil || !ok {
			return "", nil, convassets.ErrNotFound
		}
		var m struct {
			ProjectID string `json:"projectId"`
		}
		if err = json.Unmarshal(meta, &m); err != nil {
			return "", nil, err
		}
		ws := d.Broker.WorkspaceOf(m.ProjectID)
		g := d.Broker.Guard(path, "read", false)
		if !ws.Empty() {
			g, _ = d.Broker.GuardWorkspaceOrGranted(ws, path, "read", false)
		}
		if !g.OK || !d.Broker.WithinTaskPaths(ctx, g.Real) {
			return "", nil, errors.New("permission_denied")
		}
		if err = tools.CheckDataSend(ctx, ec.Provider); err != nil {
			return "", nil, err
		}
		f, err := os.Open(g.Real)
		if err != nil {
			return "", nil, err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return "", nil, err
		}
		ls, err := os.Lstat(g.Real)
		if err != nil {
			return "", nil, err
		}
		if !st.Mode().IsRegular() || ls.Mode()&os.ModeSymlink != 0 || !os.SameFile(st, ls) || st.Size() > convassets.MaxBytes {
			return "", nil, convassets.ErrIntegrity
		}
		b := make([]byte, st.Size())
		if _, err = io.ReadFull(f, b); err != nil {
			return "", nil, err
		}
		return filepath.Base(g.Real), b, ctx.Err()
	}}
}

const botManualConversationPrefix = "bot:manual:"

// botAttachmentOwnerID mirrors the frontend owner namespace used when a Bot
// composer imports an attachment. Bot runtime conversation ids contain ':',
// while convassets intentionally accepts only safe ids.
func botAttachmentOwnerID(botID string) string {
	var b strings.Builder
	b.WriteString("bot_manual_")
	for _, r := range botID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == len("bot_manual_") {
		b.WriteString("unknown")
	}
	if b.Len() > 200 {
		return b.String()[:200]
	}
	return b.String()
}

func conversationAttachmentOwner(conversationID string) (string, bool) {
	if !strings.HasPrefix(conversationID, botManualConversationPrefix) {
		return conversationID, false
	}
	return botAttachmentOwnerID(strings.TrimPrefix(conversationID, botManualConversationPrefix)), true
}

// Adapt storage ownership to the existing filesystem tools. No parser, paging
// format or new model-facing read tool is introduced here.
func conversationFiles(userData string, store *convassets.Store, sharedConv ...*convstore.Store) *igtools.ConversationFiles {
	conv := func() *convstore.Store {
		if len(sharedConv) > 0 && sharedConv[0] != nil {
			return sharedConv[0]
		}
		return convstore.New(userData)
	}
	return &igtools.ConversationFiles{
		List: func(ctx context.Context, ec tools.ExecContext) ([]igtools.ConversationFile, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			owner, botOwned := conversationAttachmentOwner(ec.ConversationID)
			if !botOwned {
				rows, err := conv().Messages(ec.ConversationID, 0)
				if err != nil {
					return nil, err
				}
				if err = store.AssociateMessages(ec.ConversationID, rows); err != nil {
					return nil, err
				}
			}
			refs, err := store.List(owner)
			if err != nil {
				return nil, err
			}
			files := make([]igtools.ConversationFile, 0, len(refs))
			for _, a := range refs {
				files = append(files, igtools.ConversationFile{Path: "attachment:" + a.ID, Name: a.Name, ID: a.ID, Kind: a.Kind, MIME: a.MIME, Source: a.Source, MessageID: a.MessageID, Size: a.Size, CreatedAt: a.CreatedAt})
			}
			return files, ctx.Err()
		},
		Resolve: func(ctx context.Context, ec tools.ExecContext, ref string) (igtools.ReadFile, bool, error) {
			owner, _ := conversationAttachmentOwner(ec.ConversationID)
			a, path, handled, err := store.FilePath(owner, ref)
			if !handled || err != nil {
				return igtools.ReadFile{}, handled, err
			}
			return igtools.ReadFile{Path: path, Reference: "attachment:" + a.ID, Verify: func() error {
				if err := ctx.Err(); err != nil {
					return err
				}
				return store.VerifyFile(owner, a.ID, path)
			}}, true, nil
		},
	}
}
