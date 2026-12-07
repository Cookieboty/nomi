package cli

// workspacefileops.go：文件列表 / 顶栏右键菜单三项文件操作的内核侧。
//   - RevealWorkspacePath：在文件管理器里定位（访达 / 资源管理器 / 文件管理器）
//   - ClipboardWorkspaceFiles：把**文件本身**放进系统剪贴板（复制 / 剪切）
//
// 两者都复用 ResolveInCwd 的路径守卫：只允许操作已知工作区之内的路径。

import (
	"errors"
	"os"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ShowItemInFolder：宿主注入的「在文件管理器中显示」；nil = 这个宿主没有该能力。
var ShowItemInFolder func(path string) bool

// SetClipboardFiles：宿主注入的「把文件放进系统剪贴板」；nil = 平台不支持。
var SetClipboardFiles func(paths []string, cut bool) error

// BeginNativeFileDrag：宿主注入的「从这个窗口起一次原生文件拖拽」；nil = 平台不支持。
// 网页拖拽只能给系统字符串，真实文件必须走原生拖拽会话。
var BeginNativeFileDrag func(paths []string) error

// NativeFileDragSupported：当前宿主能不能原生拖出（界面据此决定走哪条路）。
var NativeFileDragSupported = func() bool { return BeginNativeFileDrag != nil }

// TrashItem：宿主注入的「移到系统废纸篓」；nil = 没有这个能力。
// 与 chatassets 删除生成的图片走同一个实现（internal/shell/trash），可「放回原处」。
var TrashItem func(path string) error

// ClipboardFilesSupported：当前宿主能不能把文件放进剪贴板（界面据此决定菜单项是否可点）。
var ClipboardFilesSupported = func() bool { return SetClipboardFiles != nil }

// RevealWorkspacePath：在文件管理器里定位 cwd 下的某个路径；path 为空串 = cwd 自己。
func RevealWorkspacePath(cwd, path string) *util.Obj {
	root := resolveFrom(absOf("."), cwd)
	// 空路径 = 定位工作区目录本身，不走相对路径守卫（守卫会把空路径判成 invalid）
	abs := root
	if util.JSTrim(path) != "" {
		r := ResolveInCwd(cwd, path)
		if r.code != "" {
			return util.NewObj("ok", false, "code", r.code, "reason", r.err)
		}
		abs = r.abs
	} else if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return util.NewObj("ok", false, "code", "invalid", "reason", "invalid cwd")
	}
	if _, err := os.Stat(abs); err != nil {
		return util.NewObj("ok", false, "code", "missing", "path", abs, "reason", "path does not exist")
	}
	if ShowItemInFolder == nil {
		return util.NewObj("ok", false, "code", "unsupported", "path", abs, "reason", "host has no reveal")
	}
	if !ShowItemInFolder(abs) {
		return util.NewObj("ok", false, "code", "failed", "path", abs, "reason", "reveal failed")
	}
	return util.NewObj("ok", true, "path", abs)
}

// TrashWorkspacePath：把 cwd 下的一个**普通文件**移到系统废纸篓（可恢复）。
//
// 返回 { ok, path, code?, reason? }：
//   - code=invalid/outside：路径不合法或跑出了工作区
//   - code=missing：文件不存在
//   - code=is-dir：是目录。刻意拒绝：右键一下带走整棵子树风险太高
//   - code=unsupported：宿主没有移废纸篓的能力（测试 / 无外壳环境）
func TrashWorkspacePath(cwd, path string) *util.Obj {
	r := ResolveInCwd(cwd, path)
	if r.code != "" {
		return util.NewObj("ok", false, "code", r.code, "reason", r.err)
	}
	st, err := os.Stat(r.abs)
	if err != nil {
		return util.NewObj("ok", false, "code", "missing", "path", r.abs, "reason", "path does not exist")
	}
	if st.IsDir() {
		return util.NewObj("ok", false, "code", "is-dir", "path", r.abs, "reason", "is a directory")
	}
	if TrashItem == nil {
		return util.NewObj("ok", false, "code", "unsupported", "path", r.abs, "reason", "host has no trash")
	}
	if err := TrashItem(r.abs); err != nil {
		return util.NewObj("ok", false, "code", "failed", "path", r.abs, "reason", err.Error())
	}
	return util.NewObj("ok", true, "path", r.abs)
}

// BeginWorkspaceFileDrag：把 cwd 下的若干路径交给宿主原生拖出（真实文件，复制语义）。
//
// 返回 { ok, supported, count?, code?, reason? }：
//   - supported=false：这个平台做不到原生拖出，前端退回网页拖拽
//   - 全部路径都不合法 / 不存在时 code=invalid
func BeginWorkspaceFileDrag(cwd string, paths []string) *util.Obj {
	if !NativeFileDragSupported() {
		return util.NewObj("ok", false, "supported", false, "code", "unsupported",
			"reason", "this platform cannot start a native file drag")
	}
	abs := make([]string, 0, len(paths))
	for _, p := range paths {
		r := ResolveInCwd(cwd, p)
		if r.code != "" {
			continue
		}
		if st, err := os.Stat(r.abs); err != nil || st.IsDir() {
			continue
		}
		abs = append(abs, r.abs)
	}
	if len(abs) == 0 {
		return util.NewObj("ok", false, "supported", true, "code", "invalid",
			"reason", "no valid files")
	}
	if err := BeginNativeFileDrag(abs); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return util.NewObj("ok", false, "supported", false, "code", "unsupported", "reason", err.Error())
		}
		return util.NewObj("ok", false, "supported", true, "code", "failed", "reason", err.Error())
	}
	return util.NewObj("ok", true, "supported", true, "count", float64(len(abs)))
}

// ClipboardWorkspaceFiles：把 cwd 下的若干路径放进系统剪贴板（cut=true 为剪切）。
// 返回 { ok, supported, count?, cut?, code?, reason? }：
//   - supported=false：这个平台做不到「文件进剪贴板」，界面把复制 / 剪切置灰
//   - 全部路径都不合法 / 不存在时 code=invalid
func ClipboardWorkspaceFiles(cwd string, paths []string, cut bool) *util.Obj {
	if !ClipboardFilesSupported() {
		return util.NewObj("ok", false, "supported", false, "cut", cut, "code", "unsupported",
			"reason", "this platform cannot put files on the clipboard")
	}
	abs := make([]string, 0, len(paths))
	root := resolveFrom(absOf("."), cwd)
	for _, p := range paths {
		// 空路径 = 工作区目录自己（例如顶栏会话胶囊右键「拷贝文件」），与 RevealWorkspacePath 对齐
		if util.JSTrim(p) == "" {
			if st, err := os.Stat(root); err == nil && st.IsDir() {
				abs = append(abs, root)
			}
			continue
		}
		r := ResolveInCwd(cwd, p)
		if r.code != "" {
			continue
		}
		if _, err := os.Stat(r.abs); err != nil {
			continue
		}
		abs = append(abs, r.abs)
	}
	if len(abs) == 0 {
		return util.NewObj("ok", false, "supported", true, "cut", cut, "code", "invalid",
			"reason", "no valid files")
	}
	if err := SetClipboardFiles(abs, cut); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return util.NewObj("ok", false, "supported", false, "cut", cut, "code", "unsupported",
				"reason", err.Error())
		}
		return util.NewObj("ok", false, "supported", true, "cut", cut, "code", "failed",
			"reason", err.Error())
	}
	return util.NewObj("ok", true, "supported", true, "cut", cut, "count", float64(len(abs)))
}
