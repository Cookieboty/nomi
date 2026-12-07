package nodeproc

import (
	"io"
	"sync/atomic"
	"testing"
	"time"
)

type nopWriteCloser struct {
	closed atomic.Bool
}

func (n *nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (n *nopWriteCloser) Close() error {
	n.closed.Store(true)
	return nil
}

var _ io.WriteCloser = (*nopWriteCloser)(nil)

func TestStdinWriteFullQueueNeverDeadlocksAndAbortClosesWriter(t *testing.T) {
	wc := &nopWriteCloser{}
	s := &Stdin{
		w:        wc,
		writable: true,
		queue:    make(chan []byte, 2),
	}

	if !s.Write("1") || !s.Write("2") {
		t.Fatal("expected initial writes to succeed")
	}

	done := make(chan bool, 1)
	go func() {
		done <- s.Write("overflow")
	}()

	select {
	case ok := <-done:
		if ok {
			t.Fatal("expected Write on full queue to return false")
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Write deadlocked when queue was full")
	}

	if s.Writable() {
		t.Fatal("expected Writable() to become false after queue overflow")
	}
	if !wc.closed.Load() {
		t.Fatal("expected overflow to close underlying stdin writer")
	}

	// End 与 Abort 应当保持幂等且不 panic
	s.End()
	s.Abort()
}
