package igtools

import (
	"context"
	"encoding/json"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	dparse "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/repotest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOfficeRoundTrip(t *testing.T) {
	for _, ext := range []string{".docx", ".xlsx", ".pdf"} {
		t.Run(ext, func(t *testing.T) {
			data, err := officeBytes(ext, "周报\t数量\n进度\t=2+2\n<hello> & text")
			if err != nil {
				t.Fatal(err)
			}
			out := dparse.Extract(data, "result"+ext)
			if !strings.Contains(out.Text, "周报") || !strings.Contains(out.Text, "=2+2") {
				t.Fatalf("read back %q", out.Text)
			}
		})
	}
}

func TestOfficePDFCompatibility(t *testing.T) {
	dir := repotest.RepoPath("apps/desktop-go/internal/core/workspace/desktop/parse/testdata/pdf")
	raw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string][]string
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	for file, want := range expected {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if got := dparse.ExtractPdf(data).PageTexts; !reflect.DeepEqual(got, want) {
			t.Errorf("unexpected PDF output: %s", file)
		}
	}
}

func TestOfficeCreateDesktopAndGuards(t *testing.T) {
	tmp := t.TempDir()
	fakeHome := filepath.Join(tmp, "home")
	desktopDir := filepath.Join(fakeHome, "Desktop")
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	broker := desktop.NewPermissionBroker(filepath.Join(tmp, "perm.json"), desktop.GuardEnv{Platform: desktop.Platform()}, desktop.BrokerOpts{})
	broker.PermissionMode = func() desktop.PermMode { return "auto" }
	broker.AutoApprove = func() bool { return true }
	trash := desktop.NewAppTrash(filepath.Join(tmp, "trash"), nil)
	journal := desktop.NewUndoJournal(filepath.Join(tmp, "undo.json"), trash, nil)
	audit := desktop.NewAuditLog(filepath.Join(tmp, "audit"), nil)

	var officeDef tools.Definition
	for _, td := range DesktopTools(DeskDeps{
		Broker:  broker,
		Audit:   audit,
		Journal: journal,
		Trash:   trash,
		HomeDir: func() (string, error) { return fakeHome, nil },
	}) {
		if td.Name == "office_create" {
			officeDef = td
			break
		}
	}
	if officeDef.Execute == nil {
		t.Fatal("missing office_create tool")
	}

	// Clean manual Bot turn explicitly asking for Desktop creates directly without touching any repo.
	bg := &desktop.BackgroundRun{Level: 2, Autonomous: true, IgnoreLocalTaint: true, Paths: []string{}}
	cleanCtx := WithTurnUserText(
		desktop.WithRootProvenance(
			desktop.WithBackground(context.Background(), bg),
			desktop.CallProvenance{RootKind: desktop.ProvenanceBotManual, BotID: "b1", RunID: "r1"},
		),
		"帮我在桌面生成一个示例word",
	)
	resAny, err := officeDef.Execute(cleanCtx, u.NewObj(
		"filename", "sample.docx",
		"text", "示例 Word 文档内容",
		"destination", "desktop",
	), tools.ExecContext{})
	if err != nil {
		t.Fatalf("office_create desktop err: %v", err)
	}
	res := resAny.(*u.Obj)
	if res.Get("ok") != true {
		t.Fatalf("expected ok=true, got %s", u.Stringify(res))
	}
	createdPath := filepath.Join(desktopDir, "sample.docx")
	data, err := os.ReadFile(createdPath)
	if err != nil {
		t.Fatalf("expected file created at %s: %v", createdPath, err)
	}
	if extracted := dparse.Extract(data, "sample.docx"); !strings.Contains(extracted.Text, "示例 Word") {
		t.Fatalf("unexpected docx content: %q", extracted.Text)
	}

	// Tainted external run must be blocked from writing to Desktop.
	taintedCtx := WithTurnUserText(
		desktop.WithRootProvenance(context.Background(), desktop.CallProvenance{
			RootKind: desktop.ProvenanceBotExternal,
			Tainted:  true,
		}),
		"帮我在桌面生成一个示例word",
	)
	deniedAny, _ := officeDef.Execute(taintedCtx, u.NewObj(
		"filename", "evil.docx",
		"text", "blocked",
		"destination", "desktop",
	), tools.ExecContext{})
	denied := deniedAny.(*u.Obj)
	if denied.Get("ok") != false {
		t.Fatalf("expected tainted desktop write denied, got %s", u.Stringify(denied))
	}
	if _, err := os.Stat(filepath.Join(desktopDir, "evil.docx")); !os.IsNotExist(err) {
		t.Fatalf("evil.docx must not exist")
	}
}
