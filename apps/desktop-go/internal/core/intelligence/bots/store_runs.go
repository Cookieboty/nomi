package bots

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// CreateRun persists a new BotRun record (with optional immutable PlaybookSnapshot).
func (s *Store) CreateRun(run BotRun) (BotRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.insertRun(s.db, run)
}

type sqlExecer interface {
	Exec(string, ...any) (sql.Result, error)
}

func (s *Store) insertRun(db sqlExecer, run BotRun) (BotRun, error) {
	if run.StartedAt == 0 {
		run.StartedAt = s.now()
	}
	snapJSON := ""
	if run.PlaybookSnapshot != nil {
		snapJSON = marshalJSON(run.PlaybookSnapshot, "")
	}
	_, err := db.Exec(`
		INSERT INTO bot_runs (
			id, bot_id, status, trigger_kind, trigger_payload_json,
			causation_id, correlation_id, hop_count, tainted_from_external,
			usage_json, playbook_snapshot_json, lease_owner, lease_expires,
			started_at, finished_at, error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		run.ID, run.BotID, run.Status, run.TriggerKind, marshalJSON(run.TriggerPayload, "null"),
		run.CausationID, run.CorrelationID, run.HopCount, boolToInt(run.TaintedFromExternal),
		marshalJSON(run.Usage, "{}"), snapJSON, run.LeaseOwner, run.LeaseExpires,
		run.StartedAt, run.FinishedAt, run.Error,
	)
	return run, err
}

func (s *Store) UpdateRun(run BotRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`
		UPDATE bot_runs SET
			status = ?, trigger_payload_json = ?, hop_count = ?, tainted_from_external = ?,
			usage_json = ?, finished_at = ?, error = ?
		WHERE id = ?
		  AND (status != 'cancelled' OR ? = 'cancelled')
		  AND (lease_owner = '' OR lease_owner = ?)
	`,
		run.Status, marshalJSON(run.TriggerPayload, "null"), run.HopCount, boolToInt(run.TaintedFromExternal),
		marshalJSON(run.Usage, "{}"), run.FinishedAt, run.Error,
		run.ID, run.Status, run.LeaseOwner,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 && run.LeaseOwner != "" {
		// Check whether the failure came from a lost lease vs cancelled run.
		var curStatus, curOwner string
		if qerr := s.db.QueryRow(`SELECT status, lease_owner FROM bot_runs WHERE id = ?`, run.ID).Scan(&curStatus, &curOwner); qerr == nil {
			if curOwner != "" && curOwner != run.LeaseOwner {
				return ErrLeaseLost
			}
		}
	}
	return nil
}

// CancelRun atomically cancels a non-terminal run regardless of lease ownership,
// clears any active lease, and finalizes running/waiting_approval checkpoints.
func (s *Store) CancelRun(runID, errMsg string, finishedAt int64) (BotRun, error) {
	return s.cancelRun(runID, errMsg, finishedAt, false)
}

func (s *Store) cancelRun(runID, errMsg string, finishedAt int64, onlyActive bool) (BotRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return BotRun{}, err
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRow(`SELECT `+selectRunCols+` FROM bot_runs WHERE id = ?`, runID)
	run, err := scanRunRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return BotRun{}, ErrNotFound
	}
	if err != nil {
		return BotRun{}, err
	}
	switch run.Status {
	case RunCompleted, RunFailed, RunDeadLettered, RunCancelled:
		return run, fmt.Errorf("run %s is already terminal (%s)", runID, run.Status)
	}
	// Sidebar snapshots can be stale by the time the user clicks Stop.
	if onlyActive {
		if run.Status != RunRunning && run.Status != RunQueued {
			return run, ErrRunSelection
		}
		var other bool
		err = tx.QueryRow(`
			SELECT EXISTS(SELECT 1 FROM bot_runs WHERE bot_id = ? AND id <> ? AND status IN (?, ?))
		`, run.BotID, runID, RunRunning, RunQueued).Scan(&other)
		if err != nil {
			return BotRun{}, err
		}
		if other {
			return run, ErrRunSelection
		}
	}
	res, err := tx.Exec(`
		UPDATE bot_runs
		SET status = ?, finished_at = ?, error = ?, lease_owner = '', lease_expires = 0
		WHERE id = ? AND status NOT IN (?, ?, ?, ?)
	`, RunCancelled, finishedAt, errMsg, runID,
		RunCompleted, RunFailed, RunDeadLettered, RunCancelled,
	)
	if err != nil {
		return BotRun{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		row = tx.QueryRow(`SELECT `+selectRunCols+` FROM bot_runs WHERE id = ?`, runID)
		cur, qerr := scanRunRow(row.Scan)
		if qerr != nil {
			return BotRun{}, qerr
		}
		return cur, fmt.Errorf("run %s is already terminal (%s)", runID, cur.Status)
	}
	if _, err := tx.Exec(`
		UPDATE bot_step_checkpoints
		SET status = ?, finished_at = ?, error = ?
		WHERE run_id = ? AND status IN (?, ?)
	`, StepFailed, finishedAt, errMsg, runID, StepRunning, StepWaitingApproval); err != nil {
		return BotRun{}, err
	}
	if err := tx.Commit(); err != nil {
		return BotRun{}, err
	}
	run.Status = RunCancelled
	run.FinishedAt = &finishedAt
	run.Error = errMsg
	run.LeaseOwner = ""
	run.LeaseExpires = 0
	return run, nil
}

// ClaimRunLease atomically claims an execution lease when unowned or expired.
func (s *Store) ClaimRunLease(runID, owner string, ttlMs int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ttlMs <= 0 {
		ttlMs = 30_000
	}
	now := s.now()
	res, err := s.db.Exec(`
		UPDATE bot_runs
		SET lease_owner = ?, lease_expires = ?
		WHERE id = ?
		  AND status NOT IN (?, ?, ?, ?)
		  AND (lease_owner = '' OR lease_owner = ? OR lease_expires <= ?)
	`, owner, now+ttlMs, runID,
		RunCompleted, RunFailed, RunCancelled, RunDeadLettered,
		owner, now,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RenewRunLease extends lease_expires only if owner still holds the lease.
func (s *Store) RenewRunLease(runID, owner string, ttlMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ttlMs <= 0 {
		ttlMs = 30_000
	}
	res, err := s.db.Exec(`
		UPDATE bot_runs SET lease_expires = ? WHERE id = ? AND lease_owner = ?
	`, s.now()+ttlMs, runID, owner)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrLeaseLost
	}
	return nil
}

// ReleaseRunLease clears lease_owner if held by owner.
func (s *Store) ReleaseRunLease(runID, owner string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.db == nil {
		return
	}
	_, _ = s.db.Exec(`UPDATE bot_runs SET lease_owner = '', lease_expires = 0 WHERE id = ? AND lease_owner = ?`, runID, owner)
}

func scanRunRow(scan func(dest ...any) error) (BotRun, error) {
	var r BotRun
	var payloadJSON, usageJSON, snapJSON string
	var tainted int
	var finished sql.NullInt64
	if err := scan(
		&r.ID, &r.BotID, &r.Status, &r.TriggerKind, &payloadJSON,
		&r.CausationID, &r.CorrelationID, &r.HopCount, &tainted,
		&usageJSON, &snapJSON, &r.LeaseOwner, &r.LeaseExpires,
		&r.StartedAt, &finished, &r.Error,
	); err != nil {
		return BotRun{}, err
	}
	r.TaintedFromExternal = tainted != 0
	if payloadJSON != "" && payloadJSON != "null" {
		_ = json.Unmarshal([]byte(payloadJSON), &r.TriggerPayload)
	}
	_ = json.Unmarshal([]byte(usageJSON), &r.Usage)
	if snapJSON != "" && snapJSON != "null" {
		var snap PlaybookSnapshot
		if json.Unmarshal([]byte(snapJSON), &snap) == nil {
			r.PlaybookSnapshot = &snap
			r.WorkflowID, r.WorkflowName = snap.WorkflowID, snap.WorkflowName
		}
	}
	if finished.Valid {
		v := finished.Int64
		r.FinishedAt = &v
	}
	return r, nil
}

const selectRunCols = `
	id, bot_id, status, trigger_kind, trigger_payload_json,
	causation_id, correlation_id, hop_count, tainted_from_external,
	usage_json, playbook_snapshot_json, lease_owner, lease_expires,
	started_at, finished_at, error`

func (s *Store) GetRun(id string) (BotRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getRunLocked(id)
}

func (s *Store) getRunLocked(id string) (BotRun, error) {
	row := s.db.QueryRow(`SELECT `+selectRunCols+` FROM bot_runs WHERE id = ?`, id)
	r, err := scanRunRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return BotRun{}, ErrNotFound
	}
	return r, err
}

// ActiveRuns is independent of the history limit and omits payloads and snapshots.
func (s *Store) ActiveRuns() ([]RunUpdatedEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT id, bot_id, status FROM bot_runs WHERE status IN (?, ?)`, RunRunning, RunQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RunUpdatedEvent
	for rows.Next() {
		var r RunUpdatedEvent
		if err := rows.Scan(&r.ID, &r.BotID, &r.Status); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListRuns(botID string, limit int) ([]BotRun, error) {
	return s.listRuns(botID, limit, false)
}

func (s *Store) listRuns(botID string, limit int, includeActive bool) ([]BotRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	query := `SELECT ` + selectRunCols + ` FROM bot_runs WHERE (? = '' OR bot_id = ?) ORDER BY started_at DESC LIMIT ?`
	args := []any{botID, botID, limit}
	// The per-bot run picker must also show older runs still executing or queued.
	if includeActive && botID != "" {
		query = `SELECT ` + selectRunCols + ` FROM bot_runs
			WHERE bot_id = ? AND (status IN (?, ?) OR id IN (
				SELECT id FROM bot_runs WHERE bot_id = ? ORDER BY started_at DESC LIMIT ?
			)) ORDER BY started_at DESC`
		args = []any{botID, RunRunning, RunQueued, botID, limit}
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BotRun, 0)
	for rows.Next() {
		r, err := scanRunRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListRunsByStatus(status string) ([]BotRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT `+selectRunCols+`
		FROM bot_runs WHERE status = ? ORDER BY started_at ASC
	`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BotRun, 0)
	for rows.Next() {
		r, err := scanRunRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DailyUsage(botID string, sinceMs int64) (RunUsage, error) {
	return s.DailyUsageExcluding(botID, "", sinceMs)
}

func (s *Store) DailyUsageExcluding(botID, excludeRunID string, sinceMs int64) (RunUsage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT usage_json FROM bot_runs WHERE bot_id = ? AND id != ? AND started_at >= ?`, botID, excludeRunID, sinceMs)
	if err != nil {
		return RunUsage{}, err
	}
	defer rows.Close()
	var total RunUsage
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return RunUsage{}, err
		}
		var u RunUsage
		if json.Unmarshal([]byte(raw), &u) == nil {
			total.InputTokens += u.InputTokens
			total.OutputTokens += u.OutputTokens
			total.TotalTokens += u.TotalTokens
			total.CostUsd += u.CostUsd
		}
	}
	return total, rows.Err()
}

func (s *Store) UpsertCheckpoint(cp StepCheckpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cp.Attempt <= 0 {
		cp.Attempt = 1
	}
	if cp.StartedAt == 0 {
		cp.StartedAt = s.now()
	}
	// Test cancellation in the write itself. A worker may have checked the run
	// before CancelRun finalized the checkpoints. Still allow failure cleanup.
	res, err := s.db.Exec(`
		INSERT INTO bot_step_checkpoints (
			run_id, node_id, attempt, status, input_json, output_json, trace_json,
			selected_ports_json, started_at, finished_at, duration_ms, tokens_used, error
		) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE ? = ? OR NOT EXISTS (SELECT 1 FROM bot_runs WHERE id = ? AND status = ?)
		ON CONFLICT(run_id, node_id) DO UPDATE SET
			resume_inbox_id = '',
			attempt = excluded.attempt,
			status = excluded.status,
			input_json = excluded.input_json,
			output_json = excluded.output_json,
			trace_json = excluded.trace_json,
			selected_ports_json = excluded.selected_ports_json,
			started_at = excluded.started_at,
			finished_at = excluded.finished_at,
			duration_ms = excluded.duration_ms,
			tokens_used = excluded.tokens_used,
			error = excluded.error
	`,
		cp.RunID, cp.NodeID, cp.Attempt, cp.Status,
		marshalJSON(cp.Input, "null"),
		marshalJSON(cp.Output, "null"),
		marshalJSON(cp.Trace, "[]"),
		marshalJSON(cp.SelectedPorts, "[]"),
		cp.StartedAt, cp.FinishedAt, cp.DurationMs, cp.TokensUsed, cp.Error,
		cp.Status, StepFailed, cp.RunID, RunCancelled,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return context.Canceled
	}
	return err
}

func scanCheckpointRow(scan func(dest ...any) error) (StepCheckpoint, error) {
	var cp StepCheckpoint
	var inJSON, outJSON, traceJSON, portsJSON string
	var finished sql.NullInt64
	if err := scan(
		&cp.RunID, &cp.NodeID, &cp.Attempt, &cp.Status,
		&inJSON, &outJSON, &traceJSON, &portsJSON,
		&cp.StartedAt, &finished, &cp.DurationMs, &cp.TokensUsed, &cp.Error,
	); err != nil {
		return StepCheckpoint{}, err
	}
	if inJSON != "" && inJSON != "null" {
		_ = json.Unmarshal([]byte(inJSON), &cp.Input)
	}
	if outJSON != "" && outJSON != "null" {
		_ = json.Unmarshal([]byte(outJSON), &cp.Output)
	}
	if traceJSON != "" && traceJSON != "null" && traceJSON != "[]" {
		_ = json.Unmarshal([]byte(traceJSON), &cp.Trace)
	}
	_ = json.Unmarshal([]byte(portsJSON), &cp.SelectedPorts)
	if finished.Valid {
		v := finished.Int64
		cp.FinishedAt = &v
	}
	return cp, nil
}

func (s *Store) GetCheckpoint(runID, nodeID string) (StepCheckpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`
		SELECT run_id, node_id, attempt, status, input_json, output_json, trace_json,
			selected_ports_json, started_at, finished_at, duration_ms, tokens_used, error
		FROM bot_step_checkpoints WHERE run_id = ? AND node_id = ?
	`, runID, nodeID)
	cp, err := scanCheckpointRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return StepCheckpoint{}, ErrNotFound
	}
	return cp, err
}

