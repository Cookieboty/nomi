package convstore

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	inProcStoreLocksMu sync.Mutex
	inProcStoreLocks   = map[string]*sync.Mutex{}
)

func inProcStoreLock(dir string) *sync.Mutex {
	key := filepath.Clean(dir)
	inProcStoreLocksMu.Lock()
	m := inProcStoreLocks[key]
	if m == nil {
		m = &sync.Mutex{}
		inProcStoreLocks[key] = m
	}
	inProcStoreLocksMu.Unlock()
	return m
}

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
	// 同进程先走内存互斥，避免同进程并发请求撞上 2ms..50ms 的 OS 文件锁轮询睡眠。
	pm := inProcStoreLock(s.dir)
	pm.Lock()
	unlock, err := lockPathMode(filepath.Join(s.dir, ".writer.lock"), true)
	if err != nil {
		pm.Unlock()
		return nil, err
	}
	s.mu.Lock()
	if fp := s.diskFingerprint(); !s.loaded || s.lastDiskFP == "" || fp != s.lastDiskFP {
		s.loaded = false // Another Store instance modified disk state under the OS lock.
	}
	s.locked = true
	return func() { s.locked = false; s.mu.Unlock(); unlock(); pm.Unlock() }, nil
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
