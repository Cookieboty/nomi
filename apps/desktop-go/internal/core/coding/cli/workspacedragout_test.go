package cli

// workspacedragout_test.go：原生文件拖出。
// 守两条：只把工作区内的**普通文件**交出去（目录 / 越界 / 不存在都跳过）；
// 平台不支持时如实报 supported=false，让前端退回网页拖拽。

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBeginWorkspaceFileDrag(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "a.ts"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	var dragged []string
	oldBegin := BeginNativeFileDrag
	oldSupported := NativeFileDragSupported
	t.Cleanup(func() {
		BeginNativeFileDrag = oldBegin
		NativeFileDragSupported = oldSupported
	})
	BeginNativeFileDrag = func(paths []string) error {
		dragged = paths
		return nil
	}
	NativeFileDragSupported = func() bool { return true }

	got := BeginWorkspaceFileDrag(root, []string{"src/a.ts"})
	if got.Get("ok") != true || got.Get("supported") != true {
		t.Fatalf("ok: %v", got)
	}
	if len(dragged) != 1 || filepath.Base(dragged[0]) != "a.ts" {
		t.Fatalf("dragged=%v", dragged)
	}
	// 交出去的必须是绝对路径：原生拖拽拿它建 file URL
	if !filepath.IsAbs(dragged[0]) {
		t.Fatalf("not absolute: %v", dragged[0])
	}

	// 目录不当文件拖出去
	dragged = nil
	got = BeginWorkspaceFileDrag(root, []string{"src"})
	if got.Get("ok") != false || got.Get("code") != "invalid" {
		t.Fatalf("dir: %v", got)
	}
	if len(dragged) != 0 {
		t.Fatalf("should not drag a directory: %v", dragged)
	}

	// 越界 + 不存在的都跳过；一个不剩 → invalid
	dragged = nil
	got = BeginWorkspaceFileDrag(root, []string{"../escape.ts", "src/nope.ts"})
	if got.Get("ok") != false || got.Get("code") != "invalid" {
		t.Fatalf("invalid: %v", got)
	}
	if len(dragged) != 0 {
		t.Fatalf("should not drag anything: %v", dragged)
	}

	// 平台不支持：supported=false（前端据此退回网页拖拽）
	NativeFileDragSupported = func() bool { return false }
	got = BeginWorkspaceFileDrag(root, []string{"src/a.ts"})
	if got.Get("supported") != false || got.Get("ok") != false {
		t.Fatalf("unsupported: %v", got)
	}

	// 原生起拖失败：报 failed
	NativeFileDragSupported = func() bool { return true }
	BeginNativeFileDrag = func([]string) error { return os.ErrPermission }
	got = BeginWorkspaceFileDrag(root, []string{"src/a.ts"})
	if got.Get("ok") != false || got.Get("code") != "failed" {
		t.Fatalf("failed: %v", got)
	}

	// 宿主运行时返回 ErrUnsupported：如实报 supported=false
	BeginNativeFileDrag = func([]string) error { return errors.ErrUnsupported }
	got = BeginWorkspaceFileDrag(root, []string{"src/a.ts"})
	if got.Get("supported") != false || got.Get("code") != "unsupported" {
		t.Fatalf("runtime unsupported: %v", got)
	}
}
