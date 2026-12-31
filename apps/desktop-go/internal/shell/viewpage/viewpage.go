// Package viewpage：Go 宿主提供视图页面（packages/renderer、packages/ai-chat 的 index.html）时的改写。
// 视图构建产物是通用的，宿主差异在这里补：
//   - CSP 的 connect-src 放行 ws://127.0.0.1:*（契约传输是连本机内核的 WebSocket，构建产物里没有）；
//   - 插入 Wails 完整运行时 /wails/runtime.js（--wails-draggable 拖动窗口、文件拖放；Wails 加载完页面只注入核心桥）；
//   - 插入宿主脚本 /__nomi/host.js（同源，CSP 'self' 放行）：外链交给系统浏览器；
//   - 开发态再插入报错转发：页面的 console 与未捕获错误经 Wails 消息通道打到宿主日志（WebView 默认没有检查器）。
package viewpage

import (
	"bytes"
	"io/fs"
	"net/http"
	"strconv"
)

// RuntimeTag：Wails 完整运行时（BundledAssetFileServer 在 /wails/runtime.js 提供）
const RuntimeTag = `<script type="module" src="/wails/runtime.js"></script>`

// HostScriptPath：宿主脚本的路径（Middleware 提供）
const HostScriptPath = "/__nomi/host.js"

// OpenExternalPrefix：页面请宿主用系统浏览器打开外链的消息前缀（后接网址；宿主只认 http / https）
const OpenExternalPrefix = "nomi:open-external:"

const hostTag = `<script src="` + HostScriptPath + `"></script>`

// hostScript：视图侧的外链处理：Wails 的 WebView 不会把 target=_blank / window.open 交给系统浏览器
// （mac 没有 createWebView 委托，点了没反应；Windows 会在应用内弹窗），也不拦跨文档跳转。这里把跨源链接的点击
// 与 window.open 都转给宿主（宿主只放行 http / https），同源链接照常。
// 监听在捕获阶段，比视图自己的 onClick 早，看不到视图的 preventDefault：视图自己负责打开的链接
// （对话与文档预览里带 data-resource-preview 的，经内核打开）这里跳过，否则同一个网址会打开两次
const hostScript = `(() => {
  const post = (m) => { try { (window.webkit && webkit.messageHandlers.external || window.chrome && chrome.webview).postMessage(m); } catch (e) {} };
  const external = (href) => { try { const u = new URL(href, location.href); return u.origin !== location.origin ? u.href : null; } catch (e) { return null; } };
  addEventListener('click', (e) => {
    const a = e.target && e.target.closest && e.target.closest('a[href]');
    if (!a || e.defaultPrevented || a.hasAttribute('data-resource-preview')) return;
    const url = external(a.getAttribute('href'));
    if (!url) return;
    e.preventDefault();
    post('` + OpenExternalPrefix + `' + url);
  }, true);
  window.open = (href) => { const url = external(String(href)); if (url) post('` + OpenExternalPrefix + `' + url); return null; };
  // 禁止空白区域与非编辑区域的原生右键菜单（避免误触 WebView「刷新」/「返回」；冒泡阶段执行，不阻断自定义右键菜单）
  const nonTextInputs = { button: 1, checkbox: 1, color: 1, file: 1, hidden: 1, image: 1, radio: 1, range: 1, reset: 1, submit: 1 };
  const allowNativeCtx = (e) => {
    const raw = e.target;
    const el = raw && raw.nodeType === 1 ? raw : raw && raw.parentElement;
    if (!el) return false;
    if (el.closest && el.closest('[data-allow-native-contextmenu]')) return true;
    if (el.tagName === 'TEXTAREA') return !el.disabled;
    if (el.tagName === 'INPUT') {
      if (el.disabled) return false;
      const t = (el.getAttribute('type') || 'text').trim().toLowerCase();
      return !nonTextInputs[t];
    }
    if (el.isContentEditable || (el.closest && el.closest('[contenteditable]:not([contenteditable="false"])'))) return true;
    const sel = window.getSelection && window.getSelection();
    if (!sel || sel.isCollapsed || !String(sel).trim() || !sel.rangeCount) return false;
    const isKb = e.pointerType === '' || (e.button === 0 && e.clientX === 0 && e.clientY === 0);
    for (let i = 0; i < sel.rangeCount; i += 1) {
      const r = sel.getRangeAt(i);
      if (isKb) {
        try { if (r.intersectsNode && r.intersectsNode(el)) return true; } catch (_) {}
        continue;
      }
      const rects = r.getClientRects && r.getClientRects();
      if (!rects) continue;
      for (let j = 0; j < rects.length; j += 1) {
        const rc = rects[j];
        if (!rc || (rc.width === 0 && rc.height === 0)) continue;
        if (e.clientX >= rc.left - 4 && e.clientX <= rc.right + 4 && e.clientY >= rc.top - 4 && e.clientY <= rc.bottom + 4) return true;
      }
    }
    return false;
  };
  addEventListener('contextmenu', (e) => { if (!e.defaultPrevented && !allowNativeCtx(e)) e.preventDefault(); }, false);
})();
`

