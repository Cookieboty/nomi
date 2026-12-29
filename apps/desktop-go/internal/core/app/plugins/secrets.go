package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

var secretSlotRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// SecretMeta describes non-sensitive metadata for a plugin-isolated secret slot.
type SecretMeta struct {
	BoundHost string `json:"boundHost"`
	Mask      string `json:"mask"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

type secretRecord struct {
	Ciphertext string `json:"ciphertext"`
	BoundHost  string `json:"boundHost"`
	Mask       string `json:"mask"`
	ExpiresAt  string `json:"expiresAt,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// PluginSecretStore persists per-plugin secrets encrypted via security.SecretBox.
// Each slot is bound to a single hostname to prevent cross-host token confusion.
type PluginSecretStore struct {
	mu  sync.Mutex
	dir string
	box security.SecretBox
}

// NewPluginSecretStore creates a secret store rooted at <pluginsRoot>/secrets.
func NewPluginSecretStore(pluginsRoot string, box security.SecretBox) *PluginSecretStore {
	if box == nil {
		box = security.NewSecretBox("plugins")
	}
	return &PluginSecretStore{
		dir: filepath.Join(pluginsRoot, "secrets"),
		box: box,
	}
}

func (ps *PluginSecretStore) SetBox(box security.SecretBox) {
	if ps == nil || box == nil {
		return
	}
	ps.mu.Lock()
	ps.box = box
	ps.mu.Unlock()
}

func isValidSecretSlot(slot string) bool {
	return secretSlotRe.MatchString(strings.TrimSpace(slot))
}

func (ps *PluginSecretStore) filePath(pluginID string) string {
	return filepath.Join(ps.dir, pluginID+".json")
}

func (ps *PluginSecretStore) loadLocked(pluginID string) map[string]secretRecord {
	raw, err := os.ReadFile(ps.filePath(pluginID))
	if err != nil {
		return make(map[string]secretRecord)
	}
	var m map[string]secretRecord
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return make(map[string]secretRecord)
	}
	return m
}

func (ps *PluginSecretStore) saveLocked(pluginID string, m map[string]secretRecord) error {
	if len(m) == 0 {
		if err := os.Remove(ps.filePath(pluginID)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(ps.dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(ps.filePath(pluginID), data)
}

// MaskSecret returns a UI-safe redacted representation of a token or API key.
func MaskSecret(plain string) string {
	s := strings.TrimSpace(plain)
	if len(s) < 10 {
		return "••••••"
	}
	headLen := 8
	if len(s) < 16 {
		headLen = 4
	}
	return s[:headLen] + "…" + s[len(s)-4:]
}

func normalizeSecretHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	return h
}

// Set encrypts and saves plaintext under (pluginID, slot), bound strictly to boundHost.
func (ps *PluginSecretStore) Set(pluginID, slot, plaintext, boundHost, expiresAt string) (SecretMeta, error) {
	if ps == nil {
		return SecretMeta{}, fmt.Errorf("%w: secret store unavailable", ErrInvalid)
	}
	slot = strings.TrimSpace(slot)
	host := normalizeSecretHost(boundHost)
	if !IsValidID(pluginID) || !isValidSecretSlot(slot) || host == "" {
		return SecretMeta{}, fmt.Errorf("%w: invalid secret slot or host", ErrInvalid)
	}
	if strings.TrimSpace(plaintext) == "" {
		return SecretMeta{}, fmt.Errorf("%w: empty secret value", ErrInvalid)
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ct, err := ps.box.Encrypt(plaintext, "system keyring unavailable for plugin secrets")
	if err != nil {
		return SecretMeta{}, err
	}
	m := ps.loadLocked(pluginID)
	meta := SecretMeta{
		BoundHost: host,
		Mask:      MaskSecret(plaintext),
		ExpiresAt: strings.TrimSpace(expiresAt),
		UpdatedAt: time.Now().UnixMilli(),
	}
	m[slot] = secretRecord{
		Ciphertext: ct,
		BoundHost:  meta.BoundHost,
		Mask:       meta.Mask,
		ExpiresAt:  meta.ExpiresAt,
		UpdatedAt:  meta.UpdatedAt,
	}
	if err := ps.saveLocked(pluginID, m); err != nil {
		return SecretMeta{}, err
	}
	return meta, nil
}

// Get decrypts a secret slot for kernel-internal use only; callers must never return plaintext to WebViews.
func (ps *PluginSecretStore) Get(pluginID, slot string) (string, SecretMeta, bool, error) {
	if ps == nil || !IsValidID(pluginID) || !isValidSecretSlot(slot) {
		return "", SecretMeta{}, false, nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	m := ps.loadLocked(pluginID)
	rec, ok := m[strings.TrimSpace(slot)]
	if !ok {
		return "", SecretMeta{}, false, nil
	}
	plain := ps.box.Decrypt(rec.Ciphertext)
	if plain == "" {
		return "", SecretMeta{}, false, fmt.Errorf("failed to decrypt secret slot %q", slot)
	}
	return plain, SecretMeta{
		BoundHost: rec.BoundHost,
		Mask:      rec.Mask,
		ExpiresAt: rec.ExpiresAt,
		UpdatedAt: rec.UpdatedAt,
	}, true, nil
}

// Meta returns non-sensitive metadata for a slot without decrypting the secret.
func (ps *PluginSecretStore) Meta(pluginID, slot string) (SecretMeta, bool) {
	if ps == nil || !IsValidID(pluginID) || !isValidSecretSlot(slot) {
		return SecretMeta{}, false
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	m := ps.loadLocked(pluginID)
	rec, ok := m[strings.TrimSpace(slot)]
	if !ok {
		return SecretMeta{}, false
	}
	return SecretMeta{
		BoundHost: rec.BoundHost,
		Mask:      rec.Mask,
		ExpiresAt: rec.ExpiresAt,
		UpdatedAt: rec.UpdatedAt,
	}, true
}

// Delete removes one slot for a plugin.
func (ps *PluginSecretStore) Delete(pluginID, slot string) error {
	if ps == nil || !IsValidID(pluginID) || !isValidSecretSlot(slot) {
		return nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	m := ps.loadLocked(pluginID)
	if _, ok := m[strings.TrimSpace(slot)]; !ok {
		return nil
	}
	delete(m, strings.TrimSpace(slot))
	return ps.saveLocked(pluginID, m)
}

// DeleteByPrefix removes all secret slots for pluginID whose name starts with slotPrefix.
func (ps *PluginSecretStore) DeleteByPrefix(pluginID, slotPrefix string) (int, error) {
	prefix := strings.TrimSpace(slotPrefix)
	if ps == nil || !IsValidID(pluginID) || prefix == "" {
		return 0, nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	m := ps.loadLocked(pluginID)
	removed := 0
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			delete(m, k)
			removed++
		}
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, ps.saveLocked(pluginID, m)
}

// ClearPlugin wipes all encrypted secret slots owned by pluginID.
func (ps *PluginSecretStore) ClearPlugin(pluginID string) error {
	if ps == nil || !IsValidID(pluginID) {
		return nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if err := os.Remove(ps.filePath(pluginID)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
