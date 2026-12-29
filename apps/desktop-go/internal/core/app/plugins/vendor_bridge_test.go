package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type fakeManagedGateway struct {
	providers map[string]*util.Obj
	mainModel string
	removed   []string
	nextSeq   int
}

func newFakeManagedGateway(initialMain string) *fakeManagedGateway {
	return &fakeManagedGateway{
		providers: make(map[string]*util.Obj),
		mainModel: initialMain,
	}
}

func (f *fakeManagedGateway) State() *util.Obj {
	clients := util.NewObj()
	if f.mainModel != "" {
		clients.Set("nomi", util.NewObj("models", util.NewObj("main", f.mainModel)))
	}
	provs := make([]any, 0, len(f.providers))
	for _, p := range f.providers {
		provs = append(provs, p)
	}
	return util.NewObj("clients", clients, "providers", provs)
}

func (f *fakeManagedGateway) UpsertProvider(in *util.Obj) (*util.Obj, error) {
	id, _ := in.Get("id").(string)
	if id == "" {
		f.nextSeq++
		id = "prov_" + string(rune('0'+f.nextSeq))
	}
	cp := in.Clone()
	cp.Set("id", id)
	f.providers[id] = cp
	return cp, nil
}

func (f *fakeManagedGateway) RemoveProvider(id string) error {
	f.removed = append(f.removed, id)
	delete(f.providers, id)
	return nil
}

func (f *fakeManagedGateway) SetAssignment(client string, patch *util.Obj) error {
	if client == "nomi" {
		// 严格对齐真实 gwstore.Service.SetAssignment：读取 models.main
		if models, ok := patch.Get("models").(*util.Obj); ok && models != nil {
			if m, okM := models.Get("main").(string); okM {
				f.mainModel = m
			}
		}
	}
	return nil
}

