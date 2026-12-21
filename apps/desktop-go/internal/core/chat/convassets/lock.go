package convassets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

var ErrBusy = errors.New("attachment_store_busy")

// Lock order is OS operation lock, then instance mutex. A fresh index is read
// for every operation so distinct instances cannot overwrite each other's refs.
func (s *Store) lock() (func(), error) {
	if e := os.MkdirAll(s.root, 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(s.root, ".writer.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		e = lockFile(f, false)
		if !errors.Is(e, ErrBusy) || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if e != nil {
		f.Close()
		return nil, e
	}
	s.mu.Lock()
	unlock := func() { s.mu.Unlock(); _ = unlockFile(f); _ = f.Close() }
	idxPath := filepath.Join(s.root, "index.json")
	if st, stErr := os.Stat(idxPath); stErr == nil {
		if s.idxOK && st.ModTime().UnixNano() == s.idxMtim && st.Size() == s.idxSize {
			return unlock, nil
		}
		next := index{Version: 1, References: map[string][]Attachment{}, Deleted: map[string]bool{}}
		b, e := os.ReadFile(idxPath)
		if e == nil {
			e = json.Unmarshal(b, &next)
		}
		if e == nil {
			e = validateIndex(next)
		}
		if e != nil {
			unlock()
			return nil, e
		}
		s.state = next
		s.idxMtim = st.ModTime().UnixNano()
		s.idxSize = st.Size()
		s.idxOK = true
		return unlock, nil
	} else if os.IsNotExist(stErr) {
		s.state = index{Version: 1, References: map[string][]Attachment{}, Deleted: map[string]bool{}}
		s.idxOK = false
		return unlock, nil
	} else {
		unlock()
		return nil, stErr
	}
}
