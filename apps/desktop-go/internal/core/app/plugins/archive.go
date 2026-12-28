package plugins

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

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

func validateZipEntriesBasic(zr *zip.Reader) (int, error) {
	seen := make(map[string]bool, len(zr.File))
	manifestCount := 0
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return 0, fmt.Errorf("%w: symlinks are not allowed in plugin packages", ErrInvalid)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		norm, ok := normalizeZipEntryName(f.Name)
		if !ok {
			return 0, fmt.Errorf("%w: unsafe archive entry %q", ErrInvalid, f.Name)
		}
		if seen[norm] {
			return 0, fmt.Errorf("%w: duplicate archive entry %q", ErrInvalid, norm)
		}
		seen[norm] = true
		if norm == manifestFileName {
			manifestCount++
		}
	}
	return manifestCount, nil
}

func validateZipEntriesUnique(zr *zip.Reader) error {
	manifestCount, err := validateZipEntriesBasic(zr)
	if err != nil {
		return err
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
	return extractZipEntriesSafe(zr, dest)
}

func extractZipRawSafe(zr *zip.Reader, dest string) error {
	if _, err := validateZipEntriesBasic(zr); err != nil {
		return err
	}
	return extractZipEntriesSafe(zr, dest)
}

func extractZipEntriesSafe(zr *zip.Reader, dest string) error {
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
