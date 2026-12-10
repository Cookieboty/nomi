package utils

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Cancel after Flush has already taken the pending produce must not recreate the file.
func TestFileWriterCancelDuringFlushDoesNotRecreate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "messages.json")
	if err := os.WriteFile(path, []byte(`[{"id":"m1"}]`), 0o666); err != nil {
		t.Fatal(err)
	}

	var (
		started sync.WaitGroup
		release sync.WaitGroup
	)
	started.Add(1)
	release.Add(1)

	w := NewFileWriter(1, func(string, error) {})
	defer w.Dispose()

	w.Schedule(path, func() (string, error) {
		started.Done()
		release.Wait()
		// Mimic a late persist after the tab's in-memory messages were dropped:
		// rewriting "[]" would recreate a deleted transcript file.
		return "[]", nil
	})

	// Flush runs produce on the caller goroutine; keep it off the test goroutine.
	doneCh := make(chan (<-chan struct{}), 1)
	go func() { doneCh <- w.Flush() }()
	started.Wait()
	w.Cancel(path)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	release.Done()
	var done <-chan struct{}
	select {
	case done = <-doneCh:
	case <-time.After(5 * time.Second):
		t.Fatal("flush did not return")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("flush write goroutine did not finish")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("cancelled flush recreated %s: %v", path, err)
	}
}

func TestFileWriterSkipErrorDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gone.json")
	w := NewFileWriter(1, func(string, error) {
		t.Fatal("ErrWriteSkipped must not call onError")
	})
	defer w.Dispose()
	w.Schedule(path, func() (string, error) {
		return "[]", ErrWriteSkipped
	})
	<-w.Flush()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("skipped write created %s: %v", path, err)
	}
}

func waitFlushDone(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("flush did not complete in time")
	}
}

func TestFileWriterOverlappingFlushesKeepNewestRegardlessOfReturnOrder(t *testing.T) {
	for _, olderReturnsFirst := range []bool{true, false} {
		name := "newer-first"
		if olderReturnsFirst {
			name = "older-first"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "messages.json")
			w := NewFileWriter(60_000, func(file string, err error) {
				t.Errorf("unexpected error on %s: %v", file, err)
			})
			defer w.Dispose()

			started1 := make(chan struct{})
			release1 := make(chan struct{})
			started2 := make(chan struct{})
			release2 := make(chan struct{})

			w.Schedule(path, func() (string, error) {
				close(started1)
				<-release1
				return `["v1"]`, nil
			})
			ch1 := make(chan (<-chan struct{}), 1)
			go func() { ch1 <- w.Flush() }()
			<-started1

			w.Schedule(path, func() (string, error) {
				close(started2)
				<-release2
				return `["v2"]`, nil
			})
			ch2 := make(chan (<-chan struct{}), 1)
			go func() { ch2 <- w.Flush() }()
			<-started2

			if olderReturnsFirst {
				close(release1)
				waitFlushDone(t, <-ch1)
				close(release2)
				waitFlushDone(t, <-ch2)
			} else {
				close(release2)
				waitFlushDone(t, <-ch2)
				close(release1)
				waitFlushDone(t, <-ch1)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			if string(got) != `["v2"]` {
				t.Fatalf("expected newest snapshot [\"v2\"], got %q", string(got))
			}
		})
	}
}

func TestFileWriterOverlappingCancelDoesNotResurrectAndFailedCommitRetries(t *testing.T) {
	dir := t.TempDir()
	deletedPath := filepath.Join(dir, "deleted.json")
	if err := os.WriteFile(deletedPath, []byte(`["init"]`), 0o666); err != nil {
		t.Fatal(err)
	}

	w := NewFileWriter(60_000, func(string, error) {})
	defer w.Dispose()

	started := make(chan struct{})
	release := make(chan struct{})
	w.Schedule(deletedPath, func() (string, error) {
		close(started)
		<-release
		return `["stale"]`, nil
	})
	ch := make(chan (<-chan struct{}), 1)
	go func() { ch <- w.Flush() }()
	<-started

	w.Cancel(deletedPath)
	if err := os.Remove(deletedPath); err != nil {
		t.Fatal(err)
	}
	close(release)
	waitFlushDone(t, <-ch)
	if _, err := os.Stat(deletedPath); !os.IsNotExist(err) {
		t.Fatalf("cancelled overlapping write resurrected %s", deletedPath)
	}

	retryPath := filepath.Join(dir, "retry.json")
	commitErr := errors.New("injected commit failure")
	reported := make(chan error, 1)
	w2 := NewFileWriter(60_000, func(_ string, err error) {
		reported <- err
	})
	defer w2.Dispose()

	w2.SetCommitHook(func(string) error {
		return commitErr
	})
	w2.Schedule(retryPath, func() (string, error) {
		return `["latest-retry"]`, nil
	})
	waitFlushDone(t, w2.Flush())
	if !w2.HasUncommitted(retryPath) {
		t.Fatal("failed commit must retain inflight snapshot for retry")
	}

	w2.SetCommitHook(nil)
	w2.FlushSync()
	got, err := os.ReadFile(retryPath)
	if err != nil {
		t.Fatalf("read retried file: %v", err)
	}
	if string(got) != `["latest-retry"]` {
		t.Fatalf("expected retried content, got %q", string(got))
	}
	// Flush waits for the write, but dispatches onError separately.
	select {
	case err := <-reported:
		if !errors.Is(err, commitErr) {
			t.Fatalf("onError got %v, want %v", err, commitErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("expected onError to be called on failed commit")
	}
}
