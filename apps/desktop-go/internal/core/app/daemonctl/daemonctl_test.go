package daemonctl

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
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
