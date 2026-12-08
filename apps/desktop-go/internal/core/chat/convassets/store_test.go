package convassets

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestPersistReadAndOwnership(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	a, e := s.Import("c1", "m1", "a.csv", "upload", []byte("x,y\n1,2\n"))
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.Import("c1", "m1", "a.csv", "upload", []byte("x,y\n1,2\n"))
	if e != nil || again.ID != a.ID {
		t.Fatal(again, e)
	}
	if _, _, e = s.Read("c2", a.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal(e)
	}
	s = New(root)
	_, b, e := s.Read("c1", a.ID)
	if e != nil || string(b) != "x,y\n1,2\n" {
		t.Fatal(string(b), e)
	}
}
func TestDeleteSharedAndRevokeLateWrites(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	a, _ := s.Import("c1", "m", "a.txt", "upload", []byte("original"))
	if e := s.Fork("c1", "c2"); e != nil {
		t.Fatal(e)
	}
	result, e := s.Delete("c1")
	if e != nil || result.RetainedShared != 1 {
		t.Fatal(result, e)
	}
	if _, _, e = s.Read("c1", a.ID); !errors.Is(e, ErrDeleted) {
		t.Fatal(e)
	}
	if _, e = s.Import("c1", "late", "a.txt", "upload", []byte("late")); !errors.Is(e, ErrDeleted) {
		t.Fatal(e)
	}
	if _, b, e := s.Read("c2", a.ID); e != nil || string(b) != "original" {
		t.Fatal(e)
	}
	if _, e = s.Delete("c2"); e != nil {
		t.Fatal(e)
	}
	p, _ := s.file(a.AssetID)
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e = New(root).Delete("c2"); e != nil {
		t.Fatal(e)
	}
}
func TestArchiveRoundTripAndCorruption(t *testing.T) {
	s := New(t.TempDir())
	a, _ := s.Import("c1", "m1", "a.md", "upload", []byte("# original\n"))
	var b bytes.Buffer
	msgs := []json.RawMessage{json.RawMessage(`{"id":"m1","role":"user","content":"analyze"}`)}
	if e := s.Export(context.Background(), &b, "c1", json.RawMessage(`{"id":"c1","title":"example"}`), msgs); e != nil {
		t.Fatal(e)
	}
	archive, objects, e := DecodeArchive(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if e != nil {
		t.Fatal(e)
	}
	dst := New(t.TempDir())
	if e = dst.ImportArchive("new", archive, objects); e != nil {
		t.Fatal(e)
	}
	_, data, e := dst.Read("new", a.ID)
	if e != nil || string(data) != "# original\n" {
		t.Fatal(e)
	}
	p, _ := s.file(a.AssetID)
	_ = os.WriteFile(p, []byte("corrupt"), 0600)
	if e = s.Export(context.Background(), &bytes.Buffer{}, "c1", json.RawMessage(`{}`), msgs); !errors.Is(e, ErrIntegrity) {
		t.Fatal(e)
	}
}
func TestRejectUnsafeArchive(t *testing.T) {
	for _, name := range []string{"../secret", "/absolute", "a/../secret", "a\\file", "C:/secret"} {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			w, _ := z.Create(name)
			_, _ = w.Write([]byte("x"))
			_ = z.Close()
			if _, _, e := DecodeArchive(bytes.NewReader(b.Bytes()), int64(b.Len())); e == nil {
				t.Fatal("accepted unsafe path")
			}
		})
	}
}
func TestCorruptIndexFailsClosed(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	_, _ = s.Import("c", "m", "a.txt", "upload", []byte("x"))
	if e := os.WriteFile(s.root+"/index.json", []byte(`{`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := New(root).List("c"); e == nil {
		t.Fatal("lost authority silently")
	}
}
func TestObjectSymlinkDenied(t *testing.T) {
	s := New(t.TempDir())
	a, _ := s.Import("c", "m", "a.txt", "upload", []byte("x"))
	p, _ := s.file(a.AssetID)
	_ = os.Remove(p)
	if e := os.Symlink("/etc/passwd", p); e != nil {
		t.Skip(e)
	}
	if _, _, e := s.Read("c", a.ID); e == nil {
		t.Fatal("followed symlink")
	}
}
