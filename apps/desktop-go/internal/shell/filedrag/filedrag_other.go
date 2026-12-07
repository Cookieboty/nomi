//go:build !darwin

package filedrag

import "unsafe"

// 非 macOS 暂时没有原生拖出实现：如实返回 ErrUnsupported，
// 界面据此退回网页拖拽（text/uri-list）的老行为，而不是假装成功。
// 要加时按平台补：Windows 走 DoDragDrop + CF_HDROP，Linux 走 x-special/gnome-copied-files。
func begin(unsafe.Pointer, []string) error { return ErrUnsupported }
