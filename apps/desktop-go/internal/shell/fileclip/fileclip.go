// Package fileclip：把**文件本身**放进系统剪贴板（不是路径文本）。
//
// 用途：文件列表 / 顶栏右键菜单的「复制」「剪切」。复制后可以直接粘到访达、
// 桌面、邮件附件等接受文件的地方。
//
// 平台差异（如实说明，不假装支持）：
//   - macOS：写 NSPasteboard（public.file-url），访达粘贴 = 复制文件。
//   - 其它平台：返回 ErrUnsupported，调用方据此在菜单里禁用。
//
// 「剪切」在跨应用语义上有限制：访达的「移动」是访达自己的内部状态，
// 第三方应用无法通过剪贴板让访达执行移动 —— 粘贴出去仍然是复制一份。
// 所以这里的 cut 只额外写一个应用内标记（见 MarkerType），供本应用将来的
// 「粘贴」执行真正的移动。
package fileclip

import "errors"

// ErrUnsupported：当前平台不支持把文件写进剪贴板。
var ErrUnsupported = errors.New("fileclip: unsupported platform")

// MarkerType：标记「这次是剪切而不是复制」的私有剪贴板类型。
// 访达会忽略它；本应用读剪贴板时据此判断该执行移动。
const MarkerType = "com.cookieboty.nomi-ai.cut-files"

// Set：把 paths 放进系统剪贴板。cut 为 true 时额外写剪切标记。
// 路径必须已经存在（调用方负责在沙箱 / 授权范围内解析成绝对路径）。
func Set(paths []string, cut bool) error {
	if len(paths) == 0 {
		return errors.New("fileclip: no files")
	}
	return set(paths, cut)
}
