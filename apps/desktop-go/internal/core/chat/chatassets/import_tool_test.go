package chatassets

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, G: 100, B: 80, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArtifactImportImagesTool(t *testing.T) {
	ud := t.TempDir()
	workspace := t.TempDir()
	outside := t.TempDir()

	wsImg := filepath.Join(workspace, "desktop-home.png")
	if err := os.WriteFile(wsImg, makeTestPNG(t, 320, 200), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideImg := filepath.Join(outside, "secret.png")
	if err := os.WriteFile(outsideImg, makeTestPNG(t, 16, 16), 0o600); err != nil {
		t.Fatal(err)
	}

	changed := 0
	lib := New(Deps{
		ChatRoot:  filepath.Join(ud, "chat"),
		OnChanged: func() { changed++ },
	})

	var canvasGot []ImportedCanvasImage
	defs := ImportToolDefinitions(ImportToolDeps{
		Library: lib,
		ResolveAllowedRoots: func(context.Context, tools.ExecContext) []string {
			return []string{workspace}
		},
		CanvasAvailable: func() bool { return true },
		AddToCanvas: func(_ tools.ExecContext, _, title string, items []ImportedCanvasImage) (CanvasImportResult, error) {
			canvasGot = items
			return CanvasImportResult{
				DocID:          "doc_canvas1",
				StudioType:     "ui-canvas",
				Title:          title,
				ItemCount:      len(items),
				UpdatedItemIDs: []string{"itm_1"},
				HeadRevision:   2,
			}, nil
		},
	})
	if len(defs) != 1 {
		t.Fatalf("expected 1 tool def, got %d", len(defs))
	}
	exec := defs[0].Execute
	ec := tools.ExecContext{
		ConversationID: "conv_123",
		ProjectID:      "proj_abc",
		Provider:       &tools.ToolCallProvider{ID: "cli:codex"},
	}

	// Reject outside path
	if _, err := exec(context.Background(), map[string]any{
		"images": []map[string]any{{"path": outsideImg}},
	}, ec); err == nil {
		t.Fatal("expected outside path to be rejected")
	}

	// Import valid relative path with addToCanvas=true
	rawRes, err := exec(context.Background(), map[string]any{
		"images": []map[string]any{
			{"path": "desktop-home.png", "title": "Desktop Home", "tags": []string{"desktop"}},
		},
		"addToCanvas": true,
		"canvasTitle": "Desktop Pages",
	}, ec)
	if err != nil {
		t.Fatalf("import failed: %v", err)
	}
	res := rawRes.(map[string]any)
	if res["ok"] != true || res["importedCount"] != 1 || res["docId"] != "doc_canvas1" {
		t.Fatalf("unexpected res: %+v", res)
	}
	if changed != 1 {
		t.Fatalf("expected OnChanged once, got %d", changed)
	}
	items := lib.List()
	if len(items) != 1 {
		t.Fatalf("expected 1 asset in library, got %d", len(items))
	}
	it := items[0]
	if !strings.HasPrefix(it.File, "codex-") || it.ConversationID != "conv_123" || it.ProjectID != "proj_abc" || it.Prompt != "Desktop Home" {
		t.Fatalf("unexpected item metadata: %+v", it)
	}
	if it.Width != 320 || it.Height != 200 {
		t.Fatalf("unexpected dimensions: %dx%d", it.Width, it.Height)
	}
	if len(canvasGot) != 1 || canvasGot[0].File != it.File {
		t.Fatalf("unexpected canvas handoff: %+v", canvasGot)
	}
}
