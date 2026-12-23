package nodeproc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	ledgerFlushDelay   = 300 * time.Millisecond
	crashLoopWindowMs  = 10 * 60 * 1000
	crashLoopThreshold = 3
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
	Owned             bool // 当前实例持有此数据目录的进程账本锁
	OrphansKilled     int
	UncleanExit       bool
	CrashLoopDetected bool
}

var (
	ledgerMu      sync.Mutex
	ledgerPath    string
	ledgerTimer   *time.Timer
	ledgerHistory []int64
	ledgerLock    *os.File
	ledgerWriteMu sync.Mutex
)

// ConfigureLedger 启用活跃托管进程账本并执行一次启动孤儿清理与崩溃循环检测。
// 只清理上次异常退出遗留且启动时间匹配的进程（绝不 SIGCONT、绝不自动重启）。
func ConfigureLedger(path string) LedgerRecoveryReport {
	var report LedgerRecoveryReport
	if path == "" {
		return report
	}
	// Wails 在各域装配之后才检查单实例。先独占独立的锁文件，账本本身会被原子替换。
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	if ledgerLock != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return report
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return report
	}
	if !tryLockLedger(lock) {
		_ = lock.Close()
		return report
	}
	nowMs := time.Now().UnixMilli()
	var prev LedgerFile
	var history []int64
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &prev) == nil {
		history = pruneCrashHistory(prev.CrashHistory, nowMs)
		self := os.Getpid()
		// 兼容未使用锁文件的旧宿主：仅当启动时间确认仍是原宿主进程时放弃所有权；
		// 若遇到 PID 被其他用户进程复用（EPERM 且无法读出启动时间）或旧记录缺少 HostStart，
		// 仅跳过旧孤儿清理以避免误杀，不放弃当前实例对账本和冻结保护的所有权。
		skipOrphanKill := false
		if !prev.CleanExit && prev.HostPid > 1 && prev.HostPid != self && hostMayBeAlive(prev.HostPid) {
			start := procStartToken(prev.HostPid)
			if prev.HostStart != "" && start != "" && start == prev.HostStart {
				_ = lock.Close()
				return report
			}
			if prev.HostStart == "" || start == "" {
				skipOrphanKill = true
			}
		}
		if !prev.CleanExit && prev.HostPid != self && len(prev.Entries) > 0 {
			if !skipOrphanKill {
				report.UncleanExit = true
				report.OrphansKilled = killLedgerOrphans(prev.Entries, self)
				history = append(history, nowMs)
				if len(history) >= crashLoopThreshold {
					report.CrashLoopDetected = true
				}
			}
		} else if !prev.CleanExit && prev.HostPid != self && !skipOrphanKill {
			report.UncleanExit = true
		}
	}
	ledgerMu.Lock()
	ledgerHistory = history
	ledgerPath = path
	ledgerLock = lock
	report.Owned = true
	ledgerMu.Unlock()

	flushLedgerTo(path, false)
	return report
}

// ShutdownLedger 在宿主优雅退出时调用，停止防抖定时器并写入 CleanExit=true。
func ShutdownLedger() {
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	if ledgerLock == nil {
		return
	}
	ledgerMu.Lock()
	path := ledgerPath
	if ledgerTimer != nil {
		ledgerTimer.Stop()
		ledgerTimer = nil
	}
	ledgerPath = ""
	ledgerMu.Unlock()
	flushLedgerTo(path, true)
	_ = ledgerLock.Close()
	ledgerLock = nil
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
	if ledgerPath == "" {
		ledgerMu.Unlock()
		return
	}
	if ledgerTimer == nil {
		var timer *time.Timer
		timer = time.AfterFunc(ledgerFlushDelay, func() {
			ledgerWriteMu.Lock()
			defer ledgerWriteMu.Unlock()
			ledgerMu.Lock()
			if ledgerTimer != timer {
				ledgerMu.Unlock()
				return
			}
			ledgerTimer = nil
			path := ledgerPath
			ledgerMu.Unlock()
			flushLedgerTo(path, false)
		})
		ledgerTimer = timer
	}
	ledgerMu.Unlock()
}

// 调用方持有 ledgerWriteMu 和账本文件锁。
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
	data := LedgerFile{
		HostPid:      os.Getpid(),
		HostStart:    procStartToken(os.Getpid()),
		CleanExit:    cleanExit,
		CrashHistory: ledgerHistory,
		Entries:      entries,
	}
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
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
