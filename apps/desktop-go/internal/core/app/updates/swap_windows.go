package updates

import "errors"

// Windows 用 NSIS 安装器覆盖升级，不做 .app 原地替换
func macSwapTarget() (string, bool) { return "", false }

func startMacSwap(string, string, bool) error {
	return errors.New("in-place update is only supported on macOS")
}

// startMacSwapWithStage：Windows 构建也要有同名符号，供 github.go 在非测试路径引用；
// 实际 Windows 更新走 installerCommand，不会进入 mac zip 替换分支。
func startMacSwapWithStage(string, string, bool, func(stage string, percent float64)) error {
	return startMacSwap("", "", false)
}
