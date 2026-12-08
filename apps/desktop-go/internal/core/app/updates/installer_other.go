//go:build !windows

package updates

import "os/exec"

// startWindowsInstaller 仅在 runtime.GOOS=="windows" 分支调用；非 Windows 构建保留同名符号以便编译。
func startWindowsInstaller(path string, args []string) error {
	return exec.Command(path, args...).Start()
}
