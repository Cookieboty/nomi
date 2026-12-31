package wailsshell

import (
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell/filedrag"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (w *Wails) windowBgRGBA() application.RGBA {
	if w.app != nil && w.IsDarkMode() {
		return application.NewRGB(31, 31, 31)
	}
	return application.NewRGB(255, 255, 255)
}

func (w *Wails) signalFirstPaint(win *application.WebviewWindow) {
	w.mu.Lock()
	ch := w.firstPaints[win]
	delete(w.firstPaints, win)
	w.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (w *Wails) waitFirstPaint(win *application.WebviewWindow, fallback time.Duration) <-chan struct{} {
	w.mu.Lock()
	ch := w.firstPaints[win]
	w.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if ch == nil {
			return
		}
		t := time.NewTimer(fallback)
		defer t.Stop()
		select {
		case <-ch:
		case <-t.C:
		}
	}()
	return done
}

func (w *Wails) Recreate(k shell.WindowKind) {
	w.createMu.Lock()
	old := w.win(k)
	if old == nil {
		w.createMu.Unlock()
		return
	}
	b := old.Bounds()
	r := shell.Rect{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
	next := w.create(k, &r)
	w.createMu.Unlock()
	// 新页面发出首帧信号后立即关掉旧窗口（700ms 兜底），减少双 WebView 驻留时间与闪烁
	go func() {
		<-w.waitFirstPaint(next, 700*time.Millisecond)
		if w.shuttingDown.Load() {
			return
		}
		application.InvokeSync(func() {
			if w.shuttingDown.Load() {
				return
			}
			old.Close()
		})
		log.Printf("[shell] %s recreated", k)
	}()
}

func (w *Wails) reactivate() {
	if w.cfg.OnReactivate != nil {
		w.cfg.OnReactivate()
		return
	}
	w.Show(shell.Chat)
}

// IsDarkMode = nativeTheme.shouldUseDarkColors（系统当前是否深色）
func (w *Wails) IsDarkMode() bool { return w.app.Env.IsDarkMode() }

// Hide 隐藏窗口但不销毁
// Reveal：显示并激活窗口（提到最前、拿到键盘焦点）。Show 对已经开着的窗口什么也不做（Windows 上不提到前面，
// mac 上应用不在前台时也不激活），从灵动岛「打开」时要用这个
func (w *Wails) Reveal(k shell.WindowKind) {
	w.Show(k)
	if win := w.win(k); win != nil {
		if win.IsMinimised() {
			win.Restore()
		}
		win.Focus()
	}
}

// DragFiles：从这个窗口起一次**原生**文件拖拽（真实文件，带内容）。
// 网页拖拽在受限 WebView 里无法直接向系统文件管理器交付真实文件，需由平台原生拖拽会话承接。
func (w *Wails) DragFiles(k shell.WindowKind, paths []string) error {
	if !filedrag.Supported() {
		return filedrag.ErrUnsupported
	}
	win := w.win(k)
	if win == nil {
		return errors.New("no window")
	}
	return dispatchFileDrag(win, paths)
}

func (w *Wails) Hide(k shell.WindowKind) {
	if win := w.win(k); win != nil {
		win.Hide()
	}
}

func (w *Wails) Destroy(k shell.WindowKind) {
	w.mu.Lock()
	delete(w.deferring, k)
	win := w.wins[k]
	delete(w.wins, k)
	delete(w.loads, win)
	w.mu.Unlock()
	if win != nil {
		w.notify(k, "closed")
		win.Close()
		w.release(win) // 原生窗口还没出来时 Close 不发 WindowClosing
		log.Printf("[shell] %s destroyed", k)
	}
}

func (w *Wails) Visible(k shell.WindowKind) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wins[k] != nil
}

func (w *Wails) Run() error { return w.app.Run() }
func (w *Wails) Quit()      { w.app.Quit() }

func (w *Wails) win(k shell.WindowKind) *application.WebviewWindow {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wins[k]
}

func (w *Wails) Bounds(k shell.WindowKind) (shell.Rect, bool) {
	win := w.win(k)
	if win == nil {
		return shell.Rect{}, false
	}
	b := win.Bounds()
	return shell.Rect{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}, true
}

func (w *Wails) SetBounds(k shell.WindowKind, r shell.Rect) {
	if win := w.win(k); win != nil {
		if k == shell.Island {
			setWindowBoundsNoAnimate(win, r)
			return
		}
		win.SetBounds(application.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height})
	}
}

func (w *Wails) SetAlwaysOnTop(k shell.WindowKind, on bool) {
	w.mu.Lock()
	w.aot[k] = on
	w.mu.Unlock()
	if win := w.win(k); win != nil {
		win.SetAlwaysOnTop(on)
	}
}

func (w *Wails) WorkAreas() []shell.WorkArea {
	var out []shell.WorkArea
	for _, s := range w.app.Screen.GetAll() {
		a := s.WorkArea
		out = append(out, shell.WorkArea{Rect: shell.Rect{X: a.X, Y: a.Y, Width: a.Width, Height: a.Height}, ScaleFactor: float64(s.ScaleFactor)})
	}
	return out
}

