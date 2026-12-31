package security

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHeadlessKeyringRoundTripAndPersistence(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "secrets")
	b, err := NewHeadlessKeyring(dir)
	if err != nil {
		t.Fatalf("NewHeadlessKeyring: %v", err)
	}
	if err := b.Set("Nomi", "mobile-control-device:d1", "nomi-dev-abc"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := b.Get("Nomi", "mobile-control-device:d1")
	if err != nil || got != "nomi-dev-abc" {
		t.Fatalf("Get: got=%q err=%v", got, err)
	}
	if _, err := b.Get("Nomi", "missing"); !IsKeyringNotFound(err) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	// Reload from disk to verify persistence and AES-GCM encryption.
	raw, err := os.ReadFile(filepath.Join(dir, headlessDataFile))
	if err != nil {
		t.Fatalf("read keyring.enc: %v", err)
	}
	if string(raw) == "" || containsBytes(raw, []byte("nomi-dev-abc")) {
		t.Fatalf("keyring.enc must not contain plaintext secret")
	}
	b2, err := NewHeadlessKeyring(dir)
	if err != nil {
		t.Fatalf("reload NewHeadlessKeyring: %v", err)
	}
	got, err = b2.Get("Nomi", "mobile-control-device:d1")
	if err != nil || got != "nomi-dev-abc" {
		t.Fatalf("reloaded Get: got=%q err=%v", got, err)
	}
	if err := b2.Delete("Nomi", "mobile-control-device:d1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := b2.Get("Nomi", "mobile-control-device:d1"); !IsKeyringNotFound(err) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestHeadlessKeyringSystemdCredential(t *testing.T) {
	credDir := t.TempDir()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := os.WriteFile(filepath.Join(credDir, headlessCredName), []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	dir := filepath.Join(t.TempDir(), "secrets")
	b, err := NewHeadlessKeyring(dir)
	if err != nil {
		t.Fatalf("NewHeadlessKeyring with CREDENTIALS_DIRECTORY: %v", err)
	}
	if err := b.Set("Nomi", "k1", "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, headlessMasterKeyFile)); !os.IsNotExist(err) {
		t.Fatalf("expected no master.key file when CREDENTIALS_DIRECTORY provides key")
	}
}

func TestHeadlessKeyringPermCheckUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits checked on non-Windows only")
	}
	dir := filepath.Join(t.TempDir(), "secrets")
	if _, err := NewHeadlessKeyring(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, headlessMasterKeyFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewHeadlessKeyring(dir); err == nil {
		t.Fatalf("expected fail-closed error for 0644 master.key")
	}
}

func TestStripSensitiveBootstrapEnv(t *testing.T) {
	env := []string{
		"PATH=/usr/bin",
		"NOMI_LINK=nomi-link://v1#secret",
		"NOMI_LINK_FILE=/run/secrets/link",
		"nomi_link_extra=1",
		"HOME=/home/dev",
	}
	got := StripSensitiveBootstrapEnv(env)
	if len(got) != 2 || got[0] != "PATH=/usr/bin" || got[1] != "HOME=/home/dev" {
		t.Fatalf("unexpected filtered env: %v", got)
	}
}

func TestReadPrivateFile(t *testing.T) {
	dir := t.TempDir()
	rw := filepath.Join(dir, "rw.secret")
	if err := os.WriteFile(rw, []byte("ok-rw"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPrivateFile(rw)
	if err != nil || string(got) != "ok-rw" {
		t.Fatalf("ReadPrivateFile(0600): got=%q err=%v", got, err)
	}

	ro := filepath.Join(dir, "ro.secret")
	if err := os.WriteFile(ro, []byte("ok-ro"), 0o400); err != nil {
		t.Fatal(err)
	}
	got, err = ReadPrivateFile(ro)
	if err != nil || string(got) != "ok-ro" {
		t.Fatalf("ReadPrivateFile(0400): got=%q err=%v", got, err)
	}

	if runtime.GOOS == "windows" {
		return
	}
	open := filepath.Join(dir, "open.secret")
	if err := os.WriteFile(open, []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPrivateFile(open); err == nil {
		t.Fatalf("expected error for 0644 file")
	}

	link := filepath.Join(dir, "sym.secret")
	if err := os.Symlink(rw, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPrivateFile(link); err == nil {
		t.Fatalf("expected error for symlink file")
	}
}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
