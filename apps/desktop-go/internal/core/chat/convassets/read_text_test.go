package convassets

import (
	"context"
	"strings"
	"testing"
)

func TestTextSnapshotUTF16RangeAndLargeLimits(t *testing.T) {
	s := New(t.TempDir())
	a, err := s.Import("c", "m", "data.csv", "upload", []byte("a😀,b\r\n"+strings.Repeat("x", 70000)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.ReadText(context.Background(), "c", a.ID, 1, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	m := r.(map[string]any)
	if m["text"] != "<file_content>\n😀\n</file_content>" || m["nextOffset"] != 3 || m["offsetUnit"] != "utf16" {
		t.Fatal(m)
	}
	r, err = s.ReadText(context.Background(), "c", a.ID, 0, 60000, "")
	if err != nil || !r.(map[string]any)["truncated"].(bool) {
		t.Fatal(r, err)
	}
	if _, err = s.ReadText(context.Background(), "other", a.ID, 0, 4000, ""); err == nil {
		t.Fatal("cross conversation read")
	}
	if _, err = s.ReadText(context.Background(), "c", a.ID, 0, 60001, ""); err == nil {
		t.Fatal("unbounded read")
	}
}