// PrimaryDisplay 主屏 bounds / workArea（DIP），供灵动岛刘海检测
func (w *Wails) PrimaryDisplay() (bounds, work shell.Rect, ok bool) {
	sc := w.app.Screen.GetPrimary()
	if sc == nil {
		return bounds, work, false
	}
	b, a := sc.Bounds, sc.WorkArea
	return shell.Rect{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}, shell.Rect{X: a.X, Y: a.Y, Width: a.Width, Height: a.Height}, true
}

func (w *Wails) Resizable(k shell.WindowKind) bool {
	if win := w.win(k); win != nil {
		return win.Resizable()
	}
	return false
}

func (w *Wails) SetResizable(k shell.WindowKind, on bool) {
	if win := w.win(k); win != nil {
		win.SetResizable(on)
	}
}

// mascotInitialPos：保存的位置在 (0, workAreaSize) 开区间内就用，
// 否则 x = 宽 - 窗宽、y = 高 - 窗高（主屏工作区右下角）。返回绝对坐标。
func mascotInitialPos(saved func() (int, int), areaW, areaH, width, height int) *[2]int {
	x, y := 0, 0
	if saved != nil {
		x, y = saved()
	}
	if x <= 0 || x >= areaW || y <= 0 || y >= areaH {
		x, y = areaW-width, areaH-height
	}
	return &[2]int{x, y}
}

func (w *Wails) SetPosition(k shell.WindowKind, x, y int) {
	if win := w.win(k); win != nil {
		win.SetPosition(x, y)
	}
}

func (w *Wails) Shown(k shell.WindowKind) (bool, bool) {
	if win := w.win(k); win != nil {
		return win.IsVisible(), win.IsMinimised()
	}
	return false, false
}

func (w *Wails) SetIgnoreMouse(k shell.WindowKind, ignore bool) {
	if win := w.win(k); win != nil {
		win.SetIgnoreMouseEvents(ignore)
	}
}

func (w *Wails) SetInputShape(k shell.WindowKind, rects []shell.Rect) {
	if win := w.win(k); win != nil {
		nativeInputShape(win, rects)
	}
}

// CursorPosition：应用起来之前（ApplicationStarted 之前）Wails 的主线程分发还没就绪，InvokeSync 会空指针崩溃
// （Linux CI 上 deb 启动偶发，mousetrack 每 100ms 一次）；这之前按光标不在任何窗口里处理
func (w *Wails) CursorPosition() (int, int) {
	w.mu.Lock()
	started := w.started
	w.mu.Unlock()
	if !started {
		return math.MinInt32, math.MinInt32
	}
	return nativeCursor(w.app)
}

var _ shell.WindowControl = (*Wails)(nil)
var _ shell.Shell = (*Wails)(nil)
var _ shell.Geometry = (*Wails)(nil)
var _ shell.Dialogs = (*Wails)(nil)
var _ shell.HostEnv = (*Wails)(nil)
var _ shell.Notifications = (*Wails)(nil)
var _ shell.AppIcons = (*Wails)(nil)
var _ shell.WindowFocus = (*Wails)(nil)

// ExecJS 在窗口页面里执行脚本（拿不到返回值）
func (w *Wails) ExecJS(k shell.WindowKind, js string) {
	if win := w.win(k); win != nil {
		win.ExecJS(js)
	}
}

// AnyFocused：任一应用窗口处于焦点（WindowFocus 接口）
func (w *Wails) AnyFocused() bool {
	w.mu.Lock()
	ws := make([]*application.WebviewWindow, 0, len(w.wins)+len(w.detached))
	for _, win := range w.wins {
		if win != nil {
			ws = append(ws, win)
		}
	}
	for _, win := range w.detached {
		ws = append(ws, win)
	}
	w.mu.Unlock()
	for _, win := range ws {
		if win.IsFocused() {
			return true
		}
	}
	return false
}

// singleInstanceID：截图脚本 / CI（NOMI_POC_CTL）用单独的单实例 ID，本机开着的 Nomi 不会把测试实例挡掉
func singleInstanceID() string {
	if os.Getenv("NOMI_POC_CTL") != "" {
		return AppID + ".ctl"
	}
	return AppID
}

// 正式版保留 Wails 的默认目录；开发版 WebView2 缓存落在自己的数据目录下。
func windowsOptions() application.WindowsOptions {
	opts := application.WindowsOptions{DisableQuitOnLastWindowClosed: true}
	if hostports.Development {
		opts.WebviewUserDataPath = filepath.Join(hostports.DefaultPaths().UserData(), "webview")
		// WebView2 启动时会清掉环境变量里的远程调试覆盖；开发版显式打开调试端口便于查卡顿。
		opts.AdditionalBrowserArgs = append(opts.AdditionalBrowserArgs, "--remote-debugging-port=9222")
	}
	return opts
}

// assetMiddleware：浏览器标签窗口的拦截放在最外层，再接调用方的中间件
func assetMiddleware(next func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		if next != nil {
			h = next(h)
		}
		return shell.GuardBrowserWindowAssets(h)
	}
}
