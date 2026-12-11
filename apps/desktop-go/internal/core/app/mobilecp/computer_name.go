package mobilecp

// computer_name.go：界面上显示「这台电脑叫什么」用的名字。
//
// 和 Hostname() 不是一回事，别混用：
//   - Hostname() 是内核 hostname（macOS 上常是 `MacBook-cookie-4.local`），mDNS 广告与证书 SAN 用它，
//     改了就换掉网络上的身份；
//   - ComputerName() 只用来显示。macOS 上优先用户起的「电脑名称」（系统设置 › 通用 › 关于 › 名称，
//     `scutil --get ComputerName`）：内核 hostname 会被 Bonjour 撞名后缀污染成 `-2` / `-3` / `-4`，
//     直接显示会莫名其妙。取不到（Linux / Windows / scutil 失败）就退回清理过的 hostname。
//
// 名字运行中基本不变，进程内取一次就记住（在系统设置里改了要重启应用才生效，跟其它系统信息一致）。

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
)

// errNoComputerName：平台没有「电脑名称」这一层（只有 macOS 有）
var errNoComputerName = errors.New("computer name not supported on this platform")

var computerNameOnce = sync.OnceValue(func() string {
	return strings.TrimSpace(displayComputerName())
})

// ComputerName：给人看的那台电脑的名字；取不到就是空串（调用方自己回退）
func ComputerName() string {
	return computerNameOnce()
}

// fallbackComputerName：没有系统「电脑名称」时用 hostname，去掉 `.local` / `.localdomain` 与尾点
func fallbackComputerName() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return cleanHostnameSuffix(h)
}

func cleanHostnameSuffix(h string) string {
	name := strings.TrimSpace(h)
	name = strings.TrimSuffix(name, ".")
	lower := strings.ToLower(name)
	for _, suffix := range []string{".localdomain", ".local"} {
		if strings.HasSuffix(lower, suffix) {
			trimmed := name[:len(name)-len(suffix)]
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return name
}

// scutilComputerName：macOS 的「电脑名称」；平台不对 / 没设过 / 超时都是空串
func scutilComputerName() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := scutilGetComputerName(ctx)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}
