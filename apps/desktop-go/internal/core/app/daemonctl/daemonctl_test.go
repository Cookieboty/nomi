package daemonctl

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/mobilecprelay"
)

func TestDaemonCtlLifecycleAndHotLinkOps(t *testing.T) {
	security.UseMockKeyring()
	t.Cleanup(func() { security.SetKeyringBackend(nil) })

	relaySrv := mobilecprelay.New(mobilecprelay.Config{})
	hs := httptest.NewServer(relaySrv.Handler())
	t.Cleanup(hs.Close)
	relayURL := "ws" + strings.TrimPrefix(hs.URL, "http")

	dir := t.TempDir()
	svc := mobilecp.New(mobilecp.Options{
		UserData:     dir,
		SettingsFile: filepath.Join(dir, "settings.json"),
	})
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)

	srv, err := Start(dir, svc)
	if err != nil {
		t.Fatalf("daemonctl.Start: %v", err)
	}
	t.Cleanup(srv.Close)

	raw, err := Call(context.Background(), dir, Request{
		Op:       "link.create",
		Name:     "gpu-box",
		RelayURL: relayURL,
		Scopes:   []string{"control"},
	})
	if err != nil {
		t.Fatalf("link.create: %v", err)
	}
	var info mobilecp.StaticLinkInfo
	if err := json.Unmarshal(raw, &info); err != nil || !strings.HasPrefix(info.Link, "nomi-link://v1#") {
		t.Fatalf("unexpected link.create result: %s (%v)", raw, err)
	}
	rawBoot, err := Call(context.Background(), dir, Request{
		Op: "pair.bootstrap",
		Pair: &mobilecp.SSHPairRequest{
			ClientName: "MacBook",
			Scopes:     []string{"control"},
		},
	})
	if err != nil {
		t.Fatalf("pair.bootstrap: %v", err)
	}
	var pairResp mobilecp.SSHPairResponse
	if err := json.Unmarshal(rawBoot, &pairResp); err != nil || pairResp.DeviceToken == "" {
		t.Fatalf("unexpected pair.bootstrap response: %s (%v)", rawBoot, err)
	}
	if _, err := Call(context.Background(), dir, Request{Op: "link.revoke", DeviceID: info.Device.ID}); err != nil {
		t.Fatalf("link.revoke: %v", err)
	}
}

func TestDaemonCtlShortPathUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket test runs on non-Windows only")
	}
	security.UseMockKeyring()
	t.Cleanup(func() { security.SetKeyringBackend(nil) })

	shortDir, err := os.MkdirTemp("/tmp", "nd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortDir) })

	sockPath := filepath.Join(shortDir, socketFileName)
	if len(sockPath) > maxUnixSocketPathLen {
		t.Fatalf("expected short socket path <= %d bytes, got %d (%s)", maxUnixSocketPathLen, len(sockPath), sockPath)
	}

	svc := mobilecp.New(mobilecp.Options{
		UserData:     shortDir,
		SettingsFile: filepath.Join(shortDir, "settings.json"),
	})
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)

	srv, err := Start(shortDir, svc)
	if err != nil {
		t.Fatalf("daemonctl.Start(shortDir): %v", err)
	}
	t.Cleanup(srv.Close)

	info, err := os.Lstat(sockPath)
	if err != nil {
		t.Fatalf("expected daemon.sock to exist: %v", err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("unexpected daemon.sock mode: %v", info.Mode())
	}
	if _, err := Call(context.Background(), shortDir, Request{Op: "status"}); err != nil {
		t.Fatalf("status call over unix socket failed: %v", err)
	}
}
