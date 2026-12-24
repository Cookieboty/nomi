package fleet

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/agents"
)

// govHarness：可控的时钟、内存压力与编排器（冻结 / 恢复改的是假的标签列表）
type govHarness struct {
	now      time.Time
	pressure string
	tabs     []Tab
	frozen   []string
	thawed   []string
	reclaims int
}

func (h *govHarness) tab(id string) *Tab {
	for i := range h.tabs {
		if h.tabs[i].ID == id {
			return &h.tabs[i]
		}
	}
	return nil
}

func newGov(t *testing.T, dir string) (*Service, *govHarness) {
	t.Helper()
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureNormal}
	// 两个在跑的标签：a 是对话委派的（1500 MB 以下见 procs），w 是工坊里的、内存更大
	h.tabs = []Tab{
		{ID: "a", Backend: "claude", Status: "running", HasSession: true, UpdatedAt: in.Now, Delegated: true, CallID: "c",
			Pids: []int{110}},
		{ID: "w", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Pids: []int{210}},
		{ID: "idle", Backend: "codex", Status: "idle", HasSession: true, UpdatedAt: in.Now},
	}
	s := New(Deps{
		SelfPid:   100,
		Now:       func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable { return procs(h.now, 0) },
		Tabs:      func() []Tab { return append([]Tab(nil), h.tabs...) },
		Pressure:  func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 5} },
		Freeze: func(id string, pids []int, by string) bool {
			if len(pids) == 0 || pids[0] <= 1 {
				t.Fatalf("freeze %s with pids %v", id, pids)
			}
			h.tab(id).Paused = &Paused{By: by, At: h.now.UnixMilli()}
			h.frozen = append(h.frozen, id)
			return true
		},
		Thaw: func(id string) bool {
			tb := h.tab(id)
			if tb == nil || tb.Paused == nil {
				return false
			}
			tb.Paused = nil
			h.thawed = append(h.thawed, id)
			return true
		},
		ReclaimIdle:  func() []string { h.reclaims++; return []string{"idle"} },
		SettingsPath: filepath.Join(dir, "fleet.json"),
	})
	return s, h
}

func (h *govHarness) step(s *Service, d time.Duration) {
	h.now = h.now.Add(d)
	s.Govern()
}

func TestGovernorEscalatesAndRecovers(t *testing.T) {
	s, h := newGov(t, t.TempDir())

	h.step(s, time.Second)
	if h.reclaims != 0 || len(h.frozen) != 0 {
		t.Fatal("normal pressure: nothing to do")
	}

	// 告警：只回收空闲进程，不冻结；一分钟内不重复回收
	h.pressure = agents.PressureWarn
	h.step(s, time.Second)
	h.step(s, 5*time.Second)
	if h.reclaims != 1 || len(h.frozen) != 0 {
		t.Fatalf("warn: reclaims %d frozen %v", h.reclaims, h.frozen)
	}
	if st := s.State(); st.Governor.Last == nil || st.Governor.Last.Kind != "reclaimed" || st.System.Pressure != "warn" {
		t.Fatalf("governor = %+v pressure %s", st.Governor, st.System.Pressure)
	}

	// 危险：冻结一个，Nomi 派出的（a）先于内存更大的工坊标签（w）；10 秒内不冻第二个
	h.pressure = agents.PressureCritical
	h.step(s, time.Second)
	h.step(s, 5*time.Second)
	if len(h.frozen) != 1 || h.frozen[0] != "a" {
		t.Fatalf("critical: frozen %v, want [a]", h.frozen)
	}
	h.step(s, 6*time.Second)
	if len(h.frozen) != 2 || h.frozen[1] != "w" {
		t.Fatalf("still critical: frozen %v, want [a w]", h.frozen)
	}
	st := s.State()
	if a := byID(st)["tab:a"]; a.Column != ColPaused || a.Paused == nil || a.Paused.By != PausedByMemory || a.Pausable {
		t.Fatalf("frozen tab = %+v", a)
	}

	// 回到正常：稳定 30 秒后一个一个恢复（最早暂停的先），间隔 20 秒
	h.pressure = agents.PressureNormal
	h.step(s, 5*time.Second)
	h.step(s, 20*time.Second)
	if len(h.thawed) != 0 {
		t.Fatalf("thawed too early: %v", h.thawed)
	}
	h.step(s, 10*time.Second)
	if len(h.thawed) != 1 || h.thawed[0] != "a" {
		t.Fatalf("thawed %v, want [a]", h.thawed)
	}
	h.step(s, 5*time.Second)
	if len(h.thawed) != 1 {
		t.Fatalf("thawed %v, one at a time", h.thawed)
	}
	h.step(s, 20*time.Second)
	if len(h.thawed) != 2 {
		t.Fatalf("thawed %v, want both", h.thawed)
	}

	// 刚恢复的两分钟内不再被自动冻结
	h.pressure = agents.PressureCritical
	h.step(s, 15*time.Second)
	if len(h.frozen) != 2 {
		t.Fatalf("just-thawed tabs must not be refrozen: frozen %v", h.frozen)
	}
}

