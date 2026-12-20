//go:build windows

package nodeproc

import (
	"fmt"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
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

func TestWindowsSpawnErrorCodes(t *testing.T) {
	for _, tc := range []struct {
		err   error
		code  string
		errno int
	}{
		{fmt.Errorf("procbox: assign process to job: %w", windows.ERROR_NOT_SUPPORTED), "ENOTSUP", -4049},
		{fmt.Errorf("start: %w", windows.ERROR_ACCESS_DENIED), "EACCES", -4092},
		{windows.ERROR_FILE_NOT_FOUND, "ENOENT", -4058},
		{errENOENT, "ENOENT", -4058},
	} {
		if code, errno := codeOf(tc.err), errnoOf(tc.err); code != tc.code || errno != tc.errno {
			t.Errorf("%v: got %s (%d), want %s (%d)", tc.err, code, errno, tc.code, tc.errno)
		}
	}
}
