package convstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
)

var ErrDeleted = errors.New("conversation permanently deleted")

func (s *Store) Assets() *convassets.Store     { return s.assets }
func (s *Store) deletionPath(id string) string { return filepath.Join(s.dir, "deleted", id+".json") }
func (s *Store) notDeleted(id string) error {
	if _, err := os.Lstat(s.deletionPath(id)); err == nil {
		return ErrDeleted
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// BeginDelete is a durable fence. Every writer must reject this id, even after restart.
func (s *Store) BeginDelete(id string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	done, err := s.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if err = s.notDeleted(id); errors.Is(err, ErrDeleted) {
		return nil
	} else if err != nil {
		return err
	}
	task := DeletionTask{ID: id, Status: "pending"}
	if err := s.load(); err != nil {
		return err
	}
	if i, ok := s.pos[id]; ok {
		var m nativeMeta
		_ = json.Unmarshal(s.doc.Conversations[i].Meta, &m)
		task.TabID = m.Tab
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, "detached", id+".json")); err == nil {
		var m nativeMeta
		_ = json.Unmarshal(b, &m)
		task.TabID = m.Tab
	}
	if task.TabID != "" && ValidID(task.TabID) {
		if err := atomicManaged(filepath.Join(s.dir, "deleted-tabs", task.TabID), []byte("deleted"), defaultManagedIO()); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(task)
	if err != nil {
		return err
	}
	if err := atomicManaged(s.deletionPath(id), payload, defaultManagedIO()); err != nil {
		return err
	}
	s.cancelOperations(id)
	return nil
}

// PurgeDeleted removes all private history, including retired managed checkpoints and import staging.
// The tiny payload-free fence remains so late callbacks cannot recreate the conversation.
func (s *Store) PurgeDeleted(id string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	done, err := s.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if err = s.notDeleted(id); !errors.Is(err, ErrDeleted) {
		if err != nil {
			return err
		}
		return errors.New("deletion not fenced")
	}
	if err = s.load(); err != nil {
		return err
	}
	entries := make([]entry, 0, len(s.doc.Conversations))
	for _, e := range s.doc.Conversations {
		if metaID(e.Meta) != id {
			entries = append(entries, e)
		}
	}
	s.doc.Conversations = entries
	if s.doc.Current == id {
		s.doc.Current = ""
	}
	if s.doc.LastNomi == id {
		s.doc.LastNomi = ""
	}
	if err = s.writeIndex(); err != nil {
		return err
	}
	s.reindex()
	delete(s.previews, id)
	if err = s.writePreviews(); err != nil {
		return err
	}
	taskBytes, err := os.ReadFile(s.deletionPath(id))
	if err != nil {
		return err
	}
	var task DeletionTask
	if err = json.Unmarshal(taskBytes, &task); err != nil {
		return err
	}
	if task.TabID != "" && ValidID(task.TabID) {
		// These are application-private caches, never the CLI's external workspace.
		root := filepath.Join(filepath.Dir(s.dir), "harness")
		for _, p := range []string{filepath.Join(root, "tabs", task.TabID+".json"), filepath.Join(root, "tabs", task.TabID+".carry.txt"), filepath.Join(root, "prompt-images", task.TabID)} {
			if err = os.RemoveAll(p); err != nil {
				return err
			}
		}
		for _, p := range []string{s.nativeJournalPath(task.TabID), s.nativeJournalPath(task.TabID) + ".complete"} {
			if err = os.Remove(p); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	for _, p := range []string{s.msgPath(id), s.msgPath(id) + importSuffix, s.managedPath(id), filepath.Join(s.dir, "detached", id+".json")} {
		if err = os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if s.managedCache != nil {
		if _, ok := s.managedCache[s.managedPath(id)]; ok {
			delete(s.managedCache, s.managedPath(id))
			s.persistSummaryCacheLocked()
		}
	}
	return nil
}
func (s *Store) FinishDelete(id string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	b, err := os.ReadFile(s.deletionPath(id))
	if err != nil {
		return err
	}
	var task DeletionTask
	if err = json.Unmarshal(b, &task); err != nil {
		return err
	}
	task.ID = id
	task.Status = "complete"
	b, err = json.Marshal(task)
	if err != nil {
		return err
	}
	return atomicManaged(s.deletionPath(id), b, defaultManagedIO())
}
func (s *Store) PendingDeletes() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "deleted"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".json")
		if !ValidID(id) {
			continue
		}
		b, err := os.ReadFile(s.deletionPath(id))
		if err != nil {
			return nil, err
		}
		var v struct {
			Status string `json:"status"`
		}
		if err = json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		if v.Status != "complete" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s *Store) DeletionStatus(id string) (string, error) {
	if !ValidID(id) {
		return "", ErrBadID
	}
	b, err := os.ReadFile(s.deletionPath(id))
	if err != nil {
		return "", err
	}
	var v struct {
		Status string `json:"status"`
	}
	if err = json.Unmarshal(b, &v); err != nil {
		return "", err
	}
	if v.Status == "complete" {
		return "completed", nil
	}
	return "cleanup_pending", nil
}

type DeletionTask struct {
	TabID          string `json:"tabId,omitempty"`
	ID             string `json:"id"`
	Status         string `json:"status"`
	Removed        int    `json:"removed"`
	RetainedShared int    `json:"retainedShared"`
}

func (s *Store) RecordAssetCleanup(id string, result convassets.DeleteResult) error {
	if !ValidID(id) {
		return ErrBadID
	}
	b, err := os.ReadFile(s.deletionPath(id))
	if err != nil {
		return err
	}
	var task DeletionTask
	if err = json.Unmarshal(b, &task); err != nil {
		return err
	}
	task.ID = id
	task.Status = "cleanup_pending"
	task.Removed = max(task.Removed, result.Removed)
	task.RetainedShared = max(task.RetainedShared, result.RetainedShared)
	b, err = json.Marshal(task)
	if err != nil {
		return err
	}
	return atomicManaged(s.deletionPath(id), b, defaultManagedIO())
}
func (s *Store) DeletionTasks() ([]DeletionTask, error) {
	ids, err := s.PendingDeletes()
	if err != nil {
		return nil, err
	}
	tasks := make([]DeletionTask, 0, len(ids))
	for _, id := range ids {
		b, err := os.ReadFile(s.deletionPath(id))
		if err != nil {
			return nil, err
		}
		var task DeletionTask
		if err = json.Unmarshal(b, &task); err != nil {
			return nil, err
		}
		task.ID = id
		task.Status = "cleanup_pending"
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func (s *Store) DeletedTab(id string) (string, error) {
	if !ValidID(id) {
		return "", ErrBadID
	}
	b, err := os.ReadFile(s.deletionPath(id))
	if err != nil {
		return "", err
	}
	var task DeletionTask
	if err = json.Unmarshal(b, &task); err != nil {
		return "", err
	}
	if task.TabID != "" && !ValidID(task.TabID) {
		return "", ErrBadID
	}
	return task.TabID, nil
}