func TestGovernorRespectsUserPauseAndSwitch(t *testing.T) {
	dir := t.TempDir()
	s, h := newGov(t, dir)

	// 手动暂停的不会被自动恢复
	if _, err := s.Pause("tab:w"); err != nil {
		t.Fatalf("Pause = %v", err)
	}
	if h.tab("w").Paused.By != PausedByUser {
		t.Fatal("manual pause is by user")
	}
	h.step(s, time.Second)
	h.step(s, 40*time.Second)
	if len(h.thawed) != 0 {
		t.Fatalf("user-paused tab was thawed automatically: %v", h.thawed)
	}
	if _, err := s.Resume("tab:w"); err != nil || h.tab("w").Paused != nil {
		t.Fatalf("Resume = %v", err)
	}

	// 不能暂停的：外部的、空闲的、不存在的
	for _, id := range []string{"ext:codex:s1", "tab:idle", "nope", "run:t-nomi"} {
		if _, err := s.Pause(id); err != ErrNotPausable {
			t.Errorf("Pause(%s) = %v, want ErrNotPausable", id, err)
		}
	}
	if _, err := s.Resume("tab:a"); err != ErrNotPausable {
		t.Error("resuming a tab that is not paused must fail")
	}

	// 关掉自动暂停：不再自动动手，内存守护暂停的立刻恢复；开关存盘
	h.pressure = agents.PressureCritical
	h.step(s, 20*time.Second)
	if len(h.frozen) != 2 { // 手动暂停 w + 自动冻结一个
		t.Fatalf("frozen %v", h.frozen)
	}
	if st := s.SetAutoPause(false); st.Governor.AutoPause {
		t.Fatal("switch off")
	}
	for _, tb := range h.tabs {
		if tb.Paused != nil {
			t.Fatalf("turning auto-pause off must resume memory-paused tabs: %+v", tb)
		}
	}
	h.step(s, 20*time.Second)
	if len(h.frozen) != 2 {
		t.Fatal("auto-pause off: no more automatic freezing")
	}
	if f := loadSettings(filepath.Join(dir, "fleet.json")); f.AutoPause == nil || *f.AutoPause {
		t.Fatal("switch must be saved")
	}
	if New(Deps{SettingsPath: filepath.Join(dir, "missing.json")}).State().Governor.AutoPause != true {
		t.Fatal("auto-pause defaults to on")
	}
}

// 自动处理关着时：不回收、不冻结，但 Nomi 暂停的在内存正常后照样自动继续（工具描述就是这么承诺的）
func TestGovernorResumesNomiPausesWithAutoOff(t *testing.T) {
	s, h := newGov(t, t.TempDir())
	s.SetAutoPause(false)
	if _, err := s.PauseBy("tab:a", PausedByNomi); err != nil {
		t.Fatal(err)
	}
	h.pressure = agents.PressureCritical
	h.step(s, 20*time.Second)
	if len(h.frozen) != 1 || h.reclaims != 0 {
		t.Fatalf("auto off: no reclaim or automatic freeze (frozen %v reclaims %d)", h.frozen, h.reclaims)
	}
	h.pressure = agents.PressureNormal
	h.step(s, time.Second)
	h.step(s, 40*time.Second)
	if h.tab("a").Paused != nil {
		t.Fatal("a tab Nomi paused resumes once memory is normal, even with auto handling off")
	}
}

