//go:build !windows

package procutil

import (
	"fmt"
	"os"
	"syscall"
)

// KillGroup sends SIGKILL to the process group on Unix systems.
func KillGroup(pid int) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

// GroupGone reports whether the process group no longer exists.
func GroupGone(pid int) bool {
	return pid <= 0 || syscall.Kill(-pid, 0) == syscall.ESRCH
}

// DirectoryIdentity returns a stable device/inode identity string for a directory.
func DirectoryIdentity(_ string, info os.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	}
	return "unavailable"
}
