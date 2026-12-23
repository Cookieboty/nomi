package studio

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

func TestDualTrackStorageAndSymlinkRejection(t *testing.T) {
	userData, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	projRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := New(Options{
		UserData: userData,
		ResolveProjectRoot: func(pid string) string {
			if pid == "proj_1" {
				return projRoot
			}
			return ""
		},
	})

	projDoc, err := svc.CreateDoc(CreateDocInput{
		StudioType: "ui-canvas",
		Title:      "Project UI",
		ProjectID:  "proj_1",
		SessionID:  "sess_1",
	})
	if err != nil {
		t.Fatalf("CreateDoc project: %v", err)
	}
	draftDoc, err := svc.CreateDoc(CreateDocInput{
		StudioType: "slides-ppt",
		Title:      "Global Draft",
		SessionID:  "sess_2",
	})
	if err != nil {
		t.Fatalf("CreateDoc draft: %v", err)
	}

	projDir, ok := svc.ResolveDocRoot(projDoc.ID)
	if !ok || !strings.HasPrefix(projDir, filepath.Join(projRoot, ".nomi", "studios")) {
		t.Fatalf("expected project storage under .nomi/studios, got ok=%v dir=%s", ok, projDir)
	}
	draftDir, ok := svc.ResolveDocRoot(draftDoc.ID)
	if !ok || !strings.HasPrefix(draftDir, filepath.Join(userData, "studios")) {
		t.Fatalf("expected draft storage under userData/studios, got ok=%v dir=%s", ok, draftDir)
	}

	// Write a valid asset and read asset URL.
	assetURL, err := svc.WriteAsset(projDoc.ID, "thumb.png", []byte("png-bytes"))
	if err != nil {
		t.Fatalf("WriteAsset: %v", err)
	}
	if assetURL != "studio-asset://"+projDoc.ID+"/assets/thumb.png" {
		t.Fatalf("unexpected assetURL: %s", assetURL)
	}

	// Traversal must fail.
	if _, err := svc.ReadAssetURL(projDoc.ID, "../../etc/passwd"); err == nil {
		t.Fatal("expected traversal rejection")
	}

	// Outside file / symlink escape must fail in resolveInsideDocDir.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(projDir, "assets", "escape.txt")
	if err := os.Symlink(outside, linkPath); err == nil {
		if _, err := resolveInsideDocDir(projDir, "assets/escape.txt"); err == nil {
			t.Fatal("expected symlink escape rejection")
		}
	}
}