// 关掉自动处理只恢复内存守护暂停的：Nomi 暂停的在内存仍紧张时不跟着恢复，用户暂停的也不动（#316）
func TestGovernorSwitchOffKeepsNomiAndUserPauses(t *testing.T) {
	s, h := newGov(t, t.TempDir())
	if _, err := s.PauseBy("tab:a", PausedByNomi); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pause("tab:w"); err != nil {
		t.Fatal(err)
	}
	h.pressure = agents.PressureCritical
	h.step(s, 20*time.Second)
	s.SetAutoPause(false)
	if h.tab("a").Paused == nil || h.tab("a").Paused.By != PausedByNomi {
		t.Fatal("turning auto handling off must not resume a tab Nomi paused while memory is still tight")
	}
	if h.tab("w").Paused == nil {
		t.Fatal("turning auto handling off must not resume a user-paused tab")
	}
	for _, tb := range h.tabs {
		if tb.Paused != nil && tb.Paused.By == PausedByMemory {
			t.Fatalf("memory-paused tabs resume when auto handling is turned off: %+v", tb)
		}
	}
	h.pressure = agents.PressureNormal
	h.step(s, time.Second)
	h.step(s, 40*time.Second)
	if h.tab("a").Paused != nil {
		t.Fatal("the Nomi pause still resumes once memory is normal")
	}
	if h.tab("w").Paused == nil {
		t.Fatal("the user pause stays")
	}
}

// 用户正看着的标签不被内存守护挑中：跳过它冻下一个；切走之后照常可以冻
func TestGovernorSkipsForegroundTab(t *testing.T) {
	s, h := newGov(t, t.TempDir())
	fg := "a"
	s.d.Foreground = func() string { return fg }
	h.pressure = agents.PressureCritical
	h.step(s, time.Second)
	h.step(s, 5*time.Second)
	if len(h.frozen) != 1 || h.frozen[0] != "w" {
		t.Fatalf("critical with a in front: frozen %v, want [w]", h.frozen)
	}
	fg = ""
	h.step(s, 11*time.Second)
	if len(h.frozen) != 2 || h.frozen[1] != "a" {
		t.Fatalf("after switching away: frozen %v, want [w a]", h.frozen)
	}
}

func TestGovernorEmergencyBypassesRefreezeCooldown(t *testing.T) {
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureNormal}
	h.tabs = []Tab{
		{ID: "a", Backend: "claude", Status: "running", HasSession: true, UpdatedAt: in.Now, Delegated: true, CallID: "c",
			Pids: []int{110}},
	}
	availPct := 2.0
	s := New(Deps{
		SelfPid:   100,
		Now:       func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable { return procs(h.now, 0) },
		Tabs:      func() []Tab { return append([]Tab(nil), h.tabs...) },
		Pressure:  func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: availPct} },
		Freeze: func(id string, pids []int, by string) bool {
			h.tab(id).Paused = &Paused{By: by, At: h.now.UnixMilli()}
			h.frozen = append(h.frozen, id)
			return true
		},
		Thaw: func(id string) bool {
			tb := h.tab(id)
			if tb == nil || tb.Paused == nil {
				return false
			}
			tb.Paused = nil
			h.thawed = append(h.thawed, id)
			return true
		},
		ReclaimIdle:  func() []string { h.reclaims++; return nil },
		SettingsPath: filepath.Join(t.TempDir(), "fleet.json"),
	})

	h.pressure = agents.PressureCritical
	h.step(s, 11*time.Second)
	if len(h.frozen) != 1 || h.frozen[0] != "a" {
		t.Fatalf("initial freeze: %v", h.frozen)
	}

	h.pressure = agents.PressureNormal
	availPct = 20
	h.step(s, 5*time.Second)
	h.step(s, CalmBefore)
	if len(h.thawed) != 1 || h.thawed[0] != "a" {
		t.Fatalf("expected thaw after calm: %v", h.thawed)
	}

	// Normal critical (avail >= 3%) still respects RefreezeAfter
	h.pressure = agents.PressureCritical
	availPct = 5
	h.step(s, FreezeEvery+time.Second)
	if len(h.frozen) != 1 {
		t.Fatalf("non-emergency critical should respect RefreezeAfter: %v", h.frozen)
	}

	// Imminent OOM (avail < 3%) bypasses RefreezeAfter immediately
	availPct = 2
	h.step(s, FreezeEvery+time.Second)
	if len(h.frozen) != 2 || h.frozen[1] != "a" {
		t.Fatalf("emergency critical (<3%%) must refreeze immediately: %v", h.frozen)
	}
}

