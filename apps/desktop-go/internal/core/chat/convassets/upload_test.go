package convassets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUploadPublishesOnlyFinalBytesAndSupportsRetries(t *testing.T) {
	s := New(t.TempDir())
	chunk := bytes.Repeat([]byte("a"), UploadChunkBytes)
	if a, e := s.UploadChunk("c", "u", "large.txt", "upload", 0, false, chunk); e != nil || a != nil {
		t.Fatal(a, e)
	}
	if refs, e := s.List("c"); e != nil || len(refs) != 0 {
		t.Fatal(refs, e)
	}
	if _, e := s.UploadChunk("c", "u", "large.txt", "upload", 0, false, chunk); e != nil {
		t.Fatal(e)
	}
	if _, e := s.UploadChunk("c", "u", "large.txt", "upload", 0, false, []byte("bad")); e == nil {
		t.Fatal("conflicting retry accepted")
	}
	if _, e := s.UploadChunk("c", "u", "large.txt", "upload", UploadChunkBytes+1, true, []byte("z")); e == nil {
		t.Fatal("offset gap accepted")
	}
	a, e := s.UploadChunk("c", "u", "large.txt", "upload", UploadChunkBytes, true, []byte("z"))
	if e != nil {
		t.Fatal(e)
	}
	retry, e := s.UploadChunk("c", "u", "large.txt", "upload", UploadChunkBytes, true, []byte("z"))
	if e != nil || retry.ID != a.ID {
		t.Fatal(retry, e)
	}
	_, b, e := s.Read("c", a.ID)
	if e != nil || !bytes.Equal(b, append(chunk, 'z')) {
		t.Fatal(len(b), e)
	}
	if _, e = s.Delete("c"); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(s.root, "uploads", "c")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e = s.UploadChunk("c", "v", "large.txt", "upload", 0, true, []byte("x")); e == nil {
		t.Fatal("deleted upload accepted")
	}
}
func TestAbandonedUploadsCollectedAfterGrace(t *testing.T) {
	s := New(t.TempDir())
	_, e := s.UploadChunk("c", "u", "large.txt", "upload", 0, false, []byte("partial"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CollectOrphans(time.Now(), time.Hour); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(s.root, "uploads", "c", "u", "bytes")
	if _, e = os.Stat(p); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CollectOrphans(time.Now().Add(2*time.Hour), time.Hour); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("abandoned bytes retained", e)
	}
}
