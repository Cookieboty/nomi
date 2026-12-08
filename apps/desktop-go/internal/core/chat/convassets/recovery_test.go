package convassets

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDeleteFailureResumesAfterRestart(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	a, e := s.Import("c", "m", "a.txt", "upload", []byte("original"))
	if e != nil {
		t.Fatal(e)
	}
	p, _ := s.file(a.AssetID)
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(p, 0700); e != nil {
		t.Fatal(e)
	}
	blocker := filepath.Join(p, "blocked")
	if e = os.WriteFile(blocker, []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Delete("c"); e == nil {
		t.Fatal("reported success with remaining resource")
	}
	s = New(root)
	if status, e := s.DeletionStatus("c"); e != nil || status != "cleanup_pending" {
		t.Fatal(status, e)
	}
	if _, _, e = s.Read("c", a.ID); !errors.Is(e, ErrDeleted) {
		t.Fatal("pending deletion allowed reads", e)
	}
	if e = os.Remove(blocker); e != nil {
		t.Fatal(e)
	}
	if e = s.ResumeDeletes(); e != nil {
		t.Fatal(e)
	}
	if status, e := s.DeletionStatus("c"); e != nil || status != "completed" {
		t.Fatal(status, e)
	}
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestConcurrentImportsAndOrphanCollection(t *testing.T) {
	s := New(t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := s.Import("c", "m", "a.txt", "upload", []byte("x")); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	refs, e := s.List("c")
	if e != nil || len(refs) != 1 {
		t.Fatal(refs, e)
	}
	orphan := digest([]byte("orphan"))
	p, _ := s.file(orphan)
	if e = os.WriteFile(p, []byte("orphan"), 0600); e != nil {
		t.Fatal(e)
	}
	if n, e := s.CollectOrphans(time.Now(), 7*24*time.Hour); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if n, e := s.CollectOrphans(time.Now().Add(8*24*time.Hour), 7*24*time.Hour); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	if _, _, e = s.Read("c", refs[0].ID); e != nil {
		t.Fatal("collected a live object", e)
	}
}
func TestSnapshotFormatsAndBytes(t *testing.T) {
	for _, name := range []string{"a.txt", "中文.md", "a.csv"} {
		t.Run(name, func(t *testing.T) {
			s := New(t.TempDir())
			original := []byte("\xef\xbb\xbfa,b\r\n1,2\r\n")
			a, e := s.Import("c", "m", name, "upload", original)
			if e != nil {
				t.Fatal(e)
			}
			original[0] = 0
			_, b, e := s.Read("c", a.ID)
			if e != nil || string(b) != "\xef\xbb\xbfa,b\r\n1,2\r\n" {
				t.Fatal("original bytes not preserved", e)
			}
		})
	}
}
func TestDetectImagesFromBytesAndRejectFakeExtension(t *testing.T) {
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 3))); e != nil {
		t.Fatal(e)
	}
	s := New(t.TempDir())
	a, e := s.Import("c", "m", "not-an-extension.txt", "upload", b.Bytes())
	if e != nil || a.Kind != "image" || a.MIME != "image/png" {
		t.Fatal(a, e)
	}
	if _, e = s.Import("c", "m2", "fake.png", "upload", []byte("not an image")); e == nil {
		t.Fatal("accepted fake image")
	}
	if !strings.HasSuffix(objectEntry(a), ".png") {
		t.Fatal("image has no usable extension")
	}
}
func TestExportCanceledAndMissingResourceFails(t *testing.T) {
	s := New(t.TempDir())
	a, _ := s.Import("c", "m", "a.txt", "upload", []byte("x"))
	msgs := []json.RawMessage{json.RawMessage(`{"id":"m","role":"user","content":"read"}`)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := s.Export(ctx, &bytes.Buffer{}, "c", json.RawMessage(`{}`), msgs); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	p, _ := s.file(a.AssetID)
	_ = os.Remove(p)
	if e := s.Export(context.Background(), &bytes.Buffer{}, "c", json.RawMessage(`{}`), msgs); e == nil {
		t.Fatal("exported a supposedly complete package with missing resource")
	}
}
func makeArchive(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, entry := range entries {
		w, e := z.Create(entry[0])
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(entry[1])); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestArchiveRejectsDuplicateCaseAndLinks(t *testing.T) {
	b := makeArchive(t, [][2]string{{"a", "x"}, {"A", "y"}})
	if _, _, e := DecodeArchive(bytes.NewReader(b), int64(len(b))); e == nil {
		t.Fatal("accepted case collision")
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	h := &zip.FileHeader{Name: "resource", Method: zip.Store}
	h.SetMode(os.ModeSymlink | 0777)
	w, _ := z.CreateHeader(h)
	_, _ = w.Write([]byte("/etc/passwd"))
	_ = z.Close()
	if _, _, e := DecodeArchive(bytes.NewReader(out.Bytes()), int64(out.Len())); e == nil {
		t.Fatal("accepted a symlink")
	}
}
func TestArchiveRejectsOversizeDeclarations(t *testing.T) {
	b := makeArchive(t, [][2]string{{"bomb", "x"}})
	i := bytes.Index(b, []byte{'P', 'K', 1, 2})
	if i < 0 {
		t.Fatal("no central directory")
	}
	binary.LittleEndian.PutUint32(b[i+24:i+28], uint32(MaxBytes+1))
	if _, _, e := DecodeArchive(bytes.NewReader(b), int64(len(b))); e == nil {
		t.Fatal("accepted oversize declaration")
	}
	if _, _, e := DecodeArchive(bytes.NewReader(nil), MaxArchiveBytes+1); e == nil {
		t.Fatal("accepted oversize archive")
	}
}
func TestImportChecksAllObjectsBeforeWriting(t *testing.T) {
	source := New(t.TempDir())
	a, _ := source.Import("c", "m", "a.txt", "upload", []byte("a"))
	b, _ := source.Import("c", "m", "b.txt", "upload", []byte("b"))
	dst := New(t.TempDir())
	archive := Archive{Conversation: json.RawMessage(`{"id":"c"}`), Format: "nomi-conversation", Version: 1, Complete: true, Messages: []json.RawMessage{json.RawMessage(`{"id":"m","role":"user","content":"x"}`)}, Attachments: []Attachment{a, b}}
	if e := dst.ImportArchive("new", archive, map[string][]byte{a.AssetID: []byte("a"), b.AssetID: []byte("corrupt")}); e == nil {
		t.Fatal("accepted corrupt object")
	}
	refs, e := dst.List("new")
	if e != nil || len(refs) != 0 {
		t.Fatal(refs, e)
	}
	p, _ := dst.file(a.AssetID)
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("wrote objects before full validation", e)
	}
}
func TestUnsafeIDsAndNames(t *testing.T) {
	s := New(t.TempDir())
	if _, e := s.Import("../escape", "m", "a.txt", "upload", []byte("x")); e == nil {
		t.Fatal("accepted traversal")
	}
	a, e := s.Import("c", "m", "../../file.txt", "upload", []byte("x"))
	if e != nil || a.Name != "file.txt" {
		t.Fatal(a, e)
	}
}

func TestIdenticalBytesWithDifferentFilenamesRoundTrip(t *testing.T) {
	s := New(t.TempDir())
	data := []byte("a,b\n1,2\n")
	for _, name := range []string{"a.csv", "a.txt", "another.csv"} {
		if _, e := s.Import("c", "m", name, "upload", data); e != nil {
			t.Fatal(e)
		}
	}
	var b bytes.Buffer
	msgs := []json.RawMessage{json.RawMessage(`{"id":"m","role":"user","content":"compare"}`)}
	if e := s.Export(context.Background(), &b, "c", json.RawMessage(`{"id":"c"}`), msgs); e != nil {
		t.Fatal(e)
	}
	a, objects, e := DecodeArchive(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if e != nil || len(a.Attachments) != 3 || len(objects) != 1 {
		t.Fatal(len(a.Attachments), len(objects), e)
	}
	if objectEntry(a.Attachments[0]) == objectEntry(a.Attachments[1]) {
		t.Fatal("lost useful file extensions")
	}
}
func TestArchiveBudgetWriterRejectsOverLimit(t *testing.T) {
	var b bytes.Buffer
	w := archiveBudgetWriter{w: &b, n: MaxArchiveBytes - 1}
	if _, e := w.Write([]byte("xx")); e == nil || b.Len() != 0 {
		t.Fatal("wrote beyond budget", e)
	}
}
