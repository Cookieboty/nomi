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
	if attr.HideWindow {
		t.Fatal("expected HideWindow=false so installer progress UI stays visible")
	}
	if attr.CreationFlags&syscall.CREATE_NEW_PROCESS_GROUP == 0 {
		t.Fatalf("expected CREATE_NEW_PROCESS_GROUP, got 0x%x", attr.CreationFlags)
	}
	if attr.CreationFlags&0x08000000 != 0 { // CREATE_NO_WINDOW
		t.Fatalf("CREATE_NO_WINDOW must not hide GUI installer window, got 0x%x", attr.CreationFlags)
	}
}
