//go:build windows

package shadowgit

import (
	"os/exec"
	"testing"
)

func TestHideWindow(t *testing.T) {
	cmd := exec.Command("git", "status")
	hideWindow(cmd)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("expected HideWindow+CREATE_NO_WINDOW, got %+v", cmd.SysProcAttr)
	}
}