// LogPrefix：开发态页面转给宿主的日志消息前缀（wailsshell 的 RawMessageHandler 打到日志）
const LogPrefix = "nomi:log:"

// ConnectSrc：Go 宿主额外放行的 connect-src
const ConnectSrc = "ws://127.0.0.1:*"

const consoleScript = `(() => {
  const post = (m) => { try { (window.webkit && webkit.messageHandlers.external || window.chrome && chrome.webview).postMessage('` + LogPrefix + `' + m); } catch (e) {} };
  const errStr = (x) => {
    const name = (x && x.name) || 'Error';
    const code = x && typeof x.code === 'string' && x.code ? ' [' + x.code + ']' : '';
    const msg = x && x.message ? String(x.message) : '';
    const head = name + code + (msg ? ': ' + msg : '');
    const st = x && x.stack ? String(x.stack) : '';
    if (!st) return head;
    return msg && st.includes(msg) ? (code && !st.includes(code) ? head + '\n' + st : st) : head + '\n' + st;
  };
  const str = (a) => a.map((x) => x instanceof Error ? errStr(x) : typeof x === 'object' ? (() => { try { return JSON.stringify(x); } catch (e) { return String(x); } })() : String(x)).join(' ');
  const retryKey = '__nomi_dev_boot_retry';
  const maxRetries = 5;
  let retryTimer = null;
  const rootEl = () => (typeof document !== 'undefined' && document.getElementById ? document.getElementById('root') : null);
  const rootMounted = () => { const r = rootEl(); return !!(r && r.childNodes && r.childNodes.length > 0); };
  const readRetryCount = () => {
    try {
      if (typeof sessionStorage === 'undefined') return null;
      const raw = sessionStorage.getItem(retryKey);
      const n = raw ? parseInt(raw, 10) : 0;
      return Number.isFinite(n) && n > 0 ? n : 0;
    } catch (e) { return null; }
  };
  const clearRetryCount = () => { try { if (typeof sessionStorage !== 'undefined') sessionStorage.removeItem(retryKey); } catch (e) {} };
  const scheduleBootRetry = () => {
    if (retryTimer !== null || rootMounted()) return;
    const count = readRetryCount();
    if (count === null || count >= maxRetries) return;
    const delay = Math.min(Math.round(400 * Math.pow(1.6, count)), 3000);
    retryTimer = setTimeout(() => {
      retryTimer = null;
      if (rootMounted()) { clearRetryCount(); return; }
      const next = count + 1;
      try { sessionStorage.setItem(retryKey, String(next)); } catch (e) { return; }
      post('info [boot-retry] #root empty after boot error, reloading (' + next + '/' + maxRetries + ')');
      if (typeof location !== 'undefined' && typeof location.reload === 'function') location.reload();
    }, delay);
  };
  const initialRetries = readRetryCount();
  if (initialRetries && initialRetries > 0 && typeof document !== 'undefined') {
    setTimeout(() => { if (rootMounted()) clearRetryCount(); }, 2500);
  }
  for (const k of ['error', 'warn', 'info', 'log', 'debug']) { const f = console[k].bind(console); console[k] = (...a) => { post(k + ' ' + str(a)); f(...a); }; }
  addEventListener('error', (e) => {
    const t = e && e.target;
    if (!t || t === globalThis || t === window || typeof t.tagName !== 'string') return;
    const tag = t.tagName.toLowerCase();
    if (tag !== 'script' && tag !== 'link') return;
    post('error [resource] failed to load <' + tag + '> ' + (t.src || t.href || 'inline'));
    if (tag === 'script') scheduleBootRetry();
  }, true);
  addEventListener('error', (e) => {
    post('uncaught ' + (e.error ? errStr(e.error) : e.message) + (e.filename ? ' @' + e.filename + ':' + e.lineno : ''));
    const r = rootEl();
    if (r && (!r.childNodes || r.childNodes.length === 0)) scheduleBootRetry();
  });
  addEventListener('unhandledrejection', (e) => post('unhandled ' + str([e.reason])));
})();`

