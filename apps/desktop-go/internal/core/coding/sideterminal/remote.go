package sideterminal

import (
	"context"
	"fmt"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
)

type remoteSidePTY struct {
	p     *sshremote.RemotePTY
	label string
}

func (r remoteSidePTY) Read(b []byte) (int, error)  { return r.p.Read(b) }
func (r remoteSidePTY) Write(b []byte) (int, error) { return r.p.Write(b) }
func (r remoteSidePTY) Resize(cols, rows uint16) error {
	return r.p.Resize(int(cols), int(rows))
}
func (r remoteSidePTY) Wait() (int, string, error) {
	code, err := r.p.Wait()
	return code, "", err
}
func (r remoteSidePTY) Close() error  { return r.p.Close() }
func (r remoteSidePTY) Shell() string { return r.label }
func (r remoteSidePTY) PID() int      { return 0 }

// RemotePTYStarter adapts an sshremote.Manager to sideterminal.Deps.StartRemotePTY.
func RemotePTYStarter(rm *sshremote.Manager) func(ctx context.Context, remoteURI string, cols, rows uint16) (PTY, error) {
	if rm == nil {
		return nil
	}
	return func(ctx context.Context, remoteURI string, cols, rows uint16) (PTY, error) {
		pid, parsed, ok := rm.ProjectIDForURI(remoteURI)
		if !ok {
			return nil, fmt.Errorf("SSH project not found for %s", remoteURI)
		}
		rp, label, err := rm.OpenPTY(ctx, pid, parsed.RemotePath, int(cols), int(rows))
		if err != nil {
			return nil, err
		}
		return remoteSidePTY{p: rp, label: label}, nil
	}
}
