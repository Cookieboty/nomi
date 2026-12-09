package wailsshell

import (
	"log"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

// 对话页的开屏安全网（2.5.x 在 Win10 上出现过「一直停在启动动画」）。
//
// 开屏的收尾全靠页面自己的定时器（packages/ai-chat 的 BrandIntro/state.ts：单任务 5s、总时限 8s）。
// 渲染进程的 JS 线程一旦卡住或被杀（WebView2 会保留最后一帧），这些定时器就再也不触发，界面
// 永久停在动画上，点「跳过」也没反应。页面侧另有一条 CSS 兜底（index.module.css 的
// splashFailsafe，跑在合成线程上，主线程卡住也能退场），但整页 JS 停摆时只有宿主能救。
//
// 这里在页面加载完 splashProbeDelay 后探一次：
//   - 页面回话且开屏已退 → 正常启动，结束；
//   - 页面回话但开屏还在 → 页面活着、状态卡了：把开屏藏起来（不重载，别丢正在进行的启动）；
//   - 页面不回话 → JS 线程停摆：重载页面（重建渲染进程），次数用尽就放弃并记日志。
//
// 探针走页面 postMessage（与 renderer 的 first-paint 同一条通道，Windows 是
// window.chrome.webview，macOS 是 window.webkit.messageHandlers.external）。
const (
	// splashProbeDelay：页面加载完到第一次探针。开屏最晚 8.6s 收尾（8s 总时限 + 0.6s 淡出兜底），
	// 留出余量，别把慢一点的正常启动误判成卡死。
	splashProbeDelay = 10 * time.Second
	// splashProbeWait：等探针回话的上限；超时即按「页面没应答」处理。
	splashProbeWait = 5 * time.Second
	// splashProbeAttempts：重载次数上限（每次重载都会重建渲染进程）。
	splashProbeAttempts = 2
	// splashProbePrefix：探针回话的消息前缀；窗口名由宿主侧的 RawMessageHandler 认，页面不用自报。
	splashProbePrefix = "nomi:splash-probe:"
)

const (
	splashProbeStuck = "stuck"
	splashProbeGone  = "gone"
)

// splashProbeScript：问页面「你还活着吗、开屏还在不在」。只读 DOM，不改状态。
// 取不到消息通道（浏览器预览 / 运行时没起来）时什么也不发 —— 没有回话即视为没应答。
const splashProbeScript = `(function(){try{
var w=window,ch=w.chrome&&w.chrome.webview,wk=w.webkit&&w.webkit.messageHandlers&&w.webkit.messageHandlers.external;
var p=ch||wk;if(!p||typeof p.postMessage!=='function')return;
var el=document.querySelector('[data-nomi-splash]');
p.postMessage('` + splashProbePrefix + `'+(el?'` + splashProbeStuck + `':'` + splashProbeGone + `'));
}catch(e){}})()`

// splashHideScript：页面活着但开屏没退。藏起来而不是删节点 —— React 之后还要卸载它，
// 直接摘掉会让卸载时的 removeChild 抛错。
const splashHideScript = `(function(){try{
var el=document.querySelector('[data-nomi-splash]');
if(!el)return;
el.style.setProperty('display','none','important');
el.style.setProperty('pointer-events','none','important');
}catch(e){}})()`

// startupProbeVerdict：探针结果该怎么处理（纯逻辑，单测见 startupwatch_test.go）
type startupProbeVerdict int

const (
	// startupProbeOK：页面活着，开屏状态正常
	startupProbeOK startupProbeVerdict = iota
	// startupProbeHideSplash：页面活着，开屏没退 —— 藏起来
	startupProbeHideSplash
	// startupProbeReload：页面没回话 —— 重载
	startupProbeReload
	// startupProbeGiveUp：页面没回话且重载次数已用尽 —— 只记日志，不再动窗口
	startupProbeGiveUp
)

func startupProbeVerdictFor(state string, answered bool, reloads int) startupProbeVerdict {
	if answered {
		if state == splashProbeStuck {
			return startupProbeHideSplash
		}
		return startupProbeOK
	}
	if reloads >= splashProbeAttempts {
		return startupProbeGiveUp
	}
	return startupProbeReload
}

// startupWatch：一个对话窗口某一轮页面加载的探针状态。每次导航完成换一代（gen 递增），
// 旧一轮的 goroutine 靠 gen 认领自己是不是最新的。reloads 跨代保留：同一窗口连续重载不会
// 无上限地刷。
type startupWatch struct {
	gen uint64
	ack chan string // 探针回话缓冲（容量 1，过期回话直接丢）
	mu  sync.Mutex
	// reloads：这一代之前已经因为这轮故障重载过几次（页面成功应答后清零）
	reloads int
}

func (s *startupWatch) reloadCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloads
}