func TestGovernorAbortsRunawayTabOverMemoryLimit(t *testing.T) {
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureCritical}
	h.tabs = []Tab{
		{ID: "a", Backend: "claude", Status: "running", HasSession: true, UpdatedAt: in.Now, Delegated: true, CallID: "c", Pids: []int{110}},
		{ID: "w", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Pids: []int{210}},
	}
	availPct := 5.0
	limit := 500.0 * 1024 * 1024 // 500 MB (a is 600 MB in procs(h.now, 0), w is 1300 MB)
	var aborted []string
	s := New(Deps{
		SelfPid:   100,
		Now:       func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable { return procs(h.now, 0) },
		Tabs:      func() []Tab { return append([]Tab(nil), h.tabs...) },
		Pressure:  func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: availPct} },
		Freeze: func(id string, pids []int, by string) bool {
			h.tab(id).Paused = &Paused{By: by, At: h.now.UnixMilli()}
			h.frozen = append(h.frozen, id)
			return true
		},
		AbortTab: func(id string) bool {
			aborted = append(aborted, id)
			if tb := h.tab(id); tb != nil {
				tb.Status = "idle"
				tb.Pids = nil
			}
			return true
		},
		TabMemoryLimitBytes: func() float64 { return limit },
		ReclaimIdle:         func() []string { return nil },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	// Critical 下超限标签（>= limit）一律直接强杀释放内存，绝不 SIGSTOP 冻结；先杀已内存冻结的，再按内存降序
	h.step(s, FreezeEvery+time.Second)
	if len(h.frozen) != 0 {
		t.Fatalf("critical runaway tabs must never be frozen: %v", h.frozen)
	}
	if len(aborted) != 2 || aborted[0] != "w" || aborted[1] != "a" {
		t.Fatalf("expected runaway tabs [w a] to be aborted immediately in Critical, got %v", aborted)
	}
}

func TestGovernorAbortsExtremeRunawayImmediately(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureWarn}
	h.tabs = []Tab{
		{ID: "a", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Pids: []int{120}},
	}
	var abortedID string
	var abortedPids []int
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 1, Ppid: 0, RSS: 1 * mb, Name: "launchd", Cmd: "/sbin/launchd"},
				{Pid: 100, Ppid: 1, RSS: 300 * mb, Name: "Nomi", Cmd: "Nomi"},
				{Pid: 120, Ppid: 100, RSS: 1 * gib, Name: "codex", Cmd: "codex app-server"},
				{Pid: 121, Ppid: 120, RSS: 17 * gib, Name: "node", Cmd: "node vitest"},
			})
			pt.At = h.now
			return pt
		},
		Tabs:     func() []Tab { return append([]Tab(nil), h.tabs...) },
		Pressure: func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 20} },
		Freeze: func(id string, pids []int, by string) bool {
			h.frozen = append(h.frozen, id)
			return true
		},
		AbortTabWithPids: func(id string, pids []int) bool {
			abortedID = id
			abortedPids = append([]int(nil), pids...)
			h.tab(id).Status = "idle"
			h.tab(id).Pids = nil
			return true
		},
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		ReclaimIdle:         func() []string { return nil },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	h.step(s, time.Second)
	if len(h.frozen) != 0 {
		t.Fatalf("extreme runaway must never be frozen: frozen=%v", h.frozen)
	}
	if abortedID != "a" {
		t.Fatalf("expected extreme runaway tab a to be aborted immediately under Warn, got %q", abortedID)
	}
	if len(abortedPids) != 2 || abortedPids[0] != 120 || abortedPids[1] != 121 {
		t.Fatalf("expected full subtree pids [120 121], got %v", abortedPids)
	}
}

func TestGovernorEscalatesFrozenRunawayInNonEmergencyCritical(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureCritical}
	h.tabs = []Tab{
		{ID: "a", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Pids: []int{120}},
	}
	var aborted []string
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 1, Ppid: 0, RSS: 1 * mb, Name: "launchd", Cmd: "/sbin/launchd"},
				{Pid: 100, Ppid: 1, RSS: 300 * mb, Name: "Nomi", Cmd: "Nomi"},
				{Pid: 120, Ppid: 100, RSS: 2 * gib, Name: "codex", Cmd: "codex app-server"},
				{Pid: 121, Ppid: 120, RSS: 8 * gib, Name: "node", Cmd: "node vitest"},
			})
			pt.At = h.now
			return pt
		},
		Tabs:     func() []Tab { return append([]Tab(nil), h.tabs...) },
		Pressure: func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 5} },
		Freeze: func(id string, pids []int, by string) bool {
			h.tab(id).Paused = &Paused{By: by, At: h.now.UnixMilli()}
			h.frozen = append(h.frozen, id)
			return true
		},
		AbortTabWithPids: func(id string, pids []int) bool {
			aborted = append(aborted, id)
			h.tab(id).Status = "idle"
			h.tab(id).Paused = nil
			h.tab(id).Pids = nil
			return true
		},
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		ReclaimIdle:         func() []string { return nil },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	// 预置为已被内存守护冻结且仍超过 limit -> Critical 下立即升级强杀，绝不继续冻结
	h.tabs[0].Paused = &Paused{By: PausedByMemory, At: h.now.Add(-FreezeEvery - time.Second).UnixMilli()}
	h.step(s, FreezeEvery)
	if len(h.frozen) != 0 || len(aborted) != 1 || aborted[0] != "a" {
		t.Fatalf("want immediate escalation abort of frozen runaway a, got frozen=%v aborted=%v", h.frozen, aborted)
	}
}

