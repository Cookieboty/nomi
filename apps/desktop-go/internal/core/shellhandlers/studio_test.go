package shellhandlers_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procs"
)

func callRouterRPC(t *testing.T, s *contract.Session, ch <-chan contract.ServerFrame, id, proc string, input any) contract.ServerFrame {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"t":     "req",
		"id":    id,
		"kind":  "call",
		"name":  proc,
		"input": input,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Handle(b)
	deadline := time.After(3 * time.Second)
	for {
		select {
		case f := <-ch:
			if (f.T == "res" || f.T == "err") && f.ID == id {
				return f
			}
		case <-deadline:
			t.Fatalf("timeout waiting for response %s (%s)", id, proc)
			return contract.ServerFrame{}
		}
	}
}

func TestStudioContractAndBridgeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	devPlugin := t.TempDir()
	if err := os.WriteFile(filepath.Join(devPlugin, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "manifest.json"), []byte(`{
		"schemaVersion": 1,
		"id": "studio.test",
		"version": "1.0.0",
		"bridgeApiVersion": "1.0",
		"name": {"zh": "测试画布", "en": "Test Canvas"},
		"permissions": ["bridge:studio.read", "bridge:studio.write"],
		"contributes": {
			"studios": [{
				"studioType": "ui-canvas",
				"id": "canvas",
				"title": {"zh": "画布", "en": "Canvas"},
				"entry": "index.html"
			}]
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := contract.NewRouter()
	bundle := shellhandlers.Install(shellhandlers.Deps{
		UserData:    dir,
		Router:      r,
		SystemLangs: []string{"zh-CN"},
	})
	projDir := t.TempDir()
	bundle.Studio.SetProjectRootResolver(func(pid string) string {
		if pid == "proj_1" {
			return projDir
		}
		return ""
	})
	procs.Install(r)

	ch := make(chan contract.ServerFrame, 32)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()

	installMarketPlugin(t, bundle, s, ch, devPlugin)
	grantRes := callRouterRPC(t, s, ch, "1g", "plugins.grant", map[string]any{
		"id":          "studio.test",
		"permissions": []string{"bridge:studio.read", "bridge:studio.write"},
	})
	if grantRes.T != "res" {
		t.Fatalf("plugins.grant failed: %+v", grantRes)
	}
	enableRes := callRouterRPC(t, s, ch, "1e", "plugins.setEnabled", map[string]any{
		"id":      "studio.test",
		"enabled": true,
	})
	if enableRes.T != "res" {
		t.Fatalf("plugins.setEnabled failed: %+v", enableRes)
	}

	// Create Studio document via contract studio.createDoc
	createRes := callRouterRPC(t, s, ch, "2", "studio.createDoc", map[string]any{
		"studioType": "ui-canvas",
		"title":      "Review Board",
		"projectId":  "proj_1",
		"sessionId":  "sess_1",
	})
	if createRes.T != "res" {
		t.Fatalf("studio.createDoc failed: %+v", createRes)
	}
	createBytes, _ := json.Marshal(createRes.Output)
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(createBytes, &created); err != nil || created.ID == "" {
		t.Fatalf("decode created doc failed: err=%v data=%s", err, string(createBytes))
	}

	// Unresolved project must be rejected (S13)
	badCreate := callRouterRPC(t, s, ch, "2b", "studio.createDoc", map[string]any{
		"studioType": "ui-canvas",
		"title":      "Unresolved Proj",
		"projectId":  "proj_unknown",
	})
	if badCreate.T != "err" || badCreate.Error == nil || badCreate.Error.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for unresolved project, got %+v", badCreate)
	}

	// Open host mount before Bridge RPC
	activePlugin, _ := bundle.Plugins.Get("studio.test")
	mountOpen := callRouterRPC(t, s, ch, "2m", "plugins.mountOpen", map[string]any{
		"pluginId":        "studio.test",
		"mountId":         "mnt_1",
		"runtimeRevision": activePlugin.RuntimeRevision,
		"slot":            "studio",
		"slotId":          "canvas",
		"docId":           created.ID,
		"projectId":       "proj_1",
		"studioType":      "ui-canvas",
	})
	if mountOpen.T != "res" {
		t.Fatalf("plugins.mountOpen failed: %+v", mountOpen)
	}

	// Upsert item via Bridge RPC (plugins.bridgeCall -> studio.upsertItems)
	bridgeUpsert := callRouterRPC(t, s, ch, "3", "plugins.bridgeCall", map[string]any{
		"pluginId": "studio.test",
		"mountId":  "mnt_1",
		"method":   "studio.upsertItems",
		"params": map[string]any{
			"docId": created.ID,
			"items": []map[string]any{
				{"id": "card_1", "title": "Login Screen", "contentType": "html", "payload": "<div>ok</div>"},
			},
		},
	})
	if bridgeUpsert.T != "res" {
		t.Fatalf("bridge upsert failed: %+v", bridgeUpsert)
	}
	bridgeBytes, _ := json.Marshal(bridgeUpsert.Output)
	var bridgeOut struct {
		OK     bool `json:"ok"`
		Result struct {
			UpdatedItemIDs []string `json:"updatedItemIds"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bridgeBytes, &bridgeOut); err != nil || !bridgeOut.OK || len(bridgeOut.Result.UpdatedItemIDs) != 1 {
		t.Fatalf("unexpected bridgeOut: %+v raw=%s", bridgeOut, string(bridgeBytes))
	}

	// storageDir must not be leaked in studio.listDocs
	listRes := callRouterRPC(t, s, ch, "3l", "studio.listDocs", map[string]any{})
	listBytes, _ := json.Marshal(listRes.Output)
	var listMaps []map[string]any
	if err := json.Unmarshal(listBytes, &listMaps); err != nil || len(listMaps) != 1 {
		t.Fatalf("unexpected listDocs: err=%v raw=%s", err, string(listBytes))
	}
	if _, hasStorageDir := listMaps[0]["storageDir"]; hasStorageDir {
		t.Fatalf("storageDir must not be exposed in studio.listDocs: %s", string(listBytes))
	}

	// studio.restoreRevision restores revision 1, then re-upsert for summary check
	restoreRes := callRouterRPC(t, s, ch, "3r", "studio.restoreRevision", map[string]any{
		"docId":    created.ID,
		"revision": 1,
	})
	if restoreRes.T != "res" {
		t.Fatalf("studio.restoreRevision failed: %+v", restoreRes)
	}
	reUpsert := callRouterRPC(t, s, ch, "3u", "studio.upsertItems", map[string]any{
		"docId": created.ID,
		"items": []map[string]any{
			{"id": "card_1", "title": "Login Screen", "contentType": "html", "payload": "<div>ok2</div>"},
		},
	})
	if reUpsert.T != "res" {
		t.Fatalf("reUpsert failed: %+v", reUpsert)
	}

	// Summary reflects project + session counts
	sumRes := callRouterRPC(t, s, ch, "4", "studio.summary", nil)
	if sumRes.T != "res" {
		t.Fatalf("studio.summary failed: %+v", sumRes)
	}
	sumBytes, _ := json.Marshal(sumRes.Output)
	var sum struct {
		TotalDocs int `json:"totalDocs"`
		ByProject map[string]struct {
			ItemCount int `json:"itemCount"`
		} `json:"byProject"`
	}
	if err := json.Unmarshal(sumBytes, &sum); err != nil {
		t.Fatal(err)
	}
	if sum.TotalDocs != 1 || sum.ByProject["proj_1"].ItemCount != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if bundle.Studio == nil {
		t.Fatal("expected Bundle.Studio to be initialized")
	}

	// Replacing the same version and entry URL must invalidate the old mount.
	if err := os.WriteFile(filepath.Join(devPlugin, "index.html"), []byte("<html>updated</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	replacement := callRouterRPC(t, s, ch, "replace", "plugins.installFromMarketplace", map[string]any{
		"sourceId": "fixture", "pluginId": "studio.test", "version": "1.0.0",
	})
	if replacement.T != "res" {
		t.Fatalf("reinstall failed: %+v", replacement)
	}
	read := func(mountID string) (bool, string, string) {
		t.Helper()
		res := callRouterRPC(t, s, ch, "read-"+mountID, "plugins.bridgeCall", map[string]any{
			"pluginId": "studio.test", "mountId": mountID, "method": "studio.getItems",
			"params": map[string]any{"docId": created.ID, "itemIds": []string{"card_1"}},
		})
		buf, _ := json.Marshal(res.Output)
		var out struct {
			OK        bool
			ErrorCode string
			Result    []struct{ Payload string }
		}
		if err := json.Unmarshal(buf, &out); err != nil || res.T != "res" {
			t.Fatalf("getItems: %v %s", err, buf)
		}
		if len(out.Result) == 1 {
			return out.OK, out.ErrorCode, out.Result[0].Payload
		}
		return out.OK, out.ErrorCode, ""
	}
	if ok, code, _ := read("mnt_1"); ok || code != "UNAUTHORIZED" {
		t.Fatalf("old bridge accepted: %v %s", ok, code)
	}
	current, _ := bundle.Plugins.Get("studio.test")
	if !current.Enabled || current.RuntimeRevision == activePlugin.RuntimeRevision {
		t.Fatalf("runtime did not rotate: %+v", current)
	}
	open := func(revision string) contract.ServerFrame {
		return callRouterRPC(t, s, ch, revision, "plugins.mountOpen", map[string]any{
			"pluginId": "studio.test", "mountId": "mnt_2", "runtimeRevision": revision,
			"slot": "studio", "slotId": "canvas", "docId": created.ID, "projectId": "proj_1", "studioType": "ui-canvas",
		})
	}
	if open(activePlugin.RuntimeRevision).T != "err" || open(current.RuntimeRevision).T != "res" {
		t.Fatal("wrong runtime accepted during remount")
	}
	if ok, code, payload := read("mnt_2"); !ok || payload != "<div>ok2</div>" {
		t.Fatalf("restored doc: %v %s %s", ok, code, payload)
	}
}
func TestLibrarySaveAndReadViaContract(t *testing.T) {
	r := contract.NewRouter()
	bundle := shellhandlers.Install(shellhandlers.Deps{UserData: t.TempDir(), Router: r})
	procs.Install(r)
	ch := make(chan contract.ServerFrame, 64)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()
	if _, err := bundle.Conversations.Put(json.RawMessage(`{"id":"chat_a","backend":"nomi"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	save := map[string]any{"sessionId": "chat_a", "messageId": "m1", "title": "Plan", "markdown": "# Plan\n5000"}
	if out := callRouterRPC(t, s, ch, "safe-on", "workbench.setSafeMode", map[string]any{"enabled": true}); out.T != "res" {
		t.Fatalf("enable safeMode: %+v", out)
	}
	if out := callRouterRPC(t, s, ch, "off", "studio.saveAnswer", save); out.T != "err" {
		t.Fatal("save allowed during safeMode")
	}
	if out := callRouterRPC(t, s, ch, "safe-off", "workbench.setSafeMode", map[string]any{"enabled": false}); out.T != "res" {
		t.Fatalf("disable safeMode: %+v", out)
	}
	result := callRouterRPC(t, s, ch, "save", "studio.saveAnswer", save)
	if result.T != "res" {
		t.Fatalf("save: %+v", result)
	}
	data, _ := json.Marshal(result.Output)
	var doc struct {
		ID             string
		ContentVersion int
		Deliveries     []struct{ MessageID string }
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.ContentVersion != 1 || len(doc.Deliveries) != 1 || doc.Deliveries[0].MessageID != "m1" {
		t.Fatalf("invalid delivery: %s %v", data, err)
	}
	if err := bundle.Conversations.Delete("chat_a"); err != nil {
		t.Fatal(err)
	}
	view := callRouterRPC(t, s, ch, "preview", "studio.getDoc", map[string]any{"docId": doc.ID, "version": 1, "includePayloads": true})
	data, _ = json.Marshal(view.Output)
	var snapshot struct{ Payloads map[string]string }
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Payloads["body"] != "# Plan\n5000" {
		t.Fatalf("invalid snapshot: %s %v", data, err)
	}
}
