package shellhandlers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procs"
)

func TestConversationArchiveKeepsCliEndpointWithoutLocalSession(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(t.TempDir(), "cli.zip")
	r := contract.NewRouter()
	bundle := shellhandlers.Install(shellhandlers.Deps{UserData: dir, Router: r, ThemeDialogs: shellhandlers.ThemeDialogs{
		SaveFile: func(_, _, _ string, _ []string) (string, error) { return zipPath, nil },
		PickFile: func(_, _ string, _ []string) (string, error) { return zipPath, nil },
	}})
	ch := make(chan contract.ServerFrame, 32)
	session := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer session.Close()
	invoke := func(name, in string) map[string]json.RawMessage {
		t.Helper()
		f := call(t, session, ch, name, in)
		if string(f["t"]) != `"res"` {
			t.Fatalf("%s: %s", name, f["error"])
		}
		return f
	}
	imported := func() (backend string, meta map[string]any) {
		t.Helper()
		response := invoke("conversations.importArchive", `{}`)
		var out struct {
			ID      string `json:"id"`
			Backend string `json:"backend"`
		}
		if err := json.Unmarshal(response["output"], &out); err != nil || out.ID == "" {
			t.Fatalf("import output: %s", response["output"])
		}
		raw, ok, err := bundle.Conversations.ConversationMeta(out.ID)
		if err != nil || !ok {
			t.Fatalf("imported meta missing: %v", err)
		}
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		stored, _ := meta["backend"].(string)
		if stored != out.Backend {
			t.Fatalf("output backend %q != stored %q", out.Backend, stored)
		}
		return stored, meta
	}

	// CLI 会话：端点跟着归档走，但本机的 tabId / sessionId 不还原。
	// 真实 CLI 会话的历史在原生日志里，导出要求它是一次完整捕获（否则宁可失败也不导半截）。
	invoke("conversations.put", `{"meta":{"id":"cli","name":"codex talk","backend":"codex","tabId":"tab-1","cliSessionId":"sess-9"},"messages":[{"id":"u","role":"user","content":"hi"},{"id":"a","role":"assistant","content":"yo"}]}`)
	if err := bundle.Conversations.BeginNativeJournal("tab-1", []json.RawMessage{
		json.RawMessage(`{"id":"u","role":"user","content":"hi"}`),
		json.RawMessage(`{"id":"a","role":"assistant","content":"yo"}`),
	}, true); err != nil {
		t.Fatal(err)
	}
	invoke("conversations.exportArchive", `{"id":"cli","defaultName":"cli.zip"}`)
	backend, meta := imported()
	if backend != "codex" {
		t.Fatalf("backend = %q, want codex", backend)
	}
	if _, exists := meta["tabId"]; exists {
		t.Fatal("archive restored a local tab binding")
	}
	if _, exists := meta["cliSessionId"]; exists {
		t.Fatal("archive restored a local CLI session id")
	}

	// 归档里写的不是已装端点（旧版 / 别机器）：不能当成端点用，落回 nomi
	invoke("conversations.put", `{"meta":{"id":"odd","name":"odd","backend":"not-a-cli"},"messages":[{"id":"u","role":"user","content":"hi"}]}`)
	invoke("conversations.exportArchive", `{"id":"odd","defaultName":"odd.zip"}`)
	if backend, _ := imported(); backend != "nomi" {
		t.Fatalf("unknown backend = %q, want nomi", backend)
	}
}

