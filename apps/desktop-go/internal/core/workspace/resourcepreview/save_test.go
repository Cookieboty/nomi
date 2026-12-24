package resourcepreview

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestPreviewSaveAtomicRevisionAndPermissions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "readme.md")
	original := "# title\r\n\r\n```mermaid\r\nA --> B\r\n```\r\n"
	_ = os.WriteFile(path, []byte(original), 0640)
	s := New()
	r := s.Open(root, path, "/nonexistent-home", false)
	if !r.Editable || r.Revision != revisionOf(original) {
		t.Fatalf("open %+v", r)
	}
	text := strings.Replace(original, "title", "edited", 1)
	saved := s.Save(r.URL, r.Revision, text)
	if !saved.OK || saved.Revision != revisionOf(text) {
		t.Fatalf("save %+v", saved)
	}
	b, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if string(b) != text {
		t.Fatal("content lost")
	}
	// Windows 没有 Unix 权限位（只有只读与否），只在 Unix 上比较
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0640 {
		t.Fatalf("permissions lost: %v", st.Mode().Perm())
	}
	if r := s.Save(r.URL, r.Revision, "stale"); r.Code != "conflict" {
		t.Fatalf("stale %+v", r)
	}
	if r := s.Save(r.URL, saved.Revision, text+"next"); !r.OK {
		t.Fatalf("next %+v", r)
	}
}
func TestPreviewSaveRejectsExternalChangesAndReadOnlyCapabilities(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "doc.md")
	_ = os.WriteFile(path, []byte("old"), 0600)
	s := New()
	r := s.Open(root, path, "/nonexistent-home", false)
	_ = os.WriteFile(path, []byte("external"), 0600)
	if v := s.Save(r.URL, r.Revision, "overwrite"); v.Code != "conflict" {
		t.Fatalf("external %+v", v)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "external" {
		t.Fatal("clobbered external write")
	}
	outside := s.Open(filepath.Join(root, "unregistered"), path, "/nonexistent-home", true)
	if outside.Editable {
		t.Fatal("read consent allowed writes")
	}
	if v := s.Save(outside.URL, revisionOf("external"), "x"); v.Code != "readonly" {
		t.Fatalf("readonly %+v", v)
	}
	s.Close(r.URL)
	if v := s.Save(r.URL, r.Revision, "x"); v.Code != "expired" {
		t.Fatalf("closed %+v", v)
	}
}
func TestPreviewSaveRejectsReplacementSymlinkAndBinary(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "doc.md")
	_ = os.WriteFile(path, []byte("old"), 0600)
	s := New()
	r := s.Open(root, path, "/nonexistent-home", false)
	other := filepath.Join(t.TempDir(), "other.md")
	_ = os.WriteFile(other, []byte("old"), 0600)
	_ = os.Remove(path)
	if err := os.Symlink(other, path); err != nil {
		t.Skip(err)
	}
	if v := s.Save(r.URL, r.Revision, "bad"); v.Code != "denied" {
		t.Fatalf("symlink %+v", v)
	}
	for _, text := range []string{"bad\x00", strings.Repeat("x", textLimit+1)} {
		if v := s.Save(r.URL, r.Revision, text); v.Code != "invalid" {
			t.Fatalf("invalid %+v", v)
		}
	}
	_ = os.Remove(path)
	_ = os.WriteFile(path, []byte(strings.Repeat("x", textLimit+1)), 0600)
	large := s.Open(root, path, "/nonexistent-home", false)
	if large.Editable {
		t.Fatal("truncated preview writable")
	}
}
func TestConcurrentPreviewSavesOnlyOneExpectedRevisionWins(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "doc.md")
	_ = os.WriteFile(path, []byte("old"), 0600)
	s := New()
	r := s.Open(root, path, "/nonexistent-home", false)
	var wg sync.WaitGroup
	results := make(chan SaveResult, 2)
	for _, text := range []string{"a", "b"} {
		wg.Add(1)
		go func(text string) { defer wg.Done(); results <- s.Save(r.URL, r.Revision, text) }(text)
	}
	wg.Wait()
	close(results)
	wins := 0
	for res := range results {
		if res.OK {
			wins++
		} else if res.Code != "conflict" {
			t.Fatalf("save %+v", res)
		}
	}
	if wins != 1 {
		t.Fatalf("wins %d", wins)
	}
}

func TestPreviewReadOnlyFileIsNotEditable(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "readonly.md")
	_ = os.WriteFile(path, []byte("readonly"), 0400)
	s := New()
	r := s.Open(root, path, "/nonexistent-home", false)
	if r.Editable {
		t.Fatal("read-only file marked editable")
	}
	if saved := s.Save(r.URL, revisionOf("readonly"), "changed"); saved.Code != "readonly" {
		t.Fatalf("read-only %+v", saved)
	}
}

// #562：文件名末尾带空格时，预览和保存必须指向用户选中的那个文件（不能 TrimSpace 指到同名无空格文件）。
func TestPreviewTrailingSpaceFilenameResolvesExactFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows trims trailing spaces/dots in file names")
	}
	root := t.TempDir()
	plain := filepath.Join(root, "report.txt")
	spaced := filepath.Join(root, "report.txt ")
	if err := os.WriteFile(plain, []byte("plain\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spaced, []byte("spaced\n"), 0644); err != nil {
		t.Fatal(err)
	}
	wantSpaced := spaced
	if real, err := filepath.EvalSymlinks(spaced); err == nil {
		wantSpaced = real
	}
	wantPlain := plain
	if real, err := filepath.EvalSymlinks(plain); err == nil {
		wantPlain = real
	}
	s := New()

	// 相对路径也要精确保留末尾空格
	opened := s.Open(root, "report.txt ", "/nonexistent-home", false)
	if !opened.OK || opened.Path != wantSpaced || opened.Content != "spaced\n" {
		t.Fatalf("open trailing-space file: %+v", opened)
	}
	if !opened.Editable {
		t.Fatalf("trailing-space file should be editable: %+v", opened)
	}
	saved := s.Save(opened.URL, opened.Revision, "spaced edited\n")
	if !saved.OK {
		t.Fatalf("save trailing-space file: %+v", saved)
	}
	spacedBytes, _ := os.ReadFile(spaced)
	plainBytes, _ := os.ReadFile(plain)
	if string(spacedBytes) != "spaced edited\n" {
		t.Fatalf("spaced file not saved: %q", spacedBytes)
	}
	if string(plainBytes) != "plain\n" {
		t.Fatalf("plain file was overwritten: %q", plainBytes)
	}

	// 只选择不带空格的文件时，仍打开无空格的那个
	openedPlain := s.Open(root, "report.txt", "/nonexistent-home", false)
	if !openedPlain.OK || openedPlain.Path != wantPlain || openedPlain.Content != "plain\n" {
		t.Fatalf("open plain file: %+v", openedPlain)
	}

	// 不存在的带空格文件名不能回落到无空格的文件（那样会指向另一个文件）
	s2 := New()
	stray := filepath.Join(t.TempDir(), "report.txt ")
	if err := os.WriteFile(stray, []byte("stray\n"), 0644); err != nil {
		t.Fatal(err)
	}
	missingRoot := filepath.Dir(stray)
	onlyPlain := filepath.Join(missingRoot, "report.txt")
	if err := os.WriteFile(onlyPlain, []byte("only\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// 删掉带空格文件后，请求带空格路径必须失败而不是打开无空格的同名文件
	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	if r := s2.Open(missingRoot, "report.txt ", "/nonexistent-home", false); r.OK || r.Code != "missing" {
		t.Fatalf("expected missing for absent trailing-space path, got %+v", r)
	}
}
