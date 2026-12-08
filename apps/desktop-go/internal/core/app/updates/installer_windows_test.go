//go:build windows

package updates

import (
	"syscall"
	"testing"
)

func TestWindowsInstallerSysProcAttrDetachesProcessGroup(t *testing.T) {
	attr := windowsInstallerSysProcAttr()
	if attr == nil {
		t.Fatal("expected non-nil SysProcAttr")
	}
	if !attr.HideWindow {
		t.Fatal("expected HideWindow=true")
	}
	if attr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("expected CREATE_NO_WINDOW, got 0x%x", attr.CreationFlags)
	}
	if attr.CreationFlags&syscall.CREATE_NEW_PROCESS_GROUP == 0 {
		t.Fatalf("expected CREATE_NEW_PROCESS_GROUP, got 0x%x", attr.CreationFlags)
	}
	if attr.CreationFlags&0x00000008 != 0 { // DETACHED_PROCESS
		t.Fatalf("DETACHED_PROCESS must not be set with CREATE_NO_WINDOW, got 0x%x", attr.CreationFlags)
	}
}