func TestGovernorAbortsRunawayInNormalPressure(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureNormal}
	h.tabs = []Tab{
		{ID: "a", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Pids: []int{120}},
	}
	childMem := 9 * gib
	var aborted []AbortReason
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 64 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 100, Ppid: 1, RSS: 200 * mb, Name: "Nomi"},
				{Pid: 120, Ppid: 100, RSS: childMem, Name: "node"},
			})
			pt.At = h.now
			return pt
		},
		Tabs:     func() []Tab { return append([]Tab(nil), h.tabs...) },
		Pressure: func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 75} },
		AbortUnit: func(u ManagedUnit, pids []int, reason AbortReason) bool {
			aborted = append(aborted, reason)
			h.tab(u.ID).Pids = nil
			return true
		},
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	// 第一次超限只计数不杀（防瞬间抖动误杀）
	h.step(s, time.Second)
	if len(aborted) != 0 {
		t.Fatalf("first normal sample should only increment streak, got %+v", aborted)
	}
	// 第二次连续超限 -> Normal 态下也强制熔断
	h.step(s, 3*time.Second)
	if len(aborted) != 1 || aborted[0].Code != "single_limit" {
		t.Fatalf("second consecutive over-limit sample in Normal must abort, got %+v", aborted)
	}
}

func TestGovernorAbortsMainchatManagedUnit(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureWarn}
	var gotUnit ManagedUnit
	var gotPids []int
	var gotReason AbortReason
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 100, Ppid: 1, Pgid: 100, RSS: 200 * mb, Name: "Nomi"},
				{Pid: 300, Ppid: 100, Pgid: 300, RSS: 100 * mb, Name: "codex"},
				// 孤儿孙进程：Ppid=1 但仍在 PGID 300
				{Pid: 301, Ppid: 1, Pgid: 300, RSS: 18 * gib, Name: "vitest"},
			})
			pt.At = h.now
			return pt
		},
		ManagedUnits: func() []ManagedUnit {
			return []ManagedUnit{{Kind: "mainchat", ID: "conv-1", Title: "codex", RootPids: []int{300}, Origin: "chat"}}
		},
		Pressure: func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 10} },
		AbortUnit: func(u ManagedUnit, pids []int, reason AbortReason) bool {
			gotUnit, gotPids, gotReason = u, pids, reason
			return true
		},
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	h.step(s, time.Second)
	if gotUnit.Kind != "mainchat" || gotUnit.ID != "conv-1" || gotReason.Code != "extreme_limit" {
		t.Fatalf("expected mainchat conv-1 extreme_limit abort, got unit=%+v reason=%+v", gotUnit, gotReason)
	}
	if len(gotPids) != 2 || gotPids[0] != 300 || gotPids[1] != 301 {
		t.Fatalf("expected reparented orphan pid 301 included via GroupSubtree, got %v", gotPids)
	}
}

func TestGovernorEnforcesTotalManagedMemoryBudget(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureWarn}
	h.tabs = []Tab{
		{ID: "fg", Backend: "claude", Status: "running", HasSession: true, UpdatedAt: in.Now, Pids: []int{200}},
		{ID: "bg1", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Delegated: true, CallID: "c1", Pids: []int{210}},
		{ID: "bg2", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Delegated: true, CallID: "c2", Pids: []int{220}},
	}
	var aborted []string
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			// 每个均低于单源 8 GiB 上限，但合计 11 GiB > 总预算 10 GiB
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 100, Ppid: 1, RSS: 200 * mb, Name: "Nomi"},
				{Pid: 200, Ppid: 100, RSS: 4 * gib, Name: "claude"},
				{Pid: 210, Ppid: 100, RSS: 3 * gib, Name: "codex"},
				{Pid: 220, Ppid: 100, RSS: 4 * gib, Name: "codex"},
			})
			pt.At = h.now
			return pt
		},
		Tabs:       func() []Tab { return append([]Tab(nil), h.tabs...) },
		Foreground: func() string { return "fg" },
		Pressure:   func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 15} },
		AbortUnit: func(u ManagedUnit, pids []int, reason AbortReason) bool {
			if reason.Code != "total_budget" {
				t.Errorf("expected total_budget, got %+v", reason)
			}
			aborted = append(aborted, u.ID)
			return true
		},
		TabMemoryLimitBytes:    func() float64 { return 8 * gib },
		TotalMemoryBudgetBytes: func() float64 { return 10 * gib },
		SettingsPath:           filepath.Join(t.TempDir(), "fleet.json"),
	})

	h.step(s, time.Second)
	// 非前台且内存更大的 bg2 必须先被中止
	if len(aborted) != 1 || aborted[0] != "bg2" {
		t.Fatalf("expected non-foreground largest bg2 aborted for total_budget, got %v", aborted)
	}
}

