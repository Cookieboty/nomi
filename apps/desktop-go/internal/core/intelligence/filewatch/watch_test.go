package filewatch

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestWatcherFiresOnceOnChangeAndNotWhenIdle(t *testing.T) {
	root := t.TempDir()
	var mu sync.Mutex
	var paths []string
	w := New(func() []string { return []string{root} }, func(_ context.Context, event string, payload map[string]string) {
		if event != "file:changed" {
			t.Errorf("event = %q", event)
		}
		mu.Lock()
		paths = append(paths, payload["path"])
		mu.Unlock()
	})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	<-w.baselineCh
	time.Sleep(400 * time.Millisecond)
	mu.Lock()
	if len(paths) != 0 {
		t.Fatalf("idle fired: %v", paths)
	}
	mu.Unlock()

	target := filepath.Join(root, "note.txt")
	if err := os.WriteFile(target, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Burst of writes should debounce to one dispatch.
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(target, []byte{byte('b' + i)}, 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(paths)
		mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for file:changed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 1 {
		t.Fatalf("expected 1 debounced dispatch, got %d (%v)", len(paths), paths)
	}
	if paths[0] != target {
		t.Fatalf("path = %q, want %q", paths[0], target)
	}
}

func TestWatcherDoesNotWatchWithoutRoots(t *testing.T) {
	home := t.TempDir()
	var fired int
	w := New(func() []string { return nil }, func(context.Context, string, map[string]string) {
		fired++
	})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	if err := os.WriteFile(filepath.Join(home, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if fired != 0 {
		t.Fatalf("fired=%d without roots", fired)
	}
}

func TestWatcherSeesDeepNestedChange(t *testing.T) {
	root := t.TempDir()
	deep := root
	for i := 0; i < 8; i++ {
		deep = filepath.Join(deep, "d"+string(rune('a'+i)))
		if err := os.Mkdir(deep, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var paths []string
	w := New(func() []string { return []string{root} }, func(_ context.Context, event string, payload map[string]string) {
		if event != "file:changed" {
			t.Errorf("event = %q", event)
		}
		mu.Lock()
		paths = append(paths, payload["path"])
		mu.Unlock()
	})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	<-w.baselineCh

	target := filepath.Join(deep, "note.txt")
	if err := os.WriteFile(target, []byte("deep"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		n := len(paths)
		mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for deep file:changed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, p := range paths {
		if p == target {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("deep path not reported: %v", paths)
	}
}
