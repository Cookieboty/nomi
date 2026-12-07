//go:build !darwin && !windows && !(linux && cgo)

package fileclip

// 无原生图形壳构建（例如非 cgo Linux 或未知平台）：如实返回 ErrUnsupported，
// 界面据此把「拷贝文件」置灰，而不是假装成功。
func supported() bool { return false }

func set([]string, bool) error { return ErrUnsupported }
