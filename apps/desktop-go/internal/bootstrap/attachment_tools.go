package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

// Attachment paths use the same live project/granted-directory policy as fs_read_text.
// Never derive filesystem authority from message text, exports or a model's cwd.
func attachmentToolOptions(userData string, d *desktop.Service) convassets.ToolOptions {
	return convassets.ToolOptions{RefreshIndex: func(ctx context.Context, id string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		store := convstore.New(userData)
		rows, err := store.Messages(id, 0)
		if err != nil {
			return err
		}
		return store.Assets().AssociateMessages(id, rows)
	}, ReadPath: func(ctx context.Context, ec tools.ExecContext, path string) (string, []byte, error) {
		if d == nil || d.Broker == nil {
			return "", nil, errors.New("permission_denied")
		}
		meta, ok, err := convstore.New(userData).ConversationMeta(ec.ConversationID)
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
