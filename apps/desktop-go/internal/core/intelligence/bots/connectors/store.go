package connectors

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

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	_ "modernc.org/sqlite"
)

var memConnSeq atomic.Uint64

type storedConnector struct {
	ConnectorConfig
	EncSecret string `json:"encSecret,omitempty"`
}

// Store persists connector configurations (with SecretBox-encrypted secrets),
// webhook replay nonces, and polling cursors (GitHub / Email UIDVALIDITY).
type Store struct {
	mu      sync.RWMutex
	db      *sql.DB
	secrets security.SecretBox
	now     func() int64
	closed  bool
}

func sqliteFileURI(file string) string {
	p := filepath.ToSlash(file)
	if len(p) > 1 && p[1] == ':' {
		p = "/" + p
	}
	return "file:" + (&url.URL{Path: p}).EscapedPath()
}

func NewStore(dbFile string, secrets security.SecretBox, nowFn func() int64) (*Store, error) {
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	var dsn string
	if dbFile == "" {
		seq := strconv.FormatUint(memConnSeq.Add(1), 10)
		dsn = "file:bots_conn_mem_" + seq + "?mode=memory&cache=shared&_foreign_keys=on&_txlock=immediate"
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
	if err := initConnectorSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db, secrets: secrets, now: nowFn}, nil
}

func initConnectorSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS bot_connectors (
			id TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			name TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			settings_json TEXT NOT NULL DEFAULT '{}',
			enc_secret TEXT NOT NULL DEFAULT '',
			enc_webhook_secret TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'ok',
			last_error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS webhook_nonces (
			route_id TEXT NOT NULL,
			nonce TEXT NOT NULL,
			expires_at INTEGER NOT NULL,
			PRIMARY KEY (route_id, nonce)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_wh_nonces_exp ON webhook_nonces(expires_at)`,
		`CREATE TABLE IF NOT EXISTS connector_cursors (
			connector_id TEXT NOT NULL REFERENCES bot_connectors(id) ON DELETE CASCADE,
			cursor_key TEXT NOT NULL,
			cursor_value TEXT NOT NULL DEFAULT '',
			primed INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (connector_id, cursor_key)
		)`,
		`CREATE TABLE IF NOT EXISTS connector_meta (
			meta_key TEXT PRIMARY KEY,
			meta_value TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS bot_external_journal (
			idemp_key TEXT PRIMARY KEY,
			connector_id TEXT NOT NULL,
			action TEXT NOT NULL,
			run_id TEXT NOT NULL DEFAULT '',
			node_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			external_id TEXT NOT NULL DEFAULT '',
			result_json TEXT NOT NULL DEFAULT '',
			error_text TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("init connector schema: %w", err)
		}
	}
	// Migrate older DBs missing enc_webhook_secret column cleanly.
	_, _ = db.Exec(`ALTER TABLE bot_connectors ADD COLUMN enc_webhook_secret TEXT NOT NULL DEFAULT ''`)
	return nil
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

func (s *Store) encryptSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if s.secrets == nil {
		return "", errors.New("secretBox unavailable")
	}
	return s.secrets.Encrypt(plain, "secret storage unavailable")
}

func (s *Store) decryptSecret(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	if s.secrets == nil {
		return "", ErrSecretDecrypt
	}
	plain := s.secrets.Decrypt(enc)
	if plain == "" {
		return "", ErrSecretDecrypt
	}
	return plain, nil
}

func (s *Store) Save(cfg ConnectorConfig, plainSecret *string, clearSecret bool) (ConnectorConfig, error) {
	return s.SaveWithSecrets(cfg, plainSecret, nil, clearSecret)
}

func (s *Store) SaveWithSecrets(cfg ConnectorConfig, plainSecret *string, webhookSecret *string, clearSecret bool) (ConnectorConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var existingEnc, existingWhEnc string
	var createdAt int64
	err := s.db.QueryRow(`SELECT enc_secret, enc_webhook_secret, created_at FROM bot_connectors WHERE id = ?`, cfg.ID).Scan(&existingEnc, &existingWhEnc, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		createdAt = s.now()
	} else if err != nil {
		return ConnectorConfig{}, err
	}

	enc := existingEnc
	whEnc := existingWhEnc
	if clearSecret {
		enc = ""
		whEnc = ""
	} else {
		if plainSecret != nil && *plainSecret != "" {
			enc, err = s.encryptSecret(*plainSecret)
			if err != nil {
				return ConnectorConfig{}, err
			}
		}
		if webhookSecret != nil && *webhookSecret != "" {
			whEnc, err = s.encryptSecret(*webhookSecret)
			if err != nil {
				return ConnectorConfig{}, err
			}
		}
	}

	now := s.now()
	if cfg.Settings == nil {
		cfg.Settings = map[string]any{}
	}
	if cfg.Status == "" {
		cfg.Status = "ok"
	}
	cfg.HasSecret = enc != "" || whEnc != ""
	cfg.CreatedAt = createdAt
	cfg.UpdatedAt = now
	settingsBytes, err := json.Marshal(cfg.Settings)
	if err != nil {
		return ConnectorConfig{}, fmt.Errorf("marshal settings: %w", err)
	}
	en := 0
	if cfg.Enabled {
		en = 1
	}

	_, err = s.db.Exec(`
		INSERT INTO bot_connectors (
			id, provider, name, enabled, settings_json, enc_secret, enc_webhook_secret, status, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			provider = excluded.provider,
			name = excluded.name,
			enabled = excluded.enabled,
			settings_json = excluded.settings_json,
			enc_secret = excluded.enc_secret,
			enc_webhook_secret = excluded.enc_webhook_secret,
			status = excluded.status,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at
	`, cfg.ID, cfg.Provider, cfg.Name, en, string(settingsBytes), enc, whEnc, cfg.Status, cfg.LastError, cfg.CreatedAt, cfg.UpdatedAt)
	return cfg, err
}

// UpdatePollStatus updates only runtime poll health fields without resurrecting deleted rows
// or overwriting concurrent configuration edits.
func (s *Store) UpdatePollStatus(id, status, lastError string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(lastError) > 2048 {
		lastError = lastError[:2048] + "...(truncated)"
	}
	res, err := s.db.Exec(`
		UPDATE bot_connectors SET status = ?, last_error = ?, updated_at = ?
		WHERE id = ?
	`, status, lastError, s.now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetWithSecret(id string) (ConnectorConfig, string, error) {
	cfg, sec, _, err := s.GetWithSecrets(id)
	return cfg, sec, err
}

func (s *Store) GetWithSecrets(id string) (ConnectorConfig, string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var c ConnectorConfig
	var enabled int
	var settingsJSON, enc, whEnc string
	err := s.db.QueryRow(`
		SELECT id, provider, name, enabled, settings_json, enc_secret, enc_webhook_secret, status, last_error, created_at, updated_at
		FROM bot_connectors WHERE id = ?
	`, id).Scan(&c.ID, &c.Provider, &c.Name, &enabled, &settingsJSON, &enc, &whEnc, &c.Status, &c.LastError, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ConnectorConfig{}, "", "", ErrNotFound
	}
	if err != nil {
		return ConnectorConfig{}, "", "", err
	}
	c.Enabled = enabled != 0
	c.HasSecret = enc != "" || whEnc != ""
	_ = json.Unmarshal([]byte(settingsJSON), &c.Settings)
	if c.Settings == nil {
		c.Settings = map[string]any{}
	}
	sec, err := s.decryptSecret(enc)
	if err != nil {
		return ConnectorConfig{}, "", "", err
	}
	var whSec string
	if c.Provider == ProviderWebhook {
		whSec = sec
	}
	if whEnc != "" {
		whSec, err = s.decryptSecret(whEnc)
		if err != nil {
			return ConnectorConfig{}, "", "", err
		}
	}
	return c, sec, whSec, nil
}

func (s *Store) List() ([]ConnectorConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT id, provider, name, enabled, settings_json, enc_secret, enc_webhook_secret, status, last_error, created_at, updated_at
		FROM bot_connectors ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ConnectorConfig, 0)
	for rows.Next() {
		var c ConnectorConfig
		var enabled int
		var settingsJSON, enc, whEnc string
		if err := rows.Scan(&c.ID, &c.Provider, &c.Name, &enabled, &settingsJSON, &enc, &whEnc, &c.Status, &c.LastError, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Enabled = enabled != 0
		c.HasSecret = enc != "" || whEnc != ""
		_ = json.Unmarshal([]byte(settingsJSON), &c.Settings)
		if c.Settings == nil {
			c.Settings = map[string]any{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`DELETE FROM bot_connectors WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// HasNonce checks without mutating whether an unexpired replay nonce exists for a route.
func (s *Store) HasNonce(routeID, nonce string) (bool, error) {
	if nonce == "" {
		return false, fmt.Errorf("%w: nonce required", ErrReplayDetected)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var expires int64
	err := s.db.QueryRow(`SELECT expires_at FROM webhook_nonces WHERE route_id = ? AND nonce = ?`, routeID, nonce).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return expires > s.now(), nil
}

// CheckAndRecordNonce atomically records a delivery/nonce for replay protection.
// Returns ErrReplayDetected if the nonce already exists and has not expired.
func (s *Store) CheckAndRecordNonce(routeID, nonce string, ttlMs int64) error {
	if nonce == "" {
		return fmt.Errorf("%w: nonce required", ErrReplayDetected)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if _, err := s.db.Exec(`DELETE FROM webhook_nonces WHERE expires_at <= ?`, now); err != nil {
		return err
	}
	res, err := s.db.Exec(`
		INSERT OR IGNORE INTO webhook_nonces (route_id, nonce, expires_at)
		VALUES (?, ?, ?)
	`, routeID, nonce, now+ttlMs)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrReplayDetected
	}
	return nil
}

// DeleteNonce removes a recorded nonce (used when downstream durable delivery fails before acking).
func (s *Store) DeleteNonce(routeID, nonce string) error {
	if nonce == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`DELETE FROM webhook_nonces WHERE route_id = ? AND nonce = ?`, routeID, nonce)
	return err
}

type ExternalJournalRecord struct {
	IdempKey    string
	ConnectorID string
	Action      string
	RunID       string
	NodeID      string
	Status      string // intent | done | failed
	ExternalID  string
	ResultJSON  string
	ErrorText   string
}

func (s *Store) GetExternalJournal(idempKey string) (ExternalJournalRecord, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var r ExternalJournalRecord
	err := s.db.QueryRow(`
		SELECT idemp_key, connector_id, action, run_id, node_id, status, external_id, result_json, error_text
		FROM bot_external_journal WHERE idemp_key = ?
	`, idempKey).Scan(&r.IdempKey, &r.ConnectorID, &r.Action, &r.RunID, &r.NodeID, &r.Status, &r.ExternalID, &r.ResultJSON, &r.ErrorText)
	if errors.Is(err, sql.ErrNoRows) {
		return ExternalJournalRecord{}, false, nil
	}
	if err != nil {
		return ExternalJournalRecord{}, false, err
	}
	return r, true, nil
}

func (s *Store) RecordExternalIntent(r ExternalJournalRecord) error {
	return s.recordExternalIntent(r, false)
}

func (s *Store) recordExternalIntent(r ExternalJournalRecord, replay bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	result, err := s.db.Exec(`
		INSERT INTO bot_external_journal (
			idemp_key, connector_id, action, run_id, node_id, status, external_id, result_json, error_text, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, 'intent', '', '', '', ?, ?)
		ON CONFLICT(idemp_key) DO UPDATE SET
			status = 'intent',
			updated_at = excluded.updated_at
		WHERE bot_external_journal.status = 'failed' OR (? AND bot_external_journal.status = 'intent')
	`, r.IdempKey, r.ConnectorID, r.Action, r.RunID, r.NodeID, now, now, replay)
	if err != nil {
		return err
	}
	return requireJournalWrite(result)
}

func requireJournalWrite(result sql.Result) error {
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("external journal changed before write")
	}
	return err
}

func (s *Store) FinishExternalJournal(idempKey, status, externalID, resultJSON, errorText string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(errorText) > 2048 {
		errorText = errorText[:2048] + "...(truncated)"
	}
	result, err := s.db.Exec(`
		UPDATE bot_external_journal
		SET status = ?, external_id = ?, result_json = ?, error_text = ?, updated_at = ?
		WHERE idemp_key = ? AND status = 'intent'
	`, status, externalID, resultJSON, errorText, s.now(), idempKey)
	if err != nil {
		return err
	}
	return requireJournalWrite(result)
}

func (s *Store) GetMeta(key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var v string
	err := s.db.QueryRow(`SELECT meta_value FROM connector_meta WHERE meta_key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetMeta(key, val string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`
		INSERT INTO connector_meta (meta_key, meta_value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(meta_key) DO UPDATE SET meta_value = excluded.meta_value, updated_at = excluded.updated_at
	`, key, val, s.now())
	return err
}

func (s *Store) GetCursor(connectorID, key string) (value string, primed bool, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var p int
	err = s.db.QueryRow(`SELECT cursor_value, primed FROM connector_cursors WHERE connector_id = ? AND cursor_key = ?`, connectorID, key).Scan(&value, &p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, p != 0, err
}

func (s *Store) SetCursor(connectorID, key, value string, primed bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := 0
	if primed {
		p = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO connector_cursors (connector_id, cursor_key, cursor_value, primed, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(connector_id, cursor_key) DO UPDATE SET
			cursor_value = excluded.cursor_value,
			primed = excluded.primed,
			updated_at = excluded.updated_at
	`, connectorID, key, value, p, s.now())
	return err
}
