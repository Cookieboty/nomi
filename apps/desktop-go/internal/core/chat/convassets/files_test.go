package convassets

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestFileReferencesAreScopedAndRevocable(t *testing.T) {
	s := New(t.TempDir())
	a, err := s.Import("owner", "m", "data.csv", "upload", []byte("a,b\r\n1,2\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	var local string
	for _, ref := range []string{"attachment:" + a.ID, URL("owner", a.ID)} {
		got, path, handled, err := s.FilePath("owner", ref)
		if err != nil || !handled || got.ID != a.ID {
			t.Fatal(got, path, handled, err)
		}
		local = path
		if err := s.VerifyFile("owner", a.ID, path); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, handled, err := s.FilePath("owner", local); !handled || err != nil {
		t.Fatal(handled, err)
	}
	for _, ref := range []string{"attachment:" + a.ID, URL("owner", a.ID), local} {
		if _, _, handled, err := s.FilePath("other", ref); !handled || err == nil {
			t.Fatalf("cross-owner reference accepted: %s", ref)
		}
	}
	for _, ref := range []string{"attachment:../objects", "attachment:/owner/" + a.ID, filepath.Join(s.root, "objects", a.SHA256), filepath.Join(filepath.Dir(local), "wrong.csv")} {
		if _, _, handled, err := s.FilePath("owner", ref); !handled || err == nil {
			t.Fatalf("unsafe reference accepted: %s", ref)
		}
	}
	if _, _, handled, err := s.FilePath("owner", "/workspace/data.csv"); handled || err != nil {
		t.Fatal("workspace paths must retain original policy", err)
	}
	if err := os.Chmod(local, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifyFile("owner", a.ID, local); err == nil {
		t.Fatal("modified delivery accepted")
	}
	if _, _, _, err := s.FilePath("owner", "attachment:"+a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("owner"); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifyFile("owner", a.ID, local); err == nil {
		t.Fatal("deleted snapshot accepted")
	}
	if _, _, _, err := s.FilePath("owner", "attachment:"+a.ID); err == nil {
		t.Fatal("deleted snapshot reopened")
	}
}
func TestOnlyViewImageRemainsAnAttachmentTool(t *testing.T) {
	s := New(t.TempDir())
	defs := s.Definitions()
	if len(defs) != 1 || defs[0].Name != "view_image" {
		t.Fatal(defs)
	}
	for _, ref := range []string{"attachment:missing", URL("other", "012345678901234567890123")} {
		if _, err := defs[0].Execute(context.Background(), u.NewObj("path", ref), tools.ExecContext{ConversationID: "owner"}); err == nil {
			t.Fatal(ref)
		}
	}
}
