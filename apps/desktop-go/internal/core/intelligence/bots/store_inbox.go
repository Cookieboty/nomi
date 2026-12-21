package bots

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

func (s *Store) CreateInboxItem(item HITLInboxItem) (HITLInboxItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.insertInboxItem(s.db, item)
}

func (s *Store) pauseForDecision(run BotRun, item HITLInboxItem) (HITLInboxItem, error) {
	created, err := s.pauseForDecisions(run, []HITLInboxItem{item})
	if err != nil {
		return HITLInboxItem{}, err
	}
	return created[0], nil
}

func (s *Store) pauseForDecisions(run BotRun, items []HITLInboxItem) ([]HITLInboxItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	created := make([]HITLInboxItem, 0, len(items))
	for _, item := range items {
		c, err := s.insertInboxItem(tx, item)
		if err != nil {
			return nil, err
		}
		created = append(created, c)
	}
	result, err := tx.Exec(`UPDATE bot_runs SET status = ?, usage_json = ?, tainted_from_external = ?
		WHERE id = ? AND status = ? AND lease_owner = ?`,
		RunWaitingApproval, marshalJSON(run.Usage, "{}"), boolToInt(run.TaintedFromExternal), run.ID, RunRunning, run.LeaseOwner)
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, ErrLeaseLost
	}
	return created, tx.Commit()
}

