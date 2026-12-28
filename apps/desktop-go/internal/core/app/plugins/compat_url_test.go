package plugins_test

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

func TestCompatManifestsAndDeepLink(t *testing.T) {
	// Deep-link parsing allows public HTTPS and rejects loopback/http.
	offer, ok := plugins.ParseInstallDeepLink("nomi://plugin/install?url=https%3A%2F%2Fgithub.com%2Facme%2Fdemo")
	if !ok || offer.Host != "github.com" {
		t.Fatalf("expected valid deep-link offer, got %+v ok=%v", offer, ok)
	}
	if _, ok := plugins.ParseInstallDeepLink("nomi://plugin/install?url=http%3A%2F%2F127.0.0.1%2Fx.zip"); ok {
		t.Fatal("expected loopback deep-link to be rejected")
	}

	// Build an open agent-plugins.org 1.0 archive without manifest.json.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeFile := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("plugin.json", `{"name":"open-kit","version":"1.2.0","description":"Open standard plugin"}`)
	writeFile("skills/hello/SKILL.md", "---\ndescription: Greet\n---\nHello $ARGUMENTS\n")
	writeFile("commands/ship.md", "Ship $ARGUMENTS\n")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	svc := plugins.New(t.TempDir(), nil)
	tmpZip := filepath.Join(t.TempDir(), "open-kit.zip")
	if err := os.WriteFile(tmpZip, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	installed, err := svc.ImportLocalFile(tmpZip)
	if err != nil {
		t.Fatalf("ImportLocalFile failed for plugin.json package: %v", err)
	}
	if installed.ID != "open-kit" || !installed.Enabled || installed.Tier != plugins.TierSafe {
		t.Fatalf("unexpected imported open-kit plugin: %+v", installed)
	}
	if len(installed.Manifest.Contributes.Skills) != 1 || len(installed.Manifest.Contributes.Commands) != 1 {
		t.Fatalf("expected auto-discovered skill and command, got %+v", installed.Manifest.Contributes)
	}
}
