//go:build !windows

package sshremote

import (
	"errors"
	"net"
	"os"
	"time"
)

func dialSSHAgent() (net.Conn, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, errors.New("SSH_AUTH_SOCK is not set")
	}
	return net.DialTimeout("unix", sock, 2*time.Second)
}