func (s *Store) insertInboxItem(db sqlExecer, item HITLInboxItem) (HITLInboxItem, error) {
	if item.CreatedAt == 0 {
		item.CreatedAt = s.now()
	}
	if item.Status == "" {
		item.Status = HITLPending
	}
	_, err := db.Exec(`
		INSERT INTO bot_hitl_inbox (
			id, bot_id, run_id, node_id, title, target_action, status,
			provenance_json, impact_diff_json, allowed_actions_json, resolution_json,
			created_at, resolved_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		item.ID, item.BotID, item.RunID, item.NodeID, item.Title, item.TargetAction, item.Status,
		marshalJSON(item.Provenance, "{}"),
		marshalJSON(item.ImpactDiff, "{}"),
		marshalJSON(item.AllowedActions, "[]"),
		"",
		item.CreatedAt, item.ResolvedAt,
	)
	return item, err
}

func scanInboxRow(scan func(dest ...any) error) (HITLInboxItem, error) {
	var item HITLInboxItem
	var provJSON, diffJSON, allowedJSON, resJSON string
	var resolved sql.NullInt64
	if err := scan(
		&item.ID, &item.BotID, &item.RunID, &item.NodeID, &item.Title, &item.TargetAction, &item.Status,
		&provJSON, &diffJSON, &allowedJSON, &resJSON,
		&item.CreatedAt, &resolved,
	); err != nil {
		return HITLInboxItem{}, err
	}
	_ = json.Unmarshal([]byte(provJSON), &item.Provenance)
	_ = json.Unmarshal([]byte(diffJSON), &item.ImpactDiff)
	_ = json.Unmarshal([]byte(allowedJSON), &item.AllowedActions)
	if item.AllowedActions == nil {
		item.AllowedActions = []string{}
	}
	if resJSON != "" {
		var res HITLResolution
		if json.Unmarshal([]byte(resJSON), &res) == nil {
			item.Resolution = &res
		}
	}
	if resolved.Valid {
		v := resolved.Int64
		item.ResolvedAt = &v
	}
	return item, nil
}

func (s *Store) GetInboxItem(id string) (HITLInboxItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`
		SELECT id, bot_id, run_id, node_id, title, target_action, status,
			provenance_json, impact_diff_json, allowed_actions_json, resolution_json,
			created_at, resolved_at
		FROM bot_hitl_inbox WHERE id = ?
	`, id)
	item, err := scanInboxRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return HITLInboxItem{}, ErrNotFound
	}
	return item, err
}

func (s *Store) ListInbox(botID, status string) ([]HITLInboxItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT id, bot_id, run_id, node_id, title, target_action, status,
			provenance_json, impact_diff_json, allowed_actions_json, resolution_json,
			created_at, resolved_at
		FROM bot_hitl_inbox
		WHERE (? = '' OR bot_id = ?) AND (? = '' OR status = ?)
		ORDER BY created_at DESC
	`, botID, botID, status, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]HITLInboxItem, 0)
	for rows.Next() {
		item, err := scanInboxRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ResolveInboxItem(id, newStatus string, res HITLResolution) (HITLInboxItem, error) {
	s.mu.Lock()
	now := s.now()
	result, err := s.db.Exec(`
		UPDATE bot_hitl_inbox SET status = ?, resolution_json = ?, resolved_at = ?
		WHERE id = ? AND status = ?
	`, newStatus, marshalJSON(res, "{}"), now, id, HITLPending)
	s.mu.Unlock()
	if err != nil {
		return HITLInboxItem{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return HITLInboxItem{}, ErrNotFound
	}
	return s.GetInboxItem(id)
}

// commitDecision binds the decision to one waiting checkpoint. The next step
// write consumes that binding, so a later interruption cannot reuse approval.
// When multiple HITL nodes paused in the same wave, the run stays in
// RunWaitingApproval until every pending inbox item for the run is resolved;
// aborting any item expires all remaining pending siblings and fails their
// waiting checkpoints atomically.
func (s *Store) commitDecision(item HITLInboxItem, status string, res HITLResolution, run BotRun) (readyToResume bool, expired []HITLInboxItem, err error) {
	data, err := json.Marshal(res)
	if err != nil {
		return false, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, nil, err
	}
	defer tx.Rollback()
	update := func(query string, args ...any) error {
		result, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n != 1 {
			return ErrNotFound
		}
		return err
	}
	now := s.now()
	if err := update(`UPDATE bot_hitl_inbox SET status = ?, resolution_json = ?, resolved_at = ?
		WHERE id = ? AND run_id = ? AND node_id = ? AND status = ?`,
		status, string(data), now, item.ID, run.ID, item.NodeID, HITLPending); err != nil {
		return false, nil, err
	}
	if run.Status == RunCancelled {
		rows, err := tx.Query(`SELECT id, bot_id, run_id, node_id, title, target_action, status,
			provenance_json, impact_diff_json, allowed_actions_json, resolution_json,
			created_at, resolved_at
			FROM bot_hitl_inbox WHERE run_id = ? AND status = ?`, run.ID, HITLPending)
		if err != nil {
			return false, nil, err
		}
		for rows.Next() {
			sib, scanErr := scanInboxRow(rows.Scan)
			if scanErr != nil {
				rows.Close()
				return false, nil, scanErr
			}
			sib.Status = HITLExpired
			sib.ResolvedAt = &now
			expired = append(expired, sib)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return false, nil, err
		}
		rows.Close()
		if len(expired) > 0 {
			if _, err := tx.Exec(`UPDATE bot_hitl_inbox SET status = ?, resolved_at = ?
				WHERE run_id = ? AND status = ?`, HITLExpired, now, run.ID, HITLPending); err != nil {
				return false, nil, err
			}
		}
		if err := update(`UPDATE bot_step_checkpoints SET status = ?, finished_at = ?, error = ?
			WHERE run_id = ? AND node_id = ? AND status = ?`,
			StepFailed, run.FinishedAt, run.Error, run.ID, item.NodeID, StepWaitingApproval); err != nil {
			return false, nil, err
		}
		if _, err := tx.Exec(`UPDATE bot_step_checkpoints SET status = ?, finished_at = ?, error = ?
			WHERE run_id = ? AND status = ?`,
			StepFailed, run.FinishedAt, run.Error, run.ID, StepWaitingApproval); err != nil {
			return false, nil, err
		}
		if err := update(`UPDATE bot_runs SET status = ?, finished_at = ?, error = ?, lease_owner = '', lease_expires = 0
			WHERE id = ? AND status = ?`, run.Status, run.FinishedAt, run.Error, run.ID, RunWaitingApproval); err != nil {
			return false, nil, err
		}
		return false, expired, tx.Commit()
	}
	if err := update(`UPDATE bot_step_checkpoints SET resume_inbox_id = ?
		WHERE run_id = ? AND node_id = ? AND status = ? AND resume_inbox_id = ''`,
		item.ID, run.ID, item.NodeID, StepWaitingApproval); err != nil {
		return false, nil, err
	}
	var remaining int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM bot_hitl_inbox WHERE run_id = ? AND status = ?`,
		run.ID, HITLPending).Scan(&remaining); err != nil {
		return false, nil, err
	}
	if remaining > 0 {
		return false, nil, tx.Commit()
	}
	if err := update(`UPDATE bot_runs SET status = ?, finished_at = ?, error = ?, lease_owner = '', lease_expires = 0
		WHERE id = ? AND status = ?`, run.Status, run.FinishedAt, run.Error, run.ID, RunWaitingApproval); err != nil {
		return false, nil, err
	}
	return true, nil, tx.Commit()
}

func (s *Store) pendingDecisions(runID string) (map[string]*HITLResolution, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT c.node_id, i.resolution_json FROM bot_step_checkpoints c
		JOIN bot_hitl_inbox i ON i.id = c.resume_inbox_id AND i.run_id = c.run_id AND i.node_id = c.node_id
		WHERE c.run_id = ? AND c.status = ? AND i.status IN (?, ?, ?)`,
		runID, StepWaitingApproval, HITLApproved, HITLEdited, HITLRejected)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	decisions := make(map[string]*HITLResolution)
	for rows.Next() {
		var nodeID, raw string
		if err := rows.Scan(&nodeID, &raw); err != nil {
			return nil, err
		}
		var decision HITLResolution
		if err := json.Unmarshal([]byte(raw), &decision); err != nil {
			return nil, err
		}
		if err := ValidateHITLResolution(decision); err != nil || decision.Action == HITLActionAbort {
			return nil, ErrInvalidResolution
		}
		decisions[nodeID] = &decision
	}
	return decisions, rows.Err()
}

func (s *Store) ExpireInboxByRun(runID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE bot_hitl_inbox SET status = ?, resolved_at = ? WHERE run_id = ? AND status = ?`,
		HITLExpired, s.now(), runID, HITLPending)
	return err
}

func (s *Store) CreateDLQ(entry DLQEntry) (DLQEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.CreatedAt == 0 {
		entry.CreatedAt = s.now()
	}
	if entry.Status == "" {
		entry.Status = DLQOpen
	}
	_, err := s.db.Exec(`
		INSERT INTO bot_dlq (
			id, bot_id, run_id, failed_node_id, error_code, error_message,
			trigger_kind, tainted_from_external, causation_id, correlation_id, hop_count,
			trigger_payload_json, checkpoint_snapshot_json, affected_entity_keys_json, ledger_snapshot_json,
			retry_count, status, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		entry.ID, entry.BotID, entry.RunID, entry.FailedNodeID, entry.ErrorCode, entry.ErrorMessage,
		entry.TriggerKind, boolToInt(entry.TaintedFromExternal), entry.CausationID, entry.CorrelationID, entry.HopCount,
		marshalJSON(entry.TriggerPayload, "null"),
		marshalJSON(entry.Checkpoints, "[]"),
		marshalJSON(entry.AffectedEntityKeys, "[]"),
		marshalJSON(entry.LedgerSnapshot, "[]"),
		entry.RetryCount, entry.Status, entry.CreatedAt,
	)
	return entry, err
}

func scanDLQRow(scan func(dest ...any) error) (DLQEntry, error) {
	var e DLQEntry
	var tainted int
	var payloadJSON, cpJSON, affectedJSON, ledgerJSON string
	if err := scan(
		&e.ID, &e.BotID, &e.RunID, &e.FailedNodeID, &e.ErrorCode, &e.ErrorMessage,
		&e.TriggerKind, &tainted, &e.CausationID, &e.CorrelationID, &e.HopCount,
		&payloadJSON, &cpJSON, &affectedJSON, &ledgerJSON, &e.RetryCount, &e.Status, &e.CreatedAt,
	); err != nil {
		return DLQEntry{}, err
	}
	e.TaintedFromExternal = tainted != 0
	if payloadJSON != "" && payloadJSON != "null" {
		_ = json.Unmarshal([]byte(payloadJSON), &e.TriggerPayload)
	}
	_ = json.Unmarshal([]byte(cpJSON), &e.Checkpoints)
	_ = json.Unmarshal([]byte(affectedJSON), &e.AffectedEntityKeys)
	_ = json.Unmarshal([]byte(ledgerJSON), &e.LedgerSnapshot)
	if e.Checkpoints == nil {
		e.Checkpoints = []StepCheckpoint{}
	}
	if e.AffectedEntityKeys == nil {
		e.AffectedEntityKeys = []string{}
	}
	if e.LedgerSnapshot == nil {
		e.LedgerSnapshot = []LedgerRecord{}
	}
	return e, nil
}

const selectDLQCols = `
	id, bot_id, run_id, failed_node_id, error_code, error_message,
	trigger_kind, tainted_from_external, causation_id, correlation_id, hop_count,
	trigger_payload_json, checkpoint_snapshot_json, affected_entity_keys_json, ledger_snapshot_json,
	retry_count, status, created_at`

func (s *Store) GetDLQ(id string) (DLQEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`SELECT `+selectDLQCols+` FROM bot_dlq WHERE id = ?`, id)
	e, err := scanDLQRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return DLQEntry{}, ErrNotFound
	}
	return e, err
}

