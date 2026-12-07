//go:build !windows

package nodeproc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunSyncAndExecFileTimeoutKillsGrandchild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "sync-bg.pid")
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 0 {
				_ = KillPid(pid, "SIGKILL")
			}
		}
	})

	script := fmt.Sprintf("(sleep 30) & echo $! > %q; wait", pidFile)
	start := time.Now()
	_, err := RunSync("/bin/sh", []string{"-c", script}, Options{}, 100*time.Millisecond)
	if !errors.Is(err, ErrTimedOut) {
		t.Fatalf("RunSync err = %v, want ErrTimedOut", err)
	}
	if time.Since(start) >= 3*time.Second {
		t.Fatalf("RunSync timeout took %v, expected prompt cleanup", time.Since(start))
	}

	startExec := time.Now()
	_, _, err = ExecFile("/bin/sh", []string{"-c", "sleep 30"}, Options{}, 100*time.Millisecond, 1024)
	if !errors.Is(err, ErrTimedOut) {
		t.Fatalf("ExecFile err = %v, want ErrTimedOut", err)
	}
	if time.Since(startExec) >= 3*time.Second {
		t.Fatalf("ExecFile timeout took %v, expected prompt cleanup", time.Since(startExec))
	}
}

func TestSpawnGrandchildHoldingPipesDoesNotHangOnClose(t *testing.T) {
	prev := spawnPipeDrainTimeout
	spawnPipeDrainTimeout = 120 * time.Millisecond
	defer func() { spawnPipeDrainTimeout = prev }()

	pidFile := filepath.Join(t.TempDir(), "bg.pid")
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 0 {
				_ = KillPid(pid, "SIGKILL")
			}
		}
	})

	script := fmt.Sprintf("echo hi; (sleep 30) & echo $! > %q", pidFile)
	start := time.Now()
	_, r := run(t, "/bin/sh", []string{"-c", script}, Options{})
	v := wait(t, r)
	elapsed := time.Since(start)

	if v[0] != 0 || v[1] != "" {
		t.Fatalf("unexpected close status: %v", v)
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("OnClose took %v, expected bounded drain timeout", elapsed)
	}
	r.mu.Lock()
	out := strings.Join(r.out, "")
	r.mu.Unlock()
	if !strings.Contains(out, "hi") {
		t.Fatalf("stdout = %q, want to contain 'hi'", out)
	}
}
