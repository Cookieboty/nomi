//go:build windows

package updates

import (
	"os/exec"
	"syscall"
)

// CREATE_NO_WINDOW：避免连带弹出控制台。不要叠加 DETACHED_PROCESS（与 CREATE_NO_WINDOW 互斥）。
const createNoWindow = 0x08000000

func windowsInstallerSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

// startWindowsInstaller 启动 NSIS Setup，并放入新进程组，避免仍是 Nomi 的子进程树节点。
func startWindowsInstaller(path string, args []string) error {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = windowsInstallerSysProcAttr()
	return cmd.Start()
}
