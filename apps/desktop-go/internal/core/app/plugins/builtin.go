package plugins

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	LibraryID       = "nomi.artifact-library"
	CanvasID        = "nomi.studio.canvas"
	ACPAgentsPackID = "nomi.acp-agents-pack"
)

//go:embed acp_pack/manifest.json acp_pack/agents/acp-agents.json
var acpPack embed.FS

// RegisterACPAgentsPack registers the opt-in built-in declarative ACP CLI bundle (disabled by default).
func (s *Service) RegisterACPAgentsPack() error {
	fsys, err := fs.Sub(acpPack, "acp_pack")
	if err != nil {
		return err
	}
	_, err = s.registerBuiltinFS(fsys, false)
	return err
}

// LibraryState reports whether lightweight Markdown artifact features are allowed (`enabled`)
// and whether automatic model-driven Markdown delivery is active (`automatic`).
// Saving answers and explicit user-attached refs remain available whenever Safe Mode is off;
// automatic delivery activates once a vault plugin (e.g. nomi.artifact-library) is enabled and
// has not opted into manualOnly mode.
func (s *Service) LibraryState() (enabled, automatic bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.IsSafeMode() {
		return false, false
	}
	for _, p := range s.plugins {
		if !p.Enabled || p.Error != "" {
			continue
		}
		if p.ID == LibraryID || HasGrantedPermission(p, "bridge:artifacts.read") {
			manual, _ := p.Settings["manualOnly"].(bool)
			return true, !manual
		}
	}
	return true, false
}

// PruneRetiredBuiltins removes legacy untrusted registry entries left over from plugins
// that used to ship as built-ins (now distributed via the official workbench marketplace).
// Marketplace-installed, locally imported, and dev-mounted packages with the same ID are preserved.
func (s *Service) PruneRetiredBuiltins(ids ...string) {
	if s == nil || len(ids) == 0 {
		return
	}
	s.mu.Lock()
	changed := false
	for _, id := range ids {
		entry, ok := s.entries[id]
		if !ok || entry.Builtin || entry.DevPath != "" || entry.isTrustedArchive() {
			continue
		}
		delete(s.entries, id)
		delete(s.plugins, id)
		s.bridge.ClosePluginMounts(id)
		changed = true
		if matches, err := filepath.Glob(filepath.Join(s.root, "builtin", id+"@*")); err == nil {
			for _, m := range matches {
				_ = os.RemoveAll(m)
			}
		}
	}
	if changed {
		_ = s.persistLocked()
	}
	s.mu.Unlock()
	if changed {
		s.emitList()
	}
}

// RegisterBuiltinDir mounts an official bundled plugin directory owned by the host binary/package.
// Unlike user-supplied DevPath entries, bundled plugins are trusted first-party code and remain
// valid under marketplaceOnly mode while still preserving user enable/settings preferences.
func (s *Service) RegisterBuiltinDir(dir string) (InstalledPlugin, error) {
	return s.registerBuiltinDir(dir, false)
}