func TestRevisionDiffCommentsLayoutHandoffAndSummary(t *testing.T) {
	userData := t.TempDir()
	projADir := t.TempDir()
	var handoffEvents []HandoffEvent
	svc := New(Options{
		UserData: userData,
		ResolveProjectRoot: func(pid string) string {
			if pid == "proj_a" {
				return projADir
			}
			return ""
		},
		OnHandoff: func(ev HandoffEvent) {
			handoffEvents = append(handoffEvents, ev)
		},
	})

	if _, err := svc.CreateDoc(CreateDocInput{
		StudioType: "ui-canvas",
		Title:      "Unknown Proj",
		ProjectID:  "proj_missing",
	}); err == nil {
		t.Fatal("expected ErrEscape for unresolved projectId")
	}

	doc, err := svc.CreateDoc(CreateDocInput{
		StudioType: "ui-canvas",
		Title:      "Mobile Redesign",
		ProjectID:  "proj_a",
		SessionID:  "sess_a",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Agent upserts 2 items without MarkBaseline -> Changed=true on both.
	doc, updated, err := svc.UpsertItems(UpsertItemsInput{
		DocID:            doc.ID,
		ExpectedRevision: doc.HeadRevision,
		Author:           "agent",
		Items: []UpsertItemSpec{
			{ID: "ios_light", Title: "iOS Light", Group: "Login", Variant: "iOS-Light", ContentType: "html", Payload: "<div>v1</div>"},
			{ID: "and_dark", Title: "Android Dark", Group: "Login", Variant: "Android-Dark", ContentType: "html", Payload: "<div>v1</div>"},
		},
	})
	if err != nil || len(updated) != 2 {
		t.Fatalf("UpsertItems failed: len=%d err=%v", len(updated), err)
	}
	if !doc.Items["ios_light"].Changed {
		t.Fatal("expected agent item to start with Changed=true")
	}

	// Optimistic lock conflict test.
	if _, _, err := svc.UpsertItems(UpsertItemsInput{
		DocID:            doc.ID,
		ExpectedRevision: 1,
		Items:            []UpsertItemSpec{{ID: "ios_light", Title: "x", ContentType: "html", Payload: "y"}},
	}); err != ErrConflict {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Add & reply comment -> Summary reflects changed=2 open=1.
	ann, _, err := svc.AddComment(AddCommentInput{
		DocID:  doc.ID,
		ItemID: "ios_light",
		Body:   "Increase button contrast",
		Anchor: &StudioAnnotationAnchor{XPct: 0.4, YPct: 0.8},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ReplyComment(doc.ID, ann.ID, "agent", "Will adjust to #111"); err != nil {
		t.Fatal(err)
	}

	sum := svc.Summary()
	if sum.ByProject["proj_a"].ItemCount != 2 || sum.ByProject["proj_a"].OpenComments != 1 || sum.ByProject["proj_a"].ChangedCount != 2 {
		t.Fatalf("unexpected project summary: %+v", sum.ByProject["proj_a"])
	}
	if sum.BySession["sess_a"].ItemCount != 2 {
		t.Fatalf("unexpected session summary: %+v", sum.BySession["sess_a"])
	}

	// Arrange matrix layout.
	doc, err = svc.ArrangeLayout(ArrangeLayoutInput{DocID: doc.ID, Mode: "matrix", GapX: 40})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Items["and_dark"].Layout.X <= doc.Items["ios_light"].Layout.X {
		t.Fatalf("expected matrix row x ordering, got %+v vs %+v", doc.Items["ios_light"].Layout, doc.Items["and_dark"].Layout)
	}

	// Resolve comment & accept revision for ios_light.
	if _, _, err := svc.ResolveComment(doc.ID, ann.ID, "resolved", "run_1", "Fixed contrast"); err != nil {
		t.Fatal(err)
	}
	doc, err = svc.AcceptRevision(doc.ID, []string{"ios_light"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Items["ios_light"].Changed {
		t.Fatal("expected ios_light Changed=false after AcceptRevision")
	}
	if !doc.Items["and_dark"].Changed {
		t.Fatal("expected and_dark to remain Changed=true")
	}

	diff, err := svc.GetRevisionDiff(doc.ID, 0)
	if err != nil || len(diff.Items) != 2 {
		t.Fatalf("GetRevisionDiff: %v len=%d", err, len(diff.Items))
	}

	// Cross-plugin handoff.
	handoff, err := svc.Handoff(HandoffInput{
		SourceDocID:      doc.ID,
		TargetStudioType: "slides-ppt",
		TargetTitle:      "Design Review Deck",
		ItemIDs:          []string{"ios_light"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if handoff.TargetDoc.StudioType != "slides-ppt" || len(handoff.CopiedItemIDs) != 1 || len(handoffEvents) != 1 {
		t.Fatalf("unexpected handoff: %+v events=%d", handoff, len(handoffEvents))
	}
	var copiedItem StudioItem
	for _, it := range handoff.TargetDoc.Items {
		copiedItem = it
	}
	if copiedItem.Provenance == nil || len(copiedItem.Provenance.DerivedFromItemIDs) != 1 || copiedItem.Provenance.DerivedFromItemIDs[0] != "ios_light" {
		t.Fatalf("missing provenance on handoff item: %+v", copiedItem.Provenance)
	}
}

func TestBridgeMethodsAndTools(t *testing.T) {
	userData := t.TempDir()
	devDir := filepath.Join(t.TempDir(), "demo.studio")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "index.html"), []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestJSON := `{
		"schemaVersion": 1,
		"id": "demo.studio",
		"version": "1.0.0",
		"bridgeApiVersion": "1.0",
		"name": {"zh": "Demo", "en": "Demo"},
		"permissions": ["bridge:studio.read", "bridge:studio.write", "bridge:studio.export"],
		"contributes": {
			"studios": [{
				"studioType": "ui-canvas",
				"id": "canvas",
				"title": {"zh": "画布", "en": "Canvas"},
				"entry": "index.html"
			}]
		}
	}`
	if err := os.WriteFile(filepath.Join(devDir, "manifest.json"), []byte(manifestJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	psvc := plugins.New(filepath.Join(userData, "plugins"), nil)
	if _, err := psvc.MountDevDir(devDir); err != nil {
		t.Fatalf("MountDevDir: %v", err)
	}
	if _, err := psvc.Grant("demo.studio", []string{"bridge:studio.read", "bridge:studio.write", "bridge:studio.export"}); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if _, err := psvc.SetEnabled("demo.studio", true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	p1Root := t.TempDir()
	p2Root := t.TempDir()
	svc := New(Options{
		UserData: userData,
		ResolveProjectRoot: func(pid string) string {
			switch pid {
			case "p1":
				return p1Root
			case "p2":
				return p2Root
			default:
				return ""
			}
		},
	})
	svc.SetPluginStudios(psvc.ActiveStudioAssets())
	exportTarget := filepath.Join(t.TempDir(), "out.png")
	RegisterBridgeMethods(psvc.Bridge(), svc, psvc, func(_, _, _ string, _ []string) (string, error) {
		return exportTarget, nil
	})

	// Create & upsert via Agent Tools.
	toolMap := map[string]tools.Definition{}
	for _, def := range ToolDefinitions(svc) {
		toolMap[def.Name] = def
	}
	// Cross-project create must be rejected.
	if _, err := toolMap["studio_create_doc"].Execute(context.Background(), map[string]any{
		"studioType": "ui-canvas",
		"title":      "Evil Cross Proj",
		"projectId":  "p2",
	}, tools.ExecContext{ProjectID: "p1", ConversationID: "c1"}); err == nil {
		t.Fatal("expected cross-project studio_create_doc rejection")
	}

	resCreate, err := toolMap["studio_create_doc"].Execute(context.Background(), map[string]any{
		"studioType": "ui-canvas",
		"title":      "Tool Canvas",
	}, tools.ExecContext{ProjectID: "p1", ConversationID: "c1"})
	if err != nil {
		t.Fatalf("studio_create_doc tool: %v", err)
	}
	docID := resCreate.(map[string]any)["docId"].(string)

	// Cross-project upsert must be rejected cleanly.
	if _, err := toolMap["studio_upsert_items"].Execute(context.Background(), map[string]any{
		"docId": docID,
		"items": []map[string]any{{"title": "Nope", "contentType": "html", "payload": "x"}},
	}, tools.ExecContext{ProjectID: "p2", ConversationID: "c2"}); err == nil {
		t.Fatal("expected cross-project studio_upsert_items rejection")
	}

	resUpsert, err := toolMap["studio_upsert_items"].Execute(context.Background(), map[string]any{
		"docId": docID,
		"items": []map[string]any{
			{"title": "Screen 1", "contentType": "html", "payload": "<h1>Hi</h1>"},
		},
	}, tools.ExecContext{ProjectID: "p1", ConversationID: "c1"})
	if err != nil {
		t.Fatalf("studio_upsert_items tool: %v", err)
	}
	if resUpsert.(map[string]any)["itemCount"] != 1 {
		t.Fatalf("unexpected upsert result: %#v", resUpsert)
	}

	// Open host mount bound to docID + project p1 + studioType ui-canvas.
	if err := psvc.Bridge().OpenMount(plugins.BridgeMount{
		MountID:    "m1",
		PluginID:   "demo.studio",
		Slot:       "studio",
		SlotID:     "canvas",
		DocID:      docID,
		ProjectID:  "p1",
		StudioType: "ui-canvas",
	}); err != nil {
		t.Fatalf("OpenMount: %v", err)
	}

	// Bridge RPC upsert forces Author = plugin:demo.studio and content-addressed payload.
	bridgeUp := psvc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "demo.studio",
		MountID:  "m1",
		Method:   "studio.upsertItems",
		Params: map[string]any{
			"docId":  docID,
			"author": "spoofed-user",
			"items": []map[string]any{
				{"id": "Card_1", "title": "From Plugin", "contentType": "html", "payload": "<div>v1</div>"},
			},
		},
	})
	if !bridgeUp.OK {
		t.Fatalf("bridge studio.upsertItems failed: %+v", bridgeUp)
	}
	revs, err := svc.ListRevisions(docID)
	if err != nil || len(revs) == 0 || revs[len(revs)-1].Author != "plugin:demo.studio" {
		t.Fatalf("expected author=plugin:demo.studio, got %+v err=%v", revs, err)
	}

	// Case-insensitive conflict in UpsertItems must fail atomically before writing any items.
	if _, _, err := svc.UpsertItems(UpsertItemsInput{
		DocID: docID,
		Items: []UpsertItemSpec{
			{ID: "card_new", Title: "OK", ContentType: "html", Payload: "<p>new</p>"},
			{ID: "card_1", Title: "Conflict", ContentType: "html", Payload: "<p>dup</p>"},
		},
	}); err == nil {
		t.Fatal("expected case-insensitive item ID conflict error")
	}
	vAfter, _ := svc.GetDoc(docID, false)
	if _, exists := vAfter.Document.Items["card_new"]; exists {
		t.Fatal("expected atomic validation to prevent partial upsert of card_new")
	}

	// Create other doc of uncontributed studioType; bridge access must be FORBIDDEN.
	otherDoc, err := svc.CreateDoc(CreateDocInput{
		StudioType: "slides-ppt",
		Title:      "Other Deck",
		ProjectID:  "p1",
	})
	if err != nil {
		t.Fatal(err)
	}
	crossResp := psvc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "demo.studio",
		MountID:  "m1",
		Method:   "studio.getOutline",
		Params:   map[string]any{"docId": otherDoc.ID},
	})
	if crossResp.OK || crossResp.ErrorCode != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN on cross-doc/cross-studioType bridge access, got %+v", crossResp)
	}

	// Revision pruning + orphan payload GC across 25 commits (retains 20 newest).
	for i := 0; i < 25; i++ {
		if _, _, err := svc.UpsertItems(UpsertItemsInput{
			DocID: docID,
			Items: []UpsertItemSpec{{ID: "Card_1", Title: "Iter", ContentType: "html", Payload: string(rune('a'+i)) + strings.Repeat("x", 10)}},
		}); err != nil {
			t.Fatalf("iter %d upsert: %v", i, err)
		}
	}
	prunedRevs, err := svc.ListRevisions(docID)
	if err != nil || len(prunedRevs) != maxRetainedRevisions {
		t.Fatalf("expected %d retained revisions, got %d (err=%v)", maxRetainedRevisions, len(prunedRevs), err)
	}

	// Read outline via Bridge RPC.
	resp := psvc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "demo.studio",
		MountID:  "m1",
		Method:   "studio.getOutline",
		Params:   map[string]any{"docId": docID},
	})
	if !resp.OK {
		t.Fatalf("bridge studio.getOutline failed: %+v", resp)
	}

	// Reject disallowed extension on export.saveFile.
	badExp := psvc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "demo.studio",
		MountID:  "m1",
		Method:   "export.saveFile",
		Params:   map[string]any{"defaultName": "evil.exe", "contentText": "mz"},
	})
	if badExp.OK || badExp.ErrorCode != "BAD_INPUT" {
		t.Fatalf("expected BAD_INPUT on .exe export, got %+v", badExp)
	}

	// Allowed .png export succeeds.
	okExp := psvc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "demo.studio",
		MountID:  "m1",
		Method:   "export.saveFile",
		Params: map[string]any{
			"defaultName":   "frame.png",
			"contentBase64": base64.StdEncoding.EncodeToString([]byte("PNGDATA")),
		},
	})
	if !okExp.OK {
		t.Fatalf("expected export.saveFile ok, got %+v", okExp)
	}
	// Verify missing permission fails cleanly.
	roDir := filepath.Join(t.TempDir(), "ro.studio")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roDir, "manifest.json"), []byte(`{
		"schemaVersion": 1,
		"id": "ro.studio",
		"version": "1.0.0",
		"name": {"zh": "RO", "en": "RO"},
		"permissions": ["bridge:studio.read"]
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := psvc.MountDevDir(roDir); err != nil {
		t.Fatalf("MountDevDir ro: %v", err)
	}
	if _, err := psvc.Grant("ro.studio", []string{"bridge:studio.read"}); err != nil {
		t.Fatalf("Grant ro: %v", err)
	}
	if _, err := psvc.SetEnabled("ro.studio", true); err != nil {
		t.Fatalf("SetEnabled ro: %v", err)
	}
	denied := psvc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "ro.studio",
		MountID:  "m2",
		Method:   "studio.createDoc",
		Params:   map[string]any{"studioType": "ui-canvas", "title": "Nope"},
	})
	if denied.OK || denied.ErrorCode != "PERMISSION_DENIED" {
		t.Fatalf("expected PERMISSION_DENIED, got %+v", denied)
	}

	b, err := os.ReadFile(exportTarget)
	if err != nil || string(b) != "PNGDATA" {
		t.Fatalf("exported file mismatch: err=%v data=%q", err, string(b))
	}
}

func TestFailedStudioRevisionWriteLeavesHeadRetryable(t *testing.T) {
	svc := New(Options{UserData: t.TempDir()})
	doc, err := svc.CreateDoc(CreateDocInput{StudioType: "ui-canvas"})
	if err != nil {
		t.Fatal(err)
	}
	dir, ok := svc.ResolveDocRoot(doc.ID)
	if !ok {
		t.Fatal("document directory not found")
	}
	blocked := filepath.Join(dir, "revisions", "000002.json")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	pages := []StudioPage{{ID: "page_1", Title: "Updated", Order: 0}}
	if _, err := svc.UpdatePages(doc.ID, 1, pages); err == nil {
		t.Fatal("update succeeded while revision path was blocked")
	}
	view, err := svc.GetDoc(doc.ID, false)
	if err != nil || view.Document.HeadRevision != 1 {
		t.Fatalf("failed update changed document head: %+v, %v", view, err)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdatePages(doc.ID, 1, pages); err != nil {
		t.Fatalf("retry at original head failed: %v", err)
	}
	if err := svc.store.saveRevision(dir, StudioRevision{Revision: 3}); err != nil {
		t.Fatal(err)
	}
	revisions, err := svc.ListRevisions(doc.ID)
	if err != nil || len(revisions) != 2 || revisions[1].Revision != 2 {
		t.Fatalf("unexpected committed history: %+v, %v", revisions, err)
	}
}

func TestEmptyShellDocExcludedFromSummary(t *testing.T) {
	userData := t.TempDir()
	projRoot := t.TempDir()
	svc := New(Options{
		UserData: userData,
		ResolveProjectRoot: func(pid string) string {
			if pid == "proj_empty" {
				return projRoot
			}
			return ""
		},
	})
	doc, err := svc.CreateDoc(CreateDocInput{
		StudioType: "ui-canvas",
		Title:      "Empty Canvas",
		ProjectID:  "proj_empty",
		SessionID:  "nomi:sess_empty",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sum := svc.Summary(); sum.TotalDocs != 0 || sum.ByProject["proj_empty"].DocCount != 0 || sum.BySession["sess_empty"].DocCount != 0 {
		t.Fatalf("expected empty shell doc excluded from summary, got %+v", sum)
	}
	// ListDocs still returns it so users can find and delete it.
	if docs := svc.ListDocs(ListFilter{}); len(docs) != 1 || docs[0].ID != doc.ID {
		t.Fatalf("expected ListDocs to retain empty shell doc, got %+v", docs)
	}
	if _, _, err := svc.UpsertItems(UpsertItemsInput{
		DocID:  doc.ID,
		Author: "user",
		Items:  []UpsertItemSpec{{ID: "i1", Title: "Card", ContentType: "html", Payload: "<div/>"}},
	}); err != nil {
		t.Fatal(err)
	}
	sum := svc.Summary()
	if sum.TotalDocs != 1 || sum.ByProject["proj_empty"].ItemCount != 1 || sum.BySession["sess_empty"].ItemCount != 1 {
		t.Fatalf("expected populated doc in summary, got %+v", sum)
	}
	if err := svc.DeleteDoc(doc.ID); err != nil {
		t.Fatal(err)
	}
	if sum := svc.Summary(); sum.TotalDocs != 0 || len(sum.ByProject) != 0 || len(sum.BySession) != 0 {
		t.Fatalf("expected summary cleared after delete, got %+v", sum)
	}
}
