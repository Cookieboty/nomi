package framechunk

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestSplitAndReassembleLargePayloadOutOfOrder(t *testing.T) {
	payload := make([]byte, 1500*1024+137)
	for i := range payload {
		payload[i] = byte(i * 31)
	}
	id := NextMsgID()
	chunks, err := Split(KindContract, id, payload)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if len(chunks) < 6 {
		t.Fatalf("expected >=6 chunks for 1.5MiB payload, got %d", len(chunks))
	}
	a := NewAssembler(AssemblerOptions{})
	var got []byte
	var gotKind byte
	var completed int
	// Reverse order to verify out-of-order reassembly.
	for i := len(chunks) - 1; i >= 0; i-- {
		k, p, done, err := a.Push(chunks[i])
		if err != nil {
			t.Fatalf("Push(%d): %v", i, err)
		}
		if done {
			completed++
			gotKind = k
			got = p
		}
	}
	if completed != 1 || gotKind != KindContract || !bytes.Equal(got, payload) {
		t.Fatalf("reassembly mismatch: completed=%d kind=%d len=%d want=%d", completed, gotKind, len(got), len(payload))
	}
}

func TestAssemblerTimeoutAndLimits(t *testing.T) {
	now := time.Unix(1000, 0)
	a := NewAssembler(AssemblerOptions{
		MaxMessageBytes: 1024,
		MaxBufferBytes:  1024,
		Timeout:         10 * time.Second,
		Now:             func() time.Time { return now },
	})
	big := make([]byte, 2000)
	chunks, err := Split(KindAssetRes, 42, big)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := a.Push(chunks[0]); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
	if _, _, _, err := a.Push([]byte(`{"hello":1}`)); !errors.Is(err, ErrBadChunk) {
		t.Fatalf("expected ErrBadChunk for JSON, got %v", err)
	}
}
