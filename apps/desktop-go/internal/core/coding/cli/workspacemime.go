package cli

// workspacemime.go：给拖到系统磁盘 / 预览用的 MIME 推断。
//
// 系统库会把 `.ts` 认成 video/mp2t（MPEG 传输流）：拖个 TypeScript 到桌面会被当成视频，
// 双击用播放器打开。常见的代码后缀统一按纯文本处理。

import (
	"mime"
	"path/filepath"
	"strings"
)

// codeMime：代码 / 文本类后缀固定后的 MIME。
var codeMime = map[string]string{
	".ts": "text/plain", ".tsx": "text/plain", ".js": "text/plain", ".jsx": "text/plain",
	".mjs": "text/plain", ".cjs": "text/plain", ".md": "text/markdown", ".mdx": "text/markdown",
	".json": "application/json", ".jsonc": "application/json", ".yml": "text/yaml",
	".yaml": "text/yaml", ".go": "text/plain", ".py": "text/plain", ".rb": "text/plain",
	".rs": "text/plain", ".java": "text/plain", ".kt": "text/plain", ".c": "text/plain",
	".h": "text/plain", ".cc": "text/plain", ".cpp": "text/plain", ".css": "text/css",
	".scss": "text/plain", ".html": "text/html", ".sh": "text/plain", ".toml": "text/plain",
	".sql": "text/plain", ".txt": "text/plain",
}

// MimeForFile：按后缀推断 MIME；代码类后缀走上面的修正表，推不出给 octet-stream。
func MimeForFile(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if m, ok := codeMime[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}

// ResolveWorkspacePath：把相对路径解成工作区内的绝对路径，复用读写那套守卫。
// 返回 (abs, code, reason)；code 非空表示被拒（outside / invalid）。
// 导出给「拖到系统磁盘」用：需要绝对路径才能发能力 URL。
func ResolveWorkspacePath(cwd, path string) (string, string, string) {
	r := ResolveInCwd(cwd, path)
	return r.abs, r.code, r.err
}
