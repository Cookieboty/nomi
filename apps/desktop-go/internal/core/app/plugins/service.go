package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/google/uuid"
)

const (
	PackExt              = ".nomiplugin"
	MaxZipBytes          = 100 << 20
	MaxZipEntries        = 4096
	MaxUncompressedBytes = 256 << 20
	MaxStyleBytes        = 512 << 10
	manifestFileName     = "manifest.json"
	registryFileName     = "registry.json"
)

type PluginStyleAsset struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

var ErrPermissionRequired = errors.New("plugin requires permission confirmation before enabling")

type InstalledPlugin struct {
	ID                 string              `json:"id"`
	Manifest           Manifest            `json:"manifest"`
	Enabled            bool                `json:"enabled"`
	Tier               string              `json:"tier"`
	Settings           map[string]any      `json:"settings,omitempty"`
	DevPath            string              `json:"devPath,omitempty"`
	InstalledAt        int64               `json:"installedAt"`
	GrantedPermissions []string            `json:"grantedPermissions,omitempty"`
	GrantedAt          int64               `json:"grantedAt,omitempty"`
	Error              string              `json:"error,omitempty"`
	ResolvedStyles     []PluginStyleAsset  `json:"resolvedStyles,omitempty"`
	ResolvedUISlots    []PluginUISlotAsset `json:"resolvedUISlots,omitempty"`
	ResolvedStudios    []PluginStudioAsset `json:"resolvedStudios,omitempty"`
}

type registryEntry struct {
	PackageRevision    string         `json:"packageRevision,omitempty"`
	ID                 string         `json:"id"`
	Enabled            bool           `json:"enabled"`
	Settings           map[string]any `json:"settings,omitempty"`
	DevPath            string         `json:"devPath,omitempty"`
	InstalledAt        int64          `json:"installedAt"`
	GrantedPermissions []string       `json:"grantedPermissions,omitempty"`
	GrantedAt          int64          `json:"grantedAt,omitempty"`
}

type registryDisk struct {
	Plugins map[string]registryEntry `json:"plugins"`
}

// Service 管理 .nomiplugin 插件的安装、开发目录挂载、启停、配置、贡献分发与桥接路由。
type Service struct {
	mu       sync.Mutex
	root     string
	plugins  map[string]InstalledPlugin
	entries  map[string]registryEntry
	onChange func([]InstalledPlugin)
	registry *ContributionRegistry
	kv       *KVStore
	bridge   *BridgeRouter
	safeMode atomic.Bool
	logFn    func(string, ...any)
}

func New(root string, onChange func([]InstalledPlugin)) *Service {
	s := &Service{
		root:     root,
		plugins:  make(map[string]InstalledPlugin),
		entries:  make(map[string]registryEntry),
		onChange: onChange,
		registry: NewContributionRegistry(),
		kv:       NewKVStore(root),
	}
	s.bridge = NewBridgeRouter(s)
	s.load()
	return s
}

// SetLogger injects a structured logger function used for consumer sync and error reporting.
func (s *Service) SetLogger(fn func(string, ...any)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.logFn = fn
	s.mu.Unlock()
	if s.registry != nil {
		s.registry.SetLogger(fn)
	}
}

func (s *Service) logWarn(msg string, kv ...any) {
	if s == nil {
		return
	}
	s.mu.Lock()
	fn := s.logFn
	s.mu.Unlock()
	if fn != nil {
		fn(msg, kv...)
	}
}

func (s *Service) Registry() *ContributionRegistry { return s.registry }
func (s *Service) KV() *KVStore                    { return s.kv }
func (s *Service) Bridge() *BridgeRouter           { return s.bridge }
func (s *Service) RegisterConsumer(c ContributionConsumer) {
	if s != nil && s.registry != nil {
		s.registry.Register(c)
	}
}
func (s *Service) IsSafeMode() bool { return s != nil && s.safeMode.Load() }

func (s *Service) SetSafeMode(enabled bool) {
	if s == nil {
		return
	}
	prev := s.safeMode.Swap(enabled)
	if prev != enabled {
		if enabled && s.bridge != nil {
			s.bridge.CloseAllMounts()
		}
		s.SyncConsumers()
	}
}

