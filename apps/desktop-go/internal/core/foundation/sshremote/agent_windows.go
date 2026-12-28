//go:build windows

package sshremote

import (
	"net"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

const winOpenSSHAgentPipe = `\\.\pipe\openssh-ssh-agent`

type pipeConn struct {
	handle windows.Handle
}

func (p *pipeConn) Read(b []byte) (int, error) {
	var n uint32
	err := windows.ReadFile(p.handle, b, &n, nil)
	return int(n), err
}

func (p *pipeConn) Write(b []byte) (int, error) {
	var n uint32
	err := windows.WriteFile(p.handle, b, &n, nil)
	return int(n), err
}

func (p *pipeConn) Close() error                       { return windows.CloseHandle(p.handle) }
func (p *pipeConn) LocalAddr() net.Addr                { return dummyAddr("pipe") }
func (p *pipeConn) RemoteAddr() net.Addr               { return dummyAddr(winOpenSSHAgentPipe) }
func (p *pipeConn) SetDeadline(time.Time) error        { return nil }
func (p *pipeConn) SetReadDeadline(time.Time) error    { return nil }
func (p *pipeConn) SetWriteDeadline(time.Time) error   { return nil }

type dummyAddr string

func (a dummyAddr) Network() string { return "pipe" }
func (a dummyAddr) String() string  { return string(a) }

func dialSSHAgent() (net.Conn, error) {
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if conn, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
			return conn, nil
		}
	}
	ptr, err := windows.UTF16PtrFromString(winOpenSSHAgentPipe)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		ptr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		0,
		0,
	)
	if err != nil {
		return nil, err
	}
	return &pipeConn{handle: h}, nil
}
