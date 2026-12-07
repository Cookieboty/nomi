package claudert

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

// A fabricated worker/driver pair is enough: Steer only reads routing state.
func idleRuntime(t *testing.T) (*Runtime, *worker, cr.AttemptToken) {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake")
	if err := os.WriteFile(exe, []byte("not executed"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := &Runtime{config: Config{Executable: exe, Cwd: dir, ConfigDir: filepath.Join(dir, "config")}}
	token := cr.AttemptToken{ConversationID: "c", AttemptID: "a1", Generation: 1}
	w := &worker{closed: make(chan struct{})}
	r.worker = w
	r.token = token
	return r, w, token
}

func TestCapabilitiesAdvertiseSteer(t *testing.T) {
	r, _, _ := idleRuntime(t)
	if !r.Capabilities().Steer {
		t.Fatal("Claude profile must advertise steer (WriteUser inner queue)")
	}
	var _ cr.SteerableRuntime = r
}

func TestSteerWithoutOwnedTurnIsRejected(t *testing.T) {
	r, _, token := idleRuntime(t)
	other := cr.AttemptToken{ConversationID: "c", AttemptID: "a2", Generation: 2}
	for _, tk := range []cr.AttemptToken{other, token} {
		ok, err := r.Steer(context.Background(), tk, "补充")
		if ok || err != nil {
			t.Fatalf("steer without a live turn: ok=%v err=%v", ok, err)
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if ok, _ := r.Steer(canceled, token, "补充"); ok {
		t.Fatal("canceled context delivered a steer")
	}
	if ok, _ := r.Steer(context.Background(), token, "   "); ok {
		t.Fatal("blank text delivered a steer")
	}
}
