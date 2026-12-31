package harness

// fleet.go：给 Agent 看板（core/fleet）用的：标签起的 CLI 进程、等用户回应的授权，以及冻结 / 恢复标签的进程树
// （内存紧张时暂停：进程不占 CPU、内存由系统压缩换出，恢复后这一轮从原处接着跑，委派 / 任务察觉不到）。
// 并发安全：由 Orchestrator.mu 保护纯内存状态，进程探测 / 信号 / 磁盘读写均在锁外执行。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/agents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
)

func procAlive(ch clisdk.ChildLike) bool {
	return ch != nil && ch.PID() > 0 && ch.ExitCode() == nil && !ch.Killed()
}

func aliveProcs(list []clisdk.ChildLike) []clisdk.ChildLike {
	out := make([]clisdk.ChildLike, 0, len(list))
	for _, ch := range list {
		if procAlive(ch) {
			out = append(out, ch)
		}
	}
	return out
}

func (o *Orchestrator) trackProcLocked(tabID string, ch clisdk.ChildLike) {
	if tabID == "" || ch == nil {
		return
	}
	if o.tabProcs == nil {
		o.tabProcs = map[string][]clisdk.ChildLike{}
	}
	o.tabProcs[tabID] = append(aliveProcs(o.tabProcs[tabID]), ch)
}

// trackProc：记下标签起的 CLI 进程（顺手丢掉已经退出的）
func (o *Orchestrator) trackProc(tabID string, ch clisdk.ChildLike) {
	o.mu.Lock()
	o.trackProcLocked(tabID, ch)
	o.mu.Unlock()
}

func (o *Orchestrator) tabPidsLocked(tabID string) []int {
	list := aliveProcs(o.tabProcs[tabID])
	if len(list) == 0 || o.tabLocked(tabID) == nil {
		delete(o.tabProcs, tabID)
		return nil
	}
	o.tabProcs[tabID] = list
	out := make([]int, len(list))
	for i, ch := range list {
		out[i] = ch.PID()
	}
	return out
}

// TabPids：标签当前还活着的 CLI 进程号（启动的那个进程；子进程由调用方从进程表里展开）。
// 标签已经关掉的一并清理。
func (o *Orchestrator) TabPids(tabID string) []int {
	o.mu.Lock()
	out := o.tabPidsLocked(tabID)
	o.mu.Unlock()
	return out
}

// AllTabPids：返回所有现存标签当前存活的 CLI 根进程号快照（tabID → []pid）。
func (o *Orchestrator) AllTabPids() map[string][]int {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.tabProcs) == 0 {
		return nil
	}
	out := make(map[string][]int, len(o.tabProcs))
	for tabID := range o.tabProcs {
		if pids := o.tabPidsLocked(tabID); len(pids) > 0 {
			cp := make([]int, len(pids))
			copy(cp, pids)
			out[tabID] = cp
		}
	}
	return out
}

// PendingPermissions：标签上等用户回应的授权请求数
func (o *Orchestrator) PendingPermissions(tabID string) int {
	o.mu.Lock()
	n := len(o.pendingPerms.Get(tabID))
	o.mu.Unlock()
	return n
}

// FrozenTab：被冻结的标签（By：memory = 内存守护自动暂停；user = 用户手动暂停；nomi = Nomi 暂停的）。
// Starts：冻结时各进程的启动时间，恢复前比对，pid 被复用的不碰
type FrozenTab struct {
	Pids   []int
	Starts map[int]string
	By     string
	At     time.Time
}

// frozenRecord：落盘的冻结记录（Nomi 崩溃 / 被强杀后，下次启动据此决定恢复还是直接清理）
type frozenRecord struct {
	Pid   int    `json:"pid"`
	Start string `json:"start"`
	By    string `json:"by,omitempty"`
}

var (
	recoverFrozenLimitBytes = func() float64 {
		return float64(procbox.ComputeCLIMemoryBytes(0, os.Getenv("NOMI_CLI_MAX_MEMORY_MB")))
	}
	recoverFrozenReadProcs = func() *agents.ProcTable {
		plat := runtime.GOOS
		if plat == "windows" {
			plat = "win32"
		}
		return agents.ReadProcTableFresh(plat)
	}
	recoverFrozenPressure = agents.SystemMemory
)

func (o *Orchestrator) frozenPath() string { return filepath.Join(o.d.Root, "frozen.json") }

