//go:build windows

package updates

import (
	"os/exec"
	"syscall"
)

// windowsInstallerSysProcAttr 仅放入新进程组，不要加 HideWindow（会遮挡安装器可视化进度窗口）；
// NSIS Setup 本身是 GUI 子系统，不会弹出控制台窗口。
func windowsInstallerSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

// startWindowsInstaller 启动 NSIS Setup，并放入新进程组，避免仍是 Nomi 的子进程树节点。
func startWindowsInstaller(path string, args []string) error {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = windowsInstallerSysProcAttr()
	return cmd.Start()
}
