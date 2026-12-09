//go:build darwin

package cli

import (
	"context"
	"os/exec"
	"time"
)

func readOSSystemProxy() map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	return ParseDarwinScutilProxyWithPAC(string(out), fetchLoopbackPAC)
}
