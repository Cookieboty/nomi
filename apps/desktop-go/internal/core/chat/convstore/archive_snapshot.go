package convstore

import (
	"encoding/json"
	"errors"
	"os"
)

var errorsBusyArchive = errors.New("conversation_busy: stop generation before full export")

// ArchiveSnapshot reads the complete durable ledger under the same writer lock.
// Native bindings, permissions, credentials and unfinished execution are never portable.
func (s *Store) ArchiveSnapshot(id string) (json.RawMessage, []json.RawMessage, error) {
	if !ValidID(id) {
		return nil, nil, ErrBadID
	}
	done, err := s.lockStore()
	if err != nil {
		return nil, nil, err
	}
	defer done()
	if err = s.notDeleted(id); err != nil {
		return nil, nil, err
	}
	if d, e := readManaged(s.managedPath(id)); e == nil {
		if d.Deleted {
			return nil, nil, ErrNotFound
		}
		if (d.State.Active != nil && (d.State.Active.Phase == "running" || d.State.Active.Phase == "preparing" || d.State.Active.Phase == "canceling")) || len(d.State.Queue) > 0 || d.State.PendingSwitch != nil {
			return nil, nil, errorsBusyArchive
		}
		meta, e := projectManagedMeta(d)
		if e != nil {
			return nil, nil, e
		}
		var m map[string]any
		if e = json.Unmarshal(meta, &m); e != nil {
			return nil, nil, e
		}
		m["archiveLedger"] = d.State.History
		meta, e = json.Marshal(m)
		if e != nil {
			return nil, nil, e
		}
		messages, e := projectManaged(d, 0)
		return meta, messages, e
	} else if !os.IsNotExist(e) {
		return nil, nil, e
	}
	if err = s.load(); err != nil {
		return nil, nil, err
	}
	i, ok := s.pos[id]
	if !ok {
		return nil, nil, ErrNotFound
	}
	var native nativeMeta
	if err = json.Unmarshal(s.doc.Conversations[i].Meta, &native); err != nil {
		return nil, nil, err
	}
	if native.Tab != "" {
		messages, err := s.nativeJournalLocked(native.Tab)
		if err != nil {
			return nil, nil, err
		}
		return append(json.RawMessage(nil), s.doc.Conversations[i].Meta...), messages, nil
	}
	messages, err := readLines(s.msgPath(id))
	return append(json.RawMessage(nil), s.doc.Conversations[i].Meta...), messages, err
}