func (s *Service) registerBuiltinDir(dir string, isLibrary bool) (InstalledPlugin, error) {
	if s == nil {
		return InstalledPlugin{}, fmt.Errorf("%w: nil plugin service", ErrInvalid)
	}
	absDir, err := filepath.Abs(strings.TrimSpace(dir))
	if err != nil {
		return InstalledPlugin{}, err
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return InstalledPlugin{}, err
	}
	st, err := os.Stat(realDir)
	if err != nil || !st.IsDir() {
		return InstalledPlugin{}, fmt.Errorf("%w: builtin plugin directory not found", ErrInvalid)
	}
	m, err := readManifestDir(realDir)
	if err != nil {
		return InstalledPlugin{}, err
	}
	s.mu.Lock()
	prev, existed := s.entries[m.ID]
	// Preserve a user-installed Marketplace version if one already exists.
	if existed && prev.fromMarketplace() {
		existing := cloneInstalled(s.plugins[m.ID])
		s.mu.Unlock()
		return existing, nil
	}

	enabled := !(existed && prev.BuiltinDisabled)
	if isLibrary {
		enabled = prev.BuiltinChoice != nil && *prev.BuiltinChoice
	} else if m.ID == ACPAgentsPackID {
		enabled = prev.BuiltinChoice != nil && *prev.BuiltinChoice
	}
	grantedPerms := append([]string(nil), m.Permissions...)
	grantedAt := time.Now().UnixMilli()
	if m.ID == ACPAgentsPackID && !enabled {
		grantedPerms = nil
		grantedAt = 0
	}
	entry := registryEntry{
		BuiltinChoice:      prev.BuiltinChoice,
		ID:                 m.ID,
		Enabled:            enabled,
		Settings:           cloneSettings(prev.Settings),
		InstalledAt:        prev.InstalledAt,
		GrantedPermissions: grantedPerms,
		GrantedAt:          grantedAt,
		BuiltinDisabled:    !enabled,
		Builtin:            true,
		BuiltinDir:         realDir,
	}
	if entry.InstalledAt == 0 {
		entry.InstalledAt = entry.GrantedAt
	}

	installed := s.loadOne(entry)
	if err := validateLoaded(realDir, installed); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	s.entries[m.ID] = entry
	s.plugins[m.ID] = installed
	if err := s.persistLocked(); err != nil {
		if existed {
			s.entries[m.ID] = prev
			s.plugins[m.ID] = s.loadOne(prev)
		} else {
			delete(s.entries, m.ID)
			delete(s.plugins, m.ID)
		}
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	s.bridge.ClosePluginMounts(m.ID)
	s.mu.Unlock()
	s.emitList()
	return cloneInstalled(installed), nil
}

// RegisterBuiltinFS materializes an embedded builtin plugin FS under <root>/builtin/<id>@<version>
// and registers it as a first-party builtin plugin.
func (s *Service) RegisterBuiltinFS(fsys fs.FS) (InstalledPlugin, error) {
	return s.registerBuiltinFS(fsys, false)
}

func (s *Service) registerBuiltinFS(fsys fs.FS, isLibrary bool) (InstalledPlugin, error) {
	if s == nil || fsys == nil {
		return InstalledPlugin{}, fmt.Errorf("%w: invalid builtin fs", ErrInvalid)
	}
	rawManifest, err := fs.ReadFile(fsys, manifestFileName)
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("read embedded %s: %w", manifestFileName, err)
	}
	m, err := parseManifestBytes(rawManifest)
	if err != nil {
		return InstalledPlugin{}, err
	}
	destDir := filepath.Join(s.root, "builtin", m.ID+"@"+m.Version)
	if err := os.RemoveAll(destDir); err != nil {
		return InstalledPlugin{}, err
	}
	if err := copyEmbedFS(fsys, destDir); err != nil {
		return InstalledPlugin{}, err
	}
	return s.registerBuiltinDir(destDir, isLibrary)
}

// DiscoverBuiltinDirs locates built-in first-party plugin dist directories when running inside the monorepo.
// Spatial Canvas and Artifact Library are now distributed via the official workbench marketplace.
func DiscoverBuiltinDirs() []string {
	return nil
}

// DiscoverBuiltinFS discovers embedded first-party plugin bundles under frontend/dist/builtin-plugins.
func DiscoverBuiltinFS(dist fs.FS) []fs.FS {
	if dist == nil {
		return nil
	}
	root, err := fs.Sub(dist, "frontend/dist/builtin-plugins")
	if err != nil {
		return nil
	}
	entries, err := fs.ReadDir(root, ".")
	if err != nil {
		return nil
	}
	var out []fs.FS
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		sub, err := fs.Sub(root, ent.Name())
		if err != nil {
			continue
		}
		if _, err := fs.Stat(sub, "manifest.json"); err == nil {
			out = append(out, sub)
		}
	}
	return out
}

func copyEmbedFS(fsys fs.FS, dest string) error {
	baseAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	return fs.WalkDir(fsys, ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return os.MkdirAll(baseAbs, 0o700)
		}
		clean := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return fmt.Errorf("%w: unsafe embedded path %q", ErrInvalid, rel)
		}
		target := filepath.Join(baseAbs, clean)
		if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
			return fmt.Errorf("%w: embedded path escapes %q", ErrInvalid, rel)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		data, err := fs.ReadFile(fsys, rel)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
}
