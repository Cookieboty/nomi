package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

const (
	MaxKVKeysPerPlugin   = 500
	MaxKVValueBytes      = 512 << 10
	MaxKVTotalBytes      = 4 << 20
	MaxKVKeyLen          = 128
	kvScopeDefault       = "global"
)

var (
	ErrKVQuotaExceeded = errors.New("plugin kv quota exceeded")
	ErrInvalidKVKey    = errors.New("invalid plugin kv key or scope")
	kvScopeRe          = regexp.MustCompile(`^[a-zA-Z0-9._:/-]{0,128}$`)
)

// KVStore persists isolated JSON values per plugin and optional scope under userData/plugins/kv/.
type KVStore struct {
	mu   sync.Mutex
	root string
}

type kvDisk struct {
	Scopes map[string]map[string]json.RawMessage `json:"scopes"`
}

func NewKVStore(root string) *KVStore {
	return &KVStore{root: filepath.Join(root, "kv")}
}

func normalizeKVScope(scope string) (string, error) {
	s := strings.TrimSpace(scope)
	if s == "" {
		return kvScopeDefault, nil
	}
	if !kvScopeRe.MatchString(s) || strings.Contains(s, "..") {
		return "", ErrInvalidKVKey
	}
	return s, nil
}

func validateKVKey(key string) (string, error) {
	k := strings.TrimSpace(key)
	if k == "" || len(k) > MaxKVKeyLen {
		return "", ErrInvalidKVKey
	}
	for _, r := range k {
		if r < 0x20 || r == 0x7f {
			return "", ErrInvalidKVKey
		}
	}
	return k, nil
}

func (k *KVStore) filePath(pluginID string) string {
	return filepath.Join(k.root, pluginID+".json")
}

func (k *KVStore) readDiskLocked(pluginID string) (kvDisk, error) {
	raw, err := os.ReadFile(k.filePath(pluginID))
	if errors.Is(err, os.ErrNotExist) {
		return kvDisk{Scopes: map[string]map[string]json.RawMessage{}}, nil
	}
	if err != nil {
		return kvDisk{}, err
	}
	var disk kvDisk
	if err := json.Unmarshal(raw, &disk); err != nil {
		return kvDisk{}, err
	}
	if disk.Scopes == nil {
		disk.Scopes = map[string]map[string]json.RawMessage{}
	}
	return disk, nil
}

