//go:build windows

package wailsshell

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell/filedrag"
)

// Windows OLE DoDragDrop 运行嵌套模态消息循环，必须跑在创建窗口的 STA UI 线程，
// 且不能阻塞 contract RPC handler。通过 InvokeAsync 异步启动，内部自带左键状态校验。
func dispatchFileDrag(win *application.WebviewWindow, paths []string) error {
	copied := append([]string(nil), paths...)
	application.InvokeAsync(func() {
		_ = filedrag.Begin(win.NativeWindow(), copied)
	})
	return nil
}
