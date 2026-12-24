package fleet

// governor.go：内存守护。按系统内存压力一级级处理，只动纳管的（Nomi 派出的、工坊里的 CLI 标签），外部的从不碰：
//
//   - 告警及以上：立刻回收空闲标签的 CLI 进程（会话留着，下一条消息照常接上；无损）
//   - 危险：每隔一会儿冻结一个正在跑的标签（Nomi 派出的先于工坊里的，同类里内存大的先），放进「已暂停」
//   - 回到正常并稳定一段时间：一个一个恢复内存守护暂停的（用户手动暂停的不自动恢复）
//
// 冻结 = SIGSTOP / NtSuspendProcess：进程不占 CPU，内存由系统按需压缩换出；恢复后这一轮从原处接着跑，
// 委派与持续任务察觉不到。只有自动暂停开着时才自动动作；手动暂停 / 恢复随时可用。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/agents"
	tasks "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/taskmodel"
)

const (
	// GovernInterval：默认巡检间隔（常态有活跃托管单元时会按 nextGovernInterval 自动缩至 1–3s）
	GovernInterval = 5 * time.Second
	// GovernIdleInterval：无任何活跃托管单元时的低开销巡检间隔
	GovernIdleInterval = 10 * time.Second
	// GovernActiveNormalInterval：Normal 态且有活跃托管单元时的抽检间隔
	GovernActiveNormalInterval = 3 * time.Second
	// GovernWarnInterval：Warn 态或有单元逼近限额时的快速巡检间隔
	GovernWarnInterval = 1500 * time.Millisecond
	// GovernCriticalInterval：Critical 态的极速巡检间隔
	GovernCriticalInterval = 1 * time.Second
	// ReclaimEvery：压力没退时，多久再回收一次空闲进程
	ReclaimEvery = time.Minute
	// FreezeEvery：危险时两次冻结之间至少隔多久（等系统回收内存再看效果）
	FreezeEvery = 10 * time.Second
	// CalmBefore：回到正常后稳定多久才开始恢复
	CalmBefore = 30 * time.Second
	// ThawEvery：恢复时一个一个来，间隔多久
	ThawEvery = 20 * time.Second
	// RefreezeAfter：刚恢复的标签多久之内不再被自动冻结（防止反复暂停又恢复）
	RefreezeAfter = 2 * time.Minute
	// emergencyAvailablePct：可用物理/提交内存低于该比例时视为即将 OOM，绕过 RefreezeAfter 立即再冻结
	emergencyAvailablePct = 3
)

// ErrNotPausable：不能暂停 / 恢复（外部的、Nomi 内核里跑的、没在跑、没有进程、或已经是这个状态）
var ErrNotPausable = errors.New("FLEET_NOT_PAUSABLE")

type govState struct {
	auto            bool
	level           string
	levelSince      time.Time
	lastReclaim       time.Time
	lastFreeze        time.Time
	lastAbort         time.Time
	lastAbortSampleAt time.Time
	lastThaw          time.Time
	thawedAt        map[string]time.Time
	prevUsage       map[string]prevSample
	overLimitStreak map[string]int
	trimHistory     map[string][]time.Time
	hasActiveUnits  bool
	nearLimit       bool
	bootCrashLoop   bool
	bootCrashLoopAt time.Time
	last            *Action
	stop            chan struct{}
	// 整机 CPU（0–100，两次 Govern 之间的系统计数差；cpuOK = 已经有一次有效的采样）
	cpu, cpuBusy, cpuTotal float64
	cpuOK                  bool
}

type settingsFile struct {
	// AutoPause：内存紧张时自动处理（读不到默认开）
	AutoPause *bool `json:"autoPause,omitempty"`
	// Policy：调度策略的模式（policy.go；读不到默认 balanced）
	Policy string `json:"policy,omitempty"`
}

func loadSettings(path string) settingsFile {
	var f settingsFile
	if path == "" {
		return f
	}
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &f) != nil {
		return settingsFile{}
	}
	return f
}

