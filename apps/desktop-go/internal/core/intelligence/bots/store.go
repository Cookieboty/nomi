package bots

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("bot entity not found")
)

var memStoreSeq atomic.Uint64

// Store persists Bot definitions, durable runs, checkpoints, entity ledgers,
// HITL inbox items, and dead-letter queue snapshots in SQLite WAL.
type Store struct {
	mu     sync.RWMutex
	db     *sql.DB
	file   string
	now    func() int64
	closed bool
}

func sqliteFileURI(file string) string {
	p := filepath.ToSlash(file)
	if len(p) > 1 && p[1] == ':' {
		p = "/" + p
	}
	return "file:" + (&url.URL{Path: p}).EscapedPath()
}

// NewStore opens or initializes userData/bots.db (or an isolated in-memory SQLite DB when dbFile == "").
func NewStore(dbFile string, nowFn func() int64) (*Store, error) {
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	var dsn string
	if dbFile == "" {
		seq := strconv.FormatUint(memStoreSeq.Add(1), 10)
		dsn = "file:bots_mem_" + seq + "?mode=memory&cache=shared&_foreign_keys=on&_txlock=immediate"
	} else {
		if err := os.MkdirAll(filepath.Dir(dbFile), 0o700); err != nil {
			return nil, err
		}
		dsn = sqliteFileURI(dbFile) + "?_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL&_foreign_keys=on&_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := initStoreSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db, file: dbFile, now: nowFn}, nil
}

func initStoreSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS meta (
			k TEXT PRIMARY KEY,
			v TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS bots (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			icon TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			source TEXT NOT NULL DEFAULT 'user',
			version INTEGER NOT NULL DEFAULT 1,
			triggers_json TEXT NOT NULL,
			schedule_policy_json TEXT NOT NULL,
			playbook_json TEXT NOT NULL,
			ledger_schema_json TEXT NOT NULL DEFAULT '',
			capabilities_json TEXT NOT NULL,
			budget_json TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS bot_runs (
			id TEXT PRIMARY KEY,
			bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
			status TEXT NOT NULL,
			trigger_kind TEXT NOT NULL,
			trigger_payload_json TEXT NOT NULL DEFAULT 'null',
			causation_id TEXT NOT NULL DEFAULT '',
			correlation_id TEXT NOT NULL DEFAULT '',
			hop_count INTEGER NOT NULL DEFAULT 0,
			tainted_from_external INTEGER NOT NULL DEFAULT 0,
			usage_json TEXT NOT NULL,
			started_at INTEGER NOT NULL,
			finished_at INTEGER,
			error TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_runs_bot_status ON bot_runs(bot_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_runs_bot_started ON bot_runs(bot_id, started_at DESC)`,
		`CREATE TABLE IF NOT EXISTS bot_step_checkpoints (
			run_id TEXT NOT NULL REFERENCES bot_runs(id) ON DELETE CASCADE,
			node_id TEXT NOT NULL,
			attempt INTEGER NOT NULL DEFAULT 1,
			status TEXT NOT NULL,
			input_json TEXT NOT NULL DEFAULT 'null',
			output_json TEXT NOT NULL DEFAULT 'null',
			selected_ports_json TEXT NOT NULL DEFAULT '[]',
			started_at INTEGER NOT NULL,
			finished_at INTEGER,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			tokens_used INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (run_id, node_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_checkpoints_run_node ON bot_step_checkpoints(run_id, node_id)`,
		`CREATE TABLE IF NOT EXISTS bot_ledger (
			bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
			entity_key TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL DEFAULT '',
			data_json TEXT NOT NULL DEFAULT '{}',
			tags_json TEXT NOT NULL DEFAULT '[]',
			last_run_id TEXT NOT NULL DEFAULT '',
			version INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (bot_id, entity_key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ledger_bot_updated ON bot_ledger(bot_id, updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS bot_hitl_inbox (
			id TEXT PRIMARY KEY,
			bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
			run_id TEXT NOT NULL REFERENCES bot_runs(id) ON DELETE CASCADE,
			node_id TEXT NOT NULL,
			title TEXT NOT NULL,
			target_action TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			provenance_json TEXT NOT NULL,
			impact_diff_json TEXT NOT NULL DEFAULT '{}',
			allowed_actions_json TEXT NOT NULL,
			resolution_json TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			resolved_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_inbox_bot_status ON bot_hitl_inbox(bot_id, status)`,
		`CREATE TABLE IF NOT EXISTS bot_dlq (
			id TEXT PRIMARY KEY,
			bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
			run_id TEXT NOT NULL REFERENCES bot_runs(id) ON DELETE CASCADE,
			failed_node_id TEXT NOT NULL DEFAULT '',
			error_code TEXT NOT NULL DEFAULT '',
			error_message TEXT NOT NULL,
			trigger_kind TEXT NOT NULL DEFAULT '',
			tainted_from_external INTEGER NOT NULL DEFAULT 0,
			causation_id TEXT NOT NULL DEFAULT '',
			correlation_id TEXT NOT NULL DEFAULT '',
			hop_count INTEGER NOT NULL DEFAULT 0,
			trigger_payload_json TEXT NOT NULL DEFAULT 'null',
			checkpoint_snapshot_json TEXT NOT NULL DEFAULT '[]',
			ledger_snapshot_json TEXT NOT NULL DEFAULT '[]',
			retry_count INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_dlq_bot_status ON bot_dlq(bot_id, status)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("init bots schema: %w", err)
		}
	}
	for _, mig := range []string{
		`ALTER TABLE bot_dlq ADD COLUMN trigger_kind TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE bot_dlq ADD COLUMN tainted_from_external INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE bot_dlq ADD COLUMN causation_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE bot_dlq ADD COLUMN correlation_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE bot_dlq ADD COLUMN hop_count INTEGER NOT NULL DEFAULT 0`,
	} {
		_, _ = db.Exec(mig)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO meta(k, v) VALUES ('schema_version', ?)`, strconv.Itoa(SchemaVersion)); err != nil {
		return err
	}
	return initBlackboardSchema(db)
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.db == nil {
		return nil
	}
	s.closed = true
	return s.db.Close()
}

func marshalJSON(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fallback
	}
	return string(b)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpsertBot inserts or updates a BotSpec definition.
func (s *Store) UpsertBot(bot BotSpec) (BotSpec, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return BotSpec{}, errors.New("store closed")
	}
	bot.NormalizeDefaults()
	now := s.now()
	if bot.CreatedAt == 0 {
		bot.CreatedAt = now
	}
	bot.UpdatedAt = now
	if bot.Triggers == nil {
		bot.Triggers = []TriggerSpec{}
	}
	_, err := s.db.Exec(`
		INSERT INTO bots (
			id, name, description, icon, enabled, source, version,
			triggers_json, schedule_policy_json, playbook_json,
			ledger_schema_json, capabilities_json, budget_json,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			description = excluded.description,
			icon = excluded.icon,
			enabled = excluded.enabled,
			source = excluded.source,
			version = excluded.version,
			triggers_json = excluded.triggers_json,
			schedule_policy_json = excluded.schedule_policy_json,
			playbook_json = excluded.playbook_json,
			ledger_schema_json = excluded.ledger_schema_json,
			capabilities_json = excluded.capabilities_json,
			budget_json = excluded.budget_json,
			updated_at = excluded.updated_at
	`,
		bot.ID, bot.Name, bot.Description, bot.Icon, boolToInt(bot.Enabled), bot.Source, bot.Version,
		marshalJSON(bot.Triggers, "[]"),
		marshalJSON(bot.SchedulePolicy, "{}"),
		marshalJSON(bot.Playbook, "{}"),
		string(bot.LedgerSchema),
		marshalJSON(bot.Capabilities, "{}"),
		marshalJSON(bot.Budget, "{}"),
		bot.CreatedAt, bot.UpdatedAt,
	)
	if err != nil {
		return BotSpec{}, err
	}
	return bot, nil
}

func scanBotRow(scan func(dest ...any) error) (BotSpec, error) {
	var b BotSpec
	var enabled int
	var triggersJSON, schedJSON, pbJSON, ledgerSchema, capsJSON, budgetJSON string
	if err := scan(
		&b.ID, &b.Name, &b.Description, &b.Icon, &enabled, &b.Source, &b.Version,
		&triggersJSON, &schedJSON, &pbJSON, &ledgerSchema, &capsJSON, &budgetJSON,
		&b.CreatedAt, &b.UpdatedAt,
	); err != nil {
		return BotSpec{}, err
	}
	b.Enabled = enabled != 0
	_ = json.Unmarshal([]byte(triggersJSON), &b.Triggers)
	_ = json.Unmarshal([]byte(schedJSON), &b.SchedulePolicy)
	_ = json.Unmarshal([]byte(pbJSON), &b.Playbook)
	if ledgerSchema != "" {
		b.LedgerSchema = json.RawMessage(ledgerSchema)
	}
	_ = json.Unmarshal([]byte(capsJSON), &b.Capabilities)
	_ = json.Unmarshal([]byte(budgetJSON), &b.Budget)
	if b.Triggers == nil {
		b.Triggers = []TriggerSpec{}
	}
	b.NormalizeDefaults()
	return b, nil
}

func (s *Store) GetBot(id string) (BotSpec, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`
		SELECT id, name, description, icon, enabled, source, version,
			triggers_json, schedule_policy_json, playbook_json,
			ledger_schema_json, capabilities_json, budget_json,
			created_at, updated_at
		FROM bots WHERE id = ?
	`, id)
	b, err := scanBotRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return BotSpec{}, ErrNotFound
	}
	return b, err
}

func (s *Store) ListBots() ([]BotSpec, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT id, name, description, icon, enabled, source, version,
			triggers_json, schedule_policy_json, playbook_json,
			ledger_schema_json, capabilities_json, budget_json,
			created_at, updated_at
		FROM bots ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BotSpec, 0)
	for rows.Next() {
		b, err := scanBotRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) DeleteBot(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`DELETE FROM bots WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetBotEnabled(id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE bots SET enabled = ?, updated_at = ? WHERE id = ?`, boolToInt(enabled), s.now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateRun persists a new BotRun record.
func (s *Store) CreateRun(run BotRun) (BotRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.StartedAt == 0 {
		run.StartedAt = s.now()
	}
	_, err := s.db.Exec(`
		INSERT INTO bot_runs (
			id, bot_id, status, trigger_kind, trigger_payload_json,
			causation_id, correlation_id, hop_count, tainted_from_external,
			usage_json, started_at, finished_at, error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		run.ID, run.BotID, run.Status, run.TriggerKind, marshalJSON(run.TriggerPayload, "null"),
		run.CausationID, run.CorrelationID, run.HopCount, boolToInt(run.TaintedFromExternal),
		marshalJSON(run.Usage, "{}"), run.StartedAt, run.FinishedAt, run.Error,
	)
	return run, err
}

func (s *Store) UpdateRun(run BotRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`
		UPDATE bot_runs SET
			status = ?, trigger_payload_json = ?, hop_count = ?, tainted_from_external = ?,
			usage_json = ?, finished_at = ?, error = ?
		WHERE id = ? AND (status != 'cancelled' OR ? = 'cancelled')
	`,
		run.Status, marshalJSON(run.TriggerPayload, "null"), run.HopCount, boolToInt(run.TaintedFromExternal),
		marshalJSON(run.Usage, "{}"), run.FinishedAt, run.Error, run.ID, run.Status,
	)
	return err
}

func scanRunRow(scan func(dest ...any) error) (BotRun, error) {
	var r BotRun
	var payloadJSON, usageJSON string
	var tainted int
	var finished sql.NullInt64
	if err := scan(
		&r.ID, &r.BotID, &r.Status, &r.TriggerKind, &payloadJSON,
		&r.CausationID, &r.CorrelationID, &r.HopCount, &tainted,
		&usageJSON, &r.StartedAt, &finished, &r.Error,
	); err != nil {
		return BotRun{}, err
	}
	r.TaintedFromExternal = tainted != 0
	if payloadJSON != "" && payloadJSON != "null" {
		_ = json.Unmarshal([]byte(payloadJSON), &r.TriggerPayload)
	}
	_ = json.Unmarshal([]byte(usageJSON), &r.Usage)
	if finished.Valid {
		v := finished.Int64
		r.FinishedAt = &v
	}
	return r, nil
}

func (s *Store) GetRun(id string) (BotRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`
		SELECT id, bot_id, status, trigger_kind, trigger_payload_json,
			causation_id, correlation_id, hop_count, tainted_from_external,
			usage_json, started_at, finished_at, error
		FROM bot_runs WHERE id = ?
	`, id)
	r, err := scanRunRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return BotRun{}, ErrNotFound
	}
	return r, err
}

func (s *Store) ListRuns(botID string, limit int) ([]BotRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT id, bot_id, status, trigger_kind, trigger_payload_json,
			causation_id, correlation_id, hop_count, tainted_from_external,
			usage_json, started_at, finished_at, error
		FROM bot_runs
		WHERE (? = '' OR bot_id = ?)
		ORDER BY started_at DESC
		LIMIT ?
	`, botID, botID, limit)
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
		SELECT id, bot_id, status, trigger_kind, trigger_payload_json,
			causation_id, correlation_id, hop_count, tainted_from_external,
			usage_json, started_at, finished_at, error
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
	_, err := s.db.Exec(`
		INSERT INTO bot_step_checkpoints (
			run_id, node_id, attempt, status, input_json, output_json,
			selected_ports_json, started_at, finished_at, duration_ms, tokens_used, error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(run_id, node_id) DO UPDATE SET
			attempt = excluded.attempt,
			status = excluded.status,
			input_json = excluded.input_json,
			output_json = excluded.output_json,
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
		marshalJSON(cp.SelectedPorts, "[]"),
		cp.StartedAt, cp.FinishedAt, cp.DurationMs, cp.TokensUsed, cp.Error,
	)
	return err
}

func scanCheckpointRow(scan func(dest ...any) error) (StepCheckpoint, error) {
	var cp StepCheckpoint
	var inJSON, outJSON, portsJSON string
	var finished sql.NullInt64
	if err := scan(
		&cp.RunID, &cp.NodeID, &cp.Attempt, &cp.Status,
		&inJSON, &outJSON, &portsJSON,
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
		SELECT run_id, node_id, attempt, status, input_json, output_json,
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
		SELECT run_id, node_id, attempt, status, input_json, output_json,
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

// UpsertLedger creates or updates a LedgerRecord, incrementing version atomically.
func (s *Store) UpsertLedger(rec LedgerRecord) (LedgerRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var prevVer int
	var createdAt int64
	err := s.db.QueryRow(`SELECT version, created_at FROM bot_ledger WHERE bot_id = ? AND entity_key = ?`, rec.BotID, rec.EntityKey).Scan(&prevVer, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		rec.Version = 1
		rec.CreatedAt = now
	} else if err != nil {
		return LedgerRecord{}, err
	} else {
		rec.Version = prevVer + 1
		rec.CreatedAt = createdAt
	}
	rec.UpdatedAt = now
	if rec.Data == nil {
		rec.Data = map[string]any{}
	}
	if rec.Tags == nil {
		rec.Tags = []string{}
	}
	_, err = s.db.Exec(`
		INSERT INTO bot_ledger (
			bot_id, entity_key, status, title, data_json, tags_json, last_run_id, version, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(bot_id, entity_key) DO UPDATE SET
			status = excluded.status,
			title = excluded.title,
			data_json = excluded.data_json,
			tags_json = excluded.tags_json,
			last_run_id = excluded.last_run_id,
			version = excluded.version,
			updated_at = excluded.updated_at
	`,
		rec.BotID, rec.EntityKey, rec.Status, rec.Title,
		marshalJSON(rec.Data, "{}"), marshalJSON(rec.Tags, "[]"),
		rec.LastRunID, rec.Version, rec.CreatedAt, rec.UpdatedAt,
	)
	return rec, err
}

func scanLedgerRow(scan func(dest ...any) error) (LedgerRecord, error) {
	var rec LedgerRecord
	var dataJSON, tagsJSON string
	if err := scan(
		&rec.BotID, &rec.EntityKey, &rec.Status, &rec.Title,
		&dataJSON, &tagsJSON, &rec.LastRunID, &rec.Version, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return LedgerRecord{}, err
	}
	_ = json.Unmarshal([]byte(dataJSON), &rec.Data)
	_ = json.Unmarshal([]byte(tagsJSON), &rec.Tags)
	if rec.Data == nil {
		rec.Data = map[string]any{}
	}
	if rec.Tags == nil {
		rec.Tags = []string{}
	}
	return rec, nil
}

func (s *Store) GetLedger(botID, entityKey string) (LedgerRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`
		SELECT bot_id, entity_key, status, title, data_json, tags_json, last_run_id, version, created_at, updated_at
		FROM bot_ledger WHERE bot_id = ? AND entity_key = ?
	`, botID, entityKey)
	rec, err := scanLedgerRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return LedgerRecord{}, ErrNotFound
	}
	return rec, err
}

func (s *Store) QueryLedger(botID, status, tag string, limit int) ([]LedgerRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 200
	}
	query := `
		SELECT bot_id, entity_key, status, title, data_json, tags_json, last_run_id, version, created_at, updated_at
		FROM bot_ledger
		WHERE bot_id = ? AND (? = '' OR status = ?)
		ORDER BY updated_at DESC`
	args := []any{botID, status, status}
	if tag == "" {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LedgerRecord, 0)
	for rows.Next() {
		rec, err := scanLedgerRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		if tag != "" {
			matched := false
			for _, t := range rec.Tags {
				if t == tag {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, rec)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

func (s *Store) DeleteLedger(botID, entityKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`DELETE FROM bot_ledger WHERE bot_id = ? AND entity_key = ?`, botID, entityKey)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateInboxItem(item HITLInboxItem) (HITLInboxItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if item.CreatedAt == 0 {
		item.CreatedAt = s.now()
	}
	if item.Status == "" {
		item.Status = HITLPending
	}
	_, err := s.db.Exec(`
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
			trigger_payload_json, checkpoint_snapshot_json, ledger_snapshot_json,
			retry_count, status, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		entry.ID, entry.BotID, entry.RunID, entry.FailedNodeID, entry.ErrorCode, entry.ErrorMessage,
		entry.TriggerKind, boolToInt(entry.TaintedFromExternal), entry.CausationID, entry.CorrelationID, entry.HopCount,
		marshalJSON(entry.TriggerPayload, "null"),
		marshalJSON(entry.Checkpoints, "[]"),
		marshalJSON(entry.LedgerSnapshot, "[]"),
		entry.RetryCount, entry.Status, entry.CreatedAt,
	)
	return entry, err
}

func scanDLQRow(scan func(dest ...any) error) (DLQEntry, error) {
	var e DLQEntry
	var tainted int
	var payloadJSON, cpJSON, ledgerJSON string
	if err := scan(
		&e.ID, &e.BotID, &e.RunID, &e.FailedNodeID, &e.ErrorCode, &e.ErrorMessage,
		&e.TriggerKind, &tainted, &e.CausationID, &e.CorrelationID, &e.HopCount,
		&payloadJSON, &cpJSON, &ledgerJSON, &e.RetryCount, &e.Status, &e.CreatedAt,
	); err != nil {
		return DLQEntry{}, err
	}
	e.TaintedFromExternal = tainted != 0
	if payloadJSON != "" && payloadJSON != "null" {
		_ = json.Unmarshal([]byte(payloadJSON), &e.TriggerPayload)
	}
	_ = json.Unmarshal([]byte(cpJSON), &e.Checkpoints)
	_ = json.Unmarshal([]byte(ledgerJSON), &e.LedgerSnapshot)
	if e.Checkpoints == nil {
		e.Checkpoints = []StepCheckpoint{}
	}
	if e.LedgerSnapshot == nil {
		e.LedgerSnapshot = []LedgerRecord{}
	}
	return e, nil
}

func (s *Store) GetDLQ(id string) (DLQEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`
		SELECT id, bot_id, run_id, failed_node_id, error_code, error_message,
			trigger_kind, tainted_from_external, causation_id, correlation_id, hop_count,
			trigger_payload_json, checkpoint_snapshot_json, ledger_snapshot_json,
			retry_count, status, created_at
		FROM bot_dlq WHERE id = ?
	`, id)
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
		SELECT id, bot_id, run_id, failed_node_id, error_code, error_message,
			trigger_kind, tainted_from_external, causation_id, correlation_id, hop_count,
			trigger_payload_json, checkpoint_snapshot_json, ledger_snapshot_json,
			retry_count, status, created_at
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
