//go:build darwin && cgo

package agents

import (
	"os"
	"runtime"
	"testing"
)

func TestNativeProcessesUsesPhysFootprint(t *testing.T) {
	self := float64(os.Getpid())
	findSelf := func() RawProc {
		t.Helper()
		procs := readProcessesNative()
		if procs == nil {
			t.Fatal("readProcessesNative returned nil on darwin/cgo")
		}
		for _, p := range procs {
			if p.Pid == self {
				return p
			}
		}
		t.Fatalf("own process %v missing from readProcessesNative", self)
		return RawProc{}
	}

	before := findSelf()
	if before.RSS <= 0 {
		t.Fatalf("expected positive initial footprint, got %v", before.RSS)
	}

	const allocBytes = 32 << 20
	buf := make([]byte, allocBytes)
	for i := 0; i < len(buf); i += 4096 {
		buf[i] = byte(i/4096 + 1)
	}
	after := findSelf()
	runtime.KeepAlive(buf)

	const minDelta = 16 << 20
	if delta := after.RSS - before.RSS; delta < minDelta {
		t.Fatalf("expected footprint delta >= %d bytes after touching %d bytes, got %.0f (before=%.0f after=%.0f)",
			minDelta, allocBytes, delta, before.RSS, after.RSS)
	}
}

func TestNativeProcessesReadsPgid(t *testing.T) {
	self := float64(os.Getpid())
	procs := readProcessesNative()
	if procs == nil {
		t.Fatal("readProcessesNative returned nil on darwin/cgo")
	}
	for _, p := range procs {
		if p.Pid == self {
			if p.Pgid <= 0 {
				t.Fatalf("expected positive pgid for self (%v), got %v", self, p.Pgid)
			}
			return
		}
	}
	t.Fatalf("own process %v missing from readProcessesNative", self)
}
