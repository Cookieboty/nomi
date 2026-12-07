// Package filedrag：从窗口起始一次**原生**文件拖拽（把真实文件拖到访达 / 桌面 / 邮件）。
//
// 为什么必须走原生：
// 网页里的 HTML5 拖拽只能往 DataTransfer 放数据，WebKit 转交系统时**只会写它认识的字符串类型**。
// 给 text/plain（绝对路径）→ 系统就只有一段纯文本，访达按这段文本建出一个「名字是路径、
// 内容是空」的文件；给 text/uri-list（file:// URL）也不会被当成文件。
// File 对象也一样：WKWebView 不会把它写成磁盘文件（`dt.items.add(file)` 在 WebKit 里不生效）。
// 所以「拖出去的是源文件」只能由 AppKit 的 NSDraggingSession + NSPasteboardTypeFileURL 完成。
//
// 平台差异：目前只有 macOS 实现，其它平台返回 ErrUnsupported（界面据此退回网页拖拽的老行为）。
package filedrag

import (
	"errors"
	"unsafe"
)

// ErrUnsupported：当前平台不支持原生文件拖出。
var ErrUnsupported = errors.New("filedrag: unsupported platform")

// Begin：以 paths 为拖动内容，从 win（宿主原生窗口句柄）当前鼠标位置起一次原生拖拽。
//
// 调用方负责核对路径确实存在且在允许的范围内。win 为 nil 时尽力找 key window。
// macOS 上会在主线程异步开始拖拽（AppKit 的拖拽是主线程上的嵌套事件循环）。
func Begin(win unsafe.Pointer, paths []string) error {
	if len(paths) == 0 {
		return errors.New("filedrag: no files")
	}
	return begin(win, paths)
}