// collectFrozenRecordsLocked：须持 o.mu，提取全部冻结记录用于锁外写盘。
func (o *Orchestrator) collectFrozenRecordsLocked() []frozenRecord {
	recs := []frozenRecord{}
	for _, f := range o.frozen {
		for _, p := range f.Pids {
			recs = append(recs, frozenRecord{Pid: p, Start: f.Starts[p], By: f.By})
		}
	}
	return recs
}

func (o *Orchestrator) writeFrozenRecords(recs []frozenRecord) {
	if o.d.Root == "" || o.d.SkipFrozenRecovery {
		return
	}
	o.ioMu.Lock()
	defer o.ioMu.Unlock()
	if len(recs) == 0 {
		_ = os.Remove(o.frozenPath())
		return
	}
	b, _ := json.Marshal(recs)
	_ = os.MkdirAll(o.d.Root, 0o755)
	if err := os.WriteFile(o.frozenPath(), b, 0o600); err != nil {
		o.d.Logger.Warn("harness frozen record write failed", util.NewObj("error", err.Error()))
	}
}

// writeFrozenDisk：加锁收集当前冻结记录并在锁外写盘（没有冻结的就删掉文件）
func (o *Orchestrator) writeFrozenDisk() {
	o.mu.Lock()
	recs := o.collectFrozenRecordsLocked()
	o.mu.Unlock()
	o.writeFrozenRecords(recs)
}

// recoverFrozen：启动时处理上次没来得及恢复的进程（崩溃 / 强杀）：只处理启动时间对得上的，pid 被复用的不碰。
// 若这批进程总物理内存已超限，或内存守护/旧格式遗留且当前系统处于告警/危急压力下，直接 SIGKILL 避免二次拖死。
func (o *Orchestrator) recoverFrozen() {
	if o.d.Root == "" {
		return
	}
	b, err := os.ReadFile(o.frozenPath())
	if err != nil {
		return
	}
	_ = os.Remove(o.frozenPath())
	var recs []frozenRecord
	if json.Unmarshal(b, &recs) != nil {
		return
	}
	pids := make([]int, 0, len(recs))
	for _, r := range recs {
		pids = append(pids, r.Pid)
	}
	now := procStarts(pids)
	self := os.Getpid()
	matched := make([]frozenRecord, 0, len(recs))
	hasMemoryFreeze := false
	for _, r := range recs {
		if r.Pid > 1 && r.Pid != self && r.Start != "" && now[r.Pid] == r.Start {
			matched = append(matched, r)
			if r.By == "" || r.By == pausedByMemory {
				hasMemoryFreeze = true
			}
		}
	}
	if len(matched) == 0 {
		return
	}
	tbl := recoverFrozenReadProcs()
	seenMem := map[float64]bool{}
	totalBytes := 0.0
	if tbl != nil {
		for _, r := range matched {
			sub := tbl.GroupSubtree(float64(r.Pid), nil)
			if len(sub) == 0 {
				sub = []float64{float64(r.Pid)}
			}
			for _, p := range sub {
				if seenMem[p] {
					continue
				}
				seenMem[p] = true
				if rp, ok := tbl.Get(p); ok {
					totalBytes += rp.RSS
				}
			}
		}
	}
	limit := recoverFrozenLimitBytes()
	oversized := limit > 0 && totalBytes >= limit
	p := recoverFrozenPressure()
	pressured := hasMemoryFreeze && (p.Level == agents.PressureWarn || p.Level == agents.PressureCritical)
	if oversized || pressured {
		matchedSet := make(map[int]bool, len(matched))
		for _, r := range matched {
			matchedSet[r.Pid] = true
		}
		killSeen := map[int]bool{}
		var targets []int
		addTarget := func(pid int) {
			if pid > 1 && pid != self && !killSeen[pid] {
				killSeen[pid] = true
				targets = append(targets, pid)
			}
		}
		// 子进程在前、匹配根进程在后，确保先清理后代（含被 PID 1 收养的同组孤儿孙进程）再结束父进程
		if tbl != nil {
			for i := len(matched) - 1; i >= 0; i-- {
				sub := tbl.GroupSubtree(float64(matched[i].Pid), nil)
				for j := len(sub) - 1; j >= 0; j-- {
					pid := int(sub[j])
					if !matchedSet[pid] {
						addTarget(pid)
					}
				}
			}
		}
		for i := len(matched) - 1; i >= 0; i-- {
			addTarget(matched[i].Pid)
		}
		killed := 0
		for _, pid := range targets {
			if nodeproc.KillPid(pid, "SIGKILL") == nil {
				killed++
			}
		}
		o.d.Logger.Warn("harness killed frozen processes left by the last run",
			util.NewObj("count", float64(killed), "bytes", totalBytes, "pressure", p.Level))
		return
	}
	n := 0
	for i := len(matched) - 1; i >= 0; i-- {
		if resumePid(matched[i].Pid) == nil {
			n++
		}
	}
	if n > 0 {
		o.d.Logger.Info("harness resumed processes left frozen by the last run", util.NewObj("count", float64(n)))
	}
}

