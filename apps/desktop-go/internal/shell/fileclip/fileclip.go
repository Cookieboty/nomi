// Package fileclip：把**文件本身**放进系统剪贴板（不是路径文本）。
//
// 用途：文件列表 / 顶栏右键菜单的「拷贝文件」。拷贝后可以直接粘到访达、
// 资源管理器、Linux 文件管理器、桌面、邮件附件等接受文件的地方。
//
// 平台实现：
//   - macOS：NSPasteboard（public.file-url）
//   - Windows：CF_HDROP（DROPFILES + UTF-16LE）与 Preferred DropEffect
//   - Linux（GTK3）：x-special/gnome-copied-files + text/uri-list + UTF8_STRING
//   - 其它无图形壳构建：返回 ErrUnsupported，调用方据此在菜单里禁用。
package fileclip

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf16"
)

// ErrUnsupported：当前平台不支持把文件写进剪贴板。
var ErrUnsupported = fmt.Errorf("fileclip: %w", errors.ErrUnsupported)

// MarkerType：标记「这次是剪切而不是复制」的私有剪贴板类型（macOS 备用）。
const MarkerType = "com.cookieboty.nomi-ai.cut-files"

// Supported：当前平台构建是否支持把文件本身写进系统剪贴板。
func Supported() bool {
	return supported()
}

// Set：把 paths 放进系统剪贴板。cut 为 true 时附带剪切标记。
// 路径必须已经存在（调用方负责在沙箱 / 授权范围内解析成绝对路径）。
func Set(paths []string, cut bool) error {
	if len(paths) == 0 {
		return errors.New("fileclip: no files")
	}
	return set(paths, cut)
}

// BuildDropFiles：把路径列表编码为 Windows CF_HDROP 的 DROPFILES（UTF-16LE，双 NUL 结尾）。
//
// 结构布局（固定 20 字节头，与 Win32 shlobj_core.h 的 DROPFILES 一致）：
//
//	uint32 pFiles = 20
//	int32  pt.x   = 0
//	int32  pt.y   = 0
//	int32  fNC    = 0
//	uint32 fWide  = 1 (UTF-16)
//	uint16 paths...（每条路径以 \x00 结尾，最后再追加一个 \x00）
func BuildDropFiles(paths []string) []byte {
	const headerSize = 20
	var units []uint16
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		winPath := strings.ReplaceAll(p, "/", `\`)
		units = append(units, utf16.Encode([]rune(winPath))...)
		units = append(units, 0)
	}
	units = append(units, 0)

	buf := make([]byte, headerSize+len(units)*2)
	binary.LittleEndian.PutUint32(buf[0:4], headerSize)
	// buf[4:16] 保持 0（pt.x=0, pt.y=0, fNC=0）
	binary.LittleEndian.PutUint32(buf[16:20], 1) // fWide = TRUE
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[headerSize+i*2:headerSize+i*2+2], u)
	}
	return buf
}

// BuildFileURIs：把绝对路径转为 RFC 8089 file:/// URI（逐段 percent-encode）。
func BuildFileURIs(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, pathToFileURI(p))
	}
	return out
}

func pathToFileURI(p string) string {
	norm := strings.ReplaceAll(p, `\`, "/")
	// Windows 盘符路径（例如 C:/Users/a b/x.txt）→ file:///C:/Users/a%20b/x.txt
	if len(norm) >= 3 && norm[1] == ':' && norm[2] == '/' {
		segs := strings.Split(norm, "/")
		for i := 1; i < len(segs); i++ {
			segs[i] = url.PathEscape(segs[i])
		}
		return "file:///" + strings.Join(segs, "/")
	}
	segs := strings.Split(norm, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	joined := strings.Join(segs, "/")
	if !strings.HasPrefix(joined, "/") {
		joined = "/" + joined
	}
	return "file://" + joined
}

// BuildGnomeCopiedFiles：生成 Linux 文件管理器通用的 x-special/gnome-copied-files 负载。
func BuildGnomeCopiedFiles(paths []string, cut bool) string {
	uris := BuildFileURIs(paths)
	if len(uris) == 0 {
		return ""
	}
	action := "copy"
	if cut {
		action = "cut"
	}
	return action + "\n" + strings.Join(uris, "\n")
}

// BuildURIList：生成标准 text/uri-list 负载（CRLF 行尾）。
func BuildURIList(paths []string) string {
	uris := BuildFileURIs(paths)
	if len(uris) == 0 {
		return ""
	}
	return strings.Join(uris, "\r\n") + "\r\n"
}
