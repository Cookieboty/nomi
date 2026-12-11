package mainchat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

func TestCloseReturnsBeforeBlockedHookTimeoutAndReleasesInParallel(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	prevTimeout := closeWaitTimeout
	closeWaitTimeout = 80 * time.Millisecond
	defer func() { closeWaitTimeout = prevTimeout }()

	s := convstore.New(t.TempDir())
	for _, id := range []string{"c1", "c2"} {
		if _, err := s.Put(json.RawMessage(`{"id":"`+id+`","backend":"nomi"}`), nil, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AdoptManaged(id); err != nil {
			t.Fatal(err)
		}
	}
	r := New(s, nil)
	for _, id := range []string{"c1", "c2"} {
		if _, err := r.get(id); err != nil {
			t.Fatal(err)
		}
	}

	blockCh := make(chan struct{})
	defer close(blockCh)
	var fastCalls atomic.Int32
	r.RegisterOwned("fast", func(string) (cr.Target, error) { return cr.Target{}, nil }, func(string) {
		fastCalls.Add(1)
	})
	r.RegisterOwned("blocked", func(string) (cr.Target, error) { return cr.Target{}, nil }, func(id string) {
		if id == "c1" {
			<-blockCh
		}
	})

	start := time.Now()
	r.Close()
	elapsed := time.Since(start)
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("Registry.Close took %v, want < 500ms", elapsed)
	}
	// c2 未阻塞应快速释放
	deadline := time.Now().Add(300 * time.Millisecond)
	for fastCalls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := fastCalls.Load(); got != 2 {
		t.Fatalf("fastCalls = %d, want 2", got)
	}
}

func TestRegistryDeleteAllowsCorruptManagedConversation(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	dir := t.TempDir()
	s := convstore.New(dir)
	if _, err := s.Put(json.RawMessage(`{"id":"bad","backend":"nomi"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdoptManaged("bad"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, convstore.Dir, "managed-v2", "bad.json"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := New(s, nil)
	if err := s.BeginDelete("bad"); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete("bad"); err != nil {
		t.Fatalf("Registry.Delete(corrupt) failed: %v", err)
	}
	if err := s.PurgeDeleted("bad"); err != nil {
		t.Fatalf("PurgeDeleted(corrupt) failed: %v", err)
	}
}

func TestCloseBoundsStuckLoadingActor(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	prevTimeout := closeWaitTimeout
	closeWaitTimeout = 80 * time.Millisecond
	defer func() { closeWaitTimeout = prevTimeout }()

	s := convstore.New(t.TempDir())
	r := New(s, nil)
	stuckWait := make(chan struct{})
	defer close(stuckWait)
	r.mu.Lock()
	r.loading["stuck-conv"] = stuckWait
	r.mu.Unlock()

	start := time.Now()
	r.Close()
	if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
		t.Fatalf("Registry.Close blocked on loading channel for %v, want < 500ms", elapsed)
	}
}

func TestCloseReleasesLoadedActorsEvenWhenAnotherActorLoadingStucks(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	prevTimeout := closeWaitTimeout
	closeWaitTimeout = 80 * time.Millisecond
	defer func() { closeWaitTimeout = prevTimeout }()

	s := convstore.New(t.TempDir())
	if _, err := s.Put(json.RawMessage(`{"id":"loaded-conv","backend":"nomi"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdoptManaged("loaded-conv"); err != nil {
		t.Fatal(err)
	}
	r := New(s, nil)
	if _, err := r.get("loaded-conv"); err != nil {
		t.Fatal(err)
	}

	var released atomic.Int32
	r.RegisterOwned("owned", func(string) (cr.Target, error) { return cr.Target{}, nil }, func(id string) {
		if id == "loaded-conv" {
			released.Add(1)
		}
	})

	stuckWait := make(chan struct{})
	r.mu.Lock()
	r.loading["stuck-conv"] = stuckWait
	r.mu.Unlock()

	start := time.Now()
	r.Close()
	if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
		t.Fatalf("Registry.Close took %v, want < 500ms", elapsed)
	}
	close(stuckWait)

	r.mu.Lock()
	remaining := len(r.actors)
	r.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("remaining actors = %d, want 0", remaining)
	}
	if got := released.Load(); got != 1 {
		t.Fatalf("release hook calls = %d, want 1", got)
	}
}
