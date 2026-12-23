package bootstrap

import (
	"context"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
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
		ResolveAllowedRoots: func(_ context.Context, ec tools.ExecContext) []string {
			if a.desktopSvc == nil || a.desktopSvc.Broker == nil {
				return nil
			}
			var roots []string
			seen := map[string]bool{}
			add := func(dir string) {
				d := strings.TrimSpace(dir)
				if d != "" && !seen[d] {
					seen[d] = true
					roots = append(roots, d)
				}
			}
			if pid := strings.TrimSpace(ec.ProjectID); pid != "" {
				ws := a.desktopSvc.Broker.WorkspaceOf(pid)
				add(ws.Primary)
				for _, extra := range ws.Extra {
					add(extra)
				}
			}
			for _, sc := range a.desktopSvc.Broker.Scopes() {
				if sc.Kind == "" || sc.Kind == "dir" || sc.Kind == "folder" || sc.Kind == "workspace" {
					add(sc.Path)
				}
			}
			return roots
		},
		CanvasAvailable: func() bool {
			if studioSvc == nil {
				return false
			}
			for _, ed := range studioSvc.ListPluginStudios() {
				if ed.StudioType == "ui-canvas" {
					return true
				}
			}
			return false
		},
		AddToCanvas: func(ec tools.ExecContext, docID, title string, items []chatassets.ImportedCanvasImage) (chatassets.CanvasImportResult, error) {
			if studioSvc == nil {
				return chatassets.CanvasImportResult{}, studio.ErrNotFound
			}
			cleanConv := strings.TrimPrefix(strings.TrimSpace(ec.ConversationID), "nomi:")
			projectID := strings.TrimSpace(ec.ProjectID)
			var doc studio.StudioDocument
			var err error
			if docID != "" {
				doc, err = studioSvc.AuthorizeDocScope(docID, projectID, cleanConv)
				if err != nil {
					return chatassets.CanvasImportResult{}, err
				}
			} else {
				if title == "" {
					title = "Visual Drafts"
				}
				doc, err = studioSvc.CreateDoc(studio.CreateDocInput{
					StudioType: "ui-canvas",
					Title:      title,
					ProjectID:  projectID,
					SessionID:  cleanConv,
				})
				if err != nil {
					return chatassets.CanvasImportResult{}, err
				}
			}
			specs := make([]studio.UpsertItemSpec, 0, len(items))
			for idx, it := range items {
				assetURL, err := studioSvc.WriteAsset(doc.ID, "assets/"+it.File, it.Data)
				if err != nil {
					return chatassets.CanvasImportResult{}, err
				}
				w := 480.0
				h := 320.0
				if it.Width > 0 && it.Height > 0 {
					ratio := float64(it.Height) / float64(it.Width)
					h = w * ratio
					if h < 180 {
						h = 180
					} else if h > 720 {
						h = 720
					}
				}
				specs = append(specs, studio.UpsertItemSpec{
					Title:        it.Title,
					ContentType:  "image",
					Payload:      assetURL,
					ThumbnailRef: assetURL,
					Layout: &studio.StudioLayout{
						W:     w,
						H:     h,
						Order: idx,
					},
					Provenance: &studio.StudioProvenance{SessionID: cleanConv},
				})
			}
			doc, updated, err := studioSvc.UpsertItems(studio.UpsertItemsInput{
				DocID:   doc.ID,
				Author:  "agent",
				Summary: "Import images to canvas",
				Items:   specs,
			})
			if err != nil {
				return chatassets.CanvasImportResult{}, err
			}
			if arranged, err := studioSvc.ArrangeLayout(studio.ArrangeLayoutInput{
				DocID:   doc.ID,
				Mode:    "grid",
				Columns: 3,
				GapX:    48,
				GapY:    48,
			}); err == nil {
				doc = arranged
			}
			changedCount := 0
			for _, item := range doc.Items {
				if item.Changed {
					changedCount++
				}
			}
			openComments := 0
			for _, ann := range doc.Annotations {
				if ann.Status == "open" {
					openComments++
				}
			}
			return chatassets.CanvasImportResult{
				DocID:          doc.ID,
				StudioType:     doc.StudioType,
				Title:          doc.Title,
				ItemCount:      len(doc.Items),
				UpdatedItemIDs: updated,
				ChangedCount:   changedCount,
				OpenComments:   openComments,
				HeadRevision:   doc.HeadRevision,
			}, nil
		},
	})
}