// saveSettings：开关与调度策略一起存盘
func (s *Service) saveSettings() {
	if s.d.SettingsPath == "" {
		return
	}
	s.mu.Lock()
	on := s.gov.auto
	f := settingsFile{AutoPause: &on, Policy: s.policy}
	s.mu.Unlock()
	b, _ := json.Marshal(f)
	_ = os.MkdirAll(filepath.Dir(s.d.SettingsPath), 0o755)
	_ = os.WriteFile(s.d.SettingsPath, b, 0o600)
}

// Start：开始按自适应间隔看内存压力（没有 Pressure 依赖时不开）
func (s *Service) Start() {
	if s.d.Pressure == nil {
		return
	}
	s.mu.Lock()
	if s.gov.stop != nil || s.closed {
		s.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	s.gov.stop = stop
	s.mu.Unlock()
	go func() {
		timer := time.NewTimer(s.nextGovernInterval())
		defer timer.Stop()
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				s.Govern()
				timer.Reset(s.nextGovernInterval())
			}
		}
	}()
}

func (s *Service) nextGovernInterval() time.Duration {
	if s.d.GovernEvery > 0 {
		return s.d.GovernEvery
	}
	s.mu.Lock()
	level := s.gov.level
	active := s.gov.hasActiveUnits
	near := s.gov.nearLimit
	s.mu.Unlock()
	switch {
	case level == agents.PressureCritical && active:
		return GovernCriticalInterval
	case level == agents.PressureWarn || near:
		return GovernWarnInterval
	case active:
		return GovernActiveNormalInterval
	default:
		return GovernIdleInterval
	}
}

func (s *Service) release() {
	s.mu.Lock()
	fn := s.d.OnRelease
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// SetOnRelease：内存守护不再扣着新任务时调用（装配时设置，避免与 Deps 的构造顺序纠缠）
func (s *Service) SetOnRelease(fn func()) {
	s.mu.Lock()
	s.d.OnRelease = fn
	s.mu.Unlock()
}

// autoResumable：内存恢复正常后自动继续的（内存守护与 Nomi 暂停的；用户手动暂停的不动）
func autoResumable(by string) bool { return by == PausedByMemory || by == PausedByNomi }

// Holding：内存守护正扣着新的 agent 与后台 Nomi（自动处理开着、内存紧张）
func (s *Service) Holding() bool { return s.HoldReason() != "" }

// HoldReason：为什么扣着（QueueMemory / QueueCPU）；空 = 不扣
func (s *Service) HoldReason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holdReasonLocked()
}

func (s *Service) holdingLocked() bool { return s.holdReasonLocked() != "" }

// holdReasonLocked：崩溃循环保护 / 自动处理开着且内存紧张 / 「全速」档资源忙。调用方持有 s.mu。
func (s *Service) holdReasonLocked() string {
	if s.gov.bootCrashLoop {
		if s.gov.bootCrashLoopAt.IsZero() || s.d.Now().Sub(s.gov.bootCrashLoopAt) < crashLoopHoldTTL {
			return QueueMemory
		}
		s.gov.bootCrashLoop = false
		s.gov.bootCrashLoopAt = time.Time{}
	}
	if s.gov.auto && s.gov.level == agents.PressureCritical {
		return QueueMemory
	}
	if PolicyForMem(s.policy, s.totalMemBytes()).MaxParallel > 0 {
		return ""
	}
	if s.gov.level == agents.PressureWarn || s.gov.level == agents.PressureCritical {
		return QueueMemory
	}
	if s.gov.cpuOK && s.gov.cpu >= FullSpeedCPUHold {
		return QueueCPU
	}
	return ""
}

// Admit：任务运行时开始执行前问一次（tasks.Runtime.SetAdmit）：内存紧张时 agent 与后台 Nomi 先排着，
// 只发通知的照常
func (s *Service) Admit(t tasks.Task) bool {
	return t.Executor.Kind == "notify" || !s.Holding()
}