func (s *Store) ListDLQ(botID, status string) ([]DLQEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT `+selectDLQCols+`
		FROM bot_dlq
		WHERE (? = '' OR bot_id = ?) AND (? = '' OR status = ?)
		ORDER BY created_at DESC
	`, botID, botID, status, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DLQEntry, 0)
	for rows.Next() {
		e, err := scanDLQRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) UpdateDLQStatus(id, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE bot_dlq SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// EnqueueTriggerInbox durably writes an inbound trigger event before acking external connectors.
func (s *Store) EnqueueTriggerInbox(item TriggerInboxItem) (TriggerInboxItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.db == nil {
		return TriggerInboxItem{}, false, errors.New("store closed")
	}
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.CreatedAt == 0 {
		item.CreatedAt = s.now()
	}
	if item.Status == "" {
		item.Status = "pending"
	}
	if strings.TrimSpace(item.DedupeKey) == "" {
		item.DedupeKey = item.ID
	}
	res, err := s.db.Exec(`
		INSERT OR IGNORE INTO bot_trigger_inbox (
			id, connector_id, trigger_kind, target_bot_id, dedupe_key,
			payload_json, causation_id, correlation_id, hop_count,
			tainted_from_external, status, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		item.ID, item.ConnectorID, item.TriggerKind, item.TargetBotID, item.DedupeKey,
		marshalJSON(item.Payload, "null"), item.CausationID, item.CorrelationID, item.HopCount,
		boolToInt(item.TaintedFromExternal), item.Status, item.CreatedAt,
	)
	if err != nil {
		return TriggerInboxItem{}, false, err
	}
	n, _ := res.RowsAffected()
	return item, n > 0, nil
}

