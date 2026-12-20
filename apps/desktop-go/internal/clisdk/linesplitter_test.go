package clisdk

import (
	"reflect"
	"strings"
	"testing"
)

func TestLineSplitterPushAndTake(t *testing.T) {
	var ls LineSplitter

	if got := ls.Push(""); len(got) != 0 {
		t.Fatalf("empty push = %v, want empty", got)
	}

	if got := ls.Push("hello"); len(got) != 0 {
		t.Fatalf("partial push = %v, want empty", got)
	}
	if got := ls.Push(" world\nfoo\r\n\nbar"); !reflect.DeepEqual(got, []string{"hello world", "foo", ""}) {
		t.Fatalf("chunked push = %#v, want [hello world foo '']", got)
	}
	if rem := ls.Take(); rem != "bar" {
		t.Fatalf("Take() = %q, want %q", rem, "bar")
	}
	if rem := ls.Take(); rem != "" {
		t.Fatalf("second Take() = %q, want empty", rem)
	}

	// Single trailing byte must be independently cloned (not pinning a huge buffer).
	huge := strings.Repeat("x", 1<<20) + "\n" + "z"
	got := ls.Push(huge)
	if len(got) != 1 || len(got[0]) != 1<<20 {
		t.Fatalf("huge push lines len=%d line0=%d", len(got), len(got[0]))
	}
	if rem := ls.Take(); rem != "z" {
		t.Fatalf("Take() after huge push = %q, want %q", rem, "z")
	}

	// Oversized unterminated buffer resets cleanly instead of growing unboundedly.
	big := strings.Repeat("a", maxLineSplitterBytes+10)
	if out := ls.Push(big); len(out) != 0 {
		t.Fatalf("oversized push = %v, want empty", out)
	}
	if rem := ls.Take(); rem != "" {
		t.Fatalf("Take() after oversized push = %q, want empty", rem)
	}
}
