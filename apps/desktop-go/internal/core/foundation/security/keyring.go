package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

// KeyringBackend abstracts OS keyring operations so desktop keeps native keyring
// while headless Linux daemons can plug in an encrypted file / systemd-creds store.
type KeyringBackend interface {
	Get(service, account string) (string, error)
	Set(service, account, value string) error
	Delete(service, account string) error
}

var osKeyringMu sync.Mutex

type osKeyringBackend struct{}

func (osKeyringBackend) Get(service, account string) (string, error) {
	osKeyringMu.Lock()
	defer osKeyringMu.Unlock()
	return keyring.Get(service, account)
}
func (osKeyringBackend) Set(service, account, value string) error {
	osKeyringMu.Lock()
	defer osKeyringMu.Unlock()
	return keyring.Set(service, account, value)
}
func (osKeyringBackend) Delete(service, account string) error {
	osKeyringMu.Lock()
	defer osKeyringMu.Unlock()
	return keyring.Delete(service, account)
}

var (
	keyringBackendMu sync.RWMutex
	activeKeyring    KeyringBackend = osKeyringBackend{}
)

func currentKeyring() KeyringBackend {
	keyringBackendMu.RLock()
	b := activeKeyring
	keyringBackendMu.RUnlock()
	return b
}

// SetKeyringBackend replaces the process-wide keyring backend (pass nil to restore OS keyring).
func SetKeyringBackend(b KeyringBackend) {
	keyringBackendMu.Lock()
	if b == nil {
		activeKeyring = osKeyringBackend{}
	} else {
		activeKeyring = b
	}
	keyringBackendMu.Unlock()
	masterMu.Lock()
	cachedMasterKeys = map[string][]byte{}
	masterMu.Unlock()
}

// KeyringGetFor reads a secret from the active keyring backend.
func KeyringGetFor(service, account string) (string, error) {
	return currentKeyring().Get(service, account)
}

// KeyringSetFor writes a secret to the active keyring backend.
func KeyringSetFor(service, account, value string) error {
	return currentKeyring().Set(service, account, value)
}

// KeyringDeleteFor deletes a secret from the active keyring backend.
func KeyringDeleteFor(service, account string) error {
	return currentKeyring().Delete(service, account)
}

// IsKeyringNotFound reports whether err means the requested keyring entry does not exist.
func IsKeyringNotFound(err error) bool {
	return errors.Is(err, keyring.ErrNotFound)
}

// ReadPrivateFile reads path only after verifying it is a regular non-symlink file
// owned by the current user with no group/other permission bits on Unix (e.g. 0600 / 0400).
func ReadPrivateFile(path string) ([]byte, error) {
	if err := checkPrivateFile(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// HeadlessKeyringDirName is the default subdirectory under userData for headless daemon secrets.
const HeadlessKeyringDirName = "headless-secrets"

const (
	headlessMasterKeyFile = "master.key"
	headlessDataFile      = "keyring.enc"
	headlessCredName      = "nomi-master-key"
	headlessCipherPrefix  = "hl1:"
)

type headlessKeyring struct {
	dir    string
	mu     sync.Mutex
	key    []byte
	values map[string]string
}

// InstallHeadlessKeyring enables an AES-256-GCM encrypted file-backed keyring
// suitable for headless Linux servers without D-Bus / gnome-keyring.
// On Unix, directory and key/data files are strictly checked for owner and 0700/0600 modes.
func InstallHeadlessKeyring(dir string) error {
	b, err := NewHeadlessKeyring(dir)
	if err != nil {
		return err
	}
	SetKeyringBackend(b)
	return nil
}

// NewHeadlessKeyring initializes and validates a headless encrypted keyring rooted at dir.
func NewHeadlessKeyring(dir string) (KeyringBackend, error) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "" || dir == "." {
		return nil, errors.New("headless keyring: directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("headless keyring: create dir: %w", err)
	}
	if err := checkPrivateDir(dir); err != nil {
		return nil, fmt.Errorf("headless keyring: %w", err)
	}
	h := &headlessKeyring{dir: dir, values: map[string]string{}}
	k, err := h.loadOrCreateMasterKey()
	if err != nil {
		return nil, err
	}
	h.key = k
	if err := h.loadData(); err != nil {
		return nil, err
	}
	return h, nil
}

func (h *headlessKeyring) loadOrCreateMasterKey() ([]byte, error) {
	if credDir := strings.TrimSpace(os.Getenv("CREDENTIALS_DIRECTORY")); credDir != "" {
		credPath := filepath.Join(credDir, headlessCredName)
		if raw, err := os.ReadFile(credPath); err == nil {
			if k, ok := decodeMasterKey(raw); ok {
				return k, nil
			}
			return nil, fmt.Errorf("headless keyring: invalid systemd credential %s", headlessCredName)
		}
	}
	keyPath := filepath.Join(h.dir, headlessMasterKeyFile)
	if _, err := os.Lstat(keyPath); err == nil {
		if err := checkPrivateFile(keyPath); err != nil {
			return nil, fmt.Errorf("headless keyring: %w", err)
		}
		raw, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, fmt.Errorf("headless keyring: read master key: %w", err)
		}
		k, ok := decodeMasterKey(raw)
		if !ok {
			return nil, errors.New("headless keyring: corrupt master.key")
		}
		return k, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("headless keyring: stat master key: %w", err)
	}

	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, fmt.Errorf("headless keyring: generate master key: %w", err)
	}
	enc := []byte(base64.StdEncoding.EncodeToString(k) + "\n")
	if err := utils.WritePrivateFileAtomic(keyPath, enc); err != nil {
		return nil, fmt.Errorf("headless keyring: write master key: %w", err)
	}
	return k, nil
}

