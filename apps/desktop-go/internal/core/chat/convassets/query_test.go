package convassets

import (
	"encoding/json"
	"fmt"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"testing"
)

func TestQueryIsScopedBoundedAndSnapshotBound(t *testing.T) {
	s := New(t.TempDir())
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		if _, err := s.Import("c", "m", n, "upload", []byte(n)); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.Query("c", u.NewObj("limit", float64(2)))
	if err != nil {
		t.Fatal(err)
	}
	m := first.(map[string]any)
	if len(m["attachments"].([]Attachment)) != 2 {
		t.Fatal(m)
	}
	next := m["nextCursor"].(string)
	second, err := s.Query("c", u.NewObj("limit", float64(2), "cursor", next))
	if err != nil || len(second.(map[string]any)["attachments"].([]Attachment)) != 1 {
		t.Fatal(second, err)
	}
	if _, err = s.Query("other", u.NewObj("cursor", next)); err == nil {
		t.Fatal("cross scope cursor accepted")
	}
	if _, err = s.Import("c", "m", "d.txt", "upload", []byte("d")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Query("c", u.NewObj("cursor", next)); err == nil {
		t.Fatal("changed snapshot accepted")
	}
}

func TestAssociationPreservesImmutableRetryIdentity(t *testing.T) {
	s := New(t.TempDir())
	a, err := s.Import("c", "", "a.txt", "upload", []byte("text"))
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(fmt.Sprintf(`{"id":"u1","content":"attachment:%s"}`, a.ID))
	if err = s.AssociateMessages("c", []json.RawMessage{raw}); err != nil {
		t.Fatal(err)
	}
	retry, err := s.Import("c", "", "a.txt", "upload", []byte("text"))
	if err != nil || retry.ID != a.ID || retry.MessageID != "u1" {
		t.Fatal(retry, err)
	}
	r, err := s.Query("c", u.NewObj("message_id", "u1"))
	if err != nil || r.(map[string]any)["total"] != 1 {
		t.Fatal(r, err)
	}
}
