package convstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

type nativeMeta struct {
	ID      string `json:"id"`
	Backend string `json:"backend"`
	Session string `json:"cliSessionId"`
	Tab     string `json:"tabId"`
}

// DetachTab is ordinary close, NOT permanent deletion. Keep attachment ownership
// associated with the native session so reopening history can reuse snapshots.
func (s *Store) DetachTab(id string) error {
	meta, exists, err := s.ConversationMeta(id)
	if errors.Is(err, ErrDeleted) {
		return nil
	}
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	var m nativeMeta
	if err = json.Unmarshal(meta, &m); err != nil {
		return err
	}
	if m.Tab == "" {
		return errors.New("not a CLI mirror")
	}
	if err = utils.WritePrivateFileAtomic(filepath.Join(s.dir, "detached", id+".json"), meta); err != nil {
		return err
	}
	return s.Delete(id)
}
func (s *Store) detachedMetas() ([]json.RawMessage, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "detached"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var metas []json.RawMessage
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if !ValidID(id) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.dir, "detached", e.Name()))
		if err != nil {
			return nil, err
		}
		metas = append(metas, b)
	}
	return metas, nil
}
func (s *Store) RestoreNativeAttachments(raw json.RawMessage) error {
	var target nativeMeta
	if err := json.Unmarshal(raw, &target); err != nil {
		return err
	}
	if target.Session == "" || target.Tab == "" {
		return nil
	}
	metas, err := s.detachedMetas()
	if err != nil {
		return err
	}
	state, err := s.State()
	if err != nil {
		return err
	}
	metas = append(metas, state.Conversations...)
	for _, raw := range metas {
		var source nativeMeta
		if json.Unmarshal(raw, &source) != nil {
			return ErrBadMessage
		}
		if source.ID == target.ID || source.Tab == "" || source.Backend != target.Backend || source.Session != target.Session {
			continue
		}
		_, err := s.Assets().List(source.ID)
		if errors.Is(err, convassets.ErrDeleted) {
			continue
		}
		if err != nil {
			return err
		}
		if err = s.restoreNativeJournal(source.Tab, target.Tab); err != nil {
			return err
		}
		if err = s.Assets().Share(source.ID, target.ID); err != nil {
			return err
		}
	}
	return nil
}

// DeleteNativeAttachments is called only by explicit native-history deletion,
// never by ordinary tab close. External workspace files are not touched.
func (s *Store) DeleteNativeAttachments(backend, session, tabID string, cleanup ...func(string) error) error {
	if err := s.ReconcileLegacyImages(); err != nil {
		return err
	}
	state, err := s.State()
	if err != nil {
		return err
	}
	metas, err := s.detachedMetas()
	if err != nil {
		return err
	}
	metas = append(metas, state.Conversations...)
	seen := map[string]bool{}
	for _, raw := range metas {
		var m nativeMeta
		if json.Unmarshal(raw, &m) != nil {
			return ErrBadMessage
		}
		if seen[m.ID] || m.Backend != backend || !((session != "" && m.Session == session) || (tabID != "" && m.Tab == tabID)) {
			continue
		}
		seen[m.ID] = true
		if err = s.BeginDelete(m.ID); err != nil {
			return err
		}
		result, err := s.Assets().Delete(m.ID)
		if err != nil {
			return err
		}
		if err = s.RecordAssetCleanup(m.ID, result); err != nil {
			return err
		}
		if err = s.PurgeDeleted(m.ID); err != nil {
			return err
		}
		for _, fn := range cleanup {
			if fn != nil {
				if err = fn(m.ID); err != nil {
					return err
				}
			}
		}
		if err = s.FinishDelete(m.ID); err != nil {
			return err
		}
	}
	return nil
}