func decodeMasterKey(raw []byte) ([]byte, bool) {
	s := strings.TrimSpace(string(raw))
	if k, err := base64.StdEncoding.DecodeString(s); err == nil && len(k) == 32 {
		return k, true
	}
	if len(raw) == 32 {
		return append([]byte(nil), raw...), true
	}
	return nil, false
}

func (h *headlessKeyring) entryKey(service, account string) string {
	return service + "\x00" + account
}

func (h *headlessKeyring) loadData() error {
	dataPath := filepath.Join(h.dir, headlessDataFile)
	if _, err := os.Lstat(dataPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("headless keyring: stat data: %w", err)
	}
	if err := checkPrivateFile(dataPath); err != nil {
		return fmt.Errorf("headless keyring: %w", err)
	}
	raw, err := os.ReadFile(dataPath)
	if err != nil {
		return fmt.Errorf("headless keyring: read data: %w", err)
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	if !strings.HasPrefix(text, headlessCipherPrefix) {
		return errors.New("headless keyring: corrupt keyring.enc header")
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(text, headlessCipherPrefix))
	if err != nil {
		return errors.New("headless keyring: corrupt keyring.enc encoding")
	}
	blk, err := aes.NewCipher(h.key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return err
	}
	if len(blob) < gcm.NonceSize() {
		return errors.New("headless keyring: truncated keyring.enc")
	}
	pt, err := gcm.Open(nil, blob[:gcm.NonceSize()], blob[gcm.NonceSize():], nil)
	if err != nil {
		return errors.New("headless keyring: failed to decrypt keyring.enc")
	}
	var m map[string]string
	if err := json.Unmarshal(pt, &m); err != nil {
		return errors.New("headless keyring: corrupt keyring.enc payload")
	}
	if m != nil {
		h.values = m
	}
	return nil
}

func (h *headlessKeyring) saveDataLocked() error {
	if err := checkPrivateDir(h.dir); err != nil {
		return fmt.Errorf("headless keyring: %w", err)
	}
	dataPath := filepath.Join(h.dir, headlessDataFile)
	if _, err := os.Lstat(dataPath); err == nil {
		if err := checkPrivateFile(dataPath); err != nil {
			return fmt.Errorf("headless keyring: %w", err)
		}
	}
	pt, err := json.Marshal(h.values)
	if err != nil {
		return err
	}
	blk, err := aes.NewCipher(h.key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := gcm.Seal(nonce, nonce, pt, nil)
	out := []byte(headlessCipherPrefix + base64.StdEncoding.EncodeToString(sealed) + "\n")
	return utils.WritePrivateFileAtomic(dataPath, out)
}

func (h *headlessKeyring) Get(service, account string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if v, ok := h.values[h.entryKey(service, account)]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func (h *headlessKeyring) Set(service, account, value string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.entryKey(service, account)
	prev, had := h.values[k]
	h.values[k] = value
	if err := h.saveDataLocked(); err != nil {
		if had {
			h.values[k] = prev
		} else {
			delete(h.values, k)
		}
		return err
	}
	return nil
}

func (h *headlessKeyring) Delete(service, account string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.entryKey(service, account)
	prev, had := h.values[k]
	if !had {
		return keyring.ErrNotFound
	}
	delete(h.values, k)
	if err := h.saveDataLocked(); err != nil {
		h.values[k] = prev
		return err
	}
	return nil
}
