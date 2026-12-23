//go:build !windows

package nodeproc

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLedgerKillsMatchingOrphanAndSkipsMismatchedStart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "live-procs.json")

	orphan := exec.Command("sleep", "60")
	orphan.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := orphan.Start(); err != nil {
		t.Fatalf("start orphan: %v", err)
	}
	defer func() {
		_ = orphan.Process.Kill()
		_, _ = orphan.Process.Wait()
	}()
	orphanStart := procStartToken(orphan.Process.Pid)
	if orphanStart == "" {
		t.Skip("ps lstart unavailable in this environment")
	}

	bystander := exec.Command("sleep", "60")
	bystander.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := bystander.Start(); err != nil {
		t.Fatalf("start bystander: %v", err)
	}
	defer func() {
		_ = bystander.Process.Kill()
		_, _ = bystander.Process.Wait()
	}()

	lf := LedgerFile{
		HostPid:   999999,
		CleanExit: false,
		Entries: []LedgerEntry{
			{Pid: orphan.Process.Pid, Pgid: orphan.Process.Pid, Start: orphanStart, OwnerKind: "mainchat", OwnerID: "c1", Label: "codex"},
			{Pid: bystander.Process.Pid, Pgid: bystander.Process.Pid, Start: "Thu Jan  1 00:00:00 1970", OwnerKind: "mainchat", OwnerID: "c2", Label: "wrong"},
		},
	}
	raw, _ := json.Marshal(lf)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	report := ConfigureLedger(path)
	defer ShutdownLedger()

	if !report.UncleanExit || report.OrphansKilled == 0 {
		t.Fatalf("expected unclean exit with killed orphan, got %+v", report)
	}
	// 等待 orphan 退出
	done := make(chan error, 1)
	go func() { done <- orphan.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("matching orphan process was not killed by ConfigureLedger")
	}
	// bystander 的 start token 不匹配，必须仍存活
	if err := syscall.Kill(bystander.Process.Pid, 0); err != nil {
		t.Fatalf("bystander with mismatched start token must stay alive, got err=%v", err)
	}
}

func TestLedgerCrashLoopDetectionAndCleanExit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "live-procs.json")
	nowMs := time.Now().UnixMilli()

	// 模拟 10 分钟内已经发生 2 次带遗留托管进程的异常退出
	lf := LedgerFile{
		HostPid:      999998,
		CleanExit:    false,
		CrashHistory: []int64{nowMs - 120_000, nowMs - 60_000},
		Entries:      []LedgerEntry{{Pid: 999997, Pgid: 999997, Start: "mismatch", OwnerKind: "harness", OwnerID: "t1"}},
	}
	raw, _ := json.Marshal(lf)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	report := ConfigureLedger(path)
	if !report.CrashLoopDetected {
		t.Fatalf("expected CrashLoopDetected=true on 3rd unclean exit in window, got %+v", report)
	}

	ShutdownLedger()
	afterRaw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var after LedgerFile
	if err := json.Unmarshal(afterRaw, &after); err != nil {
		t.Fatal(err)
	}
	if !after.CleanExit || len(after.Entries) != 0 {
		t.Fatalf("expected CleanExit=true and empty entries after ShutdownLedger, got %+v", after)
	}
}