// pausedByMemory：内存守护冻结时传的 by（fleet.PausedByMemory）
const pausedByMemory = "memory"

// collectFreezePids 合并调用方传入的进程树 PID 与 Windows Job Object 内的全部活跃 PID，去重并过滤自身/无效 PID。
func collectFreezePids(pids, rootPids []int) []int {
	self := os.Getpid()
	seen := make(map[int]bool, len(pids))
	out := make([]int, 0, len(pids))
	add := func(p int) {
		if p > 1 && p != self && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range pids {
		add(p)
	}
	for _, rp := range rootPids {
		for _, p := range nodeproc.JobProcessIDs(rp) {
			add(p)
		}
	}
	return out
}

// FreezeTab：冻结标签的进程树（pids 由调用方从进程表里展开，含根进程；父进程在前）。
// 只冻结有活着的 CLI 进程的标签；已经冻结的不重复冻结。
func (o *Orchestrator) FreezeTab(id string, pids []int, by string) bool {
	if len(pids) == 0 {
		return false
	}
	o.mu.Lock()
	rootPids := o.tabPidsLocked(id)
	ok := o.tabLocked(id) != nil && len(rootPids) > 0
	if ok {
		_, already := o.frozen[id]
		ok = !already
	}
	o.mu.Unlock()
	if !ok {
		return false
	}
	// 内存守护不冻用户正看着的标签（窗口在前台、当前就是这个标签）：冻了也省不出多少，只会让正在等回复的这一轮卡住。
	// fleet 选候选时已经排除（Deps.Foreground）；这里再守一次，防止选完到冻结之间用户切了过来
	if by == pausedByMemory && id == o.ForegroundTab() {
		return false
	}
	allPids := collectFreezePids(pids, rootPids)
	starts := procStarts(allPids)
	done := make([]int, 0, len(allPids))
	doneSet := make(map[int]bool, len(allPids))
	for _, p := range allPids {
		// 读不到启动时间的不冻：之后没法确认还是它，宁可不动
		if p > 1 && starts[p] != "" && suspendPid(p) == nil {
			done = append(done, p)
			doneSet[p] = true
		}
	}
	// 补抓一次在首轮挂起完成前刚 fork 出来的 Job 子进程，避免孙进程漏网继续涨内存
	if len(done) > 0 {
		extra := collectFreezePids(nil, rootPids)
		var missing []int
		for _, p := range extra {
			if !doneSet[p] {
				missing = append(missing, p)
			}
		}
		if len(missing) > 0 {
			extraStarts := procStarts(missing)
			for _, p := range missing {
				if extraStarts[p] != "" && suspendPid(p) == nil {
					starts[p] = extraStarts[p]
					done = append(done, p)
					doneSet[p] = true
				}
			}
		}
	}
	if len(done) == 0 {
		return false
	}

	sbxStatus := o.SandboxStatus()
	var eff changedEffect
	var recs []frozenRecord
	committed := false
	o.mu.Lock()
	if o.tabLocked(id) != nil && len(o.tabPidsLocked(id)) > 0 && o.frozen[id] == nil {
		if o.frozen == nil {
			o.frozen = map[string]*FrozenTab{}
		}
		o.frozen[id] = &FrozenTab{Pids: done, Starts: starts, By: by, At: time.Now()}
		recs = o.collectFrozenRecordsLocked()
		eff = o.prepareChangedLocked(sbxStatus)
		committed = true
	}
	o.mu.Unlock()

	if !committed {
		for i := len(done) - 1; i >= 0; i-- {
			_ = resumePid(done[i])
		}
		return false
	}
	o.writeFrozenRecords(recs)
	o.d.Logger.Info("harness tab frozen", util.NewObj("tabId", id, "by", by, "processes", float64(len(done))))
	o.flushChanged(eff)
	return true
}

func (o *Orchestrator) collectThawLocked(id string) *FrozenTab {
	f := o.frozen[id]
	if f == nil {
		return nil
	}
	delete(o.frozen, id)
	return f
}

func thawFrozenProcesses(f *FrozenTab) {
	if f == nil {
		return
	}
	now := procStarts(f.Pids)
	for i := len(f.Pids) - 1; i >= 0; i-- {
		// 只恢复还是当初那个的进程（期间退出、pid 被别的程序复用的不碰）
		if p := f.Pids[i]; now[p] == f.Starts[p] {
			_ = resumePid(p)
		}
	}
}

// ThawTab：恢复被冻结的标签（子进程在前恢复，父进程最后）；没冻结时返回 false
func (o *Orchestrator) ThawTab(id string) bool {
	o.mu.Lock()
	f := o.collectThawLocked(id)
	o.mu.Unlock()
	if f == nil {
		return false
	}
	thawFrozenProcesses(f)
	o.writeFrozenDisk()
	o.d.Logger.Info("harness tab thawed", util.NewObj("tabId", id))

	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	hasTab := o.tabLocked(id) != nil
	var eff changedEffect
	if hasTab {
		eff = o.prepareChangedLocked(sbxStatus)
	}
	o.mu.Unlock()
	if hasTab {
		o.flushChanged(eff)
	}
	return true
}

// thawIfFrozen：任何要动这个标签的操作（停止、关闭、发消息、插话、审批、拆进程）之前先恢复：
// 冻结的进程收不到中断、也答不了话
func (o *Orchestrator) thawIfFrozen(id string) {
	o.mu.Lock()
	has := o.frozen[id] != nil
	o.mu.Unlock()
	if has {
		o.ThawTab(id)
	}
}

const (
	tabMaxMemoryContinues   = 2
	tabMemoryContinueWindow = 15 * time.Minute
	tabMemoryContinueDelay  = 3 * time.Second
	tabMemoryContinuePoll   = 1 * time.Second
	tabMemoryContinueWait   = 30 * time.Second
)

// TrimTab：第一层内存止血——只强杀非根高内存后代子进程（保留 CLI 主进程继续运行），
// 并在会话中写入紧凑 system 时间线事件，异步尝试 SteerTab 引导 CLI 降并发继续完成剩余任务。
func (o *Orchestrator) TrimTab(id string, descendantPids []int, steerPrompt, noticeText, detail string) bool {
	o.mu.Lock()
	tab := o.tabLocked(id)
	rootPids := o.tabPidsLocked(id)
	o.mu.Unlock()
	if tab == nil {
		return false
	}
	self := os.Getpid()
	rootSet := make(map[int]bool, len(rootPids))
	for _, rp := range rootPids {
		if rp > 1 && rp != self {
			rootSet[rp] = true
		}
	}
	killed := 0
	for _, p := range descendantPids {
		if p > 1 && p != self && !rootSet[p] {
			if nodeproc.KillPid(p, "SIGKILL") == nil {
				killed++
			}
		}
	}
	if killed == 0 {
		return false
	}
	noticeText = strings.TrimSpace(noticeText)
	detail = strings.TrimSpace(detail)
	if noticeText != "" {
		raw := util.NewObj("type", "system", "tag", "memory", "text", noticeText, "at", nowMs())
		if detail != "" {
			raw.Set("detail", detail)
		}
		var ev *util.Obj
		o.mu.Lock()
		if claude := o.live.claude[id]; claude != nil && claude.turn != nil && !claude.turn.settled {
			_, _, ev = cli.FoldAssistantEvent(claude.turn.text, claude.turn.breaks, raw)
			claude.turn.events = append(claude.turn.events, ev)
		} else if codex := o.live.codex[id]; codex != nil && codex.turn != nil && !codex.turn.settled {
			_, _, ev = cli.FoldAssistantEvent(codex.turn.text, codex.turn.breaks, raw)
			codex.turn.events = append(codex.turn.events, ev)
		} else if acp := o.live.acp[id]; acp != nil && acp.turn != nil {
			_, _, ev = cli.FoldAssistantEvent(acp.turn.text, acp.turn.breaks, raw)
			acp.turn.events = append(acp.turn.events, ev)
		} else if o.partial[id] != nil {
			ev = raw
		}
		o.mu.Unlock()
		if ev != nil {
			o.emitEvent(id, ev)
		}
	}
	if strings.TrimSpace(steerPrompt) != "" {
		go func() {
			time.Sleep(300 * time.Millisecond)
			o.SteerTab(id, steerPrompt)
		}()
	}
	o.d.Logger.Warn("harness tab trimmed descendants for memory", util.NewObj("tabId", id, "killed", float64(killed)))
	return true
}

func (o *Orchestrator) pruneMemoryContinueTabLocked(id string, now time.Time) []time.Time {
	hist := o.memContinueHistory[id]
	if len(hist) == 0 {
		return nil
	}
	cutoff := now.Add(-tabMemoryContinueWindow)
	kept := hist[:0]
	for _, ts := range hist {
		if !ts.Before(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(o.memContinueHistory, id)
		return nil
	}
	o.memContinueHistory[id] = kept
	return kept
}

// CanAutoContinueMemoryTab：检查独立用户标签页当前是否仍在自动续跑配额内。
func (o *Orchestrator) CanAutoContinueMemoryTab(id string) bool {
	now := time.Now()
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.pruneMemoryContinueTabLocked(id, now)) < tabMaxMemoryContinues
}

// ScheduleMemoryContinueTab：独立用户标签页因内存强杀后，冷却且内存缓解时有界自动续跑。
func (o *Orchestrator) ScheduleMemoryContinueTab(id, abortMsgID string, promptFn func(attempt, max int) string, holding func() bool) bool {
	if id == "" || promptFn == nil {
		return false
	}
	now := time.Now()
	o.mu.Lock()
	kept := o.pruneMemoryContinueTabLocked(id, now)
	if len(kept) >= tabMaxMemoryContinues {
		o.mu.Unlock()
		return false
	}
	if o.memContinueHistory == nil {
		o.memContinueHistory = map[string][]time.Time{}
	}
	o.memContinueHistory[id] = append(kept, now)
	attempt := len(o.memContinueHistory[id])
	o.mu.Unlock()

	go func() {
		time.Sleep(tabMemoryContinueDelay)
		if holding != nil {
			deadline := time.Now().Add(tabMemoryContinueWait)
			for holding() {
				if time.Now().After(deadline) {
					return
				}
				time.Sleep(tabMemoryContinuePoll)
			}
		}
		o.mu.Lock()
		tab := o.tabLocked(id)
		if tab == nil {
			o.mu.Unlock()
			return
		}
		status := util.Str(tab.Get("status"))
		if status == "running" || status == "queued" || tab.Get("delegation") != nil {
			o.mu.Unlock()
			return
		}
		if abortMsgID != "" {
			msgs := o.messages[id]
			if len(msgs) == 0 || util.Str(msgs[len(msgs)-1].Get("id")) != abortMsgID {
				o.mu.Unlock()
				return
			}
		}
		o.mu.Unlock()
		o.SendTab(id, promptFn(attempt, tabMaxMemoryContinues), nil, false)
	}()
	return true
}

// ForceAbortTab：内存守护专用——不先 SIGCONT 解冻、不走软中断 grace，直接对整棵进程树发 SIGKILL 释放内存并拆除会话状态。
func (o *Orchestrator) ForceAbortTab(id string, extraPids []int) bool {
	ok, _, _ := o.ForceAbortTabWithInfo(id, extraPids, "")
	return ok
}

// ForceAbortTabWithReason：同 ForceAbortTab，并在强杀后向标签写入一条明确的错误说明消息（不触发自动重试）。
func (o *Orchestrator) ForceAbortTabWithReason(id string, extraPids []int, reason string) bool {
	ok, _, _ := o.ForceAbortTabWithInfo(id, extraPids, reason)
	return ok
}

// ForceAbortTabWithInfo：同 ForceAbortTabWithReason，并返回强杀前是否为运行中的独立用户标签及错误消息 id。
func (o *Orchestrator) ForceAbortTabWithInfo(id string, extraPids []int, reason string) (aborted, wasRunningUserTab bool, abortMsgID string) {
	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	tab := o.tabLocked(id)
	wasRunningUserTab = tab != nil && tab.Get("status") == "running" && tab.Get("delegation") == nil
	frozen := o.frozen[id]
	rootPids := o.tabPidsLocked(id)
	hasChild := o.children.Has(id)
	liveClaude := o.live.claude[id]
	liveAcp := o.live.acp[id]
	liveCodex := o.live.codex[id]
	send := o.sendAborts[id]
	queued := tab != nil && tab.Get("status") == "queued"
	taskStopped, taskEff := o.stopTaskSendLocked(id)
	pendingStopped := false
	for ps := range o.pendingSends[id] {
		ps.stopped = true
		pendingStopped = true
	}
	if tab == nil && frozen == nil && len(rootPids) == 0 && !hasChild &&
		liveClaude == nil && liveAcp == nil && liveCodex == nil && send == nil && !taskStopped && !pendingStopped {
		o.mu.Unlock()
		return false, false, ""
	}
	if frozen == nil && len(rootPids) == 0 && !hasChild &&
		liveClaude == nil && liveAcp == nil && liveCodex == nil && send == nil &&
		!queued && !taskStopped && !pendingStopped && len(extraPids) == 0 {
		o.mu.Unlock()
		return false, false, ""
	}
	o.stopRequested[id] = true
	if o.delegatedUnsent[id] {
		o.stopBeforeStart[id] = true
	}
	// 先摘除冻结记录，避免 collectTeardownClaudeLiveLocked 把它塞进 act.thaws 发 SIGCONT。
	f := o.collectThawLocked(id)
	var frozenRecs []frozenRecord
	if f != nil {
		frozenRecs = o.collectFrozenRecordsLocked()
	}
	var act teardownActions
	o.collectTeardownClaudeLiveLocked(id, &act, sbxStatus)
	// 强杀路径不做异步 closeSession（防止等 1.5s）。
	for i := range act.acpCloses {
		act.acpCloses[i].closeSession = false
	}
	if child := o.children.Get(id); child != nil {
		act.extraChildren = append(act.extraChildren, child)
		o.children.Delete(id)
		o.collectClearPermissionTimeoutsLocked(id, &act)
	}
	o.mu.Unlock()

	self := os.Getpid()
	rootSet := make(map[int]bool, len(rootPids))
	for _, rp := range rootPids {
		if rp > 1 && rp != self {
			rootSet[rp] = true
		}
	}
	seen := map[int]bool{}
	var targets []int
	add := func(p int) {
		if p > 1 && p != self && !seen[p] {
			seen[p] = true
			targets = append(targets, p)
		}
	}
	// 先杀所有非根后代，再杀根进程。
	for _, rp := range rootPids {
		for _, p := range cli.ListDescendants(rp, 8) {
			if !rootSet[p] {
				add(p)
			}
		}
		for _, p := range nodeproc.JobProcessIDs(rp) {
			if !rootSet[p] {
				add(p)
			}
		}
	}
	for _, p := range extraPids {
		if !rootSet[p] {
			add(p)
		}
	}
	var matchedFrozen []int
	if f != nil {
		now := procStarts(f.Pids)
		for i := len(f.Pids) - 1; i >= 0; i-- {
			p := f.Pids[i]
			if f.Starts[p] != "" && now[p] == f.Starts[p] {
				matchedFrozen = append(matchedFrozen, p)
				if !rootSet[p] {
					add(p)
				}
			}
		}
	}
	for _, p := range extraPids {
		add(p)
	}
	for _, p := range matchedFrozen {
		add(p)
	}
	for _, rp := range rootPids {
		add(rp)
	}
	killed := 0
	for _, p := range targets {
		if nodeproc.KillPid(p, "SIGKILL") == nil {
			killed++
		}
	}
	if f != nil {
		o.writeFrozenRecords(frozenRecs)
	}
	if taskEff != nil {
		taskEff.run(o)
	}
	if send != nil {
		send.Abort()
	}
	act.run(o)
	if reason != "" {
		o.mu.Lock()
		hasTab := o.tabLocked(id) != nil
		o.mu.Unlock()
		if hasTab {
			abortMsgID = fmt.Sprintf("mem-abort-%d", time.Now().UnixNano())
			o.appendMessage(id, util.NewObj(
				"id", abortMsgID,
				"role", "assistant",
				"content", reason,
				"isError", true,
				"timestamp", nowMs(),
			))
		}
	}
	o.d.Logger.Warn("harness tab force-aborted for memory", util.NewObj("tabId", id, "killed", float64(killed)))
	return true, wasRunningUserTab, abortMsgID
}

// thawAll：退出前恢复所有冻结的进程（不能把用户的 CLI 留在冻结状态）
func (o *Orchestrator) thawAll() {
	o.mu.Lock()
	ids := make([]string, 0, len(o.frozen))
	for id := range o.frozen {
		ids = append(ids, id)
	}
	o.mu.Unlock()
	for _, id := range ids {
		o.ThawTab(id)
	}
}

// FrozenTabs：当前冻结的标签（副本）
func (o *Orchestrator) FrozenTabs() map[string]FrozenTab {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make(map[string]FrozenTab, len(o.frozen))
	for id, f := range o.frozen {
		out[id] = *f
	}
	return out
}

type cachedLastReply struct {
	updatedAt float64
	reply     string
}

// LastReply：标签最后一条助手回复（Agent 看板「已完成」卡片上的总结用）；没有时空串
func (o *Orchestrator) LastReply(id string) string {
	if id == MainTabID {
		return ""
	}
	o.mu.Lock()
	tab := o.tabLocked(id)
	if tab == nil {
		o.mu.Unlock()
		return ""
	}
	updatedAt, _ := tab.Get("updatedAt").(float64)
	if c, ok := o.lastReplyCache[id]; ok && c.updatedAt == updatedAt {
		o.mu.Unlock()
		return c.reply
	}
	o.mu.Unlock()

	msgs := o.TabMessages(id)
	reply := ""
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m == nil || m.Get("role") != "assistant" {
			continue
		}
		if s, _ := m.Get("content").(string); s != "" {
			reply = s
			break
		}
	}
	o.mu.Lock()
	if curTab := o.tabLocked(id); curTab != nil {
		curUpdated, _ := curTab.Get("updatedAt").(float64)
		if curUpdated == updatedAt {
			if o.lastReplyCache == nil {
				o.lastReplyCache = map[string]cachedLastReply{}
			}
			o.lastReplyCache[id] = cachedLastReply{updatedAt: updatedAt, reply: reply}
		}
	}
	o.mu.Unlock()
	return reply
}

