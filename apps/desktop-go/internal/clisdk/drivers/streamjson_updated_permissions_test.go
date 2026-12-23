package drivers

import (
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
)

func TestStreamJsonRespondPermissionWritesUpdatedPermissions(t *testing.T) {
	child := newFakeChild()
	d := NewStreamJsonDriver(StreamJsonDriverOptions{
		Child:     child,
		ParseLine: func(string) []clisdk.Ev { return nil },
	})
	d.mu.Lock()
	d.asks["r1"] = true
	d.mu.Unlock()
	ok := d.RespondPermission("r1", O(
		"decision", "allow",
		"updatedInput", O("command", "ls"),
		"updatedPermissions", []any{O("type", "addRules")},
	))
	if !ok {
		t.Fatal("RespondPermission returned false")
	}
	written := strings.Join(child.snapshotWritten(), "")
	if !strings.Contains(written, `"updatedPermissions":[{"type":"addRules"}]`) ||
		!strings.Contains(written, `"updatedInput":{"command":"ls"}`) {
		t.Fatalf("missing updatedPermissions/updatedInput in %s", written)
	}
}
