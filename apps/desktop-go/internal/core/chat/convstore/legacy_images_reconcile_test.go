package convstore

import (
	"os"
	"path/filepath"
	"testing"
)

// 会话正文里把 chat-asset 链接当例子写出来（真实场景：排查图片链路时打出来的
// `chat-asset://images/new.png`），它既不是文件别名也不是附件引用。以前这种纯文本
// 会被当成待迁移图片，解析返回 attachment_not_found，让每次删除都在第一步失败——
// 表现就是「永久删除」后刷新又回魂。
func TestPermanentDeleteSurvivesTextMentioningImageLink(t *testing.T) {
	ud := t.TempDir()
	s := New(ud)
	mustPut(t, s, `{"id":"a"}`, msgs(
		`{"id":"m1","content":"修复前这里会写成 chat-asset://images/new.png 这种样例，然后删除就卡死"}`,
	))
	if err := s.ReconcileLegacyImages(); err != nil {
		t.Fatalf("reconcile should tolerate plain-text links: %v", err)
	}
	if err := s.BeginDelete("a"); err != nil {
		t.Fatalf("fence: %v", err)
	}
	if _, err := s.Assets().Delete("a"); err != nil {
		t.Fatalf("assets: %v", err)
	}
	if err := s.PurgeDeleted("a"); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if err := s.FinishDelete("a"); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if st := stateOf(t, New(ud)); len(st.Conversations) != 0 {
		t.Fatalf("deleted row came back: %s", st.Conversations)
	}
}

// 真的是老图片文件时，迁移保护不能一起被放过：它仍然要进附件索引，
// 否则删除别的会话时会把这张还在被引用的物理文件带走。
func TestReconcileLegacyImagesStillImportsLiveLegacyFile(t *testing.T) {
	ud := t.TempDir()
	dir := filepath.Join(ud, "chat", "images")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const name = "user-abc123-1defgh.png"
	if err := os.WriteFile(filepath.Join(dir, name), tinyPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(ud)
	link := "chat-asset://images/" + name
	mustPut(t, s, `{"id":"a"}`, msgs(`{"id":"m1","content":"`+link+`"}`))
	if err := s.ReconcileLegacyImages(); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	refs, err := s.Assets().List("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].Source != link {
		t.Fatalf("live legacy image not imported: %+v", refs)
	}
}

// 只有文件名真的像老别名（`<前缀>-<随机>.png`）才进迁移：文本里的
// `a.png`、`new.png`、`panel-bg...` 之类不该被当成待迁移图片。
func TestLegacyImageLinkIgnoresNonAliasFileNames(t *testing.T) {
	for _, s := range []string{
		"chat-asset://images/new.png",
		"chat-asset://images/a.png",
		"chat-asset://images/123-abc.png",
	} {
		if legacyImageLink.MatchString(s) {
			t.Fatalf("%q should not be treated as a legacy image alias", s)
		}
	}
	for _, s := range []string{
		"chat-asset://images/user-mx8xjtbk-36w5rk.jpg",
		"chat-asset://images/panel-bg.5891453f-4366-4196-ae59-7a4e8c0e0c9d.jpg",
	} {
		if !legacyImageLink.MatchString(s) {
			t.Fatalf("%q should be treated as a legacy image alias", s)
		}
	}
}

// 1x1 透明 PNG，只用来判断 mime / 是否常规文件。
var tinyPNG = []byte{
	0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 'I', 'D', 'A', 'T',
	0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05,
	0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00,
	0x00, 0x00, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82,
}
