package bootstrap

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/studio"
)

func TestContextMcpWrapsStudioScopeAndProjectID(t *testing.T) {
	ud := t.TempDir()
	projDir := t.TempDir()
	conv := convstore.New(ud)
	if _, err := conv.Put(json.RawMessage(`{"id":"conv_real","backend":"nomi","projectId":"proj_42"}`), nil, nil); err != nil {
		t.Fatalf("conv.Put: %v", err)
	}
	svc := studio.New(studio.Options{
		UserData: ud,
		ResolveProjectRoot: func(id string) string {
			if id == "proj_42" {
				return projDir
			}
			return ""
		},
	})
	svc.SetPluginStudios([]pluginport.PluginStudioAsset{
		{PluginID: "nomi.studio.canvas", StudioType: "ui-canvas"},
	})

	wrapped := wrapContextScopedTools(studio.EditorToolDefinitions(svc), func() *convstore.Store { return conv })
	byName := make(map[string]tools.Definition, len(wrapped))
	for _, d := range wrapped {
		byName[d.Name] = d
	}

	ctx := tools.WithConversation(context.Background(), "cli-tab:mainchat:conv_real")

	// 1. studio_create_doc without passing projectId binds automatically to proj_42 and conv_real
	resRaw, err := byName["studio_create_doc"].Execute(ctx, map[string]any{
		"studioType": "ui-canvas",
		"title":      "Board A",
	}, tools.ExecContext{})
	if err != nil {
		t.Fatalf("studio_create_doc failed: %v", err)
	}
	res := resRaw.(map[string]any)
	docID, _ := res["docId"].(string)
	if docID == "" || res["projectId"] != "proj_42" || res["sessionId"] != "conv_real" {
		t.Fatalf("unexpected doc scope: %+v", res)
	}
	docRoot, ok := svc.ResolveDocRoot(docID)
	if !ok || !strings.HasPrefix(docRoot, filepath.Join(projDir, ".nomi", "studios")) {
		t.Fatalf("expected doc stored inside project .nomi/studios, got %q (ok=%v)", docRoot, ok)
	}

	// 2. Passing matching explicit projectId also succeeds (previously rejected as unbound session)
	resRaw2, err := byName["studio_create_doc"].Execute(ctx, map[string]any{
		"studioType": "ui-canvas",
		"title":      "Board B",
		"projectId":  "proj_42",
	}, tools.ExecContext{})
	if err != nil {
		t.Fatalf("studio_create_doc with explicit matching projectId failed: %v", err)
	}
	if resRaw2.(map[string]any)["projectId"] != "proj_42" {
		t.Fatalf("unexpected doc2 scope: %+v", resRaw2)
	}

	// 3. studio_upsert_items succeeds under the same cli-tab scope
	if _, err := byName["studio_upsert_items"].Execute(ctx, map[string]any{
		"docId": docID,
		"items": []map[string]any{
			{"title": "Screen 1", "contentType": "html", "payload": "<h1>Hello</h1>"},
		},
	}, tools.ExecContext{}); err != nil {
		t.Fatalf("studio_upsert_items failed: %v", err)
	}
}
