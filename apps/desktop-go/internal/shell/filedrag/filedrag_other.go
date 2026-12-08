//go:build !darwin && !windows && !(linux && cgo)

package filedrag

import "unsafe"

// 无原生图形壳构建（例如非 cgo Linux 或未知平台）：如实返回 ErrUnsupported，
// 界面据此退回网页拖拽（DownloadURL / text/uri-list），而不是假装成功。
func supported() bool { return false }

func begin(unsafe.Pointer, []string) error { return ErrUnsupported }