// ListPendingTriggerInbox returns unconsumed inbound trigger items ordered oldest-first.
func (s *Store) ListPendingTriggerInbox(limit int) ([]TriggerInboxItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`
		SELECT id, connector_id, trigger_kind, target_bot_id, dedupe_key,
			payload_json, causation_id, correlation_id, hop_count,
			tainted_from_external, status, created_at, consumed_at
		FROM bot_trigger_inbox
		WHERE status = 'pending'
		ORDER BY created_at ASC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TriggerInboxItem, 0)
	for rows.Next() {
		var item TriggerInboxItem
		var payloadJSON string
		var tainted int
		var consumed sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.ConnectorID, &item.TriggerKind, &item.TargetBotID, &item.DedupeKey,
			&payloadJSON, &item.CausationID, &item.CorrelationID, &item.HopCount,
			&tainted, &item.Status, &item.CreatedAt, &consumed,
		); err != nil {
			return nil, err
		}
		item.TaintedFromExternal = tainted != 0
		if payloadJSON != "" && payloadJSON != "null" {
			_ = json.Unmarshal([]byte(payloadJSON), &item.Payload)
		}
		if consumed.Valid {
			v := consumed.Int64
			item.ConsumedAt = &v
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// MarkTriggerInboxConsumed marks an inbound trigger record as consumed.
func (s *Store) MarkTriggerInboxConsumed(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE bot_trigger_inbox SET status = 'consumed', consumed_at = ? WHERE id = ? AND status = 'pending'`, s.now(), id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM bot_trigger_deliveries WHERE inbox_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetTriggerState(key string) (TriggerState, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var st TriggerState
	err := s.db.QueryRow(`SELECT key, last_fire_at, buffer_json, updated_at FROM bot_trigger_state WHERE key = ?`, key).
		Scan(&st.Key, &st.LastFireAt, &st.BufferJSON, &st.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return TriggerState{}, false, nil
	}
	if err != nil {
		return TriggerState{}, false, err
	}
	return st, true, nil
}

func (s *Store) SaveTriggerBuffer(key string, bufferJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveTriggerBuffer(s.db, key, bufferJSON)
}

func (s *Store) saveTriggerBuffer(db sqlExecer, key, bufferJSON string) error {
	_, err := db.Exec(`
		INSERT INTO bot_trigger_state(key, last_fire_at, buffer_json, updated_at)
		VALUES (?, 0, ?, ?)
		ON CONFLICT(key) DO UPDATE SET buffer_json = excluded.buffer_json, updated_at = excluded.updated_at
	`, key, bufferJSON, s.now())
	return err
}

func (s *Store) ListTriggerBuffers(prefix string) ([]TriggerState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT key, last_fire_at, buffer_json, updated_at
		FROM bot_trigger_state
		WHERE buffer_json != '' AND key LIKE ?
	`, prefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TriggerState, 0)
	for rows.Next() {
		var st TriggerState
		if err := rows.Scan(&st.Key, &st.LastFireAt, &st.BufferJSON, &st.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
