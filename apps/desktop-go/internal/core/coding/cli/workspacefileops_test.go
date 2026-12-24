package cli

// workspacefileops_test.go：右键菜单三项文件操作的内核侧。
// 重点守两条：路径必须在工作区内（与读写共用同一套守卫）、平台不支持要如实报 supported=false。

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func withTempWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "a.ts"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRevealWorkspacePath(t *testing.T) {
	root := withTempWorkspace(t)
	var revealed []string
	oldShow := ShowItemInFolder
	t.Cleanup(func() { ShowItemInFolder = oldShow })
	ShowItemInFolder = func(p string) bool {
		revealed = append(revealed, p)
		return true
	}

	// 文件
	got := RevealWorkspacePath(root, "src/a.ts")
	if got.Get("ok") != true {
		t.Fatalf("file: %v", got)
	}
	if len(revealed) != 1 || filepath.Base(revealed[0]) != "a.ts" {
		t.Fatalf("revealed=%v", revealed)
	}

	// 空路径 = 工作区目录自己
	revealed = nil
	got = RevealWorkspacePath(root, "")
	if got.Get("ok") != true || len(revealed) != 1 {
		t.Fatalf("dir: %v %v", got, revealed)
	}

	// 跑出工作区：拒绝，不调宿主
	revealed = nil
	got = RevealWorkspacePath(root, "../outside.txt")
	if got.Get("ok") != false || got.Get("code") != "outside" {
		t.Fatalf("outside: %v", got)
	}
	if len(revealed) != 0 {
		t.Fatalf("should not reveal outside: %v", revealed)
	}

	// 不存在
	got = RevealWorkspacePath(root, "src/nope.ts")
	if got.Get("ok") != false || got.Get("code") != "missing" {
		t.Fatalf("missing: %v", got)
	}

	// 宿主没有这个能力
	ShowItemInFolder = nil
	got = RevealWorkspacePath(root, "src/a.ts")
	if got.Get("ok") != false || got.Get("code") != "unsupported" {
		t.Fatalf("unsupported: %v", got)
	}
}

func TestClipboardWorkspaceFiles(t *testing.T) {
	root := withTempWorkspace(t)
	var put []string
	var cutFlag bool
	oldSet := SetClipboardFiles
	oldSupport := ClipboardFilesSupported
	t.Cleanup(func() {
		SetClipboardFiles = oldSet
		ClipboardFilesSupported = oldSupport
	})
	SetClipboardFiles = func(paths []string, cut bool) error {
		put = paths
		cutFlag = cut
		return nil
	}
	ClipboardFilesSupported = func() bool { return true }

	got := ClipboardWorkspaceFiles(root, []string{"src/a.ts"}, false)
	if got.Get("ok") != true || got.Get("supported") != true {
		t.Fatalf("copy: %v", got)
	}
	if len(put) != 1 || filepath.Base(put[0]) != "a.ts" || cutFlag {
		t.Fatalf("put=%v cut=%v", put, cutFlag)
	}

	put = nil
	got = ClipboardWorkspaceFiles(root, []string{"src/a.ts"}, true)
	if got.Get("ok") != true || got.Get("cut") != true || !cutFlag {
		t.Fatalf("cut: %v cutFlag=%v", got, cutFlag)
	}

	// 越界 + 不存在的被丢掉；一个都不剩 → invalid
	put = nil
	got = ClipboardWorkspaceFiles(root, []string{"../x", "src/nope.ts"}, false)
	if got.Get("ok") != false || got.Get("code") != "invalid" {
		t.Fatalf("invalid: %v", got)
	}
	if len(put) != 0 {
		t.Fatalf("should not put anything: %v", put)
	}

	// 平台不支持：supported=false 让界面置灰
	ClipboardFilesSupported = func() bool { return false }
	got = ClipboardWorkspaceFiles(root, []string{"src/a.ts"}, false)
	if got.Get("supported") != false || got.Get("ok") != false {
		t.Fatalf("unsupported: %v", got)
	}

	// 空路径 = 工作区目录本身（顶栏会话胶囊右键拷贝）
	ClipboardFilesSupported = func() bool { return true }
	put = nil
	got = ClipboardWorkspaceFiles(root, []string{""}, false)
	if got.Get("ok") != true || len(put) != 1 || put[0] != root {
		t.Fatalf("empty path (workspace root): got=%v put=%v", got, put)
	}

	// 宿主调用返回 ErrUnsupported：如实报 supported=false
	SetClipboardFiles = func([]string, bool) error { return errors.ErrUnsupported }
	got = ClipboardWorkspaceFiles(root, []string{"src/a.ts"}, false)
	if got.Get("supported") != false || got.Get("code") != "unsupported" {
		t.Fatalf("runtime unsupported: %v", got)
	}
}

// #563：覆盖已有文件时保留原有权限位（撤销局部改动后的脚本仍可执行），新文件照旧按 umask。
func TestWriteWorkspaceFilePreservesExistingMode(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "run.sh")
	if err := os.WriteFile(script, []byte("echo original\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	// 普通内容替换（undoTurnChanges 走的就是 WriteWorkspaceFile）
	r := WriteWorkspaceFile(root, "run.sh", "echo edited\n")
	if r.Get("ok") != true {
		t.Fatalf("write: %v", r)
	}
	st, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
		t.Fatalf("mode lost: %v", st.Mode().Perm())
	}
	b, _ := os.ReadFile(script)
	if string(b) != "echo edited\n" {
		t.Fatalf("content: %q", b)
	}
	// 新建文件不意外带上可执行位（0666 & umask）
	created := WriteWorkspaceFile(root, "fresh.txt", "new\n")
	if created.Get("ok") != true {
		t.Fatalf("write fresh: %v", created)
	}
	fst, err := os.Stat(filepath.Join(root, "fresh.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if fst.Mode().Perm()&0o111 != 0 {
		t.Fatalf("fresh file should not be executable: %v", fst.Mode().Perm())
	}
}
