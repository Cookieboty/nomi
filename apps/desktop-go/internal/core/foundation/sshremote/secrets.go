package sshremote

import (
	"encoding/json"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/zalando/go-keyring"
)

// Credentials holds sensitive SSH secrets kept solely in the OS keyring (never in projects.json).
type Credentials struct {
	Password   string `json:"password,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

func secretAccount(projectID string) string {
	return "project-ssh:" + projectID
}

// SaveCredentials stores SSH password / passphrase for a project in the OS keyring.
// When both fields are empty, the keyring entry is deleted.
func SaveCredentials(projectID string, creds Credentials) error {
	if projectID == "" {
		return errors.New("missing project id")
	}
	if creds.Password == "" && creds.Passphrase == "" {
		return DeleteCredentials(projectID)
	}
	raw, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	return security.KeyringSet(secretAccount(projectID), string(raw))
}

// LoadCredentials retrieves stored SSH credentials for a project.
// Missing entries return empty Credentials with nil error.
func LoadCredentials(projectID string) (Credentials, error) {
	if projectID == "" {
		return Credentials{}, nil
	}
	raw, err := security.KeyringGet(secretAccount(projectID))
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return Credentials{}, nil
		}
		return Credentials{}, err
	}
	var creds Credentials
	if err := json.Unmarshal([]byte(raw), &creds); err != nil {
		return Credentials{}, err
	}
	return creds, nil
}

// DeleteCredentials removes stored SSH credentials for a project.
func DeleteCredentials(projectID string) error {
	if projectID == "" {
		return nil
	}
	err := security.KeyringDelete(secretAccount(projectID))
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
