//go:build !darwin

package fileclip

// 非 macOS：暂时没有跨平台的「文件进剪贴板」实现。
// 如实返回 ErrUnsupported，界面据此把「复制 / 剪切」置灰（而不是假装成功）。
// 要加时按平台补 set()：Windows 走 CF_HDROP，Linux 走 x-special/gnome-copied-files。
func set([]string, bool) error { return ErrUnsupported }