func (s *Service) SyncConsumers() {
	if s == nil || s.registry == nil {
		return
	}
	errs := s.registry.SyncAllWithSnapshot(context.Background(), func() []InstalledPlugin {
		if s.IsSafeMode() {
			return nil
		}
		all := s.List()
		var active []InstalledPlugin
		for _, p := range all {
			if p.Enabled && p.Error == "" {
				active = append(active, p)
			}
		}
		return active
	})
	for kind, err := range errs {
		s.logWarn("plugin contribution sync error", "kind", kind, "err", err)
	}
}

func (s *Service) Dispose() {
	if s != nil && s.registry != nil {
		s.registry.DisposeAll()
	}
}

func (s *Service) registryPath() string       { return filepath.Join(s.root, registryFileName) }
func (s *Service) installedDir() string       { return filepath.Join(s.root, "installed") }
func (s *Service) tmpDir() string             { return filepath.Join(s.root, "tmp") }
func (s *Service) pluginDir(id string) string { return filepath.Join(s.installedDir(), id) }

func (s *Service) load() {
	raw, err := os.ReadFile(s.registryPath())
	if err != nil {
		return
	}
	var disk registryDisk
	if err := json.Unmarshal(raw, &disk); err != nil {
		return
	}
	for id, entry := range disk.Plugins {
		if !IsValidID(id) || (entry.PackageRevision != "" && !validPackageRevision(entry.PackageRevision)) {
			continue
		}
		entry.ID = id
		s.entries[id] = entry
		s.plugins[id] = s.loadOne(entry)
	}
}

func (s *Service) dirForEntry(entry registryEntry) string {
	if entry.DevPath != "" {
		return entry.DevPath
	}
	if entry.PackageRevision != "" {
		return filepath.Join(s.installedDir(), entry.ID+"@"+entry.PackageRevision)
	}
	return s.pluginDir(entry.ID)
}

func validPackageRevision(revision string) bool {
	id, err := uuid.Parse(revision)
	return err == nil && id.String() == revision
}

func tierRank(tier string) int {
	switch tier {
	case TierNative:
		return 2
	case TierSandboxed:
		return 1
	default:
		return 0
	}
}

