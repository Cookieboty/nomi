package desktop

import (
	"os"
	"runtime"
)

// SandboxSupportedHook 由组合根注入真实的平台沙箱探测函数（含 Linux bwrap），未注入时按 macOS sandbox-exec 兜底。
var SandboxSupportedHook func() bool

func sandboxSupportedFn() bool {
	if SandboxSupportedHook != nil {
		return SandboxSupportedHook()
	}
	if runtime.GOOS == "darwin" {
		_, err := os.Stat("/usr/bin/sandbox-exec")
		return err == nil
	}
	return false
}
