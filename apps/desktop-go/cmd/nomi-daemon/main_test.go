package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
)

func TestCaptureBootstrapLinkScrubsEnv(t *testing.T) {
	t.Setenv("NOMI_LINK", "nomi-link://v1#abc")
	t.Setenv("NOMI_LINK_FILE", "/tmp/should-be-cleared")
	got, err := captureBootstrapLink()
	if err != nil {
		t.Fatalf("captureBootstrapLink: %v", err)
	}
	if got != "nomi-link://v1#abc" {
		t.Fatalf("unexpected link: %q", got)
	}
	if os.Getenv("NOMI_LINK") != "" || os.Getenv("NOMI_LINK_FILE") != "" {
		t.Fatalf("NOMI_LINK* env vars must be scrubbed immediately")
	}
}

func TestLinkImportRejectsPlaintextArgvAndAcceptsStdin(t *testing.T) {
	t.Cleanup(func() { security.SetKeyringBackend(nil) })
	dir := t.TempDir()
	t.Setenv("NOMI_USER_DATA", dir)

	var out bytes.Buffer
	err := run([]string{"link", "import", "--link", "nomi-link://v1#secret"}, nil, &out, "")
	if err == nil {
		t.Fatalf("expected error rejecting plaintext --link flag")
	}

	out.Reset()
	if err := run([]string{"link", "create", "--name", "box-1", "--relay", "ws://127.0.0.1:47910"}, nil, &out, ""); err != nil {
		t.Fatalf("link create: %v", err)
	}
	link := strings.TrimSpace(out.String())
	if !strings.HasPrefix(link, "nomi-link://v1#") {
		t.Fatalf("unexpected generated link: %q", link)
	}

	out.Reset()
	if err := run([]string{"link", "import", "--stdin"}, strings.NewReader(link+"\n"), &out, ""); err != nil {
		t.Fatalf("link import --stdin: %v", err)
	}

	out.Reset()
	pairReq, _ := json.Marshal(mobilecp.SSHPairRequest{ClientName: "Laptop", Scopes: []string{"control"}})
	if err := run([]string{"pair", "--stdin"}, bytes.NewReader(pairReq), &out, ""); err != nil {
		t.Fatalf("pair --stdin: %v", err)
	}
	var pairResp mobilecp.SSHPairResponse
	if err := json.Unmarshal(out.Bytes(), &pairResp); err != nil || pairResp.DeviceToken == "" {
		t.Fatalf("invalid pair response: %s (%v)", out.String(), err)
	}
}

func TestBootstrapAndImportLinkFileRequirePrivateMode(t *testing.T) {
	t.Cleanup(func() { security.SetKeyringBackend(nil) })
	dir := t.TempDir()
	t.Setenv("NOMI_USER_DATA", dir)

	var out bytes.Buffer
	if err := run([]string{"link", "create", "--name", "box-priv", "--relay", "ws://127.0.0.1:47910"}, nil, &out, ""); err != nil {
		t.Fatalf("link create: %v", err)
	}
	link := strings.TrimSpace(out.String())

	privFile := filepath.Join(dir, "link-0600")
	if err := os.WriteFile(privFile, []byte(link+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NOMI_LINK", "")
	t.Setenv("NOMI_LINK_FILE", privFile)
	got, err := captureBootstrapLink()
	if err != nil || got != link {
		t.Fatalf("captureBootstrapLink(0600): got=%q err=%v", got, err)
	}

	out.Reset()
	if err := run([]string{"link", "import", "--link-file", privFile}, nil, &out, ""); err != nil {
		t.Fatalf("link import --link-file (0600): %v", err)
	}

	if runtime.GOOS == "windows" {
		return
	}
	openFile := filepath.Join(dir, "link-0644")
	if err := os.WriteFile(openFile, []byte(link+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NOMI_LINK", "")
	t.Setenv("NOMI_LINK_FILE", openFile)
	if _, err := captureBootstrapLink(); err == nil {
		t.Fatalf("expected captureBootstrapLink to reject 0644 file")
	}

	out.Reset()
	if err := run([]string{"link", "import", "--link-file", openFile}, nil, &out, ""); err == nil {
		t.Fatalf("expected link import --link-file to reject 0644 file")
	}
}
