package codexrt

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

func idleRuntime(t *testing.T) (*Runtime, cr.AttemptToken) {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake")
	if err := os.WriteFile(exe, []byte("not executed"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := &Runtime{config: Config{Executable: exe, Cwd: dir, ConfigDir: filepath.Join(dir, "config")}}
	token := cr.AttemptToken{ConversationID: "c", AttemptID: "a1", Generation: 1}
	r.worker = &worker{closed: make(chan struct{})}
	r.token = token
	return r, token
}

func TestCapabilitiesAdvertiseSteer(t *testing.T) {
	r, _ := idleRuntime(t)
	if !r.Capabilities().Steer {
		t.Fatal("Codex app-server must advertise steer (turn/steer)")
	}
	var _ cr.SteerableRuntime = r
}

func TestSteerWithoutOwnedTurnIsRejected(t *testing.T) {
	r, token := idleRuntime(t)
	other := cr.AttemptToken{ConversationID: "c", AttemptID: "a2", Generation: 2}
	for _, tk := range []cr.AttemptToken{other, token} {
		ok, err := r.Steer(context.Background(), tk, "补充")
		if ok || err != nil {
			t.Fatalf("steer without a live turn: ok=%v err=%v", ok, err)
		}
	}
	if ok, _ := r.Steer(nil, token, "补充"); ok {
		t.Fatal("nil context delivered a steer")
	}
}
