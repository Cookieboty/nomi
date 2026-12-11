package wailsshell

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

func TestRebuildTrayNonBlockingCoalescedAndStopsOnShutdown(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var builds atomic.Int32
	var applies atomic.Int32

	w := &Wails{
		trayCh:   make(chan struct{}, 1),
		trayStop: make(chan struct{}),
		cfg: Config{
			TrayMenu: func() []shell.MenuItem {
				n := builds.Add(1)
				if n == 1 {
					select {
					case started <- struct{}{}:
					default:
					}
					<-release
				}
				return []shell.MenuItem{{Label: "Quit"}}
			},
		},
		trayApplyFn: func([]shell.MenuItem) {
			applies.Add(1)
		},
	}
	w.startTrayWorker()
	defer w.stopTrayWorker()

	// 触发第一次构建并在 TrayMenu 回调里阻塞，同时连续触发多次 RebuildTray
	w.RebuildTray()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("tray worker did not start first rebuild")
	}

	startCall := time.Now()
	for i := 0; i < 10; i++ {
		w.RebuildTray()
	}
	if elapsed := time.Since(startCall); elapsed > 100*time.Millisecond {
		t.Fatalf("RebuildTray blocked caller for %v", elapsed)
	}

	close(release)
	deadline := time.Now().Add(time.Second)
	for applies.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// 10 次并发脉冲应被合并成最多 2 次应用（当前在途 1 次 + 队列里保留 1 次）
	if got := applies.Load(); got != 2 {
		t.Fatalf("coalesced applies = %d, want 2", got)
	}

	// 进入关闭态后 RebuildTray / stopTrayWorker 必须彻底停止，不再调用 TrayMenu 或 apply
	w.shuttingDown.Store(true)
	w.stopTrayWorker()
	before := builds.Load()
	w.RebuildTray()
	time.Sleep(50 * time.Millisecond)
	if builds.Load() != before || applies.Load() != 2 {
		t.Fatalf("tray rebuilt after shutdown: builds=%d->%d applies=%d", before, builds.Load(), applies.Load())
	}
}
