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
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("init connector schema: %w", err)
		}
	}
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

func (s *Store) decryptSecret(enc string) string {
	if enc == "" || s.secrets == nil {
		return ""
	}
	return s.secrets.Decrypt(enc)
}

func (s *Store) Save(cfg ConnectorConfig, plainSecret *string, clearSecret bool) (ConnectorConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var existingEnc string
	var createdAt int64
	err := s.db.QueryRow(`SELECT enc_secret, created_at FROM bot_connectors WHERE id = ?`, cfg.ID).Scan(&existingEnc, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		createdAt = s.now()
	} else if err != nil {
		return ConnectorConfig{}, err
	}

	enc := existingEnc
	if clearSecret {
		enc = ""
	} else if plainSecret != nil && *plainSecret != "" {
		enc, err = s.encryptSecret(*plainSecret)
		if err != nil {
			return ConnectorConfig{}, err
		}
	}

	now := s.now()
	if cfg.Settings == nil {
		cfg.Settings = map[string]any{}
	}
	if cfg.Status == "" {
		cfg.Status = "ok"
	}
	cfg.HasSecret = enc != ""
	cfg.CreatedAt = createdAt
	cfg.UpdatedAt = now
	settingsBytes, _ := json.Marshal(cfg.Settings)
	en := 0
	if cfg.Enabled {
		en = 1
	}

	_, err = s.db.Exec(`
		INSERT INTO bot_connectors (
			id, provider, name, enabled, settings_json, enc_secret, status, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			provider = excluded.provider,
			name = excluded.name,
			enabled = excluded.enabled,
			settings_json = excluded.settings_json,
			enc_secret = excluded.enc_secret,
			status = excluded.status,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at
	`, cfg.ID, cfg.Provider, cfg.Name, en, string(settingsBytes), enc, cfg.Status, cfg.LastError, cfg.CreatedAt, cfg.UpdatedAt)
	return cfg, err
}

func (s *Store) GetWithSecret(id string) (ConnectorConfig, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var c ConnectorConfig
	var enabled int
	var settingsJSON, enc string
	err := s.db.QueryRow(`
		SELECT id, provider, name, enabled, settings_json, enc_secret, status, last_error, created_at, updated_at
		FROM bot_connectors WHERE id = ?
	`, id).Scan(&c.ID, &c.Provider, &c.Name, &enabled, &settingsJSON, &enc, &c.Status, &c.LastError, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ConnectorConfig{}, "", ErrNotFound
	}
	if err != nil {
		return ConnectorConfig{}, "", err
	}
	c.Enabled = enabled != 0
	c.HasSecret = enc != ""
	_ = json.Unmarshal([]byte(settingsJSON), &c.Settings)
	if c.Settings == nil {
		c.Settings = map[string]any{}
	}
	return c, s.decryptSecret(enc), nil
}

func (s *Store) List() ([]ConnectorConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT id, provider, name, enabled, settings_json, enc_secret, status, last_error, created_at, updated_at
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
		var settingsJSON, enc string
		if err := rows.Scan(&c.ID, &c.Provider, &c.Name, &enabled, &settingsJSON, &enc, &c.Status, &c.LastError, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Enabled = enabled != 0
		c.HasSecret = enc != ""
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

// CheckAndRecordNonce atomically records a delivery/nonce for replay protection.
// Returns ErrReplayDetected if the nonce already exists and has not expired.
func (s *Store) CheckAndRecordNonce(routeID, nonce string, ttlMs int64) error {
	if nonce == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	_, _ = s.db.Exec(`DELETE FROM webhook_nonces WHERE expires_at <= ?`, now)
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