// Govern：看一次内存压力并按需处理（Start 的定时器调用；测试里直接调）
func (s *Service) Govern() {
	if s.d.Pressure == nil {
		return
	}
	now := s.d.Now()
	p := s.d.Pressure()
	var busy, total float64
	var cpuOK bool
	if s.d.SystemCPU != nil {
		busy, total, cpuOK = s.d.SystemCPU()
	}
	s.mu.Lock()
	wasHolding := s.holdingLocked()
	if p.Level != s.gov.level {
		s.gov.level, s.gov.levelSince = p.Level, now
	}
	if cpuOK {
		if dt := total - s.gov.cpuTotal; s.gov.cpuTotal > 0 && dt > 0 {
			s.gov.cpu, s.gov.cpuOK = min(100, max(0, (busy-s.gov.cpuBusy)/dt*100)), true
		}
		s.gov.cpuBusy, s.gov.cpuTotal = busy, total
	}
	auto, since := s.gov.auto, s.gov.levelSince
	s.mu.Unlock()
	// 不再紧张：让排着的任务马上开始（不等任务运行时自己的下一次检查）
	if wasHolding && !s.Holding() {
		s.release()
	}
	// 恢复不看开关：Nomi 用 pause_agent 暂停的、关开关前没来得及恢复的，内存正常后都要接着跑
	if p.Level == agents.PressureNormal && now.Sub(since) >= CalmBefore {
		s.thawOne(now)
	}
	// 回收、强杀与冻结只在自动处理开着时做
	if !auto {
		return
	}
	units := s.allManagedUnits()
	s.mu.Lock()
	s.gov.hasActiveUnits = len(units) > 0
	s.mu.Unlock()
	if p.Level == agents.PressureNormal {
		if len(units) > 0 {
			s.abortRunaway(now, p.Level, false, units)
		} else {
			s.mu.Lock()
			s.gov.nearLimit = false
			clear(s.gov.prevUsage)
			clear(s.gov.overLimitStreak)
			s.mu.Unlock()
		}
		return
	}
	if p.Level == agents.PressureWarn || p.Level == agents.PressureCritical {
		emergency := p.Level == agents.PressureCritical && p.AvailablePercent >= 0 && p.AvailablePercent < emergencyAvailablePct
		// 真休眠优先：危急态先积极退出已完结空闲 CLI 释放 100% 物理内存，而不是发 SIGSTOP 冻结
		if p.Level == agents.PressureCritical && s.d.ReclaimIdleAggressive != nil {
			s.reclaimAggressive(now)
		} else {
			s.reclaim(now)
		}
		aborted := s.abortRunaway(now, p.Level, emergency, units)
		if p.Level == agents.PressureCritical && !aborted {
			s.freezeOne(now, emergency)
		}
	}
}

func (s *Service) act(a Action) {
	s.mu.Lock()
	s.gov.last = &a
	s.mu.Unlock()
	s.Changed()
}

func (s *Service) reclaim(now time.Time) {
	s.mu.Lock()
	due := now.Sub(s.gov.lastReclaim) >= ReclaimEvery
	if due {
		s.gov.lastReclaim = now
	}
	s.mu.Unlock()
	if !due || s.d.ReclaimIdle == nil {
		return
	}
	if ids := s.d.ReclaimIdle(); len(ids) > 0 {
		s.fresh()
		s.act(Action{Kind: "reclaimed", Count: len(ids), At: now.UnixMilli()})
	}
}

func (s *Service) reclaimAggressive(now time.Time) {
	if s.d.ReclaimIdleAggressive == nil {
		return
	}
	if ids := s.d.ReclaimIdleAggressive(); len(ids) > 0 {
		s.mu.Lock()
		s.gov.lastReclaim = now
		s.mu.Unlock()
		s.fresh()
		s.emitMemoryEvent(agents.PressureCritical, "reclaimed_aggressive", map[string]any{"count": len(ids)})
		s.act(Action{Kind: "reclaimed", Count: len(ids), At: now.UnixMilli()})
	}
}

