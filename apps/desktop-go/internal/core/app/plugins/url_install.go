package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	InstallOriginURLImport = "url-import"
	maxURLImportBytes      = 32 << 20
)

var (
	githubRepoPathRe = regexp.MustCompile(`^/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	githubTreePathRe = regexp.MustCompile(`^/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/tree/([^/]+)(?:/(.*))?$`)
)

// resolveInstallTarget converts a GitHub repository/tree URL into a codeload zip URL + subdir,
// or returns a direct public HTTPS archive URL as-is.
func resolveInstallTarget(rawURL string) (downloadURL, subDir string, isGitHub bool, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", "", false, fmt.Errorf("%w: only public https:// URLs are supported", ErrInvalidMarketplace)
	}
	if isBlockedMarketplaceURL(u.String(), false) {
		return "", "", false, ErrMarketplaceBlocked
	}
	host := strings.ToLower(u.Hostname())
	if host == "github.com" || host == "www.github.com" {
		if m := githubTreePathRe.FindStringSubmatch(u.Path); len(m) == 5 {
			owner, repo, ref, sub := m[1], m[2], m[3], strings.Trim(m[4], "/")
			return fmt.Sprintf("https://codeload.github.com/%s/%s/zip/%s", owner, repo, url.PathEscape(ref)), sub, true, nil
		}
		if m := githubRepoPathRe.FindStringSubmatch(u.Path); len(m) == 3 {
			owner, repo := m[1], m[2]
			return fmt.Sprintf("https://codeload.github.com/%s/%s/zip/HEAD", owner, repo), "", true, nil
		}
	}
	return u.String(), "", false, nil
}

// InstallFromURL downloads a .nomiplugin / .zip archive or GitHub repository URL over public HTTPS
// (with SSRF protection, optional SHA-256 verification, and no symlink extraction).
// Non-safe packages remain disabled until the user explicitly reviews and grants permissions.
func (s *Service) InstallFromURL(ctx context.Context, rawURL, expectedSHA256 string) (InstalledPlugin, error) {
	downloadURL, subDir, isGitHub, err := resolveInstallTarget(rawURL)
	if err != nil {
		return InstalledPlugin{}, err
	}
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if expected != "" && !isHexSha256(expected) {
		return InstalledPlugin{}, fmt.Errorf("%w: invalid sha256", ErrInvalid)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return InstalledPlugin{}, err
	}
	client := newMarketplaceHTTPClient(false, 60*time.Second)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrMarketplaceBlocked) || strings.Contains(err.Error(), ErrMarketplaceBlocked.Error()) {
			return InstalledPlugin{}, ErrMarketplaceBlocked
		}
		return InstalledPlugin{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return InstalledPlugin{}, fmt.Errorf("plugin download HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxURLImportBytes+1))
	if err != nil {
		return InstalledPlugin{}, err
	}
	if len(raw) > maxURLImportBytes {
		return InstalledPlugin{}, ErrTooLarge
	}
	sum := sha256.Sum256(raw)
	pkgSHA := hex.EncodeToString(sum[:])
	if expected != "" && pkgSHA != expected {
		return InstalledPlugin{}, ErrChecksumMismatch
	}
	return s.installArchiveBytes(raw, pkgSHA, subDir, isGitHub, InstallOriginURLImport, rawURL)
}

func (s *Service) installArchiveBytes(zipBytes []byte, pkgSHA, subDir string, stripTopLevel bool, origin, sourceURL string) (InstalledPlugin, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("%w: invalid zip: %v", ErrInvalid, err)
	}
	if len(zr.File) > MaxZipEntries {
		return InstalledPlugin{}, fmt.Errorf("%w: too many archive entries", ErrTooLarge)
	}
	if err := os.MkdirAll(s.tmpDir(), 0o700); err != nil {
		return InstalledPlugin{}, err
	}
	stageDir, err := os.MkdirTemp(s.tmpDir(), "url-import-*")
	if err != nil {
		return InstalledPlugin{}, err
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()
	if err := extractZipRawSafe(zr, stageDir); err != nil {
		return InstalledPlugin{}, err
	}

	rootDir := stageDir
	if stripTopLevel {
		if ents, rerr := os.ReadDir(stageDir); rerr == nil && len(ents) == 1 && ents[0].IsDir() {
			rootDir = filepath.Join(stageDir, ents[0].Name())
		}
	}
	if cleanSub := strings.Trim(path.Clean("/"+subDir), "/"); cleanSub != "" {
		cand := filepath.Join(rootDir, filepath.FromSlash(cleanSub))
		realBase, _ := filepath.EvalSymlinks(rootDir)
		realCand, rerr := filepath.EvalSymlinks(cand)
		if rerr != nil || !strings.HasPrefix(realCand, realBase+string(filepath.Separator)) {
			return InstalledPlugin{}, fmt.Errorf("%w: subdirectory %q not found", ErrInvalid, subDir)
		}
		rootDir = realCand
	}

	manifest, synthesized, err := readCompatManifestDir(rootDir)
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("%w: no compatible manifest found: %v", ErrInvalid, err)
	}
	if manifest.ID == LibraryID {
		return InstalledPlugin{}, ErrInvalid
	}
	if synthesized {
		if err := writeSynthesizedManifestIfMissing(rootDir, manifest); err != nil {
			return InstalledPlugin{}, err
		}
	}

	unlock := s.lockPluginInstall(manifest.ID)
	defer unlock()

	treeSHA, err := computeDirTreeSHA256(rootDir)
	if err != nil {
		return InstalledPlugin{}, err
	}
	s.mu.Lock()
	prev, existed := s.entries[manifest.ID]
	if prev.Builtin {
		s.mu.Unlock()
		return InstalledPlugin{}, fmt.Errorf("%w: cannot overwrite builtin plugin %q", ErrInvalid, manifest.ID)
	}
	newTier := ComputeTrustTier(manifest)
	entry := registryEntry{
		ID:              manifest.ID,
		InstallOrigin:   origin,
		MarketplaceURL:  strings.TrimSpace(sourceURL),
		PackageSHA256:   pkgSHA,
		TreeSHA256:      treeSHA,
		PackageRevision: uuid.NewString(),
		Enabled:         newTier == TierSafe,
		Settings:        cloneSettings(prev.Settings),
		InstalledAt:     time.Now().UnixMilli(),
	}
	if newTier != TierSafe {
		entry.Enabled = false
		entry.GrantedPermissions = nil
		entry.GrantedAt = 0
	}
	if err := os.MkdirAll(s.installedDir(), 0o700); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	targetDir := s.dirForEntry(entry)
	if err := os.Rename(rootDir, targetDir); err != nil {
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	if rootDir != stageDir {
		_ = os.RemoveAll(stageDir)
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
