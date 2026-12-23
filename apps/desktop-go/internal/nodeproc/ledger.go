package nodeproc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	ledgerFlushDelay    = 300 * time.Millisecond
	crashLoopWindowMs   = 10 * 60 * 1000
	crashLoopThreshold  = 3
)

// LedgerEntry 是落盘的单个活跃托管进程记录（用于重启时核对 PID 复用并清理孤儿）。
type LedgerEntry struct {
	Pid       int    `json:"pid"`
	Pgid      int    `json:"pgid"`
	Start     string `json:"start"`
	OwnerKind string `json:"ownerKind,omitempty"`
	OwnerID   string `json:"ownerId,omitempty"`
	Label     string `json:"label,omitempty"`
}

// LedgerFile 是持久化在磁盘上的活跃托管进程账本。
type LedgerFile struct {
	HostPid      int           `json:"hostPid"`
	HostStart    string        `json:"hostStart,omitempty"`
	CleanExit    bool          `json:"cleanExit"`
	CrashHistory []int64       `json:"crashHistory,omitempty"`
	Entries      []LedgerEntry `json:"entries,omitempty"`
}

// LedgerRecoveryReport 是启动恢复时的检查结果。
type LedgerRecoveryReport struct {
	OrphansKilled     int
	UncleanExit       bool
	CrashLoopDetected bool
}

var (
	ledgerMu      sync.Mutex
	ledgerPath    string
	ledgerTimer   *time.Timer
	ledgerHistory []int64
	ledgerClosed  bool
	ledgerWriteMu sync.Mutex
)

// ConfigureLedger 启用活跃托管进程账本并执行一次启动孤儿清理与崩溃循环检测。
// 只清理上次异常退出遗留且启动时间匹配的进程（绝不 SIGCONT、绝不自动重启）。
func ConfigureLedger(path string) LedgerRecoveryReport {
	var report LedgerRecoveryReport
	if path == "" {
		return report
	}
	nowMs := time.Now().UnixMilli()
	var prev LedgerFile
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &prev) == nil {
		history := pruneCrashHistory(prev.CrashHistory, nowMs)
		self := os.Getpid()
		if !prev.CleanExit && prev.HostPid != self && len(prev.Entries) > 0 {
			report.UncleanExit = true
			report.OrphansKilled = killLedgerOrphans(prev.Entries, self)
			history = append(history, nowMs)
			if len(history) >= crashLoopThreshold {
				report.CrashLoopDetected = true
			}
		} else if !prev.CleanExit && prev.HostPid != self {
			report.UncleanExit = true
		}
		ledgerMu.Lock()
		ledgerHistory = history
		ledgerMu.Unlock()
	} else {
		ledgerMu.Lock()
		ledgerHistory = nil
		ledgerMu.Unlock()
	}

	ledgerMu.Lock()
	if ledgerTimer != nil {
		ledgerTimer.Stop()
		ledgerTimer = nil
	}
	ledgerPath = path
	ledgerClosed = false
	ledgerMu.Unlock()

	flushLedgerNow(false)
	return report
}

// ShutdownLedger 在宿主优雅退出时调用，停止防抖定时器并写入 CleanExit=true。
func ShutdownLedger() {
	ledgerMu.Lock()
	path := ledgerPath
	if ledgerTimer != nil {
		ledgerTimer.Stop()
		ledgerTimer = nil
	}
	ledgerClosed = true
	ledgerMu.Unlock()
	if path == "" {
		return
	}
	flushLedgerTo(path, true)
}

func pruneCrashHistory(in []int64, nowMs int64) []int64 {
	cutoff := nowMs - crashLoopWindowMs
	var out []int64
	for _, ts := range in {
		if ts >= cutoff && ts <= nowMs+60_000 {
			out = append(out, ts)
		}
	}
	return out
}

func killLedgerOrphans(entries []LedgerEntry, selfPid int) int {
	killed := 0
	seen := map[int]bool{}
	killOne := func(pid int) {
		if pid <= 1 || pid == selfPid || seen[pid] {
			return
		}
		seen[pid] = true
		if KillPid(pid, "SIGKILL") == nil {
			killed++
		}
	}
	// 先按组清理存活孤儿孙进程，再清理记录的根进程（仅在启动时间严格匹配时动它的组）
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Pid <= 1 || e.Pid == selfPid || e.Start == "" {
			continue
		}
		if procStartToken(e.Pid) != e.Start {
			continue
		}
		if e.Pgid > 1 && e.Pgid == e.Pid {
			for _, member := range JobProcessIDs(e.Pgid) {
				if member != e.Pid {
					killOne(member)
				}
			}
		}
		killOne(e.Pid)
	}
	return killed
}

func scheduleLedgerFlush() {
	ledgerMu.Lock()
	if ledgerPath == "" || ledgerClosed {
		ledgerMu.Unlock()
		return
	}
	if ledgerTimer == nil {
		ledgerTimer = time.AfterFunc(ledgerFlushDelay, func() {
			ledgerMu.Lock()
			ledgerTimer = nil
			closed := ledgerClosed
			ledgerMu.Unlock()
			if !closed {
				flushLedgerNow(false)
			}
		})
	}
	ledgerMu.Unlock()
}

func flushLedgerNow(cleanExit bool) {
	ledgerMu.Lock()
	path := ledgerPath
	ledgerMu.Unlock()
	if path == "" {
		return
	}
	flushLedgerTo(path, cleanExit)
}

func flushLedgerTo(path string, cleanExit bool) {
	var entries []LedgerEntry
	if !cleanExit {
		live := LiveManaged()
		entries = make([]LedgerEntry, 0, len(live))
		for _, p := range live {
			if p.StartTime == "" {
				continue
			}
			entries = append(entries, LedgerEntry{
				Pid:       p.Pid,
				Pgid:      p.Pgid,
				Start:     p.StartTime,
				OwnerKind: p.Meta.OwnerKind,
				OwnerID:   p.Meta.OwnerID,
				Label:     p.Meta.Label,
			})
		}
	}
	ledgerMu.Lock()
	history := append([]int64(nil), ledgerHistory...)
	ledgerMu.Unlock()
	data := LedgerFile{
		HostPid:      os.Getpid(),
		HostStart:    procStartToken(os.Getpid()),
		CleanExit:    cleanExit,
		CrashHistory: history,
		Entries:      entries,
	}
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".live-procs-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
	}
}
