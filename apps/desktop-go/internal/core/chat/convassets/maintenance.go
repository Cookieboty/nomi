package convassets

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type DeleteResult struct {
	Removed        int `json:"removed"`
	RetainedShared int `json:"retainedShared"`
}

// Delete first persists a tombstone. Failed cleanup keeps its references as a
// durable retry journal; reads/imports remain revoked even after a restart.
func (s *Store) Delete(conversation string) (DeleteResult, error) {
	unlock, e := s.lock()
	if e != nil {
		return DeleteResult{}, e
	}
	defer unlock()
	var out DeleteResult
	if !validID.MatchString(conversation) {
		return out, errors.New("invalid conversation id")
	}
	if !s.state.Deleted[conversation] {
		s.state.Deleted[conversation] = true
		if e := s.save(); e != nil {
			delete(s.state.Deleted, conversation)
			return out, e
		}
	}
	shared := map[string]bool{}
	for c, refs := range s.state.References {
		if c != conversation {
			for _, a := range refs {
				shared[a.AssetID] = true
			}
		}
	}
	done := map[string]bool{}
	for _, a := range s.state.References[conversation] {
		if done[a.AssetID] {
			continue
		}
		done[a.AssetID] = true
		if shared[a.AssetID] {
			out.RetainedShared++
			continue
		}
		p, e := s.file(a.AssetID)
		if e != nil {
			return out, e
		}
		if e = os.Remove(p); e != nil && !os.IsNotExist(e) {
			return out, e
		}
		out.Removed++
	}
	old := s.state.References[conversation]
	delete(s.state.References, conversation)
	if e := s.save(); e != nil {
		s.state.References[conversation] = old
		return out, e
	}
	return out, nil
}
func (s *Store) ResumeDeletes() error {
	unlock, e := s.lock()
	if e != nil {
		return e
	}
	ids := []string{}
	for id := range s.state.Deleted {
		if len(s.state.References[id]) > 0 {
			ids = append(ids, id)
		}
	}
	unlock()
	sort.Strings(ids)
	for _, id := range ids {
		if _, e := s.Delete(id); e != nil {
			return e
		}
	}
	return nil
}

// DeletionStatus remains queryable after records disappear from the conversation
// list. A tombstone with references is a durable pending-cleanup task.
func (s *Store) DeletionStatus(conversation string) (string, error) {
	unlock, e := s.lock()
	if e != nil {
		return "", e
	}
	defer unlock()
	if !validID.MatchString(conversation) {
		return "", errors.New("invalid conversation id")
	}
	if !s.state.Deleted[conversation] {
		return "", ErrNotFound
	}
	if len(s.state.References[conversation]) > 0 {
		return "cleanup_pending", nil
	}
	return "completed", nil
}

// CollectOrphans is only for unreferenced failed imports. Permanent deletion
// bypasses this grace period. Serialized with all imports, reads and exports.
func (s *Store) CollectOrphans(now time.Time, grace time.Duration) (int, error) {
	unlock, e := s.lock()
	if e != nil {
		return 0, e
	}
	defer unlock()
	if grace < 0 {
		return 0, errors.New("invalid grace period")
	}
	live := map[string]bool{}
	for _, refs := range s.state.References {
		for _, a := range refs {
			live[a.AssetID] = true
		}
	}
	entries, e := os.ReadDir(filepath.Join(s.root, "objects"))
	if os.IsNotExist(e) {
		return 0, nil
	}
	if e != nil {
		return 0, e
	}
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if live[name] || (!validHash.MatchString(name) && !strings.HasPrefix(name, ".pending-")) {
			continue
		}
		info, e := entry.Info()
		if e != nil {
			return removed, e
		}
		if !info.Mode().IsRegular() || now.Sub(info.ModTime()) < grace {
			continue
		}
		if e = os.Remove(filepath.Join(s.root, "objects", name)); e != nil && !os.IsNotExist(e) {
			return removed, e
		}
		removed++
	}
	return removed, nil
}
