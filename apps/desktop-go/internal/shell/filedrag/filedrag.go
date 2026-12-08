// Package filedrag：从窗口起始一次**原生**文件拖拽（把真实文件拖到访达 / 资源管理器 / 文件管理器）。
//
// 为什么必须走原生：
// 网页里的 HTML5 拖拽在受限 WebView 里无法直接把真实文件交付给系统文件管理器，
// 必须由宿主原生拖拽会话承担文件交付。
//
// 平台实现：
//   - macOS：AppKit NSDraggingSession + NSPasteboardTypeFileURL
//   - Windows：OLE DoDragDrop + IDataObject(CF_HDROP) + IDropSource
//   - Linux（GTK3）：gtk_drag_begin_with_coordinates + text/uri-list + x-special/gnome-copied-files
//   - 其它无图形壳构建：返回 ErrUnsupported（界面据此退回网页拖拽）。
package filedrag

import (
	"errors"
	"fmt"
	"unsafe"
)

// ErrUnsupported：当前平台不支持原生文件拖出。
var ErrUnsupported = fmt.Errorf("filedrag: %w", errors.ErrUnsupported)

// Supported：当前平台构建是否支持原生文件拖出。
func Supported() bool {
	return supported()
}

// Begin：以 paths 为拖动内容，从 win（宿主原生窗口句柄）当前鼠标位置起一次原生拖拽。
//
// 调用方负责核对路径确实存在且在允许的范围内。win 为 nil 时尽力找当前活跃窗口。
func Begin(win unsafe.Pointer, paths []string) error {
	if len(paths) == 0 {
		return errors.New("filedrag: no files")
	}
	return begin(win, paths)
}
