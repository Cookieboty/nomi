//go:build !windows

package swarm

import "os/exec"

func hideWindow(*exec.Cmd) {}