func TestGovernorNeverFreezesHighMemoryTab(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureCritical}
	h.tabs = []Tab{
		{ID: "heavy", Backend: "codex", Status: "running", HasSession: true, UpdatedAt: in.Now, Pids: []int{210}},
	}
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			// 5 GiB >= 8 GiB * 50% (4 GiB)：即使未达强杀线，也绝不可 SIGSTOP 冻结
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 100, Ppid: 1, RSS: 200 * mb, Name: "Nomi"},
				{Pid: 210, Ppid: 100, RSS: 5 * gib, Name: "codex"},
			})
			pt.At = h.now
			return pt
		},
		Tabs:     func() []Tab { return append([]Tab(nil), h.tabs...) },
		Pressure: func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 6} },
		Freeze: func(id string, pids []int, by string) bool {
			h.frozen = append(h.frozen, id)
			return true
		},
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	h.step(s, FreezeEvery+time.Second)
	if len(h.frozen) != 0 {
		t.Fatalf("high-memory tab (>=50%% limit) must never be frozen: %v", h.frozen)
	}
}

func TestGovernorBootCrashLoopHold(t *testing.T) {
	in := baseInput()
	h := &govHarness{now: time.UnixMilli(in.Now), pressure: agents.PressureNormal}
	s := New(Deps{
		Now:      func() time.Time { return h.now },
		Pressure: func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 80} },
	})
	s.SetBootCrashLoopHold(true)
	if got := s.HoldReason(); got != QueueMemory {
		t.Fatalf("expected boot crash-loop hold QueueMemory, got %q", got)
	}
	s.SetBootCrashLoopHold(false)
	if got := s.HoldReason(); got != "" {
		t.Fatalf("expected hold cleared, got %q", got)
	}
}

func TestGovernorRequiresDistinctMeasurements(t *testing.T) {
	now := time.Now()
	table := agents.NewProcTable([]agents.RawProc{{Pid: 555, Ppid: 123, RSS: 9 << 30}})
	table.At = now
	aborts := 0
	s := New(Deps{
		SelfPid: 123, Now: func() time.Time { return now },
		TotalMem:            func() float64 { return 64 << 30 },
		TabMemoryLimitBytes: func() float64 { return 8 << 30 },
		ReadProcs:           func() *agents.ProcTable { return table },
		Tabs:                func() []Tab { return []Tab{{ID: "demo", Status: "running", Pids: []int{555}}} },
		Pressure: func() agents.MemPressure {
			return agents.MemPressure{Level: agents.PressureNormal, AvailablePercent: 80}
		},
		AbortUnit: func(_ ManagedUnit, _ []int, r AbortReason) bool { aborts++; return true },
	})
	s.Govern()
	now = now.Add(s.nextGovernInterval())
	s.Govern()
	if aborts != 0 {
		t.Fatal("one cached measurement counted twice")
	}
	now = now.Add(s.nextGovernInterval())
	table = agents.NewProcTable([]agents.RawProc{{Pid: 555, Ppid: 123, RSS: 9 << 30}})
	table.At = now
	s.Govern()
	if aborts != 1 {
		t.Fatal("second distinct measurement should trigger abort")
	}
}

func TestGovernorTotalBudgetRequiresDistinctSample(t *testing.T) {
	now := time.Now()
	table := agents.NewProcTable([]agents.RawProc{
		{Pid: 555, Ppid: 123, RSS: 6 << 30, Name: "codex"},
		{Pid: 556, Ppid: 123, RSS: 6 << 30, Name: "claude"},
	})
	table.At = now
	aborts := 0
	s := New(Deps{
		SelfPid: 123, Now: func() time.Time { return now },
		TotalMem:               func() float64 { return 16 << 30 },
		TabMemoryLimitBytes:    func() float64 { return 8 << 30 },
		TotalMemoryBudgetBytes: func() float64 { return 10 << 30 },
		ReadProcs:              func() *agents.ProcTable { return table },
		Tabs: func() []Tab {
			return []Tab{
				{ID: "a", Status: "running", Pids: []int{555}},
				{ID: "b", Status: "running", Pids: []int{556}},
			}
		},
		Pressure: func() agents.MemPressure {
			return agents.MemPressure{Level: agents.PressureWarn, AvailablePercent: 15}
		},
		AbortUnit: func(_ ManagedUnit, _ []int, r AbortReason) bool {
			if r.Code == "total_budget" {
				aborts++
			}
			return true
		},
	})
	s.Govern()
	if aborts != 1 {
		t.Fatalf("first fresh sample should abort once for total_budget, got %d", aborts)
	}
	// 时间前进但 ReadProcs 返回同一份 table.At，绝不能重复触发 total_budget 强杀
	now = now.Add(s.nextGovernInterval())
	s.Govern()
	if aborts != 1 {
		t.Fatalf("stale cached sample must not re-trigger total_budget abort, got %d", aborts)
	}
}

