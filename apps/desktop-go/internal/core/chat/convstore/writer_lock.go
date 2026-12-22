package convstore

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

var ErrWriterBusy = errors.New("conversation store writer is busy")
var ErrManaged = errors.New("conversation is managed by the kernel runtime; legacy writes forbidden")

var storeLockWaitTimeout = 5 * time.Second

func lockPath(path string) (func(), error) { return lockPathMode(path, false) }
func lockPathMode(path string, wait bool) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if wait {
		err = lockFileWithTimeout(f, storeLockWaitTimeout)
	} else {
		err = lockFile(f, false)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = unlockFile(f); _ = f.Close() }, nil
}

func lockFileWithTimeout(f *os.File, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	backoff := 2 * time.Millisecond
	for {
		err := lockFile(f, false)
		if !errors.Is(err, ErrWriterBusy) {
			return err
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return ErrWriterBusy
		}
		sleep := backoff
		if sleep > rem {
			sleep = rem
		}
		time.Sleep(sleep)
		if backoff < 50*time.Millisecond {
			backoff *= 2
			if backoff > 50*time.Millisecond {
				backoff = 50 * time.Millisecond
			}
		}
	}
}

// Existing v1 APIs and v2 commits share the same short OS operation lock.
// A separate per-conversation lease prevents two live runtime authorities.
func (s *Store) lockStore() (func(), error) {
	// 先抢文件锁再锁内存互斥，避免外部持锁时本进程多并发请求在 s.mu 上串行叠加等待超时。
	unlock, err := lockPathMode(filepath.Join(s.dir, ".writer.lock"), true)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if fp := s.diskFingerprint(); !s.loaded || s.lastDiskFP == "" || fp != s.lastDiskFP {
		s.loaded = false // Another Store instance modified disk state under the OS lock.
	}
	s.locked = true
	return func() { s.locked = false; s.mu.Unlock(); unlock() }, nil
}
func (s *Store) legacyWritable(id string) error {
	if err := s.notDeleted(id); err != nil {
		return err
	}
	_, err := os.Lstat(s.managedPath(id))
	if err == nil {
		return ErrManaged
	}
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
