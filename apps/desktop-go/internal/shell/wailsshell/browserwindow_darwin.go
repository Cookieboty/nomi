//go:build darwin && cgo

package wailsshell

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
#import <Cocoa/Cocoa.h>

// 具体实现在 browserwindow_darwin.m（Objective-C 类不能写在带 //export 的文件里）
void *nomiBrowserCreate(void *nsWindow, int handle, double x, double y, double w, double h, const char *url);
void nomiBrowserSetRegion(void *view, double x, double y, double w, double h);
void nomiBrowserSetHidden(void *view, int hidden);
void nomiBrowserLoad(void *view, const char *url);
void nomiBrowserEvaluate(void *view, const char *script, uintptr_t key);
void nomiBrowserReload(void *view);
void nomiBrowserClose(void *view);
char *nomiBrowserCopyURL(void *view);
double nomiBrowserContentHeight(void *nsWindow);
*/
import "C"

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

// macOS 的载体：WKWebView 作为对话窗口 contentView 的子视图。
//
// 为什么这样做：网页必须是顶层文档（iframe 会被 X-Frame-Options / frame-ancestors 拒掉），
// 但载体如果是独立窗口，它就有自己的层级——会浮在对话窗口之上盖住设置页、弹层，
// 且要前端不停算屏幕坐标去贴，界面一动就错位。做成子视图之后：随窗口移动 / 缩放、
// 被窗口裁剪、最小化跟着消失，坐标只需要「相对内容区」这一套。
type darwinBrowser struct {
	handle C.int
	view   unsafe.Pointer
	w      *Wails
	events browserViewEvents
}

var (
	darwinBrowsersMu sync.Mutex
	darwinBrowsers   = map[C.int]*darwinBrowser{}
	darwinNextHandle C.int
)

func (w *Wails) newBrowserView(id, target string, region shell.BrowserRegion, ev browserViewEvents) (browserView, error) {
	chat := w.win(shell.Chat)
	if chat == nil {
		return nil, errors.New("no chat window")
	}
	ns := chat.NativeWindow()
	if ns == nil {
		return nil, errors.New("no native window")
	}
	b := &darwinBrowser{w: w, events: ev}
	darwinBrowsersMu.Lock()
	darwinNextHandle++
	b.handle = darwinNextHandle
	darwinBrowsers[b.handle] = b
	darwinBrowsersMu.Unlock()

	// 初始位置与内容区高度必须在主线程读取 / 创建，避免非主线程访问 AppKit。
	targetURL := C.CString(target)
	defer C.free(unsafe.Pointer(targetURL))

	var view unsafe.Pointer
	application.InvokeSync(func() {
		x, y, width, height := 0.0, 0.0, float64(minBrowserWidth), float64(minBrowserHeight)
		if vx, vy, vw, vh, ok := regionToView(region, float64(C.nomiBrowserContentHeight(ns))); ok {
			x, y, width, height = vx, vy, vw, vh
		}
		view = C.nomiBrowserCreate(ns, b.handle, C.double(x), C.double(y), C.double(width), C.double(height), targetURL)
		if view != nil {
			darwinBrowsersMu.Lock()
			if darwinBrowsers[b.handle] == b {
				b.view = view
			}
			darwinBrowsersMu.Unlock()
		}
	})
	if view == nil {
		darwinBrowsersMu.Lock()
		delete(darwinBrowsers, b.handle)
		darwinBrowsersMu.Unlock()
		return nil, errors.New("create webview failed")
	}
	return b, nil
}

func (b *darwinBrowser) SetRegion(region shell.BrowserRegion) bool {
	chat := b.w.win(shell.Chat)
	if chat == nil {
		return false
	}
	ns := chat.NativeWindow()
	if ns == nil {
		return false
	}
	applied := false
	application.InvokeSync(func() {
		darwinBrowsersMu.Lock()
		view := unsafe.Pointer(nil)
		if darwinBrowsers[b.handle] == b {
			view = b.view
		}
		darwinBrowsersMu.Unlock()
		if view == nil {
			return
		}
		x, y, w, h, ok := regionToView(region, float64(C.nomiBrowserContentHeight(ns)))
		if !ok {
			return
		}
		C.nomiBrowserSetRegion(view, C.double(x), C.double(y), C.double(w), C.double(h))
		applied = true
	})
	return applied
}

func (b *darwinBrowser) Show() { b.setHidden(false) }
func (b *darwinBrowser) Hide() { b.setHidden(true) }

func (b *darwinBrowser) setHidden(hidden bool) {
	flag := C.int(0)
	if hidden {
		flag = 1
	}
	application.InvokeSync(func() {
		darwinBrowsersMu.Lock()
		view := unsafe.Pointer(nil)
		if darwinBrowsers[b.handle] == b {
			view = b.view
		}
		darwinBrowsersMu.Unlock()
		if view != nil {
			C.nomiBrowserSetHidden(view, flag)
		}
	})
}