func TestGovernorTrimsRunawayDescendantsBeforeAborting(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	now := time.Now()
	h := &govHarness{now: now, pressure: agents.PressureWarn}
	var trimmedPids []int
	aborts := 0
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 100, Ppid: 1, Pgid: 100, RSS: 200 * mb, Name: "Nomi"},
				{Pid: 300, Ppid: 100, Pgid: 300, RSS: 100 * mb, Name: "codex"},
				{Pid: 301, Ppid: 300, Pgid: 300, RSS: 12 * gib, Name: "vitest"},
			})
			pt.At = h.now
			return pt
		},
		ManagedUnits: func() []ManagedUnit {
			return []ManagedUnit{{Kind: "mainchat", ID: "conv-trim", Title: "codex", RootPids: []int{300}, Origin: "chat"}}
		},
		Pressure: func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 10} },
		TrimUnit: func(u ManagedUnit, desc []int, r AbortReason) bool {
			trimmedPids = append([]int(nil), desc...)
			return true
		},
		AbortUnit: func(u ManagedUnit, pids []int, r AbortReason) bool {
			aborts++
			return true
		},
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	h.step(s, time.Second)
	h.step(s, 2*time.Second)
	if aborts != 0 {
		t.Fatalf("expected TrimUnit instead of AbortUnit, got %d aborts", aborts)
	}
	if len(trimmedPids) != 1 || trimmedPids[0] != 301 {
		t.Fatalf("expected only descendant pid 301 trimmed, got %v", trimmedPids)
	}
}

func TestGovernorEscalatesToAbortOnTrimCooldownAndQuota(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	now := time.Now()
	h := &govHarness{now: now, pressure: agents.PressureWarn}
	trims, aborts := 0, 0
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 100, Ppid: 1, Pgid: 100, RSS: 200 * mb, Name: "Nomi"},
				{Pid: 300, Ppid: 100, Pgid: 300, RSS: 100 * mb, Name: "codex"},
				{Pid: 301, Ppid: 300, Pgid: 300, RSS: 10 * gib, Name: "vitest"},
			})
			pt.At = h.now
			return pt
		},
		ManagedUnits: func() []ManagedUnit {
			return []ManagedUnit{{Kind: "mainchat", ID: "conv-quota", Title: "codex", RootPids: []int{300}, Origin: "chat"}}
		},
		Pressure:            func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 10} },
		TrimUnit:            func(_ ManagedUnit, _ []int, _ AbortReason) bool { trims++; return true },
		AbortUnit:           func(_ ManagedUnit, _ []int, _ AbortReason) bool { aborts++; return true },
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	// 第 1 次：连续两次超限触发 trim（并清零 streak）
	h.step(s, time.Second)
	if trims != 0 || aborts != 0 {
		t.Fatalf("first sample should only increment streak: trims=%d aborts=%d", trims, aborts)
	}
	h.step(s, 2*time.Second)
	if trims != 1 || aborts != 0 {
		t.Fatalf("step 1: trims=%d aborts=%d, want 1/0", trims, aborts)
	}
	// 冷却期（< 15s）内再次连续两次超限：升级为 abort（streak 仍保持 >= 2）
	h.step(s, 2*time.Second)
	h.step(s, 2*time.Second)
	if trims != 1 || aborts != 1 {
		t.Fatalf("within cooldown: trims=%d aborts=%d, want 1/1", trims, aborts)
	}

	// 跨过冷却期做第 2、第 3 次 trim；第 4 次超过 10 分钟窗口配额（3 次）直接升级为 abort
	h.step(s, trimMinCooldown+time.Second)
	if trims != 2 || aborts != 1 {
		t.Fatalf("trim 2: trims=%d aborts=%d, want 2/1", trims, aborts)
	}
	h.step(s, trimMinCooldown+time.Second)
	h.step(s, 2*time.Second)
	if trims != 3 || aborts != 1 {
		t.Fatalf("trim 3: trims=%d aborts=%d, want 3/1", trims, aborts)
	}
	h.step(s, trimMinCooldown+time.Second)
	h.step(s, 2*time.Second)
	if trims != 3 || aborts != 2 {
		t.Fatalf("quota exhausted: trims=%d aborts=%d, want 3/2", trims, aborts)
	}
}

