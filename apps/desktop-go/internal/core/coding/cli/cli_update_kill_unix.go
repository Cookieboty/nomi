//go:build !windows

package cli

import (
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

// killUpdateTree terminates the detached process group (-pid) and escalates to SIGKILL if it lingers.
func killUpdateTree(c *nodeproc.Child, isSettled func() bool) {
	if c == nil {
		return
	}
	if c.Pid > 0 {
		_ = nodeproc.KillPid(-c.Pid, "SIGTERM")
	}
	c.Kill("SIGTERM")
	time.AfterFunc(3*time.Second, func() {
		if isSettled != nil && isSettled() {
			return
		}
		if c.Pid > 0 {
			_ = nodeproc.KillPid(-c.Pid, "SIGKILL")
		}
		c.Kill("SIGKILL")
	})
}
