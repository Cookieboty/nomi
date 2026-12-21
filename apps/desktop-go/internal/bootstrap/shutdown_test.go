package bootstrap

import (
	"bytes"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunCleanupsBoundedRunsOnceAndHandlesTimeoutAndPanic(t *testing.T) {
	app := &bootstrapApp{}
	var normalCalls atomic.Int32
	blockCh := make(chan struct{})
	defer close(blockCh)

	app.addCleanup("fast-1", func() {
		normalCalls.Add(1)
	})
	app.addCleanup("panicky", func() {
		panic("boom")
	})
	app.addCleanup("stuck-gateway", func() {
		<-blockCh
	})
	app.addCleanup("fast-2", func() {
		normalCalls.Add(1)
	})

	var logBuf bytes.Buffer
	prevOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevOut)

	start := time.Now()
	app.runCleanupsBounded(80 * time.Millisecond)
	elapsed := time.Since(start)
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("runCleanupsBounded took %v, expected <= 500ms", elapsed)
	}
	if got := normalCalls.Load(); got != 2 {
		t.Fatalf("normalCalls = %d, want 2", got)
	}
	if !strings.Contains(logBuf.String(), "stuck-gateway(") {
		t.Fatalf("expected timeout log to identify pending cleanup stuck-gateway, got %q", logBuf.String())
	}

	// cleanupOnce 保证第二次调用不会再执行
	app.runCleanupsBounded(80 * time.Millisecond)
	if got := normalCalls.Load(); got != 2 {
		t.Fatalf("second runCleanupsBounded executed again: normalCalls = %d, want 2", got)
	}
}

func TestForceQuitWatchdogRunsCleanupAndExitsWhenStuck(t *testing.T) {
	var cleaned atomic.Int32
	var exits atomic.Int32
	exitCodeCh := make(chan int, 2)

	app := &bootstrapApp{
		forceQuitDelay: 40 * time.Millisecond,
		forceExitFn: func(code int) {
			if cleaned.Load() != 1 {
				t.Errorf("cleanup should finish before force exit, cleaned = %d", cleaned.Load())
			}
			exits.Add(1)
			exitCodeCh <- code
		},
	}
	app.addCleanup("force-test", func() {
		cleaned.Add(1)
	})

	app.armForceQuitWatchdog()
	app.armForceQuitWatchdog()

	select {
	case code := <-exitCodeCh:
		if code != 0 {
			t.Fatalf("forceExit code = %d, want 0", code)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("force quit watchdog did not trigger within 500ms")
	}

	time.Sleep(60 * time.Millisecond)
	if got := exits.Load(); got != 1 {
		t.Fatalf("exits = %d, want 1", got)
	}
	if got := cleaned.Load(); got != 1 {
		t.Fatalf("cleaned = %d, want 1", got)
	}
}

func TestCancelForceQuitWatchdogPreventsExit(t *testing.T) {
	var exits atomic.Int32
	app := &bootstrapApp{
		forceQuitDelay: 40 * time.Millisecond,
		forceExitFn: func(int) {
			exits.Add(1)
		},
	}

	app.armForceQuitWatchdog()
	app.cancelForceQuitWatchdog()

	time.Sleep(120 * time.Millisecond)
	if got := exits.Load(); got != 0 {
		t.Fatalf("exits = %d, want 0 after cancelForceQuitWatchdog", got)
	}
}

func TestRunCleanupsBoundedRunsInLIFOOrder(t *testing.T) {
	app := &bootstrapApp{}
	var order []string
	app.addCleanup("first", func() { order = append(order, "first") })
	app.addCleanup("second", func() {
		time.Sleep(15 * time.Millisecond)
		order = append(order, "second")
	})
	app.addCleanup("third", func() {
		time.Sleep(15 * time.Millisecond)
		order = append(order, "third")
	})
	app.runCleanupsBounded(2 * time.Second)
	want := "third,second,first"
	if got := strings.Join(order, ","); got != want {
		t.Fatalf("cleanup order = %q, want %q", got, want)
	}
}
