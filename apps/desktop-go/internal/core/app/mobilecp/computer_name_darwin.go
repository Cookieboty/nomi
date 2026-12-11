//go:build darwin

package mobilecp

import (
	"context"
	"errors"
	"os/exec"
)

// scutilGetComputerName：读 macOS 的「电脑名称」（系统设置 › 通用 › 关于 › 名称）。
// 没设过时 scutil 会把 `ComputerName: not set` 打到 stdout，这里当成空串。
func scutilGetComputerName(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--get", "ComputerName").Output()
	if err != nil {
		return "", err
	}
	name := string(out)
	if name == "" || name == "not set" {
		return "", errors.New("computer name not set")
	}
	return name, nil
}

// displayComputerName：优先系统「电脑名称」，退回清理过的 hostname
func displayComputerName() string {
	if name := scutilComputerName(); name != "" {
		return name
	}
	return fallbackComputerName()
}
