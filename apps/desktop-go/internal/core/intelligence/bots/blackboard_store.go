package bots

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

func initBlackboardSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS blackboards (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			scope TEXT NOT NULL DEFAULT 'global',
			schema_json TEXT NOT NULL DEFAULT '',
			acl_json TEXT NOT NULL DEFAULT '{}',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS blackboard_entries (
			board_id TEXT NOT NULL REFERENCES blackboards(id) ON DELETE CASCADE,
			key TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'state',
			value_json TEXT NOT NULL DEFAULT 'null',
			version INTEGER NOT NULL DEFAULT 1,
			author_bot_id TEXT NOT NULL DEFAULT '',
			author_run_id TEXT NOT NULL DEFAULT '',
			causation_id TEXT NOT NULL DEFAULT '',
			hop_count INTEGER NOT NULL DEFAULT 0,
			tainted INTEGER NOT NULL DEFAULT 0,
			tags_json TEXT NOT NULL DEFAULT '[]',
			expires_at INTEGER,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (board_id, key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bb_entries_board_updated ON blackboard_entries(board_id, updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS blackboard_revisions (
			id TEXT PRIMARY KEY,
			board_id TEXT NOT NULL REFERENCES blackboards(id) ON DELETE CASCADE,
			key TEXT NOT NULL,
			prev_version INTEGER NOT NULL DEFAULT 0,
			new_version INTEGER NOT NULL DEFAULT 1,
			value_json TEXT NOT NULL DEFAULT 'null',
			author_type TEXT NOT NULL,
			author_id TEXT NOT NULL,
			run_id TEXT NOT NULL DEFAULT '',
			reason TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bb_rev_board_key ON blackboard_revisions(board_id, key, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS blackboard_leases (
			board_id TEXT NOT NULL REFERENCES blackboards(id) ON DELETE CASCADE,
			key TEXT NOT NULL,
			bot_id TEXT NOT NULL,
			run_id TEXT NOT NULL,
			token TEXT NOT NULL,
			expires_at INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (board_id, key)
		)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("init blackboard schema: %w", err)
		}
	}
	return nil
}

func (s *Store) UpsertBlackboard(b Blackboard) (Blackboard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.Scope == "" {
		b.Scope = "global"
	}
	now := s.now()
	if b.CreatedAt == 0 {
		b.CreatedAt = now
	}
	b.UpdatedAt = now
	_, err := s.db.Exec(`
		INSERT INTO blackboards (id, name, description, scope, schema_json, acl_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			description = excluded.description,
			scope = excluded.scope,
			schema_json = excluded.schema_json,
			acl_json = excluded.acl_json,
			updated_at = excluded.updated_at
	`, b.ID, b.Name, b.Description, b.Scope, string(b.Schema), marshalJSON(b.ACL, "{}"), b.CreatedAt, b.UpdatedAt)
	return b, err
}

func scanBlackboardRow(scan func(dest ...any) error) (Blackboard, error) {
	var b Blackboard
	var schemaJSON, aclJSON string
	if err := scan(&b.ID, &b.Name, &b.Description, &b.Scope, &schemaJSON, &aclJSON, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return Blackboard{}, err
	}
	if schemaJSON != "" {
		b.Schema = json.RawMessage(schemaJSON)
	}
	_ = json.Unmarshal([]byte(aclJSON), &b.ACL)
	return b, nil
}

func (s *Store) GetBlackboard(id string) (Blackboard, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`SELECT id, name, description, scope, schema_json, acl_json, created_at, updated_at FROM blackboards WHERE id = ?`, id)
	b, err := scanBlackboardRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Blackboard{}, ErrNotFound
	}
	return b, err
}

func (s *Store) ListBlackboards() ([]Blackboard, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT id, name, description, scope, schema_json, acl_json, created_at, updated_at FROM blackboards ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Blackboard, 0)
	for rows.Next() {
		b, err := scanBlackboardRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) DeleteBlackboard(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`DELETE FROM blackboards WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// PutBlackboardEntry atomically inserts or updates an entry with optional CAS expectedVersion check,
// and records an immutable revision in blackboard_revisions.
func (s *Store) PutBlackboardEntry(entry BlackboardEntry, expectedVersion *int, authorType, authorID, reason string) (BlackboardEntry, bool, error) {
	return s.PutBlackboardEntryWithLease(entry, expectedVersion, authorType, authorID, reason, "")
}

// PutBlackboardEntryWithLease adds lease fencing for bot writes when an active lease exists.
func (s *Store) PutBlackboardEntryWithLease(entry BlackboardEntry, expectedVersion *int, authorType, authorID, reason, leaseToken string) (BlackboardEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(entry.Key) == "" {
		return BlackboardEntry{}, false, fmt.Errorf("blackboard entry key required")
	}
	if entry.Kind == "" {
		entry.Kind = BlackboardKindState
	}
	if entry.Tags == nil {
		entry.Tags = []string{}
	}
	now := s.now()
	entry.UpdatedAt = now

	tx, err := s.db.Begin()
	if err != nil {
		return BlackboardEntry{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	if authorType == "bot" {
		var holderBot, holderRun, holderTok string
		lerr := tx.QueryRow(`
			SELECT bot_id, run_id, token FROM blackboard_leases
			WHERE board_id = ? AND key = ? AND expires_at > ?
		`, entry.BoardID, entry.Key, now).Scan(&holderBot, &holderRun, &holderTok)
		if lerr == nil {
			if leaseToken != "" {
				if leaseToken != holderTok {
					return BlackboardEntry{}, false, fmt.Errorf("%w: lease token mismatch (held by bot %s)", ErrLeaseHeld, holderBot)
				}
			} else if entry.AuthorBotID != holderBot || (entry.AuthorRunID != "" && holderRun != "" && entry.AuthorRunID != holderRun) {
				return BlackboardEntry{}, false, fmt.Errorf("%w: key %s leased by bot %s run %s", ErrLeaseHeld, entry.Key, holderBot, holderRun)
			}
		} else if !errors.Is(lerr, sql.ErrNoRows) {
			return BlackboardEntry{}, false, lerr
		}
	}

	var prevVer int
	err = tx.QueryRow(`SELECT version FROM blackboard_entries WHERE board_id = ? AND key = ?`, entry.BoardID, entry.Key).Scan(&prevVer)
	isCreated := false
	if errors.Is(err, sql.ErrNoRows) {
		isCreated = true
		if expectedVersion != nil && *expectedVersion != 0 {
			return BlackboardEntry{}, false, fmt.Errorf("%w: entry does not exist (expected version %d)", ErrVersionConflict, *expectedVersion)
		}
		var maxHistVer int
		_ = tx.QueryRow(`SELECT COALESCE(MAX(new_version), 0) FROM blackboard_revisions WHERE board_id = ? AND key = ?`, entry.BoardID, entry.Key).Scan(&maxHistVer)
		prevVer = maxHistVer
		entry.Version = prevVer + 1
	} else if err != nil {
		return BlackboardEntry{}, false, err
	} else {
		if expectedVersion != nil && *expectedVersion != prevVer {
			return BlackboardEntry{}, false, fmt.Errorf("%w: expected version %d, current %d", ErrVersionConflict, *expectedVersion, prevVer)
		}
		entry.Version = prevVer + 1
	}

	valJSON := marshalJSON(entry.Value, "null")
	_, err = tx.Exec(`
		INSERT INTO blackboard_entries (
			board_id, key, kind, value_json, version, author_bot_id, author_run_id,
			causation_id, hop_count, tainted, tags_json, expires_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(board_id, key) DO UPDATE SET
			kind = excluded.kind,
			value_json = excluded.value_json,
			version = excluded.version,
			author_bot_id = excluded.author_bot_id,
			author_run_id = excluded.author_run_id,
			causation_id = excluded.causation_id,
			hop_count = excluded.hop_count,
			tainted = excluded.tainted,
			tags_json = excluded.tags_json,
			expires_at = excluded.expires_at,
			updated_at = excluded.updated_at
	`,
		entry.BoardID, entry.Key, entry.Kind, valJSON, entry.Version,
		entry.AuthorBotID, entry.AuthorRunID, entry.CausationID, entry.HopCount,
		boolToInt(entry.Tainted), marshalJSON(entry.Tags, "[]"), entry.ExpiresAt, entry.UpdatedAt,
	)
	if err != nil {
		return BlackboardEntry{}, false, err
	}

	_, err = tx.Exec(`
		INSERT INTO blackboard_revisions (
			id, board_id, key, prev_version, new_version, value_json,
			author_type, author_id, run_id, reason, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		uuid.NewString(), entry.BoardID, entry.Key, prevVer, entry.Version, valJSON,
		authorType, authorID, entry.AuthorRunID, reason, now,
	)
	if err != nil {
		return BlackboardEntry{}, false, err
	}

	if err := tx.Commit(); err != nil {
		return BlackboardEntry{}, false, err
	}
	return entry, isCreated, nil
}

func scanBBEntryRow(scan func(dest ...any) error) (BlackboardEntry, error) {
	var e BlackboardEntry
	var valJSON, tagsJSON string
	var tainted int
	var exp sql.NullInt64
	if err := scan(
		&e.BoardID, &e.Key, &e.Kind, &valJSON, &e.Version,
		&e.AuthorBotID, &e.AuthorRunID, &e.CausationID, &e.HopCount,
		&tainted, &tagsJSON, &exp, &e.UpdatedAt,
	); err != nil {
		return BlackboardEntry{}, err
	}
	e.Tainted = tainted != 0
	if valJSON != "" && valJSON != "null" {
		_ = json.Unmarshal([]byte(valJSON), &e.Value)
	}
	_ = json.Unmarshal([]byte(tagsJSON), &e.Tags)
	if e.Tags == nil {
		e.Tags = []string{}
	}
	if exp.Valid {
		v := exp.Int64
		e.ExpiresAt = &v
	}
	return e, nil
}

func (s *Store) GetBlackboardEntry(boardID, key string) (BlackboardEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(`
		SELECT board_id, key, kind, value_json, version, author_bot_id, author_run_id,
			causation_id, hop_count, tainted, tags_json, expires_at, updated_at
		FROM blackboard_entries WHERE board_id = ? AND key = ?
	`, boardID, key)
	e, err := scanBBEntryRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return BlackboardEntry{}, ErrNotFound
	}
	if err != nil {
		return BlackboardEntry{}, err
	}
	if e.ExpiresAt != nil && *e.ExpiresAt <= s.now() {
		return BlackboardEntry{}, ErrNotFound
	}
	return e, nil
}

func escapeSQLiteLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func (s *Store) ListBlackboardEntries(boardID, prefix, kind string, limit int) ([]BlackboardEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 200
	}
	likePat := ""
	if prefix != "" {
		likePat = escapeSQLiteLike(prefix) + "%"
	}
	rows, err := s.db.Query(`
		SELECT board_id, key, kind, value_json, version, author_bot_id, author_run_id,
			causation_id, hop_count, tainted, tags_json, expires_at, updated_at
		FROM blackboard_entries
		WHERE board_id = ?
			AND (? = '' OR kind = ?)
			AND (? = '' OR key LIKE ? ESCAPE '\')
			AND (expires_at IS NULL OR expires_at > ?)
		ORDER BY updated_at DESC
		LIMIT ?
	`, boardID, kind, kind, likePat, likePat, s.now(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BlackboardEntry, 0)
	for rows.Next() {
		e, err := scanBBEntryRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) DeleteBlackboardEntry(boardID, key string) error {
	return s.DeleteBlackboardEntryWithActor(boardID, key, "user", "user", "", "", "deleted")
}

func (s *Store) DeleteBlackboardEntryWithActor(boardID, key, authorType, authorID, runID, leaseToken, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if authorType == "bot" {
		var holderBot, holderRun, holderTok string
		lerr := tx.QueryRow(`
			SELECT bot_id, run_id, token FROM blackboard_leases
			WHERE board_id = ? AND key = ? AND expires_at > ?
		`, boardID, key, now).Scan(&holderBot, &holderRun, &holderTok)
		if lerr == nil {
			if leaseToken != "" {
				if leaseToken != holderTok {
					return fmt.Errorf("%w: lease token mismatch (held by bot %s)", ErrLeaseHeld, holderBot)
				}
			} else if authorID != holderBot || (runID != "" && holderRun != "" && runID != holderRun) {
				return fmt.Errorf("%w: key %s leased by bot %s run %s", ErrLeaseHeld, key, holderBot, holderRun)
			}
		} else if !errors.Is(lerr, sql.ErrNoRows) {
			return lerr
		}
	}

	var prevVer int
	err = tx.QueryRow(`SELECT version FROM blackboard_entries WHERE board_id = ? AND key = ?`, boardID, key).Scan(&prevVer)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	if _, err := tx.Exec(`DELETE FROM blackboard_entries WHERE board_id = ? AND key = ?`, boardID, key); err != nil {
		return err
	}
	if reason == "" {
		reason = "deleted"
	}
	if _, err := tx.Exec(`
		INSERT INTO blackboard_revisions (
			id, board_id, key, prev_version, new_version, value_json,
			author_type, author_id, run_id, reason, created_at
		) VALUES (?, ?, ?, ?, ?, 'null', ?, ?, ?, ?, ?)
	`, uuid.NewString(), boardID, key, prevVer, prevVer+1, authorType, authorID, runID, reason, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListBlackboardRevisions(boardID, key string, limit int) ([]BlackboardRevision, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, board_id, key, prev_version, new_version, value_json,
			author_type, author_id, run_id, reason, created_at
		FROM blackboard_revisions
		WHERE board_id = ? AND (? = '' OR key = ?)
		ORDER BY created_at DESC, rowid DESC
		LIMIT ?
	`, boardID, key, key, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BlackboardRevision, 0)
	for rows.Next() {
		var r BlackboardRevision
		var valJSON string
		if err := rows.Scan(&r.ID, &r.BoardID, &r.Key, &r.PrevVersion, &r.NewVersion, &valJSON, &r.AuthorType, &r.AuthorID, &r.RunID, &r.Reason, &r.CreatedAt); err != nil {
			return nil, err
		}
		if valJSON != "" && valJSON != "null" {
			_ = json.Unmarshal([]byte(valJSON), &r.Value)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClaimBlackboardLease atomically acquires an exclusive lease on (boardID, key) if unheld or expired.
func (s *Store) ClaimBlackboardLease(boardID, key, botID, runID string, ttlMs int64) (BlackboardLease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ttlMs <= 0 {
		ttlMs = 60_000
	}
	now := s.now()
	tx, err := s.db.Begin()
	if err != nil {
		return BlackboardLease{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.Exec(`DELETE FROM blackboard_leases WHERE board_id = ? AND key = ? AND expires_at <= ?`, boardID, key, now)

	var holderBot, holderRun string
	var exp int64
	err = tx.QueryRow(`SELECT bot_id, run_id, expires_at FROM blackboard_leases WHERE board_id = ? AND key = ?`, boardID, key).Scan(&holderBot, &holderRun, &exp)
	if err == nil {
		return BlackboardLease{}, fmt.Errorf("%w: held by bot %s run %s until %d", ErrLeaseHeld, holderBot, holderRun, exp)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return BlackboardLease{}, err
	}

	lease := BlackboardLease{
		BoardID:   boardID,
		Key:       key,
		BotID:     botID,
		RunID:     runID,
		Token:     uuid.NewString(),
		ExpiresAt: now + ttlMs,
		CreatedAt: now,
	}
	_, err = tx.Exec(`
		INSERT INTO blackboard_leases (board_id, key, bot_id, run_id, token, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, lease.BoardID, lease.Key, lease.BotID, lease.RunID, lease.Token, lease.ExpiresAt, lease.CreatedAt)
	if err != nil {
		return BlackboardLease{}, err
	}
	if err := tx.Commit(); err != nil {
		return BlackboardLease{}, err
	}
	return lease, nil
}

func (s *Store) RenewBlackboardLease(boardID, key, token string, ttlMs int64) (BlackboardLease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ttlMs <= 0 {
		ttlMs = 60_000
	}
	now := s.now()
	res, err := s.db.Exec(`
		UPDATE blackboard_leases SET expires_at = ?
		WHERE board_id = ? AND key = ? AND token = ? AND expires_at > ?
	`, now+ttlMs, boardID, key, token, now)
	if err != nil {
		return BlackboardLease{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return BlackboardLease{}, ErrNotFound
	}
	row := s.db.QueryRow(`SELECT board_id, key, bot_id, run_id, token, expires_at, created_at FROM blackboard_leases WHERE board_id = ? AND key = ?`, boardID, key)
	var l BlackboardLease
	if err := row.Scan(&l.BoardID, &l.Key, &l.BotID, &l.RunID, &l.Token, &l.ExpiresAt, &l.CreatedAt); err != nil {
		return BlackboardLease{}, err
	}
	return l, nil
}

func (s *Store) ReleaseBlackboardLease(boardID, key, token string, force bool) error {
	return s.ReleaseBlackboardLeaseByActor(boardID, key, token, "", force)
}

func (s *Store) ReleaseBlackboardLeaseByActor(boardID, key, token, botID string, force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res sql.Result
	var err error
	if force {
		res, err = s.db.Exec(`DELETE FROM blackboard_leases WHERE board_id = ? AND key = ?`, boardID, key)
	} else {
		if strings.TrimSpace(token) == "" {
			return fmt.Errorf("%w: lease token required", ErrLeaseHeld)
		}
		if botID != "" {
			res, err = s.db.Exec(`DELETE FROM blackboard_leases WHERE board_id = ? AND key = ? AND token = ? AND bot_id = ?`, boardID, key, token, botID)
		} else {
			res, err = s.db.Exec(`DELETE FROM blackboard_leases WHERE board_id = ? AND key = ? AND token = ?`, boardID, key, token)
		}
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListBlackboardLeases(boardID string) ([]BlackboardLease, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := s.now()
	rows, err := s.db.Query(`
		SELECT board_id, key, bot_id, run_id, token, expires_at, created_at
		FROM blackboard_leases WHERE board_id = ? AND expires_at > ?
		ORDER BY created_at DESC
	`, boardID, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BlackboardLease, 0)
	for rows.Next() {
		var l BlackboardLease
		if err := rows.Scan(&l.BoardID, &l.Key, &l.BotID, &l.RunID, &l.Token, &l.ExpiresAt, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
