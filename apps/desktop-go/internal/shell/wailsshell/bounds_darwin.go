//go:build darwin && cgo

package wailsshell

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// nomi_set_frame_no_animate：无动画原子设置窗口位置与尺寸。
// Wails 的 windowSetSize 写死了 animate:YES，且高频调用会在主线程触发 AppKit 动画嵌套 RunLoop 重入。
static void nomi_set_frame_no_animate(void *p, double x, double y, double w, double h) {
	NSWindow *win = (__bridge NSWindow *)p;
	if (win == nil) return;
	NSScreen *primary = [[NSScreen screens] firstObject];
	if (primary == nil) primary = [NSScreen mainScreen];
	CGFloat primaryH = primary ? [primary frame].size.height : 0;
	CGFloat flipY = primaryH - h - y;
	[win setFrame:NSMakeRect(x, flipY, w, h) display:YES animate:NO];
}
*/
import "C"

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

func setWindowBoundsNoAnimate(win *application.WebviewWindow, r shell.Rect) {
	if win == nil {
		return
	}
	application.InvokeSync(func() {
		if p := win.NativeWindow(); p != nil {
			C.nomi_set_frame_no_animate(p, C.double(r.X), C.double(r.Y), C.double(r.Width), C.double(r.Height))
			return
		}
		win.SetBounds(application.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height})
	})
}