// extremeMemoryLimit：单个纳管标签达到整机物理内存（且不低于单标签限额）视为绝对失控，
// 无论系统压力等级或 AvailablePercent 均立即强杀释放内存，绝不冻结。
func (s *Service) extremeMemoryLimit(limit float64) float64 {
	if limit <= 0 || s.d.TotalMem == nil {
		return 0
	}
	total := s.d.TotalMem()
	if total <= 0 {
		return 0
	}
	if total > limit {
		return total
	}
	return limit
}

// candidates：可以自动冻结的（可暂停、未达极端失控线、非紧急时刚恢复的不算），Nomi 派出的在前、工坊里的在后，同类里内存大的在前
func (s *Service) candidates(st State, now time.Time, emergency bool) []Agent {
	s.mu.Lock()
	thawed := make(map[string]time.Time, len(s.gov.thawedAt))
	for k, v := range s.gov.thawedAt {
		thawed[k] = v
	}
	s.mu.Unlock()
	fg := ""
	if s.d.Foreground != nil {
		fg = s.d.Foreground()
	}
	limit := 0.0
	if s.d.TabMemoryLimitBytes != nil {
		limit = s.d.TabMemoryLimitBytes()
	}
	out := []Agent{}
	for _, a := range st.Agents {
		if !a.Pausable || a.Scope != "managed" || a.TabID == "" || a.TabID == fg {
			continue
		}
		// 铁律：严禁冻结高内存进程（>= 单源限额 50%），避免锁死匿名页/Compressor 蒙蔽强杀守护
		if limit > 0 && rss(a) >= limit*0.5 {
			continue
		}
		if !emergency {
			if t, ok := thawed[a.ID]; ok && now.Sub(t) < RefreezeAfter {
				continue
			}
		}
		out = append(out, a)
	}
	rank := func(a Agent) int {
		if a.Origin == "workbench" {
			return 1
		}
		return 0
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank(out[i]), rank(out[j]); ri != rj {
			return ri < rj
		}
		return rss(out[i]) > rss(out[j])
	})
	return out
}

func rss(a Agent) float64 {
	if a.Usage == nil {
		return 0
	}
	return a.Usage.RSSBytes
}

// treePids：标签的整棵进程树（父进程在前），从刚采的进程表里展开
func (s *Service) treePids(tabID string) []int {
	s.mu.Lock()
	table := s.cur
	s.mu.Unlock()
	var roots []int
	if s.d.Tabs != nil {
		for _, t := range s.d.Tabs() {
			if t.ID == tabID {
				roots = t.Pids
			}
		}
	}
	out := []int{}
	seen := map[int]bool{}
	for _, r := range roots {
		var extra []int
		if s.d.JobPids != nil {
			extra = s.d.JobPids(r)
		}
		pids := []float64{float64(r)}
		if table != nil {
			if sub := table.GroupSubtree(float64(r), extra); len(sub) > 0 {
				pids = sub
			}
		}
		for _, p := range pids {
			if !seen[int(p)] && p > 1 && int(p) != s.d.SelfPid {
				seen[int(p)] = true
				out = append(out, int(p))
			}
		}
	}
	return out
}

func (s *Service) abortUnit(u ManagedUnit, pids []int, reason AbortReason) bool {
	if s.d.AbortUnit != nil {
		return s.d.AbortUnit(u, pids, reason)
	}
	if u.Kind == "tab" {
		if s.d.AbortTabWithPids != nil {
			return s.d.AbortTabWithPids(u.ID, pids)
		}
		if s.d.AbortTab != nil {
			return s.d.AbortTab(u.ID)
		}
	}
	return false
}

