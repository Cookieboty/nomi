package convassets

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func testImagePNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 3))); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

// 加附件索引之前的会话只存了 chat-asset://images/<file>：老图还在就补登记后照旧能看。
func TestResolveImageAdoptsPreIndexLegacyImage(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(root, "chat", "images")
	if e = os.MkdirAll(dir, 0o700); e != nil {
		t.Fatal(e)
	}
	raw := testImagePNG(t)
	if e = os.WriteFile(filepath.Join(dir, "user-1.png"), raw, 0o600); e != nil {
		t.Fatal(e)
	}
	mime, b, e := New(root).ResolveImage(context.Background(), "c1", "chat-asset://images/user-1.png")
	if e != nil || mime != "image/png" || !bytes.Equal(b, raw) {
		t.Fatal(mime, e)
	}
}

// url 里写着别的会话 id、但附件确实属于当前会话（分叉 / 导入后没来得及改写）：按当前会话的索引读。
func TestResolveImageIgnoresStaleConversationInURL(t *testing.T) {
	s := New(t.TempDir())
	a, e := s.Import("c1", "m", "a.png", "upload", testImagePNG(t))
	if e != nil {
		t.Fatal(e)
	}
	// 当前会话的索引里没有这条：跨会话引用必须拒绝。
	if _, _, e = s.ResolveImage(context.Background(), "c2", URL("c1", a.ID)); !errors.Is(e, ErrNotFound) {
		t.Fatalf("cross-conversation reference accepted: %v", e)
	}
	if e = s.Fork("c1", "c2"); e != nil {
		t.Fatal(e)
	}
	if mime, _, e := s.ResolveImage(context.Background(), "c2", URL("c1", a.ID)); e != nil || mime != "image/png" {
		t.Fatal(mime, e)
	}
}

// 索引里没有、老图也早就不在：只报找不到（调用方据此降级掉这一张），不是畸形错误。
func TestResolveImageMissingReferenceIsNotFound(t *testing.T) {
	s := New(t.TempDir())
	for _, ref := range []string{"chat-asset://images/gone-1.png", "0123456789abcdef01234567"} {
		if _, _, e := s.ResolveImage(context.Background(), "c1", ref); !errors.Is(e, ErrNotFound) {
			t.Fatal(ref, e)
		}
	}
}