func intersectPermissions(granted, declared []string) []string {
	if len(granted) == 0 || len(declared) == 0 {
		return nil
	}
	declSet := make(map[string]bool, len(declared))
	for _, p := range declared {
		declSet[p] = true
	}
	seen := make(map[string]bool, len(granted))
	out := make([]string, 0, len(granted))
	for _, p := range granted {
		if declSet[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func hasPrivilegeEscalation(prevM, nextM Manifest, prevTier, nextTier string) bool {
	if tierRank(nextTier) > tierRank(prevTier) {
		return true
	}
	prevSet := make(map[string]bool, len(prevM.Permissions))
	for _, p := range prevM.Permissions {
		prevSet[p] = true
	}
	for _, p := range nextM.Permissions {
		if !prevSet[p] {
			return true
		}
	}
	return false
}

// EffectivePermissions returns granted ∩ declared permissions for an installed plugin.
func EffectivePermissions(p InstalledPlugin) []string {
	if p.GrantedAt <= 0 {
		return nil
	}
	return intersectPermissions(p.GrantedPermissions, p.Manifest.Permissions)
}

// HasGrantedPermission reports whether perm is both declared by manifest and granted by the user.
func HasGrantedPermission(p InstalledPlugin, perm string) bool {
	for _, g := range EffectivePermissions(p) {
		if g == perm {
			return true
		}
	}
	return false
}

func (s *Service) loadOne(entry registryEntry) InstalledPlugin {
	p := InstalledPlugin{
		ID:          entry.ID,
		Enabled:     entry.Enabled,
		Settings:    cloneSettings(entry.Settings),
		DevPath:     entry.DevPath,
		InstalledAt: entry.InstalledAt,
		GrantedAt:   entry.GrantedAt,
		Tier:        TierSafe,
	}
	dir := s.dirForEntry(entry)
	m, err := readManifestDir(dir)
	if err != nil {
		p.Error = err.Error()
		p.Manifest = Manifest{
			SchemaVersion: CurrentSchemaVersion,
			ID:            entry.ID,
			Version:       "0.0.0",
			Name:          map[string]string{"en": entry.ID, "zh": entry.ID},
		}
		return p
	}
	if m.ID != entry.ID {
		p.Error = fmt.Sprintf("manifest id %q mismatches registered id %q", m.ID, entry.ID)
		p.Manifest = m
		return p
	}
	p.Manifest = m
	p.Tier = ComputeTrustTier(m)
	p.GrantedPermissions = intersectPermissions(entry.GrantedPermissions, m.Permissions)
	p.ResolvedStyles = readStyles(dir, m.Contributes.Styles)
	p.ResolvedUISlots = resolveUISlots(entry.ID, dir, m.Contributes.UISlots)
	p.ResolvedStudios = resolveStudios(entry.ID, dir, m.Contributes.Studios)
	return p
}

func readManifestDir(dir string) (Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(dir, manifestFileName))
	if err != nil {
		return Manifest{}, fmt.Errorf("read %s: %w", manifestFileName, err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse %s: %w", manifestFileName, err)
	}
	if err := ValidateManifest(&m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

var (
	cssImportRe = regexp.MustCompile(`(?is)@import\b[^;]*(?:;|$)`)
	cssURLRe    = regexp.MustCompile(`(?is)url\(\s*(?:'([^']*)'|"([^"]*)"|([^)'"\s]+))\s*\)`)
)

// SanitizePluginCSS strips @import rules and blocks external/scripted url(...) schemes.
func SanitizePluginCSS(raw string) string {
	cleaned := cssImportRe.ReplaceAllString(raw, "")
	return cssURLRe.ReplaceAllStringFunc(cleaned, func(match string) string {
		sub := cssURLRe.FindStringSubmatch(match)
		if len(sub) < 4 {
			return `url("about:invalid")`
		}
		target := sub[1]
		if target == "" {
			target = sub[2]
		}
		if target == "" {
			target = sub[3]
		}
		target = strings.TrimSpace(target)
		lower := strings.ToLower(target)
		if target == "" ||
			strings.HasPrefix(lower, "plugin:") ||
			strings.HasPrefix(lower, "workbench-asset:") ||
			strings.HasPrefix(lower, "data:") ||
			strings.HasPrefix(target, "#") {
			return match
		}
		if !strings.Contains(target, ":") && !strings.HasPrefix(target, "//") {
			return match
		}
		return `url("about:invalid")`
	})
}

func readStyles(dir string, paths []string) []PluginStyleAsset {
	if len(paths) == 0 {
		return nil
	}
	out := make([]PluginStyleAsset, 0, len(paths))
	for _, rel := range paths {
		_, data, ok := resolveSafeAssetFile(dir, rel)
		if !ok || len(data) > MaxStyleBytes {
			continue
		}
		out = append(out, PluginStyleAsset{Path: rel, Code: SanitizePluginCSS(string(data))})
	}
	return out
}

func (s *Service) persistLocked() error {
	disk := registryDisk{Plugins: s.entries}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.registryPath(), data)
}

func (s *Service) listLocked() []InstalledPlugin {
	ids := make([]string, 0, len(s.plugins))
	for id := range s.plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]InstalledPlugin, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneInstalled(s.plugins[id]))
	}
	return out
}

func (s *Service) emitList(snapshot []InstalledPlugin) {
	s.SyncConsumers()
	if s.onChange != nil {
		s.onChange(snapshot)
	}
}

func (s *Service) List() []InstalledPlugin {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked()
}

func (s *Service) Get(id string) (InstalledPlugin, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plugins[id]
	if !ok {
		return InstalledPlugin{}, false
	}
	return cloneInstalled(p), true
}

func (s *Service) InstallFile(filePath string) (InstalledPlugin, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return InstalledPlugin{}, err
	}
	if info.Size() > MaxZipBytes {
		return InstalledPlugin{}, ErrTooLarge
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return InstalledPlugin{}, err
	}
	return s.InstallData(data)
}