func setupVendorPlugin(t *testing.T, id string, perms []string) (*Service, string, string) {
	t.Helper()
	root := t.TempDir()
	svc := New(root, nil)
	svc.allowLoopbackNet = true
	svc.secrets.SetBox(security.NewMemoryBox())

	pluginDir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(filepath.Join(pluginDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pluginDir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(pluginDir, "ui", "index.html"), []byte("<!doctype html><html></html>"), 0o644)
	_ = os.WriteFile(filepath.Join(pluginDir, "icons", "safe.svg"), []byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6"/></svg>`), 0o644)
	_ = os.WriteFile(filepath.Join(pluginDir, "icons", "bad.svg"), []byte(`<svg><script>alert(1)</script></svg>`), 0o644)

	manifest := map[string]any{
		"schemaVersion": 1,
		"id":            id,
		"version":       "1.0.0",
		"name":          map[string]string{"zh": "测试厂商", "en": "Test Vendor"},
		"permissions":   perms,
		"contributes": map[string]any{
			"uiSlots": []map[string]any{
				{
					"slot":         "titlebar.pill",
					"id":           "pill",
					"title":        map[string]string{"zh": "胶囊", "en": "Pill"},
					"icon":         "icons/safe.svg",
					"popoverEntry": "ui/index.html",
					"defaultSize":  map[string]int{"width": 320, "height": 380},
				},
				{
					"slot":  "workbench.page",
					"id":    "unsafe-icon",
					"title": "Unsafe",
					"icon":  "icons/bad.svg",
					"entry": "ui/index.html",
				},
			},
		},
	}
	raw, _ := json.Marshal(manifest)
	_ = os.WriteFile(filepath.Join(pluginDir, "manifest.json"), raw, 0o644)

	p, err := svc.MountDevDir(pluginDir)
	if err != nil {
		t.Fatalf("MountDevDir failed: %v", err)
	}
	if _, err := svc.Grant(p.ID, perms); err != nil {
		t.Fatalf("Grant failed: %v", err)
	}
	if _, err := svc.SetEnabled(p.ID, true); err != nil {
		t.Fatalf("SetEnabled failed: %v", err)
	}
	mountID := "mnt_" + id
	if err := svc.Bridge().OpenMount(BridgeMount{
		MountID:         mountID,
		RuntimeRevision: svc.plugins[id].RuntimeRevision,
		PluginID:        id,
		Slot:            "titlebar.pill",
		SlotID:          "pill",
	}); err != nil {
		t.Fatalf("OpenMount failed: %v", err)
	}
	return svc, id, mountID
}

func TestUISlotLocalizedTitleAndSVGSanitization(t *testing.T) {
	svc, id, _ := setupVendorPlugin(t, "vendor.demo", []string{"bridge:kv"})
	p, ok := svc.Get(id)
	if !ok {
		t.Fatal("plugin missing")
	}
	if len(p.ResolvedUISlots) != 2 {
		t.Fatalf("expected 2 resolved slots, got %d", len(p.ResolvedUISlots))
	}
	pill := p.ResolvedUISlots[0]
	if pill.Title != "Pill" || pill.Titles["zh"] != "胶囊" {
		t.Fatalf("unexpected localized title: %+v", pill)
	}
	if pill.PopoverURL != "plugin://vendor.demo/ui/index.html" {
		t.Fatalf("unexpected popoverUrl: %s", pill.PopoverURL)
	}
	if pill.IconURL != "plugin://vendor.demo/icons/safe.svg" {
		t.Fatalf("expected safe iconUrl, got %q", pill.IconURL)
	}
	bad := p.ResolvedUISlots[1]
	if bad.IconURL != "" {
		t.Fatalf("unsafe SVG with script must be rejected, got %q", bad.IconURL)
	}
}

func TestPkceNetCaptureAndBoundHostGuard(t *testing.T) {
	var seenAuthHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"sess_super_secret_token_9988"}`))
		case "/reveal":
			seenAuthHeader = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"plaintext":"r1-live-secret-key-abcd1234"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	host := u.Hostname()
	perms := []string{
		"bridge:auth.oauth",
		"bridge:net.fetch",
		"network:hosts:" + host,
		"network:hosts:other.example.com",
	}
	svc, id, mountID := setupVendorPlugin(t, "vendor.pkce", perms)

	openedCh := make(chan string, 1)
	svc.SetOpenExternal(func(raw string) error {
		openedCh <- raw
		return nil
	})

	resp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "auth.startPkce",
		Params: map[string]any{
			"slot":             "session",
			"authorizationUrl": srv.URL + "/authorize",
			"tokenUrl":         srv.URL + "/token",
		},
	})
	if !resp.OK {
		t.Fatalf("auth.startPkce failed: %s %s", resp.ErrorCode, resp.ErrorMessage)
	}

	var authURLStr string
	select {
	case authURLStr = <-openedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("openExternal not called")
	}
	au, _ := url.Parse(authURLStr)
	redirectURI := au.Query().Get("redirect_uri")
	state := au.Query().Get("state")

	cbResp, err := http.Get(redirectURI + "?code=code123&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatalf("callback GET failed: %v", err)
	}
	_ = cbResp.Body.Close()

	var signedIn bool
	for i := 0; i < 40; i++ {
		st := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
			PluginID: id,
			MountID:  mountID,
			Method:   "auth.status",
			Params:   map[string]any{"slot": "session"},
		})
		if m, ok := st.Result.(map[string]any); ok && m["signedIn"] == true {
			if b, _ := json.Marshal(m); strings.Contains(string(b), "sess_super_secret_token_9988") {
				t.Fatalf("auth.status leaked plaintext token: %s", string(b))
			}
			signedIn = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !signedIn {
		t.Fatal("PKCE sign-in did not reach signedIn=true")
	}

	// 跨域名重放必须阻断
	crossResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "net.request",
		Params: map[string]any{
			"url":      "https://other.example.com/steal",
			"authSlot": "session",
		},
	})
	if crossResp.OK || crossResp.ErrorCode != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN on cross-host authSlot replay, got %+v", crossResp)
	}

	// 通用 net.request 禁止使用 captureSecret
	forbiddenCap := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "net.request",
		Params: map[string]any{
			"method":   "POST",
			"url":      srv.URL + "/reveal",
			"authSlot": "session",
			"captureSecret": map[string]any{
				"jsonPath":       "plaintext",
				"targetSlot":     "gw_key",
				"boundHost":      host,
				"maskInResponse": true,
			},
		},
	})
	if forbiddenCap.OK || forbiddenCap.ErrorCode != "FORBIDDEN" {
		t.Fatalf("expected net.request captureSecret forbidden, got %+v", forbiddenCap)
	}

	// 普通 net.request 响应必须强制过滤敏感字段（即使未请求脱敏）
	redactedResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "net.request",
		Params: map[string]any{
			"method":   "POST",
			"url":      srv.URL + "/reveal",
			"authSlot": "session",
		},
	})
	if !redactedResp.OK {
		t.Fatalf("net.request /reveal failed: %+v", redactedResp)
	}
	rawRedacted, _ := json.Marshal(redactedResp.Result)
	if strings.Contains(string(rawRedacted), "r1-live-secret-key-abcd1234") {
		t.Fatalf("net.request leaked plaintext secret field: %s", string(rawRedacted))
	}

	// 宿主专用 secrets.captureFromEndpoint 直捕密钥，仅返回槽位/状态/掩码
	capResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "secrets.captureFromEndpoint",
		Params: map[string]any{
			"method":     "POST",
			"url":        srv.URL + "/reveal",
			"authSlot":   "session",
			"jsonPath":   "plaintext",
			"targetSlot": "gw_key",
			"boundHost":  host,
		},
	})
	if !capResp.OK {
		t.Fatalf("secrets.captureFromEndpoint failed: %+v", capResp)
	}
	if seenAuthHeader != "Bearer sess_super_secret_token_9988" {
		t.Fatalf("expected injected bearer token, got %q", seenAuthHeader)
	}
	rawCap, _ := json.Marshal(capResp.Result)
	if strings.Contains(string(rawCap), "r1-live-secret-key-abcd1234") {
		t.Fatalf("captureFromEndpoint leaked plaintext API key to response: %s", string(rawCap))
	}
	capMap := capResp.Result.(map[string]any)
	if capMap["captured"] != true || capMap["slot"] != "gw_key" || capMap["mask"] == "" {
		t.Fatalf("unexpected captureFromEndpoint result: %+v", capMap)
	}
	plain, meta, ok, err := svc.Secrets().Get(id, "gw_key")
	if err != nil || !ok || plain != "r1-live-secret-key-abcd1234" || meta.BoundHost != host {
		t.Fatalf("expected captured secret stored securely, got ok=%v host=%q err=%v", ok, meta.BoundHost, err)
	}
	// secrets.deleteSlot 可清理本地槽位
	delResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "secrets.deleteSlot",
		Params:   map[string]any{"slot": "gw_key"},
	})
	if !delResp.OK {
		t.Fatalf("secrets.deleteSlot failed: %+v", delResp)
	}
	if _, found := svc.Secrets().Meta(id, "gw_key"); found {
		t.Fatal("expected gw_key deleted by secrets.deleteSlot")
	}
}

func TestManagedProviderConfirmNoHijackAndCleanup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host := u.Hostname()

	perms := []string{"bridge:providers.connect", "network:hosts:" + host}
	svc, id, mountID := setupVendorPlugin(t, "vendor.gw", perms)
	gw := newFakeManagedGateway("existing_provider/existing_model")
	svc.SetManagedGateway(gw)

	if _, err := svc.Secrets().Set(id, "gw_key", "sk-test-1234567890", host, ""); err != nil {
		t.Fatal(err)
	}

	first := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.upsertManaged",
		Params: map[string]any{
			"managedKey":        "main",
			"name":              "Demo Cloud",
			"baseUrl":           srv.URL + "/v1",
			"urls":              map[string]any{"chat": srv.URL + "/v1"},
			"keySlot":           "gw_key",
			"models":            []any{map[string]any{"id": "gpt-demo", "label": "GPT Demo", "ctx": float64(128000), "vision": true, "reasoning": true, "toolCalling": true}},
			"requestSetDefault": true,
		},
	})
	if !first.OK {
		t.Fatalf("first upsertManaged failed: %+v", first)
	}
	fm := first.Result.(map[string]any)
	if fm["needsConfirmation"] != true || fm["hasExistingDefault"] != true {
		t.Fatalf("expected confirmation prompt with hasExistingDefault=true, got %+v", fm)
	}
	tok, _ := fm["confirmToken"].(string)

	second := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.upsertManaged",
		Params: map[string]any{
			"managedKey":          "main",
			"name":                "Demo Cloud",
			"baseUrl":             srv.URL + "/v1",
			"urls":                map[string]any{"chat": srv.URL + "/v1"},
			"keySlot":             "gw_key",
			"models":              []any{map[string]any{"id": "gpt-demo", "label": "GPT Demo", "ctx": float64(128000), "vision": true, "reasoning": true, "toolCalling": true}},
			"requestSetDefault":   true,
			"confirmToken":        tok,
			"setDefaultConfirmed": false,
		},
	})
	if !second.OK {
		t.Fatalf("second upsertManaged failed: %+v", second)
	}
	if gw.mainModel != "existing_provider/existing_model" {
		t.Fatalf("plugin must not hijack existing default model, got %q", gw.mainModel)
	}
	sm := second.Result.(map[string]any)
	provID, _ := sm["providerId"].(string)
	if provID == "" || gw.providers[provID] == nil {
		t.Fatalf("expected provider registered in gateway, got %+v", sm)
	}
	if gotBase, _ := gw.providers[provID].Get("baseUrl").(string); gotBase != srv.URL+"/v1" {
		t.Fatalf("expected baseUrl preserved, got %q", gotBase)
	}
	if models, _ := gw.providers[provID].Get("models").([]any); len(models) != 1 {
		t.Fatalf("expected 1 model, got %v", models)
	} else if m0, _ := models[0].(*util.Obj); m0 == nil || m0.Get("label") != "GPT Demo" || m0.Get("ctx") != float64(128000) || m0.Get("vision") != true {
		t.Fatalf("expected model metadata preserved, got %v", models[0])
	}

	// 停用应禁用托管供应商
	if _, err := svc.SetEnabled(id, false); err != nil {
		t.Fatal(err)
	}
	if gw.providers[provID].Get("enabled") != false {
		t.Fatalf("expected managed provider disabled when plugin disabled")
	}

	// 卸载应彻底移除托管供应商并清空密钥
	if err := svc.Uninstall(id); err != nil {
		t.Fatal(err)
	}
	if _, exists := gw.providers[provID]; exists {
		t.Fatalf("expected managed provider removed on uninstall")
	}
	if _, found := svc.Secrets().Meta(id, "gw_key"); found {
		t.Fatalf("expected plugin secret wiped on uninstall")
	}
}

func TestSignOutCleanupKvClearAndPresignedTicket(t *testing.T) {
	var seenRevokeAuth string
	var seenUploadSig string
	var storageURL string
	var redirectHits int

	storageSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/upload-ok":
			seenUploadSig = r.Header.Get("X-Amz-Meta-Test")
			w.WriteHeader(http.StatusOK)
		case "/upload-redirect":
			redirectHits++
			http.Redirect(w, r, "/should-not-follow", http.StatusFound)
		case "/should-not-follow":
			redirectHits++
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer storageSrv.Close()
	storageURL = storageSrv.URL

	var apiSrv *httptest.Server
	apiSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/presign":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"uploadUrl":"` + storageURL + `/upload-ok","key":"k1"}`))
		case "/presign-redir":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"uploadUrl":"` + storageURL + `/upload-redirect","key":"k2"}`))
		case "/auth/sign-out":
			seenRevokeAuth = r.Header.Get("Authorization")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	apiU, _ := url.Parse(apiSrv.URL)
	apiHost := apiU.Hostname()
	perms := []string{
		"bridge:kv",
		"bridge:auth.oauth",
		"bridge:net.fetch",
		"network:hosts:" + apiHost,
	}
	svc, id, mountID := setupVendorPlugin(t, "vendor.sec", perms)

	// 1. 未经白名单控制面签发预签名票据前，直传外部 URL（即便同主机测试，改用未授权外部域名）必须被拒绝
	blocked := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "net.uploadPresigned",
		Params: map[string]any{
			"uploadUrl":     "https://untrusted-bucket.example.com/put",
			"contentType":   "text/plain",
			"contentBase64": "aGVsbG8=",
		},
	})
	if blocked.OK || blocked.ErrorCode != "PERMISSION_DENIED" {
		t.Fatalf("expected unissued presigned upload blocked, got %+v", blocked)
	}

	// 2. 通过模拟另一个未在 whitelist 的主机：验证一次性票据机制直接经 issuePresignTicket / consumePresignTicket
	if !svc.issuePresignTicket(id, "https://r2-bucket.example.com/signed?sig=abc", false) {
		t.Fatal("expected valid https presign ticket issued")
	}
	if !svc.consumePresignTicket(id, "https://r2-bucket.example.com/signed?sig=abc") {
		t.Fatal("expected first ticket consume to succeed")
	}
	if svc.consumePresignTicket(id, "https://r2-bucket.example.com/signed?sig=abc") {
		t.Fatal("expected ticket replay blocked after first consume")
	}
	if svc.issuePresignTicket(id, "http://127.0.0.1:9999/ssrf", false) {
		t.Fatal("expected loopback SSRF presign ticket rejected")
	}

	// 3. capturePresignedUrl + uploadPresigned header 透传（禁止注入 Authorization）+ 禁止跟随 302
	presignResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "net.request",
		Params: map[string]any{
			"method":              "POST",
			"url":                 apiSrv.URL + "/presign",
			"capturePresignedUrl": map[string]any{"jsonPath": "uploadUrl"},
		},
	})
	if !presignResp.OK {
		t.Fatalf("presign request failed: %+v", presignResp)
	}
	pm := presignResp.Result.(map[string]any)
	if pm["presignedCaptured"] != true {
		t.Fatalf("expected presignedCaptured=true, got %+v", pm)
	}
	upResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "net.uploadPresigned",
		Params: map[string]any{
			"uploadUrl":     storageURL + "/upload-ok",
			"contentType":   "text/plain",
			"contentBase64": "aGVsbG8=",
			"headers": map[string]any{
				"X-Amz-Meta-Test": "sig-ok",
				"Authorization":   "Bearer should-strip",
			},
		},
	})
	if !upResp.OK || seenUploadSig != "sig-ok" {
		t.Fatalf("expected upload succeeded with custom header, got %+v sig=%q", upResp, seenUploadSig)
	}
	redirResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "net.uploadPresigned",
		Params: map[string]any{
			"uploadUrl":     storageURL + "/upload-redirect",
			"contentType":   "text/plain",
			"contentBase64": "aGVsbG8=",
		},
	})
	if !redirResp.OK || redirectHits != 1 {
		t.Fatalf("expected redirect not followed (hits=1), got hits=%d resp=%+v", redirectHits, redirResp)
	}

	// 4. kv.clear 保留 keepKeys，清空其他缓存键
	for k, v := range map[string]any{
		"provider_cache_v1":   map[string]any{"u": "u1"},
		"ro_team_cache_v1":    map[string]any{"c": 1},
		"dev_endpoint_config": map[string]any{"mode": "local"},
	} {
		_ = svc.Bridge().Dispatch(context.Background(), BridgeRequest{
			PluginID: id,
			MountID:  mountID,
			Method:   "kv.set",
			Params:   map[string]any{"key": k, "value": v},
		})
	}
	clrResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "kv.clear",
		Params:   map[string]any{"keepKeys": []any{"dev_endpoint_config"}},
	})
	if !clrResp.OK {
		t.Fatalf("kv.clear failed: %+v", clrResp)
	}
	listResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "kv.list",
	})
	lm := listResp.Result.(map[string]any)
	keys, _ := lm["keys"].([]string)
	if len(keys) != 1 || keys[0] != "dev_endpoint_config" {
		t.Fatalf("expected only dev_endpoint_config kept, got %v", keys)
	}

	// 5. auth.signOut 调用远端 revokeUrl 并按前缀擦除所有衍生 Key 槽位
	if _, err := svc.Secrets().Set(id, "session", "sess_tok_abc123", apiHost, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Secrets().Set(id, "ro_key_1", "r1-key-111111111", apiHost, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Secrets().Set(id, "ro_key_auto", "r1-key-222222222", apiHost, ""); err != nil {
		t.Fatal(err)
	}
	soResp := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "auth.signOut",
		Params: map[string]any{
			"slot":              "session",
			"revokeUrl":         apiSrv.URL + "/auth/sign-out",
			"revokeMethod":      "POST",
			"clearSlotPrefixes": []any{"ro_key_"},
		},
	})
	if !soResp.OK {
		t.Fatalf("auth.signOut failed: %+v", soResp)
	}
	if seenRevokeAuth != "Bearer sess_tok_abc123" {
		t.Fatalf("expected remote revoke called with bearer token, got %q", seenRevokeAuth)
	}
	for _, slot := range []string{"session", "ro_key_1", "ro_key_auto"} {
		if _, found := svc.Secrets().Meta(id, slot); found {
			t.Fatalf("expected secret slot %q wiped on signOut", slot)
		}
	}
}

func TestPkceParamLockNoRedirectAndOpenExternalConfirm(t *testing.T) {
	var redirTokenHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token-redir":
			redirTokenHits++
			http.Redirect(w, r, "/token-final", http.StatusFound)
		case "/token-final":
			redirTokenHits++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"should_not_reach"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host := u.Hostname()
	perms := []string{"bridge:auth.oauth", "bridge:ui.openExternal", "network:hosts:" + host}
	svc, id, mountID := setupVendorPlugin(t, "vendor.authsec", perms)

	opened := make([]string, 0)
	svc.SetOpenExternal(func(raw string) error {
		opened = append(opened, raw)
		return nil
	})

	// 1. extraAuthParams 试图覆盖 state / redirect_uri / code_challenge_method / response_type 必须被锁定
	start := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "auth.startPkce",
		Params: map[string]any{
			"slot":             "session",
			"authorizationUrl": srv.URL + "/authorize?state=evil&response_type=token",
			"tokenUrl":         srv.URL + "/token-redir",
			"extraAuthParams": map[string]any{
				"state":                 "attacker_state",
				"redirect_uri":          "https://evil.example/cb",
				"code_challenge_method": "plain",
				"response_type":         "token",
				"prompt":                "consent",
			},
		},
	})
	if !start.OK {
		t.Fatalf("startPkce failed: %+v", start)
	}
	au, _ := url.Parse(opened[0])
	if au.Query().Get("state") == "attacker_state" || au.Query().Get("state") == "evil" {
		t.Fatalf("PKCE state was overridden: %s", au.RawQuery)
	}
	if au.Query().Get("code_challenge_method") != "S256" || au.Query().Get("response_type") != "code" {
		t.Fatalf("PKCE core params mutated: %s", au.RawQuery)
	}
	if !strings.HasPrefix(au.Query().Get("redirect_uri"), "http://127.0.0.1:") {
		t.Fatalf("PKCE redirect_uri overridden: %s", au.RawQuery)
	}
	if au.Query().Get("prompt") != "consent" {
		t.Fatalf("expected non-core extraAuthParams preserved: %s", au.RawQuery)
	}

	// 2. tokenUrl 返回 302 必须被拒绝且不跟随跳转
	cbResp, err := http.Get(au.Query().Get("redirect_uri") + "?code=abc&state=" + url.QueryEscape(au.Query().Get("state")))
	if err != nil {
		t.Fatal(err)
	}
	_ = cbResp.Body.Close()

	var gotReason string
	for i := 0; i < 40; i++ {
		st := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
			PluginID: id,
			MountID:  mountID,
			Method:   "auth.status",
			Params:   map[string]any{"slot": "session"},
		})
		if m, ok := st.Result.(map[string]any); ok && m["phase"] == "error" {
			gotReason, _ = m["reason"].(string)
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if gotReason != "redirect_rejected" || redirTokenHits != 1 {
		t.Fatalf("expected token exchange redirect rejected (hits=1), got reason=%q hits=%d", gotReason, redirTokenHits)
	}

	// 3. 未列入 network:hosts:* 的外链必须先确认再打开
	extPrompt := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "auth.openExternal",
		Params:   map[string]any{"url": "https://unlisted.example.org/docs"},
	})
	if !extPrompt.OK {
		t.Fatalf("openExternal prompt failed: %+v", extPrompt)
	}
	em := extPrompt.Result.(map[string]any)
	if em["needsConfirmation"] != true || em["opened"] != false || em["host"] != "unlisted.example.org" {
		t.Fatalf("expected confirmation required for unlisted external host, got %+v", em)
	}
	extTok, _ := em["confirmToken"].(string)
	extDone := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "auth.openExternal",
		Params:   map[string]any{"url": "https://unlisted.example.org/docs", "confirmToken": extTok},
	})
	if !extDone.OK || extDone.Result.(map[string]any)["opened"] != true {
		t.Fatalf("expected confirmed openExternal to succeed, got %+v", extDone)
	}
}

func TestSetDefaultModelOnRealGwstoreService(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host := u.Hostname()

	gwDir := t.TempDir()
	gw := gwstore.NewServiceForUserData(gwDir, nil, nil)
	port := 0
	gw.AttachRuntime(gwstore.RuntimeDeps{Root: gwDir, Lazy: true, Port: &port, Env: map[string]string{}})
	if err := gw.Init(); err != nil {
		t.Fatal(err)
	}
	if err := gw.SetAssignment("nomi", util.NewObj("models", util.NewObj("main", "orig/model-a"))); err != nil {
		t.Fatal(err)
	}

	perms := []string{"bridge:providers.connect", "network:hosts:" + host}
	svc, id, mountID := setupVendorPlugin(t, "vendor.realgw", perms)
	svc.SetManagedGateway(gw)
	if _, err := svc.Secrets().Set(id, "gw_key", "sk-real-gw-1234567890", host, ""); err != nil {
		t.Fatal(err)
	}

	// upsertManaged 拒绝跨域名 balance.url
	badBal := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.upsertManaged",
		Params: map[string]any{
			"managedKey": "main",
			"name":       "Real Demo",
			"urls":       map[string]any{"chat": srv.URL + "/v1"},
			"keySlot":    "gw_key",
			"balance":    map[string]any{"url": "https://evil.example/credits"},
			"models":     []any{map[string]any{"id": "demo-m1", "enabled": true}},
		},
	})
	if badBal.OK {
		t.Fatalf("expected upsertManaged to reject mismatched balance.url, got %+v", badBal)
	}

	// 正常保存托管供应商（不改默认模型）
	first := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.upsertManaged",
		Params: map[string]any{
			"managedKey": "main",
			"name":       "Real Demo",
			"urls":       map[string]any{"chat": srv.URL + "/v1"},
			"keySlot":    "gw_key",
			"models":     []any{map[string]any{"id": "demo-m1", "enabled": true}, map[string]any{"id": "demo-m2", "enabled": true}},
		},
	})
	tok, _ := first.Result.(map[string]any)["confirmToken"].(string)
	saved := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.upsertManaged",
		Params: map[string]any{
			"managedKey":   "main",
			"name":         "Real Demo",
			"urls":         map[string]any{"chat": srv.URL + "/v1"},
			"keySlot":      "gw_key",
			"models":       []any{map[string]any{"id": "demo-m1", "enabled": true}, map[string]any{"id": "demo-m2", "enabled": true}},
			"confirmToken": tok,
		},
	})
	if !saved.OK {
		t.Fatalf("upsertManaged failed: %+v", saved)
	}
	provID, _ := saved.Result.(map[string]any)["providerId"].(string)
	if got := currentChatMainModel(gw); got != "orig/model-a" {
		t.Fatalf("upsertManaged must not change default model, got %q", got)
	}

	// 独立 providers.setDefaultModel：未确认不修改
	defPrompt := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.setDefaultModel",
		Params:   map[string]any{"managedKey": "main", "modelId": "demo-m1"},
	})
	if !defPrompt.OK {
		t.Fatalf("setDefaultModel prompt failed: %+v", defPrompt)
	}
	dm := defPrompt.Result.(map[string]any)
	if dm["needsConfirmation"] != true || dm["targetModel"] != provID+"/demo-m1" || dm["currentDefaultModel"] != "orig/model-a" {
		t.Fatalf("unexpected setDefaultModel prompt: %+v", dm)
	}
	defTok, _ := dm["confirmToken"].(string)

	// 篡改 modelId 不能复用 confirmToken
	tamper := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.setDefaultModel",
		Params:   map[string]any{"managedKey": "main", "modelId": "demo-m2", "confirmToken": defTok},
	})
	if !tamper.OK || tamper.Result.(map[string]any)["assigned"] != false || currentChatMainModel(gw) != "orig/model-a" {
		t.Fatalf("expected tampered modelId rejected, got %+v main=%q", tamper, currentChatMainModel(gw))
	}

	// 重新签发并对准确认后，真实 gwstore models.main 切换成功
	defPrompt2 := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.setDefaultModel",
		Params:   map[string]any{"managedKey": "main", "modelId": "demo-m1"},
	})
	defTok2, _ := defPrompt2.Result.(map[string]any)["confirmToken"].(string)
	defDone := svc.Bridge().Dispatch(context.Background(), BridgeRequest{
		PluginID: id,
		MountID:  mountID,
		Method:   "providers.setDefaultModel",
		Params:   map[string]any{"managedKey": "main", "modelId": "demo-m1", "confirmToken": defTok2},
	})
	if !defDone.OK || defDone.Result.(map[string]any)["assigned"] != true {
		t.Fatalf("expected setDefaultModel assigned, got %+v", defDone)
	}
	if got := currentChatMainModel(gw); got != provID+"/demo-m1" {
		t.Fatalf("expected real gwstore models.main=%q, got %q", provID+"/demo-m1", got)
	}
}