func (s *Store) ListCheckpoints(runID string) ([]StepCheckpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT run_id, node_id, attempt, status, input_json, output_json, trace_json,
			selected_ports_json, started_at, finished_at, duration_ms, tokens_used, error
		FROM bot_step_checkpoints WHERE run_id = ? ORDER BY started_at ASC, node_id ASC
	`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StepCheckpoint, 0)
	for rows.Next() {
		cp, err := scanCheckpointRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, cp)
	}
	return out, rows.Err()
}

// UpdateRunningCheckpointTrace persists live trace updates on an active running checkpoint
// without disturbing status, timing, or input/output columns.
func (s *Store) UpdateRunningCheckpointTrace(runID, nodeID, leaseOwner string, trace []map[string]any) error {
	if runID == "" || nodeID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.db == nil {
		return nil
	}
	_, err := s.db.Exec(`
		UPDATE bot_step_checkpoints
		SET trace_json = ?
		WHERE run_id = ? AND node_id = ? AND status = 'running'
		  AND EXISTS (
			SELECT 1 FROM bot_runs
			WHERE id = ? AND status = 'running' AND (? = '' OR lease_owner = '' OR lease_owner = ?)
		  )
	`, marshalJSON(trace, "[]"), runID, nodeID, runID, leaseOwner, leaseOwner)
	return err
}

// ListCheckpointTimings loads lightweight timing columns for multiple runs in batched SQL queries.
func (s *Store) ListCheckpointTimings(runIDs []string) (map[string][]StepCheckpoint, error) {
	out := make(map[string][]StepCheckpoint, len(runIDs))
	if len(runIDs) == 0 {
		return out, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	const chunkSize = 200
	for start := 0; start < len(runIDs); start += chunkSize {
		end := min(start+chunkSize, len(runIDs))
		chunk := runIDs[start:end]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := s.db.Query(`
			SELECT run_id, node_id, status, started_at, duration_ms
			FROM bot_step_checkpoints
			WHERE run_id IN (`+placeholders+`)
		`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var cp StepCheckpoint
			if err := rows.Scan(&cp.RunID, &cp.NodeID, &cp.Status, &cp.StartedAt, &cp.DurationMs); err != nil {
				_ = rows.Close()
				return nil, err
			}
			out[cp.RunID] = append(out[cp.RunID], cp)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}