const consoleTag = `<script>` + consoleScript + `</script>`

// Patch 改写视图页面；dev 时插入报错转发。已改写过的页面原样返回
func Patch(html []byte, dev bool) []byte {
	if bytes.Contains(html, []byte(RuntimeTag)) {
		return html
	}
	html = widenConnectSrc(html)
	i := bytes.Index(html, []byte("</head>"))
	if i < 0 {
		return html
	}
	var add []byte
	add = append(add, hostTag...)
	add = append(add, '\n')
	if dev {
		add = append(add, consoleTag...)
		add = append(add, '\n')
	}
	add = append(add, RuntimeTag...)
	add = append(add, '\n')
	out := make([]byte, 0, len(html)+len(add))
	out = append(out, html[:i]...)
	out = append(out, add...)
	return append(out, html[i:]...)
}

// widenConnectSrc：meta CSP 里 connect-src 指令末尾加上 ConnectSrc（没有 CSP 或没有 connect-src 时不动）
func widenConnectSrc(html []byte) []byte {
	m := bytes.Index(html, []byte(`http-equiv="Content-Security-Policy"`))
	if m < 0 {
		return html
	}
	c := bytes.Index(html[m:], []byte("connect-src"))
	if c < 0 {
		return html
	}
	start := m + c
	end := bytes.IndexAny(html[start:], `;"`)
	if end < 0 {
		return html
	}
	at := start + end
	out := make([]byte, 0, len(html)+len(ConnectSrc)+1)
	out = append(out, html[:at]...)
	out = append(out, ' ')
	out = append(out, ConnectSrc...)
	return append(out, html[at:]...)
}

// widenChatFrameSrc：对话窗口内置浏览器（BrowserTab）需通过沙箱 iframe 加载 http(s) 网页；
// 若嵌入资产仍带旧版 frame-src 'none'，在 /chat/index.html 提供时兜底放宽为 http: https:（桌面角色页不放宽）。
func widenChatFrameSrc(html []byte) []byte {
	m := bytes.Index(html, []byte(`http-equiv="Content-Security-Policy"`))
	if m < 0 {
		return html
	}
	endTag := bytes.IndexByte(html[m:], '>')
	if endTag < 0 {
		return html
	}
	segment := html[m : m+endTag]
	replaced := bytes.Replace(segment, []byte("frame-src 'none'"), []byte("frame-src http: https:"), 1)
	if bytes.Equal(segment, replaced) {
		return html
	}
	out := make([]byte, 0, len(html)+len(replaced)-len(segment))
	out = append(out, html[:m]...)
	out = append(out, replaced...)
	return append(out, html[m+endTag:]...)
}

// Middleware：pages 里的路径（如 /mascot/index.html，即 assets 里去掉开头 / 的文件）改由这里读出、改写后返回，
// 其余请求交给 next（嵌入资产、网关、灵动岛页）
func Middleware(assets fs.FS, pages ...string) func(http.Handler) http.Handler {
	want := map[string]bool{}
	for _, p := range pages {
		want[p] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == HostScriptPath {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write([]byte(hostScript))
				return
			}
			if !want[r.URL.Path] {
				if servePrecompressed(assets, w, r) {
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			raw, err := fs.ReadFile(assets, r.URL.Path[1:])
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			if r.URL.Path == "/chat/index.html" {
				raw = widenChatFrameSrc(raw)
			}
			body := Patch(raw, false)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = w.Write(body)
		})
	}
}
