package nodeproc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLedgerCrashLoopDetectionAndCleanExit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "live-procs.json")
	nowMs := time.Now().UnixMilli()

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

func TestLedgerLockSurvivesAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live-procs.json")
	if !ConfigureLedger(path).Owned {
		t.Fatal("failed to acquire ledger lock")
	}
	defer ShutdownLedger()
	other, err := os.OpenFile(path+".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if tryLockLedger(other) {
		t.Fatal("second writer acquired live ledger lock")
	}
	ShutdownLedger()
	if !tryLockLedger(other) {
		t.Fatal("shutdown did not release ledger lock")
	}
}

func TestLedgerReusedOrUnreadableHostSkipsKillButKeepsOwnership(t *testing.T) {
	pid := os.Getppid()
	if pid <= 1 {
		t.Skip("no parent")
	}
	path := filepath.Join(t.TempDir(), "live-procs.json")
	// 缺少 HostStart（无法确认是否仍是旧 Nomi 实例）：应跳过清理旧条目但仍取得当前实例账本所有权
	lf := LedgerFile{
		HostPid:   pid,
		HostStart: "",
		CleanExit: false,
		Entries:   []LedgerEntry{{Pid: 999995, Pgid: 999995, Start: "old"}},
	}
	raw, _ := json.Marshal(lf)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	report := ConfigureLedger(path)
	defer ShutdownLedger()
	if !report.Owned || report.OrphansKilled != 0 || report.UncleanExit || report.CrashLoopDetected {
		t.Fatalf("unexpected report: %+v", report)
	}
}
