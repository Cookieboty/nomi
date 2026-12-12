package harness

// fleet.go：给 Agent 看板（core/fleet）用的：标签起的 CLI 进程、等用户回应的授权，以及冻结 / 恢复标签的进程树
// （内存紧张时暂停：进程不占 CPU、内存由系统压缩换出，恢复后这一轮从原处接着跑，委派 / 任务察觉不到）。
// 并发安全：由 Orchestrator.mu 保护纯内存状态，进程探测 / 信号 / 磁盘读写均在锁外执行。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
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

// frozenRecord：落盘的冻结记录（Nomi 崩溃 / 被强杀后，下次启动据此把还停着的进程恢复）
type frozenRecord struct {
	Pid   int    `json:"pid"`
	Start string `json:"start"`
}

func (o *Orchestrator) frozenPath() string { return filepath.Join(o.d.Root, "frozen.json") }

// collectFrozenRecordsLocked：须持 o.mu，提取全部冻结记录用于锁外写盘。
func (o *Orchestrator) collectFrozenRecordsLocked() []frozenRecord {
	recs := []frozenRecord{}
	for _, f := range o.frozen {
		for _, p := range f.Pids {
			recs = append(recs, frozenRecord{Pid: p, Start: f.Starts[p]})
		}
	}
	return recs
}

func (o *Orchestrator) writeFrozenRecords(recs []frozenRecord) {
	if o.d.Root == "" {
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

// recoverFrozen：启动时恢复上次没来得及恢复的进程（崩溃 / 强杀）：只恢复启动时间对得上的，pid 被复用的不碰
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
	n := 0
	for i := len(recs) - 1; i >= 0; i-- {
		r := recs[i]
		if r.Pid > 1 && r.Start != "" && now[r.Pid] == r.Start && resumePid(r.Pid) == nil {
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
