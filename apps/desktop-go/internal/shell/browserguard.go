package shell

import (
	"net/http"
	"net/url"
	"strings"
)

// 浏览器标签的窗口跑的是**任意外部网页**（顶层文档）。在 Windows / Linux 上它们是普通 Wails 窗口，
// 和应用自己的页面共用一套宿主通道，所以必须在宿主侧按窗口名把它们挡在外面：
//   - RawMessageHandler：外部网页的 chrome.webview.postMessage / webkit messageHandlers 是主框架消息，
//     不能进 OnPageMessage（nomi:open-external、nomi:clipboard-files、nomi:island:* 等）；
//   - 资产服务器：外部网页能对 http://wails.localhost/* 发请求（Wails 按 WebView 拦截、并替它盖上
//     x-wails-window-name），包括 /wails/runtime（运行时调用、绑定服务）与应用页面，一律拒绝。
// macOS 的浏览器标签是不挂任何消息处理器 / 自定义 scheme 的纯 WKWebView，本来就够不到这些。

// BrowserWindowPrefix：浏览器标签窗口名前缀（wailsshell.browserName 生成）。
const BrowserWindowPrefix = "browser-"

// wailsWindowNameHeader：Wails 给每个资产请求盖上的来源窗口名（application.webViewRequestHeaderWindowName）。
// 由宿主按发起请求的 WebView 设置并覆盖页面自带的同名头，页面伪造不了。
const wailsWindowNameHeader = "x-wails-window-name"

// IsBrowserWindow：窗口名是不是浏览器标签的窗口。
func IsBrowserWindow(name string) bool { return strings.HasPrefix(name, BrowserWindowPrefix) }

// PageOrigin 描述 WebView RawMessageHandler 上报的页面来源信息。
type PageOrigin struct {
	Origin      string
	TopOrigin   string
	IsMainFrame bool
}

// AcceptPageMessage：这条页面消息能不能交给宿主处理。
// 浏览器标签窗口的一律拒（含主框架）；其它窗口只收顶层文档的（内嵌 iframe 不能伪造 nomi:* 信号）。
func AcceptPageMessage(windowName string, mainFrame bool) bool {
	return mainFrame && !IsBrowserWindow(windowName)
}

func isAppPageOrigin(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Scheme, "wails") {
		return u.Host != ""
	}
	return (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) &&
		strings.EqualFold(u.Hostname(), "wails.localhost")
}

func sameURLOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Scheme == "" || ub.Scheme == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

// AcceptPageMessageOrigin 按平台补齐 Wails v3 OriginInfo 语义：
//   - darwin：始终填充 IsMainFrame，严格以其为准；
//   - windows：WebView2 只填 Origin/TopOrigin 而未置 IsMainFrame，校验二者同源且均来自应用内 Wails 源；
//   - linux：WebKitGTK 只填 Origin 而未置 IsMainFrame，校验其来自应用内 Wails 源且顶层不跨源。
func AcceptPageMessageOrigin(goos, windowName string, origin *PageOrigin) bool {
	if IsBrowserWindow(windowName) {
		return false
	}
	if origin == nil || origin.IsMainFrame {
		return true
	}
	switch goos {
	case "windows":
		return isAppPageOrigin(origin.Origin) &&
			isAppPageOrigin(origin.TopOrigin) &&
			sameURLOrigin(origin.Origin, origin.TopOrigin)
	case "linux":
		return isAppPageOrigin(origin.Origin) &&
			(origin.TopOrigin == "" || sameURLOrigin(origin.Origin, origin.TopOrigin))
	default:
		return false
	}
}

// GuardBrowserWindowAssets：资产服务器最外层中间件，浏览器标签窗口发来的请求一律 403。
func GuardBrowserWindowAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsBrowserWindow(r.Header.Get(wailsWindowNameHeader)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
