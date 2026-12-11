//go:build !darwin

package mobilecp

import "context"

// scutilGetComputerName：只有 macOS 有「电脑名称」这一层，其它平台没有
func scutilGetComputerName(context.Context) (string, error) {
	return "", errNoComputerName
}

// displayComputerName：Windows / Linux 上电脑名就是 hostname（Windows 是 COMPUTERNAME），
// 清掉可能带的 `.local` 后缀即可
func displayComputerName() string {
	return fallbackComputerName()
}
