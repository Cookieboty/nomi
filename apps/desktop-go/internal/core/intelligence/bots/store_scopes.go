package bots

import "strings"

// ManualScope links an explicit workflow grant to one broker folder grant.
// ScopeID is private to the kernel and never accepted from the renderer.
type ManualScope struct {
	WorkflowID string `json:"workflowId"`
	Path       string `json:"path"`
	ScopeID    string `json:"-"`
}

func scopeWorkflow(id string) string {
	if id == "" {
		return "primary"
	}
	return id
}

func (g ManualScope) MatchesWorkflow(id string) bool { return g.WorkflowID == scopeWorkflow(id) }

func (s *Store) manualScopeRunLocked(runID, lease string) (BotRun, error) {
	r, err := s.getRunLocked(runID)
	if err != nil {
		return BotRun{}, err
	}
	if r.Status != RunRunning || r.LeaseOwner != lease || r.TriggerKind != "manual" || r.TaintedFromExternal {
		return BotRun{}, ErrActionDenied
	}
	b, err := s.getBotLocked(r.BotID)
	if err != nil {
		return BotRun{}, err
	}
	live, err := b.SelectWorkflow(r.WorkflowID)
	if err != nil {
		return BotRun{}, err
	}
	if !b.Enabled || !live.Capabilities.ProjectOpsEnabled() {
		return BotRun{}, ErrActionDenied
	}
	if snap := r.PlaybookSnapshot; snap != nil {
		current, original := live.Capabilities.ProjectID, snap.Capabilities.ProjectID
		if !snap.Capabilities.ProjectOpsEnabled() || (current != "" && original != "" && current != original) {
			return BotRun{}, ErrActionDenied
		}
	}
	return r, nil
}

func (s *Store) CanRequestManualScope(runID, lease string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, err := s.manualScopeRunLocked(runID, lease)
	return err == nil
}

// SaveManualScope rechecks the grant after user confirmation under the same lock as cancellation.
func (s *Store) SaveManualScope(runID, lease, scopeID, path string) error {
	if scopeID == "" || strings.TrimSpace(path) == "" {
		return ErrActionDenied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.manualScopeRunLocked(runID, lease)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT OR REPLACE INTO bot_workflow_scopes (bot_id, workflow_id, path, scope_id, granted_at)
		VALUES (?, ?, ?, ?, ?)
	`, r.BotID, scopeWorkflow(r.WorkflowID), path, scopeID, s.now())
	return err
}

func (s *Store) ListManualScopes(botID string) ([]ManualScope, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT workflow_id, path, scope_id FROM bot_workflow_scopes
		WHERE bot_id = ? ORDER BY workflow_id, granted_at, path
	`, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ManualScope
	for rows.Next() {
		var g ManualScope
		if err := rows.Scan(&g.WorkflowID, &g.Path, &g.ScopeID); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) RevokeManualScope(botID, workflowID, path string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`
		DELETE FROM bot_workflow_scopes WHERE bot_id = ? AND workflow_id = ? AND path = ?
	`, botID, scopeWorkflow(workflowID), path)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
