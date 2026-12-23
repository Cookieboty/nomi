// Package imgassets：对话与 CLI 共享的本机图片安全读取、来源前缀与大小限制原语。
package imgassets

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ImportMaxBytes = ASSET_IMPORT_MAX_BYTES：用户发送的原图上限（解码后）
const ImportMaxBytes = 20 * 1024 * 1024

// CanvasMaxBytes is the per-file limit shared by Studio and canvas imports.
const CanvasMaxBytes = 16 << 20

// LocalImageMaxBytes：本机图片的大小上限
const LocalImageMaxBytes = 10 << 20

var assetFile = regexp.MustCompile(`(?i)^([a-z][a-z0-9]*)-[A-Za-z0-9._-]+\.(png|jpe?g|webp|gif)$`)

var legacySource = map[string]string{"gen": "nomi"}

// Sources：认得的文件前缀（= ASSET_SOURCES）；user 也在里面，只是不进素材库列表
var Sources = []string{"nomi", "grok", "codex", "claude", "gemini", "dsh", "qwen", "kimi", "opencode", "copilot", "user"}

// SourceOf = assetSourceOf：不是生成的图片返回 ""
func SourceOf(file string) string {
	m := assetFile.FindStringSubmatch(file)
	if m == nil {
		return ""
	}
	p := strings.ToLower(m[1])
	if s, ok := legacySource[p]; ok {
		p = s
	}
	if slices.Contains(Sources, p) {
		return p
	}
	return ""
}

var localImageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
}

// ErrLocalImageDenied：不在允许的位置 / 不是图片 / 太大
var ErrLocalImageDenied = errors.New("local image not allowed")

// LocalImagePath：Markdown 图片地址是不是本机文件（绝对路径、~/、file://）；是的话返回绝对路径
func LocalImagePath(src string) (string, bool) {
	s := strings.TrimSpace(src)
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		u, err := url.Parse(s)
		if err != nil || (u.Host != "" && u.Host != "localhost") {
			return "", false
		}
		s = u.Path
		if len(s) >= 3 && s[0] == '/' && s[2] == ':' {
			s = s[1:]
		}
		s = filepath.FromSlash(s)
	} else if strings.HasPrefix(s, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		s = filepath.Join(home, s[2:])
	}
	if !filepath.IsAbs(s) {
		return "", false
	}
	return filepath.Clean(s), true
}

// LocalImage：读本机图片，返回 data URL。dirOk(dir)：这个目录（或它的上级）是用户认可的工作区 / 授权文件夹
func LocalImage(src string, dirOk func(dir string) bool) (string, error) {
	p, ok := LocalImagePath(src)
	if !ok {
		return "", ErrLocalImageDenied
	}
	mime, ok := localImageTypes[strings.ToLower(filepath.Ext(p))]
	if !ok {
		return "", ErrLocalImageDenied
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > LocalImageMaxBytes || !LocalImageAllowed(filepath.Dir(real), dirOk) {
		return "", ErrLocalImageDenied
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(http.DetectContentType(b), "image/") {
		return "", ErrLocalImageDenied
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

func LocalImageAllowed(dir string, dirOk func(string) bool) bool {
	for _, t := range tempRoots() {
		if within(t, dir) {
			return true
		}
	}
	if dirOk == nil {
		return false
	}
	for d, i := dir, 0; i < 64; d, i = filepath.Dir(d), i+1 {
		if dirOk(d) {
			return true
		}
		if parent := filepath.Dir(d); parent == d {
			break
		}
	}
	return false
}

func tempRoots() []string {
	out := []string{}
	for _, t := range []string{os.TempDir(), "/tmp"} {
		if r, err := filepath.EvalSymlinks(t); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)))
}
