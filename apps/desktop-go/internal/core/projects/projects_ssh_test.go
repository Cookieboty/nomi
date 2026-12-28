package projects

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
)

func TestSSHProjectPersistenceContainmentAndSecrets(t *testing.T) {
	security.UseMockKeyring()
	dir := t.TempDir()
	file := filepath.Join(dir, "projects.json")
	mgr := sshremote.NewManager(dir)
	t.Cleanup(mgr.CloseAll)

	if err := sshremote.SaveCredentials("p_ssh_1", sshremote.Credentials{Password: "super-secret"}); err != nil {
		t.Fatal(err)
	}

	seed := doc{
		Version: 1,
		Projects: []Project{
			{
				ID:      "p_ssh_1",
				Name:    "prod-api",
				Kind:    KindSSH,
				Primary: "ssh://ubuntu@prod.internal:2222/srv/app",
				Folders: []string{"ssh://ubuntu@prod.internal:2222/srv/shared"},
				SSH: &SSHConfig{
					Host:        "prod.internal",
					Port:        2222,
					User:        "ubuntu",
					AuthKind:    sshremote.AuthPassword,
					HasPassword: true,
				},
				CreatedAt: 100,
				UpdatedAt: 100,
			},
		},
	}
	raw, err := json.MarshalIndent(seed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	store := New(Deps{File: file, Remote: mgr})

	// List must not block on SSH network calls and must preserve metadata.
	views := store.List()
	if len(views) != 1 || !views[0].IsSSH() || len(views[0].Missing) != 0 {
		t.Fatalf("unexpected SSH list views: %+v", views)
	}

	// Roots / Contains / TerminalDirCheck handle ssh:// URIs without filepath normalization.
	roots := store.Roots("p_ssh_1")
	if roots.Primary != "ssh://ubuntu@prod.internal:2222/srv/app" || len(roots.Extra) != 1 {
		t.Fatalf("unexpected SSH roots: %+v", roots)
	}
	if !store.Contains("ssh://ubuntu@prod.internal:2222/srv/app/internal/main.go") {
		t.Fatal("expected nested remote path to be contained")
	}
	if store.Contains("ssh://ubuntu@prod.internal:2222/srv/other") {
		t.Fatal("unexpected containment for sibling remote path")
	}
	cwdCheck := store.TerminalDirCheck(func(string) string { return "local-denied" })
	if reason := cwdCheck("ssh://ubuntu@prod.internal:2222/srv/app"); reason != "" {
		t.Fatalf("expected SSH project root allowed, got %q", reason)
	}
	if reason := cwdCheck("ssh://other@evil.example/tmp"); reason == "" {
		t.Fatal("expected unknown SSH URI to be rejected")
	}

	// Metadata-only UpdateSSH (name/color) keeps keyring password intact and never leaks it to disk.
	newName := "prod-api-v2"
	newColor := "teal"
	updated, err := store.UpdateSSH(context.Background(), "p_ssh_1", &newName, nil, nil, false, &newColor, nil)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != newName || updated.Color != newColor || updated.SSH == nil || !updated.SSH.HasPassword {
		t.Fatalf("unexpected updated SSH project: %+v", updated)
	}
	persisted, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), "super-secret") {
		t.Fatal("SSH password must never be persisted to projects.json")
	}
	creds, err := sshremote.LoadCredentials("p_ssh_1")
	if err != nil || creds.Password != "super-secret" {
		t.Fatalf("expected keyring password preserved, got %+v err=%v", creds, err)
	}

	// Remove deletes project record and cleans up keyring credentials.
	if err := store.Remove("p_ssh_1"); err != nil {
		t.Fatal(err)
	}
	creds, err = sshremote.LoadCredentials("p_ssh_1")
	if err != nil || creds.Password != "" {
		t.Fatalf("expected keyring password removed, got %+v err=%v", creds, err)
	}
}