func TestConversationArchiveContractRoundtripAndMissingOriginal(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(t.TempDir(), "export.zip")
	pickPath := zipPath
	r := contract.NewRouter()
	bundle := shellhandlers.Install(shellhandlers.Deps{UserData: dir, Router: r, ThemeDialogs: shellhandlers.ThemeDialogs{
		SaveFile: func(_, _, _ string, _ []string) (string, error) { return zipPath, nil },
		PickFile: func(_ string, filter string, exts []string) (string, error) {
			if filter != "ZIP" || len(exts) != 1 || exts[0] != "zip" {
				t.Fatalf("archive picker must only offer ZIP: %q %v", filter, exts)
			}
			return pickPath, nil
		},
	}})
	procs.Install(r)
	ch := make(chan contract.ServerFrame, 32)
	session := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer session.Close()
	invoke := func(name, in string) map[string]json.RawMessage {
		t.Helper()
		f := call(t, session, ch, name, in)
		if string(f["t"]) != `"res"` {
			t.Fatalf("%s: %s", name, f["error"])
		}
		return f
	}
	invoke("conversations.put", `{"meta":{"id":"c","name":"archive","backend":"nomi","projectId":"archive-project","cwd":"/never/restore"},"messages":[{"id":"u","role":"user","content":"hello"}]}`)
	original := []byte("\xef\xbb\xbfcol\r\n42\r\n")
	invoke("conversations.attachmentImport", `{"id":"c","name":"test.csv","source":"upload","data":"`+base64.StdEncoding.EncodeToString(original)+`"}`)
	invoke("conversations.exportArchive", `{"id":"c","defaultName":"export.zip"}`)
	if b, err := os.ReadFile(zipPath); err != nil || len(b) < 100 || string(b[:2]) != "PK" {
		t.Fatal(err)
	}
	for _, ext := range []string{".json", ".md", ".txt", ".zip.txt", ""} {
		pickPath = filepath.Join(t.TempDir(), "not-a-zip"+ext)
		failed := call(t, session, ch, "conversations.importArchive", `{}`)
		if string(failed["t"]) != `"err"` {
			t.Fatalf("non-ZIP selection accepted: %s", pickPath)
		}
		var detail struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(failed["error"], &detail); err != nil || detail.Code != "BAD_INPUT" {
			t.Fatalf("must reject extension before opening file: %s", failed["error"])
		}
	}
	pickPath = filepath.Join(t.TempDir(), "UPPERCASE.ZIP")
	if data, err := os.ReadFile(zipPath); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(pickPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	response := invoke("conversations.importArchive", `{}`)
	var imported struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(response["output"], &imported); err != nil || imported.ID == "" || imported.ID == "c" {
		t.Fatal(imported, err)
	}
	assertProject := func(id, want string) {
		t.Helper()
		raw, ok, err := bundle.Conversations.ConversationMeta(id)
		if err != nil || !ok {
			t.Fatalf("imported meta missing: %v", err)
		}
		var meta map[string]any
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		project, _ := meta["projectId"].(string)
		if project != want {
			t.Fatalf("project = %q, want %q", project, want)
		}
		if _, exists := meta["cwd"]; exists {
			t.Fatal("archive restored a source workspace path")
		}
	}
	assertProject(imported.ID, "")
	for _, target := range []string{"local-project", "another-project", ""} {
		response := invoke("conversations.importArchive", `{"projectId":"`+target+`"}`)
		var result struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(response["output"], &result); err != nil || result.ID == "" {
			t.Fatal(result, err)
		}
		assertProject(result.ID, target)
	}
	refs, err := bundle.Conversations.Assets().List(imported.ID)
	if err != nil || len(refs) != 1 || refs[0].Source != "archive" {
		t.Fatal(refs, err)
	}
	invoke("conversations.delete", `{"id":"c"}`)
	_, bytes, err := bundle.Conversations.Assets().Read(imported.ID, refs[0].ID)
	if err != nil || string(bytes) != string(original) {
		t.Fatal(string(bytes), err)
	}
	invoke("conversations.put", `{"meta":{"id":"missing","backend":"nomi"},"messages":[{"id":"u","role":"user","content":"<attached-file name=\"lost.txt\" path=\"/never/read/me\" />"}]}`)
	failed := call(t, session, ch, "conversations.exportArchive", `{"id":"missing","defaultName":"bad.zip"}`)
	if string(failed["t"]) != `"err"` {
		t.Fatal("path-only export silently succeeded")
	}
}
