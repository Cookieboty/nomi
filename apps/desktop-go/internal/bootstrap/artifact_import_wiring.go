package bootstrap

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/imgassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/studio"
)

func (a *bootstrapApp) artifactImportToolDefs() []tools.Definition {
	if a == nil || a.chatAssetsLib == nil {
		return nil
	}
	var studioSvc *studio.Service
	if a.bundle != nil {
		studioSvc = a.bundle.Studio
	}
	return chatassets.ImportToolDefinitions(chatassets.ImportToolDeps{
		Library: a.chatAssetsLib,
		ResolveImagePath: func(ctx context.Context, ec tools.ExecContext, path string) (string, error) {
			if a.desktopSvc == nil || a.desktopSvc.Broker == nil {
				return "", imgassets.ErrLocalImageDenied
			}
			b := a.desktopSvc.Broker
			ws := b.WorkspaceOfContext(ctx, ec.ProjectID)
			if ws.Empty() && !filepath.IsAbs(path) {
				// 无项目时保留以首个非空授权目录为基准的相对路径。
				for _, sc := range b.Scopes() {
					dir := strings.TrimSpace(sc.Path)
					if dir != "" && (sc.Kind == "folder" || sc.Kind == "dir" || sc.Kind == "workspace" || sc.Kind == "") {
						path = filepath.Join(dir, filepath.FromSlash(path))
						break
					}
				}
			}
			g, _ := b.GuardWorkspaceOrGranted(ws, path, "read", false)
			if !g.OK || !b.WithinTaskPaths(ctx, g.Real) {
				return "", imgassets.ErrLocalImageDenied
			}
			return g.Real, nil
		},
		CanvasAvailable: func() bool { return studio.HasCanvasStudio(studioSvc) },
		AddToCanvas: func(ec tools.ExecContext, docID, title string, items []chatassets.ImportedCanvasImage) (chatassets.CanvasImportResult, error) {
			in := make([]studio.CanvasImageInput, len(items))
			for i, it := range items {
				in[i] = studio.CanvasImageInput{File: it.File, Title: it.Title, Data: it.Data, Width: it.Width, Height: it.Height}
			}
			cleanConv := strings.TrimPrefix(strings.TrimSpace(ec.ConversationID), "nomi:")
			res, err := studio.ImportImagesToCanvas(studioSvc, cleanConv, strings.TrimSpace(ec.ProjectID), docID, title, in)
			if err != nil {
				return chatassets.CanvasImportResult{}, err
			}
			return chatassets.CanvasImportResult{
				DocID: res.DocID, StudioType: res.StudioType, Title: res.Title,
				ItemCount: res.ItemCount, UpdatedItemIDs: res.UpdatedItemIDs,
				ChangedCount: res.ChangedCount, OpenComments: res.OpenComments, HeadRevision: res.HeadRevision,
			}, nil
		},
	})
}
