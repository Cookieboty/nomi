package nodeproc

import (
	"sync"
	"time"
)

// ProcessMeta 描述子进程归属，供全局内存治理与崩溃防孤儿账本使用。
type ProcessMeta struct {
	OwnerKind string // "harness" | "mainchat" | "mcp" | "shell" | "aux"
	OwnerID   string // tabID / convID / serverID / ""
	Label     string // 可执行名或后端名
	Managed   bool   // true：纳入全局内存守护与崩溃孤儿清理账本
}

// LiveProcess 是注册表中一个活跃托管进程的只读快照。
type LiveProcess struct {
	Pid       int
	Pgid      int
	StartTime string
	StartedAt int64
	Meta      ProcessMeta
}

type managedEntry struct {
	info   LiveProcess
	killFn func() int
}

var (
	managedMu    sync.Mutex
	managedProcs = map[int]managedEntry{}
)

func registerManaged(pid int, meta ProcessMeta, killFn func() int) {
	if !meta.Managed || pid <= 1 {
		return
	}
	entry := managedEntry{
		info: LiveProcess{
			Pid:       pid,
			Pgid:      procPGID(pid),
			StartTime: procStartToken(pid),
			StartedAt: time.Now().UnixMilli(),
			Meta:      meta,
		},
		killFn: killFn,
	}
	managedMu.Lock()
	managedProcs[pid] = entry
	managedMu.Unlock()
	scheduleLedgerFlush()
}

func unregisterManaged(pid int) {
	if pid <= 1 {
		return
	}
	managedMu.Lock()
	_, existed := managedProcs[pid]
	if existed {
		delete(managedProcs, pid)
	}
	managedMu.Unlock()
	if existed {
		scheduleLedgerFlush()
	}
}

// RegisterExternal 供不经由 nodeproc.Spawn 的调用方（如 extrt / deskshell）登记活跃托管进程，
// 返回的注销函数必须在进程退出后调用。
func RegisterExternal(pid int, meta ProcessMeta, killFn func() int) func() {
	if !meta.Managed || pid <= 1 {
		return func() {}
	}
	registerManaged(pid, meta, killFn)
	var once sync.Once
	return func() {
		once.Do(func() {
			unregisterManaged(pid)
		})
	}
}

// LiveManaged 返回当前所有活跃托管进程快照。
func LiveManaged() []LiveProcess {
	managedMu.Lock()
	out := make([]LiveProcess, 0, len(managedProcs))
	for _, e := range managedProcs {
		out = append(out, e.info)
	}
	managedMu.Unlock()
	return out
}

// ForceKillTree 强制终止指定托管进程及其整棵进程树/进程组/作业。返回尝试发送终止信号的进程数。
func ForceKillTree(pid int) int {
	if pid <= 1 {
		return 0
	}
	managedMu.Lock()
	entry, ok := managedProcs[pid]
	managedMu.Unlock()

	killed := 0
	if ok && entry.killFn != nil {
		killed += entry.killFn()
	}
	killed += forceKillTreeOS(pid)
	return killed
}
