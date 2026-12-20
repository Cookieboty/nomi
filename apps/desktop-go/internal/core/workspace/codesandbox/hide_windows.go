//go:build windows

package sandbox

import (
	"os/exec"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
)

func configureChildProcess(c *exec.Cmd) {
	procbox.HideWindow(c)
	c.WaitDelay = 2 * time.Second
}

func killProcessTree(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
