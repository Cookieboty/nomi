package filewatch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatcherZeroPollingWhenNoDemandThenBatchesPaths(t *testing.T) {
	root := t.TempDir()
	var demanded atomic.Bool
	demanded.Store(false)

	var mu sync.Mutex
	var events []map[string]string

	w := New(func() []string { return []string{root} }, func(_ context.Context, event string, payload map[string]string) {
		if event != "file:changed" {
			return
		}
		mu.Lock()
		events = append(events, payload)
		mu.Unlock()
	})
	w.SetDemand(func() bool { return demanded.Load() })
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()

	// Write a file while demand is false; Wait > 1s and assert ScanCount() remains 0
	if err := os.WriteFile(filepath.Join(root, "ignored.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(350 * time.Millisecond)
	if scans := w.ScanCount(); scans != 0 {
		t.Fatalf("expected 0 directory scans while demand is false, got %d", scans)
	}

	// Activate demand and wake watcher asynchronously
	demanded.Store(true)
	w.NotifyDemandChanged()
	deadline := time.Now().Add(2 * time.Second)
	for w.ScanCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if w.ScanCount() == 0 {
		t.Fatalf("expected baseline scan after demand switched to true")
	}

	// Modify 3 distinct files within one poll/debounce window -> coalesced into 1 batch event
	for i := 1; i <= 3; i++ {
		p := filepath.Join(root, fmt.Sprintf("f%d.txt", i))
		if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	time.Sleep(350 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 {
		t.Fatalf("expected 1 coalesced file:changed event, got %d (%+v)", len(events), events)
	}
	var gotPaths []string
	if err := json.Unmarshal([]byte(events[0]["paths"]), &gotPaths); err != nil {
		t.Fatalf("expected valid JSON paths array, got %q err=%v", events[0]["paths"], err)
	}
	if len(gotPaths) != 3 || events[0]["count"] != "3" {
		t.Fatalf("expected 3 coalesced paths, got %+v count=%q", gotPaths, events[0]["count"])
	}
}

func TestWatcherDebounceCapsBatchAt200(t *testing.T) {
	var mu sync.Mutex
	var events []map[string]string
	deb := newDebounce(func(_ context.Context, _ string, payload map[string]string) {
		mu.Lock()
		events = append(events, payload)
		mu.Unlock()
	})
	for i := 0; i < 250; i++ {
		deb.schedule(fmt.Sprintf("/tmp/root/file-%03d.txt", i))
	}
	time.Sleep(400 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 {
		t.Fatalf("expected 1 capped batch event, got %d", len(events))
	}
	var gotPaths []string
	if err := json.Unmarshal([]byte(events[0]["paths"]), &gotPaths); err != nil {
		t.Fatal(err)
	}
	if len(gotPaths) != maxBatchPaths {
		t.Fatalf("expected paths capped at %d, got %d", maxBatchPaths, len(gotPaths))
	}
}