func (s *Service) canTrimLocked(key string, now time.Time) bool {
	hist := s.gov.trimHistory[key]
	if len(hist) == 0 {
		return true
	}
	cutoff := now.Add(-trimWindow)
	kept := hist[:0]
	for _, ts := range hist {
		if !ts.Before(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(s.gov.trimHistory, key)
		return true
	}
	s.gov.trimHistory[key] = kept
	if len(kept) >= maxTrimsPerWindow {
		return false
	}
	if now.Sub(kept[len(kept)-1]) < trimMinCooldown {
		return false
	}
	return true
}

func (s *Service) shouldTryTrimLocked(now time.Time, sm unitSample, reason AbortReason, limit float64) bool {
	if s.d.TrimUnit == nil {
		return false
	}
	if sm.unit.Kind != "mainchat" && sm.unit.Kind != "tab" {
		return false
	}
	if reason.Code == "frozen_escalation" || reason.Code == "total_budget" {
		return false
	}
	if len(sm.descendantPids) == 0 {
		return false
	}
	if sm.descendantBytes < sm.bytes*0.5 {
		return false
	}
	if limit > 0 && sm.protectedBytes >= limit*0.75 {
		return false
	}
	if limit > 0 && (sm.bytes-sm.descendantBytes) >= limit*0.85 {
		return false
	}
	return s.canTrimLocked(sm.unit.key(), now)
}

func (s *Service) abortRunaway(now time.Time, level string, emergency bool, units []ManagedUnit) bool {
	if s.d.AbortUnit == nil && s.d.AbortTab == nil && s.d.AbortTabWithPids == nil {
		return false
	}
	limit := 0.0
	if s.d.TabMemoryLimitBytes != nil {
		limit = s.d.TabMemoryLimitBytes()
	}
	budget := s.totalBudgetBytes()
	if limit <= 0 && budget <= 0 {
		return false
	}
	hardLimit := s.extremeMemoryLimit(limit)
	// 接近上限时轮询间隔短于共享缓存。必须拿到新的采样才能确认又一次超限。
	s.mu.Lock()
	near := s.gov.nearLimit
	s.mu.Unlock()
	force := near || level == agents.PressureWarn || level == agents.PressureCritical
	var mark uint64
	if force {
		mark = s.fresh()
	}
	table, _ := s.sample()
	s.mu.Lock()
	verified := !force || s.okSeq > mark
	s.mu.Unlock()
	if !verified || table == nil || table.At.IsZero() || now.Sub(table.At) >= agents.ProcessesShareTTL {
		return false
	}
	// 防止无 ReadProcsFresh 路径复用相同时间戳的缓存快照，绕过单源 streak 直接触发总预算强杀。
	s.mu.Lock()
	staleSample := !s.gov.lastAbortSampleAt.IsZero() && !table.At.After(s.gov.lastAbortSampleAt)
	if !staleSample {
		s.gov.lastAbortSampleAt = table.At
	}
	s.mu.Unlock()
	if staleSample {
		return false
	}

	samples := make([]unitSample, 0, len(units))
	liveKeys := make(map[string]bool, len(units))
	totalManaged := 0.0
	nearLimit := false
	for _, u := range units {
		if u.Kind != "tab" && s.d.AbortUnit == nil {
			continue
		}
		pids, used, topProcs := collectUnitUsage(table, u.RootPids, s.d.SelfPid, s.d.JobPids)
		if len(pids) == 0 || used <= 0 {
			continue
		}
		key := u.key()
		liveKeys[key] = true
		totalManaged += used
		if limit > 0 && used >= limit*0.75 {
			nearLimit = true
		}
		protPids, descPids, protBytes, descBytes := classifyUnitProcesses(table, u, pids, s.d.SelfPid)
		samples = append(samples, unitSample{
			unit:            u,
			pids:            pids,
			bytes:           used,
			topProcs:        topProcs,
			protectedPids:   protPids,
			descendantPids:  descPids,
			protectedBytes:  protBytes,
			descendantBytes: descBytes,
		})
	}

	type candidate struct {
		sample unitSample
		reason AbortReason
		prio   int
	}
	var toAbort []candidate
	abortedKeys := map[string]bool{}

	s.mu.Lock()
	if s.gov.prevUsage == nil {
		s.gov.prevUsage = map[string]prevSample{}
	}
	if s.gov.overLimitStreak == nil {
		s.gov.overLimitStreak = map[string]int{}
	}
	for k := range s.gov.prevUsage {
		if !liveKeys[k] {
			delete(s.gov.prevUsage, k)
		}
	}
	for k := range s.gov.overLimitStreak {
		if !liveKeys[k] {
			delete(s.gov.overLimitStreak, k)
		}
	}
	cutoff := now.Add(-trimWindow)
	for k, hist := range s.gov.trimHistory {
		if liveKeys[k] {
			continue
		}
		kept := hist[:0]
		for _, ts := range hist {
			if !ts.Before(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(s.gov.trimHistory, k)
		} else {
			s.gov.trimHistory[k] = kept
		}
	}
	for _, sm := range samples {
		key := sm.unit.key()
		prev, hasPrev := s.gov.prevUsage[key]
		if hasPrev && !table.At.After(prev.at) {
			continue
		}
		s.gov.prevUsage[key] = prevSample{bytes: sm.bytes, at: table.At}

		var reasonCode string
		prio := 99
		switch {
		case hardLimit > 0 && sm.bytes >= hardLimit:
			reasonCode, prio = "extreme_limit", 0
		case limit > 0 && hasPrev && table.At.Sub(prev.at) <= rapidSpikeMaxGap && sm.bytes >= limit*0.75 && sm.bytes-prev.bytes >= rapidSpikeBytes:
			reasonCode, prio = "rapid_spike", 1
		case level == agents.PressureCritical && limit > 0 && sm.bytes >= limit && sm.unit.Paused != nil && sm.unit.Paused.By == PausedByMemory:
			reasonCode, prio = "frozen_escalation", 2
		case level == agents.PressureCritical && limit > 0 && sm.bytes >= limit:
			reasonCode, prio = "single_limit", 3
		case limit > 0 && sm.bytes >= limit:
			s.gov.overLimitStreak[key]++
			if s.gov.overLimitStreak[key] >= 2 {
				reasonCode, prio = "single_limit", 4
			}
		default:
			delete(s.gov.overLimitStreak, key)
		}
		if emergency && limit > 0 && sm.bytes >= limit && reasonCode == "" {
			reasonCode, prio = "single_limit", 2
		}
		if reasonCode != "" {
			abortedKeys[key] = true
			toAbort = append(toAbort, candidate{
				sample: sm,
				reason: AbortReason{
					Code:        reasonCode,
					UsedBytes:   sm.bytes,
					LimitBytes:  limit,
					TotalBytes:  totalManaged,
					BudgetBytes: budget,
					TopProcs:    sm.topProcs,
				},
				prio: prio,
			})
		}
	}
	s.gov.nearLimit = nearLimit
	s.mu.Unlock()

	sort.SliceStable(toAbort, func(i, j int) bool {
		if toAbort[i].prio != toAbort[j].prio {
			return toAbort[i].prio < toAbort[j].prio
		}
		return toAbort[i].sample.bytes > toAbort[j].sample.bytes
	})

	// 全局总内存预算检查（仅在 Warn / Critical 下触发）
	if (level == agents.PressureWarn || level == agents.PressureCritical) && budget > 0 && totalManaged >= budget {
		remaining := totalManaged
		for _, c := range toAbort {
			remaining -= c.sample.bytes
		}
		if remaining >= budget {
			var pool []unitSample
			for _, sm := range samples {
				if !abortedKeys[sm.unit.key()] {
					pool = append(pool, sm)
				}
			}
			// 非前台优先 → 非 workbench 优先 → 内存降序
			sort.SliceStable(pool, func(i, j int) bool {
				if pool[i].unit.Foreground != pool[j].unit.Foreground {
					return !pool[i].unit.Foreground
				}
				wi := pool[i].unit.Origin == "workbench"
				wj := pool[j].unit.Origin == "workbench"
				if wi != wj {
					return !wi
				}
				return pool[i].bytes > pool[j].bytes
			})
			target := budget * budgetReleaseRatio
			for _, sm := range pool {
				if remaining < target {
					break
				}
				remaining -= sm.bytes
				toAbort = append(toAbort, candidate{
					sample: sm,
					reason: AbortReason{
						Code:        "total_budget",
						UsedBytes:   sm.bytes,
						LimitBytes:  limit,
						TotalBytes:  totalManaged,
						BudgetBytes: budget,
						TopProcs:    sm.topProcs,
					},
					prio: 10,
				})
			}
		}
	}

	abortedCount := 0
	for _, c := range toAbort {
		if abortedCount >= maxAbortsPerCycle {
			break
		}
		key := c.sample.unit.key()
		s.mu.Lock()
		tryTrim := s.shouldTryTrimLocked(now, c.sample, c.reason, limit)
		s.mu.Unlock()
		if tryTrim && s.d.TrimUnit(c.sample.unit, c.sample.descendantPids, c.reason) {
			s.mu.Lock()
			if s.gov.trimHistory == nil {
				s.gov.trimHistory = map[string][]time.Time{}
			}
			s.gov.trimHistory[key] = append(s.gov.trimHistory[key], now)
			delete(s.gov.overLimitStreak, key)
			delete(s.gov.prevUsage, key)
			s.mu.Unlock()
			s.emitMemoryEvent(level, "trim_"+c.reason.Code, map[string]any{
				"kind":            c.sample.unit.Kind,
				"id":              c.sample.unit.ID,
				"title":           c.sample.unit.Title,
				"usedBytes":       c.sample.bytes,
				"descendantBytes": c.sample.descendantBytes,
				"protectedBytes":  c.sample.protectedBytes,
				"limitBytes":      limit,
				"killedPids":      c.sample.descendantPids,
				"topProcs":        c.sample.topProcs,
			})
			abortedCount++
			continue
		}
		if s.abortUnit(c.sample.unit, c.sample.pids, c.reason) {
			abortedCount++
			s.emitMemoryEvent(level, "abort_"+c.reason.Code, map[string]any{
				"kind":        c.sample.unit.Kind,
				"id":          c.sample.unit.ID,
				"title":       c.sample.unit.Title,
				"usedBytes":   c.sample.bytes,
				"limitBytes":  limit,
				"totalBytes":  totalManaged,
				"budgetBytes": budget,
				"topProcs":    c.sample.topProcs,
			})
		}
	}
	if abortedCount > 0 {
		s.mu.Lock()
		s.gov.lastAbort = now
		s.mu.Unlock()
		s.act(Action{Kind: "reclaimed", Count: abortedCount, At: now.UnixMilli()})
		return true
	}
	return false
}

func (s *Service) freezeOne(now time.Time, emergency bool) {
	s.mu.Lock()
	due := now.Sub(s.gov.lastFreeze) >= FreezeEvery
	if due {
		s.gov.lastFreeze = now
	}
	s.mu.Unlock()
	if !due || s.d.Freeze == nil {
		return
	}
	s.fresh()
	for _, a := range s.candidates(s.State(), now, emergency) {
		if pids := s.treePids(a.TabID); len(pids) > 0 && s.d.Freeze(a.TabID, pids, PausedByMemory) {
			s.act(Action{Kind: "paused", ID: a.ID, At: now.UnixMilli()})
			return
		}
	}
}

// thawOne：恢复最早被内存守护暂停的一个
func (s *Service) thawOne(now time.Time) {
	s.mu.Lock()
	due := now.Sub(s.gov.lastThaw) >= ThawEvery
	s.mu.Unlock()
	if !due || s.d.Thaw == nil || s.d.Tabs == nil {
		return
	}
	var pick *Tab
	tabs := s.d.Tabs()
	for i := range tabs {
		t := &tabs[i]
		if t.Paused != nil && autoResumable(t.Paused.By) && (pick == nil || t.Paused.At < pick.Paused.At) {
			pick = t
		}
	}
	if pick == nil || !s.d.Thaw(pick.ID) {
		return
	}
	s.mu.Lock()
	s.gov.lastThaw = now
	s.gov.thawedAt["tab:"+pick.ID] = now
	s.mu.Unlock()
	s.act(Action{Kind: "resumed", ID: "tab:" + pick.ID, At: now.UnixMilli()})
}

// Pause：用户手动暂停一个纳管的、正在跑的 CLI 标签
func (s *Service) Pause(id string) (State, error) { return s.PauseBy(id, PausedByUser) }

// PauseBy：暂停一个纳管的、正在跑的 CLI 标签，记下是谁暂停的（user / nomi）。
// 后台 Nomi 跑在内核进程里，不能冻结：改为暂停任务（这一轮跑完，之后不再调度，等手动继续，内存恢复也不自动继续）
func (s *Service) PauseBy(id, by string) (State, error) {
	s.fresh()
	st := s.State()
	for _, a := range st.Agents {
		if a.ID != id {
			continue
		}
		if a.Kind == "nomi" && a.TaskID != "" {
			if !a.Pausable || s.d.TaskCommand == nil {
				return st, ErrNotPausable
			}
			s.mu.Lock()
			s.taskPausedBy[a.TaskID] = by // 先记下：任务一变就会推送看板，推送里要带上是谁暂停的
			s.mu.Unlock()
			if !s.d.TaskCommand(a.TaskID, tasks.Command{Type: "pause"}).OK {
				s.mu.Lock()
				delete(s.taskPausedBy, a.TaskID)
				s.mu.Unlock()
				return st, ErrNotPausable
			}
			return s.State(), nil
		}
		if !a.Pausable || s.d.Freeze == nil {
			return st, ErrNotPausable
		}
		if pids := s.treePids(a.TabID); len(pids) > 0 && s.d.Freeze(a.TabID, pids, by) {
			s.fresh()
			return s.State(), nil
		}
		return st, ErrNotPausable
	}
	return st, ErrNotPausable
}

// Resume：恢复一个暂停中的标签（不管谁暂停的）；后台 Nomi 恢复任务的调度
func (s *Service) Resume(id string) (State, error) {
	st := s.State()
	for _, a := range st.Agents {
		if a.ID == id && a.Paused != nil && a.Kind == "nomi" && a.TaskID != "" {
			if s.d.TaskCommand == nil || !s.d.TaskCommand(a.TaskID, tasks.Command{Type: "resume"}).OK {
				return st, ErrNotPausable
			}
			s.mu.Lock()
			delete(s.taskPausedBy, a.TaskID)
			s.mu.Unlock()
			return s.State(), nil
		}
		if a.ID == id && a.Paused != nil && a.TabID != "" && s.d.Thaw != nil && s.d.Thaw(a.TabID) {
			s.mu.Lock()
			s.gov.thawedAt[id] = s.d.Now()
			s.mu.Unlock()
			return s.State(), nil
		}
	}
	return st, ErrNotPausable
}

// SetAutoPause：打开 / 关闭自动暂停（存盘）；关掉时同时解除启动崩溃循环挂起并恢复内存守护暂停的标签。
// Nomi 暂停的不跟着开关走，照旧等内存恢复正常后自动继续（#316）；用户手动暂停的不动
func (s *Service) SetAutoPause(on bool) State {
	wasHolding := s.Holding()
	s.mu.Lock()
	s.gov.auto = on
	if !on {
		s.gov.bootCrashLoop = false
		s.gov.bootCrashLoopAt = time.Time{}
	}
	s.mu.Unlock()
	if wasHolding && !s.Holding() {
		s.release()
	}
	s.saveSettings()
	if !on && s.d.Tabs != nil && s.d.Thaw != nil {
		for _, t := range s.d.Tabs() {
			if t.Paused != nil && t.Paused.By == PausedByMemory {
				s.d.Thaw(t.ID)
			}
		}
	}
	return s.State()
}