func (b *darwinBrowser) Load(target string) {
	text := C.CString(target)
	defer C.free(unsafe.Pointer(text))
	application.InvokeSync(func() {
		darwinBrowsersMu.Lock()
		view := unsafe.Pointer(nil)
		if darwinBrowsers[b.handle] == b {
			view = b.view
		}
		darwinBrowsersMu.Unlock()
		if view != nil {
			C.nomiBrowserLoad(view, text)
		}
	})
}

func (b *darwinBrowser) Reload() {
	application.InvokeSync(func() {
		darwinBrowsersMu.Lock()
		view := unsafe.Pointer(nil)
		if darwinBrowsers[b.handle] == b {
			view = b.view
		}
		darwinBrowsersMu.Unlock()
		if view != nil {
			C.nomiBrowserReload(view)
		}
	})
}

func (b *darwinBrowser) currentURL() string {
	var out string
	application.InvokeSync(func() {
		darwinBrowsersMu.Lock()
		view := unsafe.Pointer(nil)
		if darwinBrowsers[b.handle] == b {
			view = b.view
		}
		darwinBrowsersMu.Unlock()
		if view == nil {
			return
		}
		cstr := C.nomiBrowserCopyURL(view)
		if cstr != nil {
			out = C.GoString(cstr)
			C.free(unsafe.Pointer(cstr))
		}
	})
	return out
}

func (b *darwinBrowser) Close() {
	application.InvokeSync(func() {
		darwinBrowsersMu.Lock()
		delete(darwinBrowsers, b.handle)
		view := b.view
		b.view = nil
		darwinBrowsersMu.Unlock()
		if view != nil {
			C.nomiBrowserClose(view)
		}
	})
}

// followChatBrowser：子视图跟着窗口走，不需要额外同步
func (w *Wails) followChatBrowser(*application.WebviewWindow) {}

// closeStrayBrowser：子视图挂在窗口上，窗口一关就没了，没有可残留的独立窗口
func (w *Wails) closeStrayBrowser(string) {}

//export nomiBrowserDidLoad
func nomiBrowserDidLoad(handle C.int, ok C.int, message *C.char) {
	darwinBrowsersMu.Lock()
	b := darwinBrowsers[handle]
	darwinBrowsersMu.Unlock()
	if b == nil || b.events.Loaded == nil {
		return
	}
	msg := ""
	if message != nil {
		msg = C.GoString(message)
	}
	b.events.Loaded(ok != 0, msg)
}

//export nomiBrowserDownloadStarted
func nomiBrowserDownloadStarted(handle C.int, path *C.char, name *C.char) {
	darwinBrowsersMu.Lock()
	b := darwinBrowsers[handle]
	darwinBrowsersMu.Unlock()
	if b == nil || b.events.DownloadStarted == nil {
		return
	}
	goPath, goName := "", ""
	if path != nil {
		goPath = C.GoString(path)
	}
	if name != nil {
		goName = C.GoString(name)
	}
	b.events.DownloadStarted(goPath, goName)
}

//export nomiBrowserDidDownload
func nomiBrowserDidDownload(handle C.int, path *C.char, name *C.char, size C.longlong, ok C.int, message *C.char) {
	darwinBrowsersMu.Lock()
	b := darwinBrowsers[handle]
	darwinBrowsersMu.Unlock()
	if b == nil || b.events.Downloaded == nil {
		return
	}
	goPath, goName, goMsg := "", "", ""
	if path != nil {
		goPath = C.GoString(path)
	}
	if name != nil {
		goName = C.GoString(name)
	}
	if message != nil {
		goMsg = C.GoString(message)
	}
	b.events.Downloaded(goPath, goName, int64(size), ok != 0, goMsg)
}

var evaluationID atomic.Uint64
var evaluations sync.Map

//export nomiBrowserResult
func nomiBrowserResult(key C.uintptr_t, raw *C.char) {
	if ch, ok := evaluations.LoadAndDelete(uint64(key)); ok {
		ch.(chan string) <- C.GoString(raw)
	}
}

func (b *darwinBrowser) evaluate(ctx context.Context, script string) (string, error) {
	key := evaluationID.Add(1)
	ch := make(chan string, 1)
	evaluations.Store(key, ch)
	defer evaluations.Delete(key)
	code := C.CString(script)
	defer C.free(unsafe.Pointer(code))
	sent := false
	application.InvokeSync(func() {
		darwinBrowsersMu.Lock()
		defer darwinBrowsersMu.Unlock()
		if darwinBrowsers[b.handle] == b && b.view != nil && ctx.Err() == nil {
			C.nomiBrowserEvaluate(b.view, code, C.uintptr_t(key))
			sent = true
		}
	})
	if !sent {
		return "", errBrowserUnavailable
	}
	select {
	case raw := <-ch:
		if raw == "" || len(raw) > maxBrowserReply {
			return "", errBrowserUnavailable
		}
		return raw, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
