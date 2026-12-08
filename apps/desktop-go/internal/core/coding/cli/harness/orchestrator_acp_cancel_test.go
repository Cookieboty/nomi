package harness

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestCancelAcpTurnTearsDownOnGraceTimeout(t *testing.T) {
	o, _ := grokAcpTestOrch(t)
	graceMs := 40.0
	o.d.ClaudeInterruptGraceMs = &graceMs

	var cleared atomic.Int32
	o.OnQuestionsCleared = func(string) { cleared.Add(1) }

	var permCancelled atomic.Int32
	live := &acpLiveSession{
		backend: "grok",
		turn:    &acpTurn{},
		perms: map[string]func(*bool, string){
			"perm_1": func(allow *bool, _ string) {
				if allow == nil {
					permCancelled.Add(1)
				}
			},
		},
		permOrder: []string{"perm_1"},
	}
	o.live.setAcp("tab_acp_hang", live)

	o.cancelAcpTurn(live)

	if cleared.Load() != 1 {
		t.Fatalf("OnQuestionsCleared calls = %d, want 1", cleared.Load())
	}
	if permCancelled.Load() != 1 {
		t.Fatalf("permCancelled calls = %d, want 1", permCancelled.Load())
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		stillLive := o.live.acp["tab_acp_hang"] != nil
		o.mu.Unlock()
		if !stillLive {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("cancelAcpTurn did not tear down unresponsive ACP live session after grace period")
}