func (s *Service) InstallData(zipBytes []byte) (InstalledPlugin, error) {
	if len(zipBytes) > MaxZipBytes {
		return InstalledPlugin{}, ErrTooLarge
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("%w: invalid zip: %v", ErrInvalid, err)
	}
	if len(zr.File) > MaxZipEntries {
		return InstalledPlugin{}, fmt.Errorf("%w: too many archive entries", ErrTooLarge)
	}

	manifest, err := readZipManifest(zr)
	if err != nil {
		return InstalledPlugin{}, err
	}

	if err := os.MkdirAll(s.tmpDir(), 0o700); err != nil {
		return InstalledPlugin{}, err
	}
	stageDir, err := os.MkdirTemp(s.tmpDir(), "install-*")
	if err != nil {
		return InstalledPlugin{}, err
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	if err := extractZipSafe(zr, stageDir); err != nil {
		return InstalledPlugin{}, err
	}

	s.mu.Lock()
	prev, existed := s.entries[manifest.ID]
	prevPlug := s.plugins[manifest.ID]
	newTier := ComputeTrustTier(manifest)
	entry := registryEntry{
		ID:              manifest.ID,
		PackageRevision: uuid.NewString(),
		Enabled:         newTier == TierSafe,
		Settings:        prev.Settings,
		InstalledAt:     time.Now().UnixMilli(),
	}
	if existed {
		if hasPrivilegeEscalation(prevPlug.Manifest, manifest, prevPlug.Tier, newTier) {
			entry.Enabled = false
			entry.GrantedPermissions = nil
			entry.GrantedAt = 0
		} else {
			entry.Enabled = prev.Enabled
			entry.GrantedAt = prev.GrantedAt
			entry.GrantedPermissions = intersectPermissions(prev.GrantedPermissions, manifest.Permissions)
		}
	}
	if err := os.MkdirAll(s.installedDir(), 0o700); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	targetDir := s.dirForEntry(entry)
	if err := os.Rename(stageDir, targetDir); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	cleanupStage = false

	installed := s.loadOne(entry)
	s.entries[manifest.ID] = entry
	if err := s.persistLocked(); err != nil {
		if existed {
			s.entries[manifest.ID] = prev
		} else {
			delete(s.entries, manifest.ID)
		}
		_ = os.RemoveAll(targetDir)
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	s.plugins[manifest.ID] = installed
	if existed && prev.DevPath == "" {
		_ = os.RemoveAll(s.dirForEntry(prev))
	}
	snap := s.listLocked()
	s.mu.Unlock()
	s.emitList(snap)
	return cloneInstalled(installed), nil
}

func normalizeZipEntryName(raw string) (string, bool) {
	if strings.ContainsRune(raw, '\x00') || strings.ContainsRune(raw, '\\') {
		return "", false
	}
	if strings.HasPrefix(raw, "/") || (len(raw) >= 2 && raw[1] == ':') {
		return "", false
	}
	clean := path.Clean(raw)
	clean = strings.TrimPrefix(clean, "./")
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

func validateZipEntriesUnique(zr *zip.Reader) error {
	seen := make(map[string]bool, len(zr.File))
	manifestCount := 0
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlinks are not allowed in plugin packages", ErrInvalid)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		norm, ok := normalizeZipEntryName(f.Name)
		if !ok {
			return fmt.Errorf("%w: unsafe archive entry %q", ErrInvalid, f.Name)
		}
		if seen[norm] {
			return fmt.Errorf("%w: duplicate archive entry %q", ErrInvalid, norm)
		}
		seen[norm] = true
		if norm == manifestFileName {
			manifestCount++
		}
	}
	if manifestCount == 0 {
		return fmt.Errorf("%w: missing %s at archive root", ErrInvalid, manifestFileName)
	}
	if manifestCount > 1 {
		return fmt.Errorf("%w: duplicate %s in archive", ErrInvalid, manifestFileName)
	}
	return nil
}

func readZipManifest(zr *zip.Reader) (Manifest, error) {
	if err := validateZipEntriesUnique(zr); err != nil {
		return Manifest{}, err
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		norm, ok := normalizeZipEntryName(f.Name)
		if !ok || norm != manifestFileName {
			continue
		}
		if f.UncompressedSize64 > 1<<20 {
			return Manifest{}, fmt.Errorf("%w: manifest.json too large", ErrTooLarge)
		}
		rc, err := f.Open()
		if err != nil {
			return Manifest{}, err
		}
		raw, err := io.ReadAll(io.LimitReader(rc, (1<<20)+1))
		_ = rc.Close()
		if err != nil {
			return Manifest{}, err
		}
		if len(raw) > 1<<20 {
			return Manifest{}, fmt.Errorf("%w: manifest.json too large", ErrTooLarge)
		}
		var m Manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			return Manifest{}, fmt.Errorf("%w: parse manifest.json: %v", ErrInvalid, err)
		}
		if err := ValidateManifest(&m); err != nil {
			return Manifest{}, err
		}
		return m, nil
	}
	return Manifest{}, fmt.Errorf("%w: missing %s at archive root", ErrInvalid, manifestFileName)
}

func extractZipSafe(zr *zip.Reader, dest string) error {
	if err := validateZipEntriesUnique(zr); err != nil {
		return err
	}
	baseAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	var total int64
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlinks are not allowed in plugin packages", ErrInvalid)
		}
		clean := filepath.Clean(filepath.FromSlash(f.Name))
		if clean == "." || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return fmt.Errorf("%w: unsafe archive entry %q", ErrInvalid, f.Name)
		}
		target := filepath.Join(baseAbs, clean)
		if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
			return fmt.Errorf("%w: archive entry escapes target %q", ErrInvalid, f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = rc.Close()
			return err
		}
		rem := int64(MaxUncompressedBytes) - total
		n, copyErr := io.Copy(out, io.LimitReader(rc, rem+1))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		total += n
		if total > MaxUncompressedBytes {
			return fmt.Errorf("%w: uncompressed payload exceeds limit", ErrTooLarge)
		}
	}
	return nil
}

