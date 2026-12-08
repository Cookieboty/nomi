package convstore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const testAttachmentPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="

func TestAttachmentActiveHistoryCompactionRestartAndDelete(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	png, _ := base64.StdEncoding.DecodeString(testAttachmentPNG)
	a, err := s.Assets().Import("c", "", "a.png", "upload", png)
	if err != nil {
		t.Fatal(err)
	}
	raw := func(id, role, content, origin string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"id": id, "role": role, "content": content, "origin": origin})
		return b
	}
	msgs := []json.RawMessage{raw("u", "user", "[Original image attachments — use view_image with attachment_id: a.png: "+a.ID+"]", "")}
	if _, err = s.Put(json.RawMessage(`{"id":"c","name":"test","backend":"nomi"}`), msgs, nil); err != nil {
		t.Fatal(err)
	}
	imgs, err := New(dir).ActiveImages("c")
	if err != nil || len(imgs) != 1 || imgs[0].Data != "conversation-attachment:"+a.ID {
		t.Fatal(imgs, err)
	}
	msgs = append(msgs, raw("summary", "assistant", "summary", "compaction"), raw("u2", "user", "read old original", ""))
	if err = s.Replace("c", msgs, nil, nil); err != nil {
		t.Fatal(err)
	}
	imgs, err = s.ActiveImages("c")
	if err != nil || len(imgs) != 0 {
		t.Fatal(imgs, err)
	}
	_, b, err := s.Assets().Read("c", a.ID)
	if err != nil || !bytes.Equal(b, png) {
		t.Fatal(err)
	}
	if err = s.BeginDelete("c"); err != nil {
		t.Fatal(err)
	}
	if _, err = New(dir).Put(json.RawMessage(`{"id":"c"}`), nil, nil); !errors.Is(err, ErrDeleted) {
		t.Fatal(err)
	}
	if _, err = s.Assets().Delete("c"); err != nil {
		t.Fatal(err)
	}
	if err = s.PurgeDeleted("c"); err != nil {
		t.Fatal(err)
	}
	if err = s.FinishDelete("c"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "conversations", "messages", "c.jsonl")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if status, err := New(dir).DeletionStatus("c"); err != nil || status != "completed" {
		t.Fatal(status, err)
	}
}
func TestLegacyPathOnlyExportFailsClosed(t *testing.T) {
	s := New(t.TempDir())
	err := s.ReconcileAttachments("c", []json.RawMessage{json.RawMessage(`{"id":"u","role":"user","content":"<attached-file name=\"secret.txt\" path=\"/etc/secret\" />"}`)})
	if err == nil {
		t.Fatal("path-only history claimed to contain an original snapshot")
	}
	refs, _ := s.Assets().List("c")
	if len(refs) != 0 {
		t.Fatal(refs)
	}
}

func TestPublicationCannotPassAnotherStoresDeleteFence(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	ctx, release, err := s.Operation(context.Background(), "c")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err = New(dir).BeginDelete("c"); err != nil {
		t.Fatal(err)
	}
	published := false
	if err = s.CommitOperation(ctx, "c", func() error { published = true; return nil }); !errors.Is(err, ErrDeleted) || published {
		t.Fatal("published after cross-store delete", err)
	}
	if err = s.CommitOperation(context.Background(), "live", func() error { published = true; return nil }); err != nil || !published {
		t.Fatal(err)
	}
}
