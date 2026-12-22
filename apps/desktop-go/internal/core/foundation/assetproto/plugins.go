package assetproto

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	PluginScheme         = "plugin"
	WorkbenchAssetScheme = "workbench-asset"
)

var pluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)

var pluginMime = map[string]string{
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".avif":  "image/avif",
	".svg":   "image/svg+xml",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".mp3":   "audio/mpeg",
	".wav":   "audio/wav",
	".ogg":   "audio/ogg",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".md":    "text/markdown; charset=utf-8",
	".glsl":  "text/plain; charset=utf-8",
	".frag":  "text/plain; charset=utf-8",
	".vert":  "text/plain; charset=utf-8",
	".riv":   "application/octet-stream",
	".wasm":  "application/wasm",
}

var workbenchMime = map[string]string{
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".avif":  "image/avif",
	".svg":   "image/svg+xml",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
}

// PluginMimeFor 返回插件允许资产扩展名对应的 MIME；空字符串表示不允许提供该扩展名。
func PluginMimeFor(file string) string {
	return pluginMime[strings.ToLower(extname(file))]
}

// WorkbenchMimeFor 返回工作台媒体扩展名对应的 MIME；空字符串表示不允许提供该扩展名。
func WorkbenchMimeFor(file string) string {
	return workbenchMime[strings.ToLower(extname(file))]
}

// ResolvePluginAssetURL 解析 plugin://<plugin-id>/<rel-path> 为插件目录内经过 realpath 校验的安全文件路径。
func ResolvePluginAssetURL(rawURL string, resolveRoot func(pluginID string) string) string {
	if resolveRoot == nil {
		return ""
	}
	u, ok := parseURL(rawURL)
	if !ok || u.Protocol != PluginScheme+":" || !pluginIDRe.MatchString(u.Hostname) {
		return ""
	}
	root := resolveRoot(u.Hostname)
	if root == "" {
		return ""
	}
	return resolveSafeRel(root, u.Pathname, PluginMimeFor)
}

// ResolveWorkbenchAssetURL 解析 workbench-asset://media/<filename> 为工作台媒体目录内的安全文件路径。
func ResolveWorkbenchAssetURL(mediaRoot, rawURL string) string {
	if mediaRoot == "" {
		return ""
	}
	u, ok := parseURL(rawURL)
	if !ok || u.Protocol != WorkbenchAssetScheme+":" || u.Hostname != "media" {
		return ""
	}
	return resolveSafeRel(mediaRoot, u.Pathname, WorkbenchMimeFor)
}

func resolveSafeRel(root, rawPathname string, mimeFor func(string) string) string {
	rel, ok := decodeRel(rawPathname)
	if !ok || rel == "" || strings.Contains(rel, "\x00") {
		return ""
	}
	for _, seg := range sepRe.Split(rel, -1) {
		if seg == ".." || seg == "" {
			return ""
		}
	}
	if mimeFor(rel) == "" {
		return ""
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	file, err := filepath.Abs(filepath.Join(base, rel))
	if err != nil {
		return ""
	}
	sep := string(filepath.Separator)
	if !strings.HasPrefix(file, base+sep) {
		return ""
	}
	real, ok1 := realpath(file)
	realBase, ok2 := realpath(base)
	if !ok1 || !ok2 || !strings.HasPrefix(real, realBase+sep) {
		return ""
	}
	return real
}

var cspHostRe = regexp.MustCompile(`^[A-Za-z0-9.\-:\[\]]{1,255}$`)

func pluginHTMLCSP(r *http.Request, rawURL string) string {
	sources := []string{"'self'"}
	u, ok := parseURL(rawURL)
	if ok && u.Protocol == PluginScheme+":" && pluginIDRe.MatchString(u.Hostname) {
		prefix := GatewayPrefix + PluginScheme + "/" + u.Hostname + "/"
		seen := map[string]bool{}
		add := func(origin string) {
			src := origin + prefix
			if !seen[src] {
				seen[src] = true
				sources = append(sources, src)
			}
		}
		// sandbox="allow-scripts" 使插件 iframe 处于 opaque origin ('self' 不匹配任何 URL)，
		// 显式放行当前插件目录下的 Wails 网关源，避免外部 JS/CSS 被 CSP 拦截。
		for _, origin := range []string{
			"wails://wails.localhost",
			"wails://localhost",
			"wails://wails",
			"http://wails.localhost",
			"https://wails.localhost",
		} {
			add(origin)
		}
		if r != nil && cspHostRe.MatchString(r.Host) {
			scheme := "http"
			if r.URL != nil && (r.URL.Scheme == "http" || r.URL.Scheme == "https" || r.URL.Scheme == "wails") {
				scheme = r.URL.Scheme
			} else if r.TLS != nil {
				scheme = "https"
			}
			add(scheme + "://" + r.Host)
		}
	}
	return "default-src " + strings.Join(sources, " ") + " 'unsafe-inline' 'unsafe-eval' blob: data:; connect-src 'none'; form-action 'none'; base-uri 'none'; frame-src 'self';"
}

// ServePluginAsset 提供 plugin:// 资产，支持 HTTP Range 与安全隔离响应头。
func ServePluginAsset(w http.ResponseWriter, r *http.Request, rawURL string, resolveRoot func(pluginID string) string) {
	file := ResolvePluginAssetURL(rawURL, resolveRoot)
	serveFileWithRange(w, r, file, PluginMimeFor, false, pluginHTMLCSP(r, rawURL))
}

// ServeWorkbenchAsset 提供 workbench-asset:// 媒体文件，支持 HTTP Range（用于循环视频平滑播放）。
func ServeWorkbenchAsset(w http.ResponseWriter, r *http.Request, mediaRoot, rawURL string) {
	file := ResolveWorkbenchAssetURL(mediaRoot, rawURL)
	serveFileWithRange(w, r, file, WorkbenchMimeFor, true, "")
}

func serveFileWithRange(w http.ResponseWriter, r *http.Request, file string, mimeFor func(string) string, allowConditionalCache bool, htmlCSP string) {
	var f *os.File
	var st os.FileInfo
	var err error
	if file != "" {
		if f, err = os.Open(file); err == nil {
			defer f.Close()
			st, err = f.Stat()
		}
	}
	if file == "" || err != nil || st.IsDir() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not found"))
		return
	}
	ct := mimeFor(file)
	if ct == "" {
		ct = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "no-store")
	ext := strings.ToLower(extname(file))
	if htmlCSP != "" && (ext == ".html" || ext == ".htm") {
		h.Set("Content-Security-Policy", htmlCSP)
	}
	modtime := time.Time{}
	if allowConditionalCache {
		modtime = st.ModTime()
	}
	http.ServeContent(w, r, filepath.Base(file), modtime, f)
}
