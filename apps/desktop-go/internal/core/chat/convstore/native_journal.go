package convstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func (s *Store) nativeJournalPath(tabID string) string {
	return filepath.Join(s.dir, "native-journal", tabID+".jsonl")
}

// BeginNativeJournal records whether capture started at the actual beginning.
// An old/native-resumed tab's UI cache must never masquerade as a full transcript.
func (s *Store) BeginNativeJournal(tabID string, seeded []json.RawMessage, complete bool) error {
	if !ValidID(tabID) {
		return ErrBadID
	}
	done, err := s.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if _, err = os.Lstat(filepath.Join(s.dir, "deleted-tabs", tabID)); err == nil {
		return ErrDeleted
	} else if !os.IsNotExist(err) {
		return err
	}
	marker := s.nativeJournalPath(tabID) + ".complete"
	if err = os.Remove(marker); err != nil && !os.IsNotExist(err) {
		return err
	}
	b, err := encodeLines(seeded)
	if err != nil {
		return err
	}
	if err = atomicManaged(s.nativeJournalPath(tabID), b, defaultManagedIO()); err != nil {
		return err
	}
	if complete {
		return atomicManaged(marker, []byte("complete"), defaultManagedIO())
	}
	return nil
}

// RecordNativeMessage retains every emitted record, independent of the harness
// UI's 300-message cache. Duplicate ids are updates, not duplicate chat turns.
func (s *Store) RecordNativeMessage(tabID string, raw json.RawMessage) error {
	if !ValidID(tabID) {
		return ErrBadID
	}
	if _, err := encodeLines([]json.RawMessage{raw}); err != nil {
		return err
	}
	done, err := s.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if _, err := os.Lstat(filepath.Join(s.dir, "deleted-tabs", tabID)); err == nil {
		return ErrDeleted
	} else if !os.IsNotExist(err) {
		return err
	}
	err = appendFile(s.nativeJournalPath(tabID), append(append([]byte(nil), raw...), '\n'))
	if err != nil {
		_ = os.Remove(s.nativeJournalPath(tabID) + ".complete")
	}
	return err
}
func (s *Store) nativeJournalLocked(tabID string) ([]json.RawMessage, error) {
	if !ValidID(tabID) {
		return nil, ErrBadID
	}
	if _, err := os.Lstat(s.nativeJournalPath(tabID) + ".complete"); err != nil {
		return nil, errors.New("native_history_not_fully_captured: native history was resumed without a complete capture")
	}
	rows, err := readLines(s.nativeJournalPath(tabID))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []json.RawMessage
	positions := map[string]int{}
	for _, row := range rows {
		var m struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(row, &m) != nil || m.ID == "" {
			return nil, ErrBadMessage
		}
		if i, ok := positions[m.ID]; ok {
			out[i] = row
		} else {
			positions[m.ID] = len(out)
			out = append(out, row)
		}
	}
	return out, nil
}

// restoreNativeJournal copies only proven-complete capture, never a UI cache.
func (s *Store) restoreNativeJournal(from, to string) error {
	if !ValidID(from) || !ValidID(to) {
		return ErrBadID
	}
	done, err := s.lockStore()
	if err != nil {
		return err
	}
	defer done()
	rows, err := s.nativeJournalLocked(from)
	if err != nil {
		return nil
	} // source predates capture; target stays incomplete
	tail, e := readLines(s.nativeJournalPath(to))
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	rows = append(rows, tail...)
	b, err := encodeLines(rows)
	if err != nil {
		return err
	}
	if err = atomicManaged(s.nativeJournalPath(to), b, defaultManagedIO()); err != nil {
		return err
	}
	return atomicManaged(s.nativeJournalPath(to)+".complete", []byte("complete"), defaultManagedIO())
}
