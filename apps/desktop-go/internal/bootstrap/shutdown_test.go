package bootstrap

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestRunCleanupsBoundedRunsOnceAndHandlesTimeoutAndPanic(t *testing.T) {
	app := &bootstrapApp{}
	var normalCalls atomic.Int32
	blockCh := make(chan struct{})
	defer close(blockCh)

	app.addCleanup(func() {
		normalCalls.Add(1)
	})
	app.addCleanup(func() {
		panic("boom")
	})
	app.addCleanup(func() {
		<-blockCh
	})
	app.addCleanup(func() {
		normalCalls.Add(1)
	})

	start := time.Now()
	app.runCleanupsBounded(80 * time.Millisecond)
	elapsed := time.Since(start)
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("runCleanupsBounded took %v, expected <= 500ms", elapsed)
	}
	if got := normalCalls.Load(); got != 2 {
		t.Fatalf("normalCalls = %d, want 2", got)
	}

	// cleanupOnce 保证第二次调用不会再执行
	app.runCleanupsBounded(80 * time.Millisecond)
	if got := normalCalls.Load(); got != 2 {
		t.Fatalf("second runCleanupsBounded executed again: normalCalls = %d, want 2", got)
	}
}
