//go:build windows

package shadowgit

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
	"os/exec"
	"testing"
)

func TestHideWindow(t *testing.T) {
	cmd := exec.Command("git", "status")
	procbox.HideWindow(cmd)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&0x08000000 == 0 {
		t.Fatalf("expected HideWindow+CREATE_NO_WINDOW, got %+v", cmd.SysProcAttr)
	}
}
