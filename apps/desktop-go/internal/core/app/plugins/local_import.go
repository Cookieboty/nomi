package plugins

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
)

const (
	InstallOriginMarketplace = "marketplace"
	InstallOriginLocalImport = "local-import"
	InstallOriginBuiltin     = "builtin"
	InstallOriginDev         = "dev"
)

// SetCharacterValidator registers a callback that validates each contributed character pack directory
// during local import (keeping app/plugins decoupled from companion/charcontract).
func (s *Service) SetCharacterValidator(fn func(dir string) error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.charValidator = fn
	s.mu.Unlock()
}

// ImportLocalFile imports a .nomiplugin/.zip chosen via the host's native file picker dialog.
// Unlike unverified directory mounts, imported archives are unpacked into an immutable
// installed/<id>@<packageRevision>/ directory and protected by PackageSHA256 + TreeSHA256.
// TierSafe pure-asset packages (characters/backgrounds/themes) enable automatically after validation;
// sandboxed/native packages remain disabled until the user explicitly grants permissions.
func (s *Service) ImportLocalFile(filePath string) (InstalledPlugin, error) {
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
	return s.ImportLocalData(data)
}

// ImportLocalData validates and installs a locally imported .nomiplugin zip payload.
func (s *Service) ImportLocalData(zipBytes []byte) (InstalledPlugin, error) {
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
	sum := sha256.Sum256(zipBytes)
	pkgSHA := hex.EncodeToString(sum[:])
	manifest, err := readZipManifest(zr)
	if err != nil {
		// Fall back to compatible formats (nomi-plugin.json / agent-plugins.org plugin.json / workflow.yaml).
		return s.installArchiveBytes(zipBytes, pkgSHA, "", false, InstallOriginLocalImport, "")
	}

	unlock := s.lockPluginInstall(manifest.ID)
	defer unlock()

	if err := os.MkdirAll(s.tmpDir(), 0o700); err != nil {
		return InstalledPlugin{}, err
	}
	stageDir, err := os.MkdirTemp(s.tmpDir(), "import-*")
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
	charValidator := s.charValidator
	s.mu.Unlock()
	if charValidator != nil {
		for _, rel := range manifest.Contributes.Characters {
			subDir, ok := resolveSafeAssetDir(stageDir, rel)
			if !ok {
				return InstalledPlugin{}, invalidf("invalid character pack %q", rel)
			}
			if err := charValidator(subDir); err != nil {
				return InstalledPlugin{}, fmt.Errorf("%w: character pack %q: %v", ErrInvalid, rel, err)
			}
		}
	}

	treeSHA, err := computeDirTreeSHA256(stageDir)
	if err != nil {
		return InstalledPlugin{}, err
	}

	s.mu.Lock()
	prev, existed := s.entries[manifest.ID]
	prevPlug := s.plugins[manifest.ID]
	if prev.Builtin {
		s.mu.Unlock()
		return InstalledPlugin{}, fmt.Errorf("%w: cannot overwrite builtin plugin %q", ErrInvalid, manifest.ID)
	}
	newTier := ComputeTrustTier(manifest)
	entry := registryEntry{
		ID:              manifest.ID,
		InstallOrigin:   InstallOriginLocalImport,
		PackageSHA256:   pkgSHA,
		TreeSHA256:      treeSHA,
		PackageRevision: uuid.NewString(),
		Enabled:         newTier == TierSafe,
		Settings:        cloneSettings(prev.Settings),
		InstalledAt:     time.Now().UnixMilli(),
	}
	if existed && !prevPlug.RequiresMarketplaceInstall && prev.effectiveOrigin() == InstallOriginLocalImport {
		if newTier != TierSafe && (prev.TreeSHA256 == "" || prev.TreeSHA256 != treeSHA) {
			// 本地导入包无法独立验证同一发布者身份，内容变更时强制重新授权
			entry.Enabled = false
			entry.GrantedPermissions = nil
			entry.GrantedAt = 0
		} else if hasPrivilegeEscalation(prevPlug.Manifest, manifest, prevPlug.Tier, newTier) {
			entry.Enabled = false
			entry.GrantedPermissions = nil
			entry.GrantedAt = 0
		} else {
			entry.Enabled = prev.Enabled || newTier == TierSafe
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
	if err := validateLoaded(targetDir, installed); err != nil {
		_ = os.RemoveAll(targetDir)
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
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
	s.bridge.ClosePluginMounts(manifest.ID)
	oldDir := ""
	if existed && prev.DevPath == "" && !prev.Builtin {
		prevDir := s.dirForEntry(prev)
		if prevDir != targetDir {
			oldDir = prevDir
		}
	}
	s.mu.Unlock()
	s.emitList()
	if oldDir != "" {
		_ = os.RemoveAll(oldDir)
	}
	return cloneInstalled(installed), nil
}