func (k *KVStore) writeDiskLocked(pluginID string, disk kvDisk) error {
	if err := os.MkdirAll(k.root, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > MaxKVTotalBytes {
		return fmt.Errorf("%w: total size %d exceeds %d bytes", ErrKVQuotaExceeded, len(data), MaxKVTotalBytes)
	}
	return utils.WritePrivateFileAtomic(k.filePath(pluginID), data)
}

func (k *KVStore) Get(pluginID, scope, key string) (any, bool, error) {
	if !IsValidID(pluginID) {
		return nil, false, fmt.Errorf("%w: invalid plugin id %q", ErrInvalid, pluginID)
	}
	normScope, err := normalizeKVScope(scope)
	if err != nil {
		return nil, false, err
	}
	normKey, err := validateKVKey(key)
	if err != nil {
		return nil, false, err
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	disk, err := k.readDiskLocked(pluginID)
	if err != nil {
		return nil, false, err
	}
	bucket := disk.Scopes[normScope]
	if bucket == nil {
		return nil, false, nil
	}
	raw, ok := bucket[normKey]
	if !ok {
		return nil, false, nil
	}
	var val any
	if err := json.Unmarshal(raw, &val); err != nil {
		return nil, false, err
	}
	return val, true, nil
}

func (k *KVStore) Set(pluginID, scope, key string, value any) error {
	if !IsValidID(pluginID) {
		return fmt.Errorf("%w: invalid plugin id %q", ErrInvalid, pluginID)
	}
	normScope, err := normalizeKVScope(scope)
	if err != nil {
		return err
	}
	normKey, err := validateKVKey(key)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidKVKey, err)
	}
	if len(encoded) > MaxKVValueBytes {
		return fmt.Errorf("%w: value size %d exceeds %d bytes", ErrKVQuotaExceeded, len(encoded), MaxKVValueBytes)
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	disk, err := k.readDiskLocked(pluginID)
	if err != nil {
		return err
	}
	bucket := disk.Scopes[normScope]
	if bucket == nil {
		bucket = map[string]json.RawMessage{}
		disk.Scopes[normScope] = bucket
	}
	if _, exists := bucket[normKey]; !exists {
		totalKeys := 0
		for _, m := range disk.Scopes {
			totalKeys += len(m)
		}
		if totalKeys >= MaxKVKeysPerPlugin {
			return fmt.Errorf("%w: key count limit %d reached", ErrKVQuotaExceeded, MaxKVKeysPerPlugin)
		}
	}
	bucket[normKey] = json.RawMessage(encoded)
	return k.writeDiskLocked(pluginID, disk)
}

func (k *KVStore) Delete(pluginID, scope, key string) error {
	if !IsValidID(pluginID) {
		return fmt.Errorf("%w: invalid plugin id %q", ErrInvalid, pluginID)
	}
	normScope, err := normalizeKVScope(scope)
	if err != nil {
		return err
	}
	normKey, err := validateKVKey(key)
	if err != nil {
		return err
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	disk, err := k.readDiskLocked(pluginID)
	if err != nil {
		return err
	}
	bucket := disk.Scopes[normScope]
	if bucket == nil {
		return nil
	}
	if _, exists := bucket[normKey]; !exists {
		return nil
	}
	delete(bucket, normKey)
	if len(bucket) == 0 {
		delete(disk.Scopes, normScope)
	}
	return k.writeDiskLocked(pluginID, disk)
}

func (k *KVStore) List(pluginID, scope string) ([]string, error) {
	if !IsValidID(pluginID) {
		return nil, fmt.Errorf("%w: invalid plugin id %q", ErrInvalid, pluginID)
	}
	normScope, err := normalizeKVScope(scope)
	if err != nil {
		return nil, err
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	disk, err := k.readDiskLocked(pluginID)
	if err != nil {
		return nil, err
	}
	bucket := disk.Scopes[normScope]
	out := make([]string, 0, len(bucket))
	for key := range bucket {
		out = append(out, key)
	}
	sort.Strings(out)
	return out, nil
}

// ClearScope removes all keys in scope for pluginID except those listed in keepKeys.
func (k *KVStore) ClearScope(pluginID, scope string, keepKeys []string) error {
	if !IsValidID(pluginID) {
		return fmt.Errorf("%w: invalid plugin id %q", ErrInvalid, pluginID)
	}
	normScope, err := normalizeKVScope(scope)
	if err != nil {
		return err
	}
	keep := make(map[string]bool, len(keepKeys))
	for _, kk := range keepKeys {
		if t := strings.TrimSpace(kk); t != "" {
			keep[t] = true
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	disk, err := k.readDiskLocked(pluginID)
	if err != nil {
		return err
	}
	bucket := disk.Scopes[normScope]
	if bucket == nil {
		return nil
	}
	if len(keep) == 0 {
		delete(disk.Scopes, normScope)
	} else {
		for key := range bucket {
			if !keep[key] {
				delete(bucket, key)
			}
		}
		if len(bucket) == 0 {
			delete(disk.Scopes, normScope)
		}
	}
	if len(disk.Scopes) == 0 {
		err := os.Remove(k.filePath(pluginID))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return k.writeDiskLocked(pluginID, disk)
}

func (k *KVStore) ClearPlugin(pluginID string) error {
	if !IsValidID(pluginID) {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	err := os.Remove(k.filePath(pluginID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
