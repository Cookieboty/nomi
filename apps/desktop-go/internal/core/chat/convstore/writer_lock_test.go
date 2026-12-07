package convstore

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLockStoreTimesOutWhenWriterLockHeld(t *testing.T) {
	prev := storeLockWaitTimeout
	storeLockWaitTimeout = 120 * time.Millisecond
	defer func() { storeLockWaitTimeout = prev }()

	s := New(t.TempDir())
	lockFilePath := filepath.Join(s.dir, ".writer.lock")
	unlock, err := lockPath(lockFilePath)
	if err != nil {
		t.Fatalf("lockPath failed: %v", err)
	}
	defer unlock()

	start := time.Now()
	_, err = s.State()
	elapsed := time.Since(start)
	if !errors.Is(err, ErrWriterBusy) {
		t.Fatalf("State() err = %v, want ErrWriterBusy", err)
	}
	if elapsed < 100*time.Millisecond || elapsed >= time.Second {
		t.Fatalf("State() elapsed = %v, want bounded near 120ms", elapsed)
	}
}

func TestLockStoreSucceedsWhenLockReleasedBeforeTimeout(t *testing.T) {
	prev := storeLockWaitTimeout
	storeLockWaitTimeout = 500 * time.Millisecond
	defer func() { storeLockWaitTimeout = prev }()

	s := New(t.TempDir())
	lockFilePath := filepath.Join(s.dir, ".writer.lock")
	unlock, err := lockPath(lockFilePath)
	if err != nil {
		t.Fatalf("lockPath failed: %v", err)
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		unlock()
	}()

	if _, err := s.State(); err != nil {
		t.Fatalf("State() err = %v, want nil after lock release", err)
	}
}

func TestLockStoreConcurrentWaitDoesNotStackTimeout(t *testing.T) {
	prev := storeLockWaitTimeout
	storeLockWaitTimeout = 150 * time.Millisecond
	defer func() { storeLockWaitTimeout = prev }()

	s := New(t.TempDir())
	unlock, err := lockPath(filepath.Join(s.dir, ".writer.lock"))
	if err != nil {
		t.Fatalf("lockPath failed: %v", err)
	}
	defer unlock()

	const n = 3
	errs := make(chan error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	start := time.Now()
	for range n {
		go func() {
			defer wg.Done()
			_, err := s.State()
			errs <- err
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	close(errs)

	for err := range errs {
		if !errors.Is(err, ErrWriterBusy) {
			t.Fatalf("concurrent State() err = %v, want ErrWriterBusy", err)
		}
	}
	if elapsed >= 400*time.Millisecond {
		t.Fatalf("concurrent lockStore took %v, expected parallel bounded wait near 150ms", elapsed)
	}
}