func TestGovernorAbortsDirectlyWhenRootConsumesMemory(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	now := time.Now()
	h := &govHarness{now: now, pressure: agents.PressureWarn}
	trims, aborts := 0, 0
	s := New(Deps{
		SelfPid:  100,
		TotalMem: func() float64 { return 16 * gib },
		Now:      func() time.Time { return h.now },
		ReadProcs: func() *agents.ProcTable {
			pt := agents.NewProcTable([]agents.RawProc{
				{Pid: 100, Ppid: 1, Pgid: 100, RSS: 200 * mb, Name: "Nomi"},
				{Pid: 300, Ppid: 100, Pgid: 300, RSS: 7 * gib, Name: "codex"},
				{Pid: 301, Ppid: 300, Pgid: 300, RSS: 2 * gib, Name: "vitest"},
			})
			pt.At = h.now
			return pt
		},
		ManagedUnits: func() []ManagedUnit {
			return []ManagedUnit{{Kind: "mainchat", ID: "conv-root", Title: "codex", RootPids: []int{300}, Origin: "chat"}}
		},
		Pressure:            func() agents.MemPressure { return agents.MemPressure{Level: h.pressure, AvailablePercent: 10} },
		TrimUnit:            func(_ ManagedUnit, _ []int, _ AbortReason) bool { trims++; return true },
		AbortUnit:           func(_ ManagedUnit, _ []int, _ AbortReason) bool { aborts++; return true },
		TabMemoryLimitBytes: func() float64 { return 8 * gib },
		SettingsPath:        filepath.Join(t.TempDir(), "fleet.json"),
	})

	h.step(s, time.Second)
	h.step(s, 2*time.Second)
	if trims != 0 || aborts != 1 {
		t.Fatalf("root consuming >=75%% limit must skip trim and abort directly: trims=%d aborts=%d", trims, aborts)
	}
}

func TestClassifyUnitProcessesProtectsSandboxWrapperAndMcpHelper(t *testing.T) {
	const gib = 1024.0 * 1024 * 1024
	pt := agents.NewProcTable([]agents.RawProc{
		{Pid: 100, Ppid: 1, Pgid: 100, RSS: 200 * mb, Name: "Nomi", Cmd: "/Applications/Nomi.app/Contents/MacOS/Nomi"},
		{Pid: 200, Ppid: 100, Pgid: 200, RSS: 10 * mb, Name: "sandbox-exec", Cmd: "sandbox-exec -f p.sb claude"},
		{Pid: 201, Ppid: 200, Pgid: 200, RSS: 250 * mb, Name: "claude", Cmd: "claude -p"},
		{Pid: 202, Ppid: 201, Pgid: 200, RSS: 60 * mb, Name: "Nomi", Cmd: "/Applications/Nomi.app/Contents/MacOS/Nomi --context-mcp /tmp/x.json"},
		{Pid: 203, Ppid: 201, Pgid: 200, RSS: 10 * mb, Name: "zsh", Cmd: "zsh -c pnpm test"},
		{Pid: 204, Ppid: 203, Pgid: 200, RSS: 9 * gib, Name: "node", Cmd: "node vitest"},
	})
	u := ManagedUnit{Kind: "tab", ID: "t1", RootPids: []int{200}}
	prot, desc, protBytes, descBytes := classifyUnitProcesses(pt, u, []int{200, 201, 202, 203, 204}, 100)
	protSet := map[int]bool{}
	for _, p := range prot {
		protSet[p] = true
	}
	if !protSet[200] || !protSet[201] || !protSet[202] || len(prot) != 3 {
		t.Fatalf("unexpected protected pids: %v", prot)
	}
	// 叶节点 204（vitest）必须排在父壳 203（zsh）之前
	if len(desc) != 2 || desc[0] != 204 || desc[1] != 203 {
		t.Fatalf("unexpected descendant pids order: %v", desc)
	}
	if protBytes != 320*mb || descBytes != 9*gib+10*mb {
		t.Fatalf("unexpected byte split: prot=%v desc=%v", protBytes, descBytes)
	}
}
