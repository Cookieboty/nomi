package sshremote

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// knownHostsStore performs TOFU (accept-new) host key verification against both
// ~/.ssh/known_hosts and Nomi's userData/ssh_known_hosts file.
// Unknown hosts are recorded on first connect; mismatches against any recorded key are rejected.
type knownHostsStore struct {
	mu           sync.Mutex
	userFile     string
	appFile      string
}

func newKnownHostsStore(homeDir, userData string) *knownHostsStore {
	userFile := ""
	if homeDir != "" {
		userFile = filepath.Join(homeDir, ".ssh", "known_hosts")
	}
	appFile := ""
	if userData != "" {
		appFile = filepath.Join(userData, "ssh_known_hosts")
	}
	return &knownHostsStore{userFile: userFile, appFile: appFile}
}

func (k *knownHostsStore) hostKeyCallback() ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		k.mu.Lock()
		defer k.mu.Unlock()

		var files []string
		for _, f := range []string{k.userFile, k.appFile} {
			if f == "" {
				continue
			}
			if _, err := os.Stat(f); err == nil {
				files = append(files, f)
			}
		}

		if len(files) > 0 {
			cb, err := knownhosts.New(files...)
			if err == nil {
				verifyErr := cb(hostname, remote, key)
				if verifyErr == nil {
					return nil
				}
				var keyErr *knownhosts.KeyError
				if errors.As(verifyErr, &keyErr) && len(keyErr.Want) > 0 {
					return fmt.Errorf("SSH host key mismatch for %s (possible MITM or rebuilt host): %w", hostname, verifyErr)
				}
				// Host not yet known: fall through to TOFU persist.
			}
		}

		if k.appFile == "" {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(k.appFile), 0o700); err != nil {
			return fmt.Errorf("cannot prepare known_hosts dir: %w", err)
		}
		line := knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key)
		f, err := os.OpenFile(k.appFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return fmt.Errorf("cannot persist ssh host key: %w", err)
		}
		defer f.Close()
		if _, err := fmt.Fprintln(f, line); err != nil {
			return fmt.Errorf("cannot write ssh host key: %w", err)
		}
		return nil
	}
}
