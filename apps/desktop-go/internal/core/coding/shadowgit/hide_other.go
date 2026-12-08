//go:build !windows

package shadowgit

import "os/exec"

func hideWindow(*exec.Cmd) {}
