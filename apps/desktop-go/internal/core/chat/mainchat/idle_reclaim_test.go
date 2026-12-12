package mainchat

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

func TestReclaimIdleSkipsBusyAndReleasesIdleActors(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	s := convstore.New(t.TempDir())
	for _, id := range []string{"c-idle", "c-busy"} {
		if _, err := s.Put(json.RawMessage(`{"id":"`+id+`","backend":"nomi","name":"Chat"}`), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(1_700_000_000, 0)
	r := New(s, nil)
	r.nowFn = func() time.Time { return now }
	t.Cleanup(r.Close)

	var released []string
	r.RegisterOwned("claude", func(string) (cr.Target, error) {
		return cr.Target{
			Runtime:  hangRuntime{},
			Identity: cr.NativeIdentity{DriverID: "claude", Transport: "fake", DriverVersion: "1", ResumeProtocol: "none", Executable: "claude", Source: "local", ConfigDir: "/tmp/cfg", Cwd: "/tmp/ws", ConfigGen: 1},
			Env:      cr.CompatibilityKey{PermissionMode: "ask"},
		}, nil
	}, func(id string) { released = append(released, id) })

	if err := r.Adopt("c-idle", "claude", true); err != nil {
		t.Fatal(err)
	}
	if err := r.Adopt("c-busy", "claude", true); err != nil {
		t.Fatal(err)
	}
	st, err := r.State("c-busy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Send(context.Background(), "c-busy", cr.Request{MessageID: "m1", TurnID: "t1", Text: "run"}, st.Generation); err != nil {
		t.Fatal(err)
	}

	// Not idle long enough yet
	now = now.Add(30 * time.Second)
	if got := r.ReclaimIdle(2 * time.Minute); len(got) != 0 {
		t.Fatalf("too early reclaim: %v", got)
	}

	// After maxIdle: idle actor is released, busy actor is preserved
	now = now.Add(5 * time.Minute)
	got := r.ReclaimIdle(2 * time.Minute)
	if len(got) != 1 || got[0] != "c-idle" {
		t.Fatalf("ReclaimIdle = %v, want [c-idle]", got)
	}
	if len(released) != 1 || released[0] != "c-idle" {
		t.Fatalf("release hook = %v, want [c-idle]", released)
	}
	r.mu.Lock()
	_, idleStillLoaded := r.actors["c-idle"]
	_, busyStillLoaded := r.actors["c-busy"]
	r.mu.Unlock()
	if idleStillLoaded {
		t.Fatal("c-idle actor should be evicted")
	}
	if !busyStillLoaded {
		t.Fatal("c-busy actor must remain loaded")
	}
}
