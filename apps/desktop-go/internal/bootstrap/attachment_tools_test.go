package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	dparse "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type fileToolEnv struct {
	userData string
	store    *convstore.Store
	svc      *desktop.Service
	deps     igtools.DeskDeps
	defs     map[string]tools.Definition
}

func newFileToolEnv(t *testing.T) *fileToolEnv {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, ud := filepath.Join(root, "home"), filepath.Join(root, "ud")
	for _, dir := range []string{home, ud} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	svc := desktop.CreateService(ud, desktop.Ports{Home: home}, nil)
	store := convstore.New(ud)
	for _, id := range []string{"owner", "other"} {
		if _, err := store.Put(json.RawMessage(`{"id":"`+id+`","backend":"nomi"}`), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	deps := igtools.DeskDepsFor(svc, nil)
	deps.ConversationFiles = conversationFiles(ud, store.Assets())
	e := &fileToolEnv{store: store, svc: svc, deps: deps, userData: ud}
	e.rebuild()
	t.Cleanup(func() { tools.SetDataSendCheck(nil) })
	return e
}
func (e *fileToolEnv) rebuild() {
	e.defs = map[string]tools.Definition{}
	for _, def := range igtools.DesktopTools(e.deps) {
		e.defs[def.Name] = def
	}
}
func (e *fileToolEnv) call(t *testing.T, name, owner string, input *u.Obj) *u.Obj {
	t.Helper()
	out, err := e.defs[name].Execute(context.Background(), input, tools.ExecContext{ConversationID: owner, Provider: &tools.ToolCallProvider{ID: "local", BaseURL: "http://127.0.0.1:11434/v1"}})
	if err != nil {
		t.Fatal(err)
	}
	return out.(*u.Obj)
}
func importFile(t *testing.T, e *fileToolEnv, name, text string) convassets.Attachment {
	t.Helper()
	a, err := e.store.Assets().Import("owner", "m", name, "archive", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func TestConversationFilesUseExistingFilesystemTools(t *testing.T) {
	e := newFileToolEnv(t)
	a := importFile(t, e, "data.csv", "a😀,b\r\n"+strings.Repeat("x", 70000))
	ref := "attachment:" + a.ID
	list := e.call(t, "fs_list", "owner", u.NewObj("path", "attachment:", "limit", float64(1)))
	if list.Get("ok") != true || !strings.Contains(u.Stringify(list), ref) {
		t.Fatal(u.Stringify(list))
	}
	for _, name := range []string{"fs_read_text", "fs_stat"} {
		for _, path := range []string{ref, convassets.URL("owner", a.ID)} {
			out := e.call(t, name, "owner", u.NewObj("path", path))
			if out.Get("ok") != true {
				t.Fatal(name, u.Stringify(out))
			}
			if strings.Contains(filepath.ToSlash(u.Stringify(out)), "/delivery/") {
				t.Fatal("leaked physical path", u.Stringify(out))
			}
		}
	}
	out := e.call(t, "fs_read_text", "owner", u.NewObj("path", ref, "offset", float64(1), "maxChars", float64(256)))
	data := out.Get("data").(*u.Obj)
	if !strings.Contains(data.Get("text").(string), "😀,b") || data.Get("offset") != float64(1) || data.Get("truncated") != true {
		t.Fatal(u.Stringify(out))
	}
	out = e.call(t, "fs_read_text", "owner", u.NewObj("path", ref, "maxChars", float64(60000)))
	if out.Get("ok") != true || out.Get("data").(*u.Obj).Get("truncated") != true {
		t.Fatal(u.Stringify(out))
	}
	if _, err := e.defs["fs_read_text"].Execute(context.Background(), u.NewObj("path", ref, "maxChars", float64(60001)), tools.ExecContext{ConversationID: "owner"}); err == nil {
		t.Fatal("unbounded range")
	}
	search := e.call(t, "fs_search", "owner", u.NewObj("root", "attachment:", "name", "*.csv", "contains", "😀"))
	if search.Get("ok") != true || !strings.Contains(u.Stringify(search), ref) {
		t.Fatal(u.Stringify(search))
	}
	for _, name := range []string{"fs_read_text", "fs_stat"} {
		if out = e.call(t, name, "other", u.NewObj("path", ref)); out.Get("ok") == true {
			t.Fatal("cross conversation", name)
		}
	}
	for _, name := range []string{"fs_write_text", "fs_trash"} {
		input := u.NewObj("path", ref)
		if name == "fs_write_text" {
			input.Set("mode", "overwrite")
			input.Set("text", "changed")
		}
		if out = e.call(t, name, "owner", input); out.Get("ok") == true {
			t.Fatal("attachment modification", name)
		}
	}
	if _, err := e.store.Assets().Delete("owner"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fs_list", "fs_read_text", "fs_stat"} {
		path := ref
		if name == "fs_list" {
			path = "attachment:"
		}
		if out = e.call(t, name, "owner", u.NewObj("path", path)); out.Get("ok") == true {
			t.Fatal("deleted conversation", name)
		}
	}
}

func TestBotAttachmentOwnerIDVectors(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "bot_manual_unknown"},
		{"bot-1", "bot_manual_bot-1"},
		{"bot:a", "bot_manual_u_626f743a61"},
		{"bot/a", "bot_manual_u_626f742f61"},
		{"bot-🚀", "bot_manual_u_626f742df09f9a80"},
		{"unknown", "bot_manual_u_756e6b6e6f776e"},
		{"u_1", "bot_manual_u_755f31"},
		{strings.Repeat("a", 220), "bot_manual_h_a5888b68988c4bfa9406d3cb30338d824bc7319b4f91a8d2008cc631a3c7929f"},
	}
	for _, tc := range cases {
		got := botAttachmentOwnerID(tc.in)
		if got != tc.want || len(got) > 200 {
			t.Fatalf("botAttachmentOwnerID(%q) = %q (len=%d), want %q", tc.in, got, len(got), tc.want)
		}
	}
}

func TestBotConversationFilesUseBotOwnerNamespace(t *testing.T) {
	e := newFileToolEnv(t)
	owner := botAttachmentOwnerID("bot-1")
	a, err := e.store.Assets().Import(owner, "draft", "report.csv", "upload", []byte("name,value\nalpha,42\n"))
	if err != nil {
		t.Fatal(err)
	}
	ref := "attachment:" + a.ID
	botConversation := "bot:manual:bot-1"

	out, err := e.defs["fs_list"].Execute(context.Background(), u.NewObj("path", "attachment:"), tools.ExecContext{ConversationID: botConversation})
	if err != nil {
		t.Fatal(err)
	}
	if out.(*u.Obj).Get("ok") != true || !strings.Contains(u.Stringify(out), ref) {
		t.Fatal(u.Stringify(out))
	}

	out, err = e.defs["fs_read_text"].Execute(context.Background(), u.NewObj("path", ref), tools.ExecContext{ConversationID: botConversation})
	if err != nil {
		t.Fatal(err)
	}
	if out.(*u.Obj).Get("ok") != true || !strings.Contains(u.Stringify(out), "alpha,42") {
		t.Fatal(u.Stringify(out))
	}

	other, err := e.defs["fs_read_text"].Execute(context.Background(), u.NewObj("path", ref), tools.ExecContext{ConversationID: "bot:manual:bot-2"})
	if err != nil {
		t.Fatal(err)
	}
	if other.(*u.Obj).Get("ok") == true {
		t.Fatal("attachment leaked between Bot owners")
	}
}

func TestBotImageAttachmentsResolveViaBotManualConversationID(t *testing.T) {
	e := newFileToolEnv(t)
	owner := convassets.BotAttachmentOwnerID("bot-img")
	// Minimal 1x1 PNG.
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
		0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
		0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
		0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
		0x44, 0xae, 0x42, 0x60, 0x82,
	}
	a, err := e.store.Assets().Import(owner, "draft", "shot.png", "upload", pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	botConv := "bot:manual:bot-img"
	mime, got, err := e.store.Assets().ResolveImage(context.Background(), botConv, a.ID)
	if err != nil || mime != "image/png" || len(got) != len(pngBytes) {
		t.Fatalf("ResolveImage(%q) = mime=%q len=%d err=%v", botConv, mime, len(got), err)
	}
	if _, _, err := e.store.Assets().ResolveImage(context.Background(), "bot:manual:other", a.ID); err == nil {
		t.Fatal("expected image attachment isolated between Bot owners")
	}
	var viewDef tools.Definition
	for _, d := range e.store.Assets().Definitions() {
		if d.Name == "view_image" {
			viewDef = d
			break
		}
	}
	res, err := viewDef.Execute(context.Background(), u.NewObj("attachment_id", a.ID), tools.ExecContext{ConversationID: botConv})
	if err != nil {
		t.Fatalf("view_image failed: %v", err)
	}
	if img, ok := res.(tools.ImageResult); !ok || img.AttachmentID != a.ID {
		t.Fatalf("unexpected view_image result: %#v", res)
	}
	turn := tools.Turn{ConversationID: botConv, ConvoText: "帮我分析有没有调整的地方"}
	resolvedOwner, _ := convassets.ResolveOwner(turn.ConversationID)
	refs, err := e.store.Assets().List(resolvedOwner)
	if err != nil || len(refs) != 1 {
		t.Fatalf("expected attachment list visible for resolved owner %q, refs=%d err=%v", resolvedOwner, len(refs), err)
	}
	fsRead := igtools.WithGate(tools.Definition{Name: "fs_read_text"})
	if !tools.IsRelevant(fsRead, tools.Turn{ConversationID: botConv, ConvoText: `<attached-file name="report.bin" path="attachment:` + a.ID + `" />`}) {
		t.Fatal("expected gateFiles to match attachment references regardless of file extension")
	}
}
func TestFilesystemReaderRechecksDeletionAndDeliveryIntegrity(t *testing.T) {
	for _, deletion := range []bool{false, true} {
		t.Run(map[bool]string{false: "tamper", true: "delete"}[deletion], func(t *testing.T) {
			e := newFileToolEnv(t)
			a := importFile(t, e, "note.md", "# original")
			originalParse := e.deps.Parse
			e.deps.Parse = func(path string) dparse.ParseResult {
				r := originalParse(path)
				if deletion {
					_, _ = e.store.Assets().Delete("owner")
				} else {
					_ = os.Chmod(path, 0600)
					_ = os.WriteFile(path, []byte("tampered"), 0600)
				}
				return r
			}
			e.rebuild()
			out := e.call(t, "fs_read_text", "owner", u.NewObj("path", "attachment:"+a.ID))
			if out.Get("ok") == true || strings.Contains(u.Stringify(out), "# original") {
				t.Fatal(u.Stringify(out))
			}
		})
	}
}
func TestAttachmentReadUsesSameParserAndLocalOnlyPolicy(t *testing.T) {
	e := newFileToolEnv(t)
	a := importFile(t, e, "note.md", "# immutable original")
	calls := 0
	parse := e.deps.Parse
	e.deps.Parse = func(path string) dparse.ParseResult { calls++; return parse(path) }
	e.rebuild()
	out := e.call(t, "fs_read_text", "owner", u.NewObj("path", "attachment:"+a.ID))
	if out.Get("ok") != true || calls != 1 {
		t.Fatal(calls, u.Stringify(out))
	}
	e.svc.Broker.SetLocalOnly(true)
	result, err := e.defs["fs_read_text"].Execute(context.Background(), u.NewObj("path", "attachment:"+a.ID), tools.ExecContext{ConversationID: "owner", Provider: &tools.ToolCallProvider{ID: "cloud", BaseURL: "https://example.com/v1"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.(*u.Obj).Get("ok") == true || calls != 1 {
		t.Fatal("cloud read parsed or published content", u.Stringify(result))
	}
}

func TestFilesystemAttachmentPDFPagesAndSummaryUseSharedLogic(t *testing.T) {
	e := newFileToolEnv(t)
	a := importFile(t, e, "report.pdf", "test fixture")
	// Inject the existing parser dependency; page selection remains fs_read_text's,
	// not a conversation-specific implementation.
	e.deps.Parse = func(string) dparse.ParseResult {
		return dparse.ParseResult{OK: true, Extracted: dparse.Extracted{Text: "first\nsecond", Mime: "application/pdf", PageTexts: []string{"first", "second"}}}
	}
	e.deps.Summarize = func(text, instruction string) (string, error) {
		if text != "first\nsecond" {
			t.Fatal(text)
		}
		return "shared summary", nil
	}
	e.rebuild()
	out := e.call(t, "fs_read_text", "owner", u.NewObj("path", "attachment:"+a.ID, "pages", "2"))
	if out.Get("ok") != true || strings.Contains(u.Stringify(out), "first") || !strings.Contains(u.Stringify(out), "second") {
		t.Fatal(u.Stringify(out))
	}
	out = e.call(t, "fs_summarize", "owner", u.NewObj("path", "attachment:"+a.ID))
	if out.Get("ok") != true || !strings.Contains(u.Stringify(out), "shared summary") {
		t.Fatal(u.Stringify(out))
	}
}

type attachmentAutoUI struct{ broker *desktop.PermissionBroker }

func (a attachmentAutoUI) Request(req desktop.ConfirmRequest) {
	go a.broker.Answer(req.ID, true, false)
}
func (attachmentAutoUI) Cancel(string) {}

func TestContextMCPAttachmentDescriptions(t *testing.T) {
	e := newFileToolEnv(t)
	before, after := 0, 0
	for _, name := range []string{"fs_list", "fs_stat", "fs_search", "fs_read_text"} {
		d := e.defs[name]
		size := func() int { return len([]rune(d.Description + u.Stringify(d.Input))) }
		before += size()
		describeAttachmentTool(&d)
		after += size()
		schema := u.Stringify(d.Input)
		if !strings.Contains(schema, "attachment:") || strings.Contains(schema, "工作区") || strings.Contains(schema, "已授权") {
			t.Errorf("%s: expected attachment-only path guidance", name)
		}
	}
	t.Logf("four attachment tool descriptions and schemas: %d -> %d characters", before, after)
	if after >= before {
		t.Fatal("attachment-only descriptions did not reduce the prompt")
	}
}

func TestContextMCPUsesSameFileToolsForManagedAndLegacyCLIs(t *testing.T) {
	e := newFileToolEnv(t)
	a := importFile(t, e, "report.csv", "name,value\nprivate,42")
	if _, err := e.store.Put(json.RawMessage(`{"id":"owner","backend":"nomi","tabId":"legacy-tab"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	e.svc.Broker.UI = attachmentAutoUI{e.svc.Broker}
	oldSrv, oldKB, oldMem := contextMcpSrv, contextKB, contextMem
	stop := wireContextMcp(e.userData, e.svc, nil, nil, e.store.Assets())
	defer func() { stop(); contextMcpSrv, contextKB, contextMem = oldSrv, oldKB, oldMem }()
	if contextMcpSrv == nil {
		t.Fatal("MCP server unavailable")
	}
	for _, scope := range []string{"mainchat:owner", "legacy-tab", "mainchat:other"} {
		file, err := contextMcpSrv.Launch(scope, "attachment-test-cli", true)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct{ URL, Token string }
		if err = json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		rpc := func(method string, params any) string {
			t.Helper()
			body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
			req, _ := http.NewRequest(http.MethodPost, cfg.URL, bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+cfg.Token)
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		list := rpc("tools/list", map[string]any{})
		if !strings.Contains(list, "fs_read_text") || !strings.Contains(list, "fs_list") || strings.Contains(list, "read_attachment") || strings.Contains(list, "conversation_attachments") {
			t.Fatal(list)
		}
		out := rpc("tools/call", map[string]any{"name": "fs_read_text", "arguments": map[string]any{"path": "attachment:" + a.ID}})
		if strings.Contains(out, "private,42") != (scope != "mainchat:other") {
			t.Fatal(scope, out)
		}
		out = rpc("tools/call", map[string]any{"name": "fs_read_text", "arguments": map[string]any{"path": "/etc/hosts"}})
		if !strings.Contains(out, "only exposes conversation attachments") {
			t.Fatal(out)
		}
	}
}

func TestWorkspacePolicyAndSourceRemainIndependentOfAttachment(t *testing.T) {
	e := newFileToolEnv(t)
	docs := filepath.Join(filepath.Dir(e.userData), "docs")
	if err := os.MkdirAll(docs, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(docs, "source.md")
	if err := os.WriteFile(path, []byte("new source contents"), 0600); err != nil {
		t.Fatal(err)
	}
	a := importFile(t, e, "source.md", "old immutable contents")
	out := e.call(t, "fs_read_text", "owner", u.NewObj("path", path))
	if out.Get("ok") == true {
		t.Fatal("workspace read bypassed existing grant policy")
	}
	e.svc.Broker.Grant(docs, "read", "folder", false)
	out = e.call(t, "fs_read_text", "owner", u.NewObj("path", path))
	if out.Get("ok") != true || !strings.Contains(u.Stringify(out), "new source contents") {
		t.Fatal(u.Stringify(out))
	}
	out = e.call(t, "fs_read_text", "owner", u.NewObj("path", "attachment:"+a.ID))
	if out.Get("ok") != true || !strings.Contains(u.Stringify(out), "old immutable contents") || strings.Contains(u.Stringify(out), "new source contents") {
		t.Fatal(u.Stringify(out))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := e.defs["fs_read_text"].Execute(ctx, u.NewObj("path", "attachment:"+a.ID), tools.ExecContext{ConversationID: "owner"})
	if err == nil && result.(*u.Obj).Get("ok") == true {
		t.Fatal("cancelled read succeeded")
	}
}
