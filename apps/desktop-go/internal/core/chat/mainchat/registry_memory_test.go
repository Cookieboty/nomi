//go:build !windows

package mainchat

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

func TestForceAbortForMemoryKillsProcessAndReleasesHooks(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	s := convstore.New(t.TempDir())
	if _, err := s.Put(json.RawMessage(`{"id":"mem-conv","backend":"nomi"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdoptManaged("mem-conv"); err != nil {
		t.Fatal(err)
	}
	var notified atomic.Int32
	r := New(s, func(id string) {
		if id == "mem-conv" {
			notified.Add(1)
		}
	})
	defer r.Close()
	a, err := r.get("mem-conv")
	if err != nil {
		t.Fatal(err)
	}
	var released atomic.Int32
	r.RegisterOwned("codex", func(string) (cr.Target, error) { return cr.Target{}, nil }, func(id string) {
		if id == "mem-conv" {
			released.Add(1)
		}
	})

	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	const reason = "memory limit exceeded: test"
	if !r.ForceAbortForMemory("mem-conv", []int{cmd.Process.Pid}, reason) {
		t.Fatal("ForceAbortForMemory returned false")
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("process was not killed by ForceAbortForMemory")
	}
	if a.ctx.Err() == nil {
		t.Fatal("actor context should be canceled")
	}
	if got := released.Load(); got != 1 {
		t.Fatalf("released = %d, want 1", got)
	}
	if got := notified.Load(); got == 0 {
		t.Fatal("expected notify callback to run")
	}
	if st := a.session.State(); strings.Contains(strings.ToLower(string(st.Phase)), "running") {
		t.Fatalf("session must not remain running after ForceAbortForMemory: %+v", st)
	}
}

func TestMemoryAbortAllowsSubsequentTurn(t *testing.T) {
	const id = "conv-review"
	r, _ := newHandoffRegistry(t, id)
	send := func(msg string) error {
		st, e := r.State(id)
		if e != nil {
			return e
		}
		_, e = r.Send(context.Background(), id, cr.Request{MessageID: msg, TurnID: "t" + msg, Text: msg}, st.Generation)
		return e
	}
	if err := send("first"); err != nil {
		t.Fatal(err)
	}
	if !r.ForceAbortForMemory(id, nil, "test limit") {
		t.Fatal("abort failed")
	}
	if err := r.Resolve(id, "abandon", true, nil); err != nil {
		t.Fatal("resolve", err)
	}
	if err := send("second"); err != nil {
		t.Error("new turn after user recovery", err)
	}
}
