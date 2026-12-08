package convstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func (s *Store) archiveImportPath(id string) string {
	return filepath.Join(s.dir, "archive-imports", id+".json")
}
func (s *Store) BeginArchiveImport(id string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	b, _ := json.Marshal(map[string]string{"id": id})
	return atomicManaged(s.archiveImportPath(id), b, defaultManagedIO())
}
func (s *Store) FinishArchiveImport(id string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	err := os.Remove(s.archiveImportPath(id))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// ResumeArchiveImports rolls back asset-only transactions after process loss.
// A fully committed conversation is retained; credentials are never imported.
func (s *Store) ResumeArchiveImports() error {
	entries, err := os.ReadDir(filepath.Join(s.dir, "archive-imports"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !ValidID(id) {
			continue
		}
		_, exists, err := s.ConversationMeta(id)
		if err != nil {
			return err
		}
		if !exists {
			if _, err = s.Assets().Delete(id); err != nil {
				return err
			}
		}
		if err = s.FinishArchiveImport(id); err != nil {
			return err
		}
	}
	return nil
}
