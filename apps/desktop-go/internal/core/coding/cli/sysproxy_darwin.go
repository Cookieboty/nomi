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
	bin := "/usr/sbin/scutil"
	out, err := exec.CommandContext(ctx, bin, "--proxy").Output()
	if err != nil {
		out, err = exec.CommandContext(ctx, "scutil", "--proxy").Output()
		if err != nil {
			return nil
		}
	}
	return ParseDarwinScutilProxyWithPAC(string(out), fetchLoopbackPAC)
}