// TabTotalUsage 汇总指定标签全部 assistant 消息上的 token 与费用；没有用量数据时返回 nil。
func (o *Orchestrator) TabTotalUsage(id string) *util.Obj {
	if id == "" || id == MainTabID {
		return nil
	}
	o.mu.Lock()
	exists := o.tabLocked(id) != nil
	o.mu.Unlock()
	if !exists {
		return nil
	}
	msgs := o.TabMessages(id)
	var inTok, outTok, crTok, cwTok, cost float64
	has := false
	for _, m := range msgs {
		if m == nil || m.Get("role") != "assistant" {
			continue
		}
		u := util.AsObj(m.Get("usage"))
		if u == nil {
			continue
		}
		has = true
		if v, ok := u.Get("inputTokens").(float64); ok {
			inTok += v
		}
		if v, ok := u.Get("outputTokens").(float64); ok {
			outTok += v
		}
		if v, ok := u.Get("cacheReadTokens").(float64); ok {
			crTok += v
		}
		if v, ok := u.Get("cacheWriteTokens").(float64); ok {
			cwTok += v
		}
		if v, ok := u.Get("costUsd").(float64); ok {
			cost += v
		}
	}
	if !has {
		return nil
	}
	res := util.NewObj("inputTokens", inTok, "outputTokens", outTok, "cacheReadTokens", crTok, "cacheWriteTokens", cwTok)
	if cost > 0 {
		res.Set("costUsd", cost)
	}
	return res
}

// AbortMemoryTab 内存守护第二层强杀入口：按续跑配额选择文案、围栏强杀并在允许时调度有界自动续跑。
func (o *Orchestrator) AbortMemoryTab(id string, pids []int, allowContinue bool, abortMsg, exhaustedMsg string, promptFn func(attempt, max int) string, isHolding func() bool) bool {
	if o == nil {
		return false
	}
	canContinue := allowContinue && o.CanAutoContinueMemoryTab(id)
	msg := abortMsg
	if !canContinue && allowContinue && exhaustedMsg != "" {
		msg = exhaustedMsg
	}
	aborted, wasRunningUserTab, abortMsgID := o.ForceAbortTabWithInfo(id, pids, msg)
	if aborted && wasRunningUserTab && canContinue {
		o.ScheduleMemoryContinueTab(id, abortMsgID, promptFn, isHolding)
	}
	return aborted
}