func (s *Service) MountDevDir(dir string) (InstalledPlugin, error) {
	absDir, err := filepath.Abs(strings.TrimSpace(dir))
	if err != nil {
		return InstalledPlugin{}, err
	}
	st, err := os.Stat(absDir)
	if err != nil || !st.IsDir() {
		return InstalledPlugin{}, fmt.Errorf("%w: directory not found", ErrInvalid)
	}
	m, err := readManifestDir(absDir)
	if err != nil {
		return InstalledPlugin{}, err
	}

	s.mu.Lock()
	prev, existed := s.entries[m.ID]
	prevPlug := s.plugins[m.ID]
	newTier := ComputeTrustTier(m)
	entry := registryEntry{
		ID:          m.ID,
		Enabled:     newTier == TierSafe,
		Settings:    prev.Settings,
		DevPath:     absDir,
		InstalledAt: time.Now().UnixMilli(),
	}
	if existed {
		if hasPrivilegeEscalation(prevPlug.Manifest, m, prevPlug.Tier, newTier) {
			entry.Enabled = false
			entry.GrantedPermissions = nil
			entry.GrantedAt = 0
		} else {
			entry.Enabled = prev.Enabled
			entry.GrantedAt = prev.GrantedAt
			entry.GrantedPermissions = intersectPermissions(prev.GrantedPermissions, m.Permissions)
		}
	}
	s.entries[m.ID] = entry
	installed := s.loadOne(entry)
	if err := s.persistLocked(); err != nil {
		if existed {
			s.entries[m.ID] = prev
		} else {
			delete(s.entries, m.ID)
		}
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	s.plugins[m.ID] = installed
	snap := s.listLocked()
	s.mu.Unlock()
	s.emitList(snap)
	return cloneInstalled(installed), nil
}

func (s *Service) Reload(id string) (InstalledPlugin, error) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrNotFound
	}
	prevPlug := s.plugins[id]
	reloaded := s.loadOne(entry)
	if reloaded.Error == "" && hasPrivilegeEscalation(prevPlug.Manifest, reloaded.Manifest, prevPlug.Tier, reloaded.Tier) {
		entry.Enabled = false
		entry.GrantedPermissions = nil
		entry.GrantedAt = 0
		reloaded.Enabled = false
		reloaded.GrantedPermissions = nil
		reloaded.GrantedAt = 0
		s.entries[id] = entry
		if err := s.persistLocked(); err != nil {
			s.mu.Unlock()
			return InstalledPlugin{}, err
		}
	}
	s.plugins[id] = reloaded
	snap := s.listLocked()
	s.mu.Unlock()
	if s.bridge != nil {
		s.bridge.ClosePluginMounts(id)
	}
	s.emitList(snap)
	return cloneInstalled(reloaded), nil
}

