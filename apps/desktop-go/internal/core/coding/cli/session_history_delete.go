package cli

import (
	"errors"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (s *SessionHistoryService) Remove(backend, sessionID string) (*util.Obj, error) {
	r, err := s.remove(backend, sessionID)
	if err != nil {
		return util.NewObj("ok", false, "error", err.Error()), nil
	}
	return r, nil
}

// RemoveTab resolves the identity in the kernel, rather than trusting the sidebar's
// snapshot from before the confirmation dialog.
func (s *SessionHistoryService) RemoveTab(id string) (*util.Obj, error) {
	if s.d.TabSession == nil || s.d.CloseTab == nil {
		return util.NewObj("ok", false, "error", i18n.T("electron.common.deleting-history-sessions-is-not-supported-here")), nil
	}
	tab := s.d.TabSession(id)
	if tab == nil {
		return util.NewObj("ok", false, "error", i18n.T("electron.common.session-not-found-it-may-have-been-deleted")), nil
	}
	backend, _ := tab.Get("backend").(string)
	sessionID, _ := tab.Get("sessionId").(string)
	if sessionID != "" && isHistoryBackend(backend) {
		return s.Remove(backend, sessionID)
	}
	if err := s.d.CloseTab(id); err != nil {
		return util.NewObj("ok", false, "error", err.Error()), nil
	}
	if s.d.OnPermanentDelete != nil {
		if err := s.d.OnPermanentDelete(backend, sessionID, id); err != nil {
			return util.NewObj("ok", false, "error", err.Error()), nil
		}
	}
	return util.NewObj("ok", true, "removed", 0), nil
}

func (s *SessionHistoryService) remove(backend, sessionID string) (*util.Obj, error) {
	if !isHistoryBackend(backend) {
		return nil, errors.New(i18n.T("electron.common.unknown-backend"))
	}
	if s.d.RemovePath == nil {
		return nil, errors.New(i18n.T("electron.common.deleting-history-sessions-is-not-supported-here"))
	}
	key := backend + ":" + sessionID
	if s.d.CloseSession != nil {
		if err := s.d.CloseSession(backend, sessionID); err != nil {
			return nil, err
		}
	}
	if s.d.OpenKeys != nil && s.d.OpenKeys()[key] {
		return util.NewObj("ok", false, "error", i18n.T("electron.common.this-session-is-open-in-a-tab-close")), nil
	}
	files := s.sessionFiles(backend, key)
	if len(files) == 0 {
		return util.NewObj("ok", false, "error", i18n.T("electron.common.session-not-found-it-may-have-been-deleted")), nil
	}
	targets := []string{}
	seen := map[string]bool{}
	for _, f := range files {
		for _, p := range s.deletionTargets(backend, f, sessionID) {
			if !seen[p] {
				seen[p] = true
				targets = append(targets, p)
			}
		}
	}
	roots := s.deletionRoots(backend)
	removed := 0
	for _, p := range targets {
		if !shExists(p) {
			continue
		}
		if !shInsideRoots(p, roots) {
			if s.d.Logger != nil {
				s.d.Logger.Warn("history delete: target outside session roots, skipped", p)
			}
			continue
		}
		if err := s.d.RemovePath(p); err != nil {
			return nil, err
		}
		removed++
	}
	s.mu.Lock()
	delete(s.listAt, backend)
	delete(s.listEnt, backend)
	for _, f := range files {
		delete(s.parsed, f.Path)
	}
	delete(s.byKey, key)
	s.mu.Unlock()
	if s.d.OnPermanentDelete != nil {
		if err := s.d.OnPermanentDelete(backend, sessionID, ""); err != nil {
			return nil, err
		}
	}
	return util.NewObj("ok", true, "removed", removed), nil
}
