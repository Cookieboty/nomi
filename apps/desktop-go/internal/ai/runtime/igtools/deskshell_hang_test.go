//go:build !windows

package igtools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunShellCommandTimeoutAndAbortWithBackgroundChild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "bg.pid")
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 0 {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})

	// 超时应杀掉同组并借助 WaitDelay 快速返回
	script := fmt.Sprintf("echo start; (sleep 30) & echo $! > %q; wait", pidFile)
	start := time.Now()
	r := RunShellCommand(script, RunShellOpts{TimeoutMs: 120})
	if !r.TimedOut {
		t.Fatalf("expected TimedOut=true, got %+v", r)
	}
	if time.Since(start) >= 4*time.Second {
		t.Fatalf("RunShellCommand timeout took too long: %v", time.Since(start))
	}

	// Abort 同样应快速结束而不卡死
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(80*time.Millisecond, cancel)
	startAbort := time.Now()
	r2 := RunShellCommand("sleep 30", RunShellOpts{TimeoutMs: 10_000, Signal: ctx})
	if !r2.Aborted {
		t.Fatalf("expected Aborted=true, got %+v", r2)
	}
	if time.Since(startAbort) >= 3*time.Second {
		t.Fatalf("RunShellCommand abort took too long: %v", time.Since(startAbort))
	}
}