// Grant persists user-confirmed permission grants for a plugin (grant ∩ declared).
func (s *Service) Grant(id string, permissions []string) (InstalledPlugin, error) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrNotFound
	}
	p := s.plugins[id]
	if p.Error != "" {
		s.mu.Unlock()
		return InstalledPlugin{}, fmt.Errorf("%w: %s", ErrInvalid, p.Error)
	}
	granted := intersectPermissions(permissions, p.Manifest.Permissions)
	entry.GrantedPermissions = granted
	entry.GrantedAt = time.Now().UnixMilli()
	s.entries[id] = entry
	p.GrantedPermissions = granted
	p.GrantedAt = entry.GrantedAt
	s.plugins[id] = p
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	snap := s.listLocked()
	s.mu.Unlock()
	s.emitList(snap)
	return cloneInstalled(p), nil
}

func (s *Service) SetEnabled(id string, enabled bool) (InstalledPlugin, error) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrNotFound
	}
	p := s.plugins[id]
	if enabled && p.Tier != TierSafe && entry.GrantedAt <= 0 {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrPermissionRequired
	}
	entry.Enabled = enabled
	s.entries[id] = entry
	p.Enabled = enabled
	s.plugins[id] = p
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	snap := s.listLocked()
	s.mu.Unlock()
	if !enabled && s.bridge != nil {
		s.bridge.ClosePluginMounts(id)
	}
	s.emitList(snap)
	return cloneInstalled(p), nil
}

func (s *Service) SetSettings(id string, settings map[string]any) (InstalledPlugin, error) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrNotFound
	}
	entry.Settings = cloneSettings(settings)
	s.entries[id] = entry
	p := s.plugins[id]
	p.Settings = cloneSettings(settings)
	s.plugins[id] = p
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	snap := s.listLocked()
	s.mu.Unlock()
	s.emitList(snap)
	return cloneInstalled(p), nil
}

func (s *Service) Uninstall(id string) error {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return ErrNotFound
	}
	delete(s.entries, id)
	if err := s.persistLocked(); err != nil {
		s.entries[id] = entry
		s.mu.Unlock()
		return err
	}
	delete(s.plugins, id)
	if entry.DevPath == "" {
		_ = os.RemoveAll(s.dirForEntry(entry))
	}
	if s.kv != nil {
		_ = s.kv.ClearPlugin(id)
	}
	snap := s.listLocked()
	s.mu.Unlock()
	if s.bridge != nil {
		s.bridge.ClosePluginMounts(id)
	}
	s.emitList(snap)
	return nil
}

// RootDir returns the plugins service root directory (userData/plugins).
func (s *Service) RootDir() string { return s.root }

// ResolveRoot 返回已启用插件在磁盘上的根目录，供 plugin:// 资产网关校验与读取。
func (s *Service) ResolveRoot(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || !entry.Enabled {
		return ""
	}
	return s.dirForEntry(entry)
}

func cloneSettings(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneInstalled(in InstalledPlugin) InstalledPlugin {
	out := in
	out.Settings = cloneSettings(in.Settings)
	if len(in.GrantedPermissions) > 0 {
		out.GrantedPermissions = append([]string(nil), in.GrantedPermissions...)
	}
	if len(in.ResolvedStyles) > 0 {
		out.ResolvedStyles = append([]PluginStyleAsset(nil), in.ResolvedStyles...)
	}
	if len(in.ResolvedUISlots) > 0 {
		out.ResolvedUISlots = append([]PluginUISlotAsset(nil), in.ResolvedUISlots...)
	}
	if len(in.ResolvedStudios) > 0 {
		out.ResolvedStudios = make([]PluginStudioAsset, len(in.ResolvedStudios))
		for i, st := range in.ResolvedStudios {
			cp := st
			if st.Title != nil {
				cp.Title = make(map[string]string, len(st.Title))
				for k, v := range st.Title {
					cp.Title[k] = v
				}
			}
			cp.FileExtensions = append([]string(nil), st.FileExtensions...)
			cp.Capabilities = append([]string(nil), st.Capabilities...)
			out.ResolvedStudios[i] = cp
		}
	}
	return out
}
