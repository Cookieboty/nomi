package studio_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/studio"
)

func TestStudioTemplatesBuiltinAndPluginSync(t *testing.T) {
	dir := t.TempDir()
	svc := studio.New(studio.Options{
		UserData:     filepath.Join(dir, "ud"),
		LibraryState: func() (bool, bool) { return true, true },
	})
	svc.SetPluginStudios([]pluginport.PluginStudioAsset{{
		PluginID:   "nomi.studio-canvas",
		StudioType: "ui-canvas",
		ID:         "canvas",
		Title:      map[string]string{"en": "Canvas", "zh": "画板"},
	}})

	// Built-in markdown + ui-canvas templates
	list := svc.ListTemplates("")
	if len(list) < 4 {
		t.Fatalf("expected >= 4 built-in templates, got %d", len(list))
	}
	mdOnly := svc.ListTemplates("markdown")
	if len(mdOnly) != 3 {
		t.Fatalf("expected 3 markdown templates, got %d", len(mdOnly))
	}

	// Plugin-contributed template parsing and lookup
	parsed := studio.ParsePluginStudioTemplates([]pluginport.PluginStudioTemplateAsset{{
		PluginID: "acme.docs",
		Entry:    "templates/changelog.json",
		RawJSON:  `{"id":"release-notes","studioType":"markdown","title":{"en":"Release Notes","zh":"发版说明"},"guidance":"Summarize highlights.","starterBody":"# Release\n"}`,
	}})
	if len(parsed) != 1 || parsed[0].ID != "plugin:acme.docs:release-notes" {
		t.Fatalf("unexpected parsed templates: %+v", parsed)
	}
	svc.SetPluginTemplates(parsed)
	if _, ok := svc.GetTemplate("plugin:acme.docs:release-notes"); !ok {
		t.Fatal("expected plugin template to be retrievable")
	}

	// Tool execution: list summary & fetch full guidance
	var listTool *tools.Definition
	for _, td := range studio.ToolDefinitions(svc) {
		if td.Name == "studio_list_templates" {
			cp := td
			listTool = &cp
			break
		}
	}
	if listTool == nil {
		t.Fatal("missing studio_list_templates tool definition")
	}
	res, err := listTool.Execute(context.Background(), map[string]any{"studioType": "markdown"}, tools.ExecContext{ConversationID: "c1"})
	if err != nil {
		t.Fatalf("studio_list_templates failed: %v", err)
	}
	m := res.(map[string]any)
	items := m["templates"].([]map[string]any)
	if len(items) != 4 {
		t.Fatalf("expected 4 markdown templates including plugin template, got %d", len(items))
	}

	detail, err := listTool.Execute(context.Background(), map[string]any{"templateId": "ui-comparison-board"}, tools.ExecContext{ConversationID: "c1"})
	if err != nil {
		t.Fatalf("studio_list_templates detail failed: %v", err)
	}
	tpl := detail.(map[string]any)["template"].(studio.StudioTemplate)
	if len(tpl.StarterItems) != 4 {
		t.Fatalf("expected 4 starter items in ui-comparison-board, got %d", len(tpl.StarterItems))
	}

	// Applying a canvas starter template seeds pages and 4 artboards
	doc, err := svc.CreateDoc(studio.CreateDocInput{StudioType: "ui-canvas", Title: "Compare", SessionID: "c1"})
	if err != nil {
		t.Fatalf("CreateDoc failed: %v", err)
	}
	seeded, applied, err := svc.ApplyTemplate(doc.ID, "ui-comparison-board")
	if err != nil || !applied || len(seeded.Items) != 4 {
		t.Fatalf("ApplyTemplate failed: applied=%v items=%d err=%v", applied, len(seeded.Items), err)
	}
}
