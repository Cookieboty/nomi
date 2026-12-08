package cli

// workspacefileops_trash_test.go：文件列表右键菜单的「删除文件」。
// 守两条：只删工作区内的普通文件（目录 / 越界一律拒绝），且走废纸篓而不是 os.Remove。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrashWorkspacePath(t *testing.T) {
	root := withTempWorkspace(t)
	var trashed []string
	old := TrashItem
	t.Cleanup(func() { TrashItem = old })
	TrashItem = func(p string) error {
		trashed = append(trashed, p)
		return nil
	}

	// 普通文件：接受
	got := TrashWorkspacePath(root, "src/a.ts")
	if got.Get("ok") != true {
		t.Fatalf("file: %v", got)
	}
	if len(trashed) != 1 || filepath.Base(trashed[0]) != "a.ts" {
		t.Fatalf("trashed=%v", trashed)
	}
	// 真的走废纸篓（不动文件本身）：文件还在
	if _, err := os.Stat(filepath.Join(root, "src", "a.ts")); err != nil {
		t.Fatalf("file should still exist (trash, not unlink): %v", err)
	}

	// 目录：拒绝（一次右键带走整棵子树风险太高）
	trashed = nil
	got = TrashWorkspacePath(root, "src")
	if got.Get("ok") != false || got.Get("code") != "is-dir" {
		t.Fatalf("dir: %v", got)
	}
	if len(trashed) != 0 {
		t.Fatalf("should not trash a dir: %v", trashed)
	}

	// 越界：拒绝且不调宿主
	got = TrashWorkspacePath(root, "../outside.txt")
	if got.Get("ok") != false || got.Get("code") != "outside" {
		t.Fatalf("outside: %v", got)
	}
	if len(trashed) != 0 {
		t.Fatalf("should not trash outside: %v", trashed)
	}

	// 不存在
	got = TrashWorkspacePath(root, "src/nope.ts")
	if got.Get("ok") != false || got.Get("code") != "missing" {
		t.Fatalf("missing: %v", got)
	}

	// 宿主没有废纸篓能力
	TrashItem = nil
	got = TrashWorkspacePath(root, "src/a.ts")
	if got.Get("ok") != false || got.Get("code") != "unsupported" {
		t.Fatalf("unsupported: %v", got)
	}
}
