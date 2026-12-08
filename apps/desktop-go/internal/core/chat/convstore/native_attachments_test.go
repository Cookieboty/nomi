package convstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestCloseNativeTabRetainsAttachmentsUntilExplicitPermanentDelete(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	_, err := s.Put(json.RawMessage(`{"id":"old","backend":"grok","tabId":"tab1","cliSessionId":"native1"}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.BeginNativeJournal("tab1", nil, true); err != nil {
		t.Fatal(err)
	}
	a, err := s.Assets().Import("old", "", "data.csv", "upload", []byte("x,y\n1,2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordNativeMessage("tab1", json.RawMessage(`{"id":"u1","role":"user","content":"first"}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordNativeMessage("tab1", json.RawMessage(`{"id":"a1","role":"assistant","content":"reply"}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordNativeMessage("tab1", json.RawMessage(`{"id":"a1","role":"assistant","content":"updated reply"}`)); err != nil {
		t.Fatal(err)
	}
	_, msgs, err := s.ArchiveSnapshot("old")
	if err != nil || len(msgs) != 2 {
		t.Fatal(msgs, err)
	}
	if err = s.DetachTab("old"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Assets().Read("old", a.ID); err != nil {
		t.Fatal("ordinary close deleted original", err)
	}
	meta := json.RawMessage(`{"id":"reopened","backend":"grok","tabId":"tab2","cliSessionId":"native1"}`)
	if err = s.RestoreNativeAttachments(meta); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Put(meta, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Assets().Read("reopened", a.ID); err != nil {
		t.Fatal("reopen lost original", err)
	}
	if err = s.DeleteNativeAttachments("grok", "native1", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Assets().Read("reopened", a.ID); err == nil {
		t.Fatal("permanent native delete retained attachment")
	}
	if _, err = os.Stat(s.nativeJournalPath("tab1")); !os.IsNotExist(err) {
		t.Fatal("journal survived delete", err)
	}
	if err = s.RecordNativeMessage("tab1", json.RawMessage(`{"id":"late","role":"assistant","content":"late"}`)); !errors.Is(err, ErrDeleted) {
		t.Fatal("late native journal write accepted", err)
	}
}
func TestNativeJournalRetainsAllMessagesBeyondUICache(t *testing.T) {
	s := New(t.TempDir())
	_, err := s.Put(json.RawMessage(`{"id":"c","backend":"grok","tabId":"t"}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.BeginNativeJournal("t", nil, true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 350; i++ {
		b, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("m%d", i), "role": "user", "content": "text"})
		if err = s.RecordNativeMessage("t", b); err != nil {
			t.Fatal(err)
		}
	}
	_, messages, err := s.ArchiveSnapshot("c")
	if err != nil || len(messages) != 350 {
		t.Fatal(len(messages), err)
	}
}
func TestArchiveImportCrashRollsBackOnlyUncommittedAssets(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if err := s.BeginArchiveImport("import1"); err != nil {
		t.Fatal(err)
	}
	a, err := s.Assets().Import("import1", "", "x.txt", "archive", []byte("private"))
	if err != nil {
		t.Fatal(err)
	}
	if err = New(dir).ResumeArchiveImports(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Assets().Read("import1", a.ID); err == nil {
		t.Fatal("orphan transaction readable after restart")
	}
}

func TestResumedNativeCacheCannotBeFullExport(t *testing.T) {
	s := New(t.TempDir())
	_, err := s.Put(json.RawMessage(`{"id":"c","backend":"grok","tabId":"t"}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.BeginNativeJournal("t", nil, false); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordNativeMessage("t", json.RawMessage(`{"id":"u","role":"user","content":"last cached turn"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ArchiveSnapshot("c"); err == nil {
		t.Fatal("partial native cache advertised as full")
	}
}
