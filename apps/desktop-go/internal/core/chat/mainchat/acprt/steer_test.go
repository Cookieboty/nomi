package acprt

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

// facetories runs fn for every builtin ACP backend with a metadata-only config
// (an executable file that is never started).
func facetories(t *testing.T, fn func(t *testing.T, id string, r *Runtime)) {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake")
	if err := os.WriteFile(exe, []byte("not executed"), 0o700); err != nil {
		t.Fatal(err)
	}
	ids := builtin.Where(builtin.UsesAcp)
	if len(ids) == 0 {
		t.Fatal("expected builtin ACP backends")
	}
	for _, id := range ids {
		id := id
		t.Run(id, func(t *testing.T) {
			f := New(id, func(string) (Config, error) {
				return Config{BackendID: id, Executable: exe, Cwd: dir, ConfigDir: filepath.Join(dir, "config")}, nil
			})
			defer f.Release("c")
			target, err := f.Target("c")
			if err != nil {
				t.Fatal(err)
			}
			fn(t, id, target.Runtime.(*Runtime))
		})
	}
}

// Only a plugin that declares an interject extension method (SteerMethod) may
// advertise steer; standard ACP must stay honest (Steer=false).
func TestCapabilitiesSteerHonestPerPlugin(t *testing.T) {
	facetories(t, func(t *testing.T, id string, r *Runtime) {
		want := acpSteerMethod(id) != ""
		if r.Capabilities().Steer != want {
			t.Fatalf("%s: Capabilities.Steer=%v, plugin declares steer=%v", id, r.Capabilities().Steer, want)
		}
		if !want {
			ok, err := r.Steer(context.Background(), cr.AttemptToken{ConversationID: "c"}, "补充")
			if ok || err != nil {
				t.Fatalf("%s: standard ACP accepted a steer: ok=%v err=%v", id, ok, err)
			}
		}
	})
}
