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

func TestLedgerActiveOwner(t *testing.T) {
	pid := os.Getppid()
	if pid <= 1 {
		t.Skip("no parent")
	}
	path := filepath.Join(t.TempDir(), "live-procs.json")
	lf := LedgerFile{HostPid: pid, HostStart: procStartToken(pid), CleanExit: false, Entries: []LedgerEntry{{Pid: 0, Start: "unused"}}}
	raw, _ := json.Marshal(lf)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	report := ConfigureLedger(path)
	defer ShutdownLedger()
	b, _ := os.ReadFile(path)
	var f LedgerFile
	json.Unmarshal(b, &f)
	if f.HostPid != pid || report.UncleanExit || report.Owned {
		t.Errorf("live parent misclassified=%v, ledger owner replaced=%v", report.UncleanExit, f.HostPid != pid)
	}
}