func (s *startupWatch) markReloaded() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloads++
	return s.reloads
}

func (s *startupWatch) resetReloads() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloads = 0
}

// watchStartup：对话页每次导航完成开始一轮探针（create 的加载事件回调里调）
func (w *Wails) watchStartup(win *application.WebviewWindow) {
	w.mu.Lock()
	prev := w.startupWatches[win]
	gen := uint64(1)
	reloads := 0
	if prev != nil {
		gen = prev.gen + 1
		reloads = prev.reloadCount()
	}
	sw := &startupWatch{gen: gen, ack: make(chan string, 1), reloads: reloads}
	w.startupWatches[win] = sw
	w.mu.Unlock()
	go w.probeStartup(win, sw)
}

// clearStartupWatch：窗口关闭时丢掉状态（进行中的那一轮靠 gen 对不上自然退出）
func (w *Wails) clearStartupWatch(win *application.WebviewWindow) {
	w.mu.Lock()
	delete(w.startupWatches, win)
	w.mu.Unlock()
}

// noteSplashProbe：页面探针的回话（RawMessageHandler 里拦下，不当成给内核的信号转发）
func (w *Wails) noteSplashProbe(win *application.WebviewWindow, state string) {
	w.mu.Lock()
	sw := w.startupWatches[win]
	w.mu.Unlock()
	if sw == nil {
		return
	}
	select {
	case sw.ack <- state:
	default: // 上一轮的回话还没被取走：丢掉，别串台
	}
}

// currentStartupWatch：这一轮还是不是最新的（窗口没关、没被下一次导航替换、也还是这个窗口的当前页）
func (w *Wails) currentStartupWatch(win *application.WebviewWindow, sw *startupWatch) bool {
	w.mu.Lock()
	cur := w.startupWatches[win] == sw && w.wins[shell.Chat] == win
	w.mu.Unlock()
	return cur
}

func (w *Wails) probeStartup(win *application.WebviewWindow, sw *startupWatch) {
	time.Sleep(splashProbeDelay)
	if !w.currentStartupWatch(win, sw) {
		return
	}
	state, answered := w.probeOnce(win, sw)
	if !w.currentStartupWatch(win, sw) {
		return
	}
	switch startupProbeVerdictFor(state, answered, sw.reloadCount()) {
	case startupProbeOK:
		sw.resetReloads()
	case startupProbeHideSplash:
		log.Printf("[shell] chat splash still up %.0fs after load but the page answers; hiding it", splashProbeDelay.Seconds())
		go win.ExecJS(splashHideScript)
		sw.resetReloads()
	case startupProbeReload:
		n := sw.markReloaded()
		log.Printf("[shell] chat page missed the startup probe; reloading (%d/%d)", n, splashProbeAttempts)
		go win.Reload() // InvokeSync：放在自己的 goroutine 里，卡住也不挡住别的窗口的逻辑
	case startupProbeGiveUp:
		log.Printf("[shell] chat page missed the startup probe and %d reloads did not help; leaving the window as it is", splashProbeAttempts)
	}
}

// probeOnce：发一次探针并等回话。ExecJS 内部走 InvokeSync（主线程），单独起 goroutine，
// 主线程被卡住时这里的等待照样会超时，不会把判断一起拖死。
func (w *Wails) probeOnce(win *application.WebviewWindow, sw *startupWatch) (string, bool) {
	for { // 清掉上一轮残留的回话，避免串台
		select {
		case <-sw.ack:
			continue
		default:
		}
		break
	}
	go win.ExecJS(splashProbeScript)
	select {
	case state := <-sw.ack:
		return state, true
	case <-time.After(splashProbeWait):
		return "", false
	}
}
