//go:build windows

package nodeproc

import (
	"os/exec"
	"syscall"
	"testing"
)

func TestSetSysProcAttrHidesConsoleEvenWhenDetached(t *testing.T) {
	const detachedProcessFlag = 0x00000008

	for _, detached := range []bool{false, true} {
		cmd := exec.Command("node.exe", "-v")
		setSysProcAttr(cmd, "node.exe", "node.exe", []string{"-v"}, Options{Detached: detached})
		if cmd.SysProcAttr == nil {
			t.Fatalf("detached=%v: expected non-nil SysProcAttr", detached)
		}
		if !cmd.SysProcAttr.HideWindow {
			t.Fatalf("detached=%v: expected HideWindow=true", detached)
		}
		if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
			t.Fatalf("detached=%v: expected CREATE_NO_WINDOW set, got 0x%x", detached, cmd.SysProcAttr.CreationFlags)
		}
		if cmd.SysProcAttr.CreationFlags&detachedProcessFlag != 0 {
			t.Fatalf("detached=%v: DETACHED_PROCESS must not be combined with CREATE_NO_WINDOW, got 0x%x", detached, cmd.SysProcAttr.CreationFlags)
		}
		if detached && cmd.SysProcAttr.CreationFlags&syscall.CREATE_NEW_PROCESS_GROUP == 0 {
			t.Fatalf("detached=true: expected CREATE_NEW_PROCESS_GROUP set, got 0x%x", cmd.SysProcAttr.CreationFlags)
		}
	}
}
