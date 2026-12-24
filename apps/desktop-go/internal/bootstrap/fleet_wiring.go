package bootstrap

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/airouter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/agents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/fleet"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/codinghandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/local"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
)

// wireFleet：Agent 看板。标签从编排器取，任务从持续任务服务取，
// 标签 / 任务变化时推 fleet.changed。
// fleetSvc：看板服务（委派的同步路径问「内存是不是正紧张」，coding_wiring.go）
var fleetSvc atomic.Pointer[fleet.Service]

// delegateSvc：委派服务（调度策略调大上限后放行排队的委派）
var delegateSvc atomic.Pointer[delegate.Service]

// fleetHolding：内存守护正扣着新的 agent（看板还没装好时不扣）
func fleetHolding() bool {
	s := fleetSvc.Load()
	return s != nil && s.Holding()
}

func wireFleet(router *contract.Router, userData string, ts *tasks.Service, chats *airouter.Handlers, reg tools.Registry, bootReady func() bool, crashLoop bool) func() {
	o := harnessOrch
	// 调度策略：持续任务与委派的同时运行上限（装配时先设一次，之后换策略时马上再排一次队）
	var policyLive atomic.Bool
	s := fleet.New(fleet.Deps{
		SystemCPU: agents.SystemCPU,
		ApplyPolicy: func(p fleet.Policy) {
			// 0 = 「全速」不设个数上限（按 CPU 与内存放行，由内存守护的 Holding 扣着）
			n := p.MaxParallel
			if n == 0 {
				n = 1 << 30
			}
			delegate.SetMaxParallel(n)
			if ts != nil {
				ts.Runtime.SetMaxConcurrent(n)
			}
			if !policyLive.Load() {
				return
			}
			if ts != nil {
				go ts.Runtime.Tick()
			}
			if d := delegateSvc.Load(); d != nil {
				d.WakeSlots()
			}
		},
		SelfPid: os.Getpid(),
		// Mock CLI（演示 / 截图 / E2E）：只看 Nomi 自己的进程，本机真实在跑的 agent 不上看板
		OwnProcsOnly:   os.Getenv("NOMI_USE_MOCK_CLI") == "1",
		Cores:          runtime.NumCPU(),
		TotalMem:       func() float64 { return float64(local.TotalMem()) },
		ReadProcs:      func() *agents.ProcTable { return agents.ReadProcTable(usage.Platform()) },
		ReadProcsFresh: func() *agents.ProcTable { return agents.ReadProcTableFresh(usage.Platform()) },
		Tabs: func() []fleet.Tab {
			if o == nil {
				return nil
			}
			out := []fleet.Tab{}
			frozen := o.FrozenTabs()
			arr, _ := o.ListTabs().Get("tabs").([]any)
			for _, x := range arr {
				if t, ok := x.(*util.Obj); ok {
					ft := fleet.TabFromObj(t, o.TabPids, o.PendingPermissions, computerWaitingOf)
					if askBroker != nil && askBroker.WaitingTabs()[ft.ID] {
						ft.PendingQuestions = 1
					}
					if f, ok := frozen[ft.ID]; ok {
						ft.Paused = &fleet.Paused{By: f.By, At: f.At.UnixMilli()}
					}
					// 已完成卡片上的总结：没在跑的才取（第一次会读一次消息文件，之后在内存里）
					if ft.HasSession && ft.Status != "running" && ft.Status != "queued" {
						ft.Summary = o.LastReply(ft.ID)
					}
					out = append(out, ft)
				}
			}
			return out
		},
		Tasks: func() []tasks.Task {
			if ts == nil {
				return nil
			}
			return ts.Runtime.List()
		},
		// 看板暂停 / 继续后台 Nomi：和任务看板走同一个入口
		TaskCommand: func(id string, c tasks.Command) tasks.CmdResult {
			if ts == nil {
				return tasks.CmdResult{}
			}
			r, err := ts.Command(id, c)
			if err != nil {
				return tasks.CmdResult{}
			}
			return r
		},
		TaskSummary: func(id string) string {
			if ts == nil {
				return ""
			}
			rec := ts.Runtime.Get(id)
			if rec == nil {
				return ""
			}
			for i := len(rec.Attempts) - 1; i >= 0; i-- {
				if r := rec.Attempts[i].Result; r != nil && r.Summary != "" {
					return r.Summary
				}
			}
			return ""
		},
		ConversationOwns: func(t tasks.Task) bool { return ts != nil && ts.ConversationOwns(t) },
		Chats: func() []fleet.Chat {
			if chats == nil {
				return nil
			}
			waiting := map[string]bool{}
			if askBroker != nil {
				waiting = askBroker.WaitingConversations()
			}
			out := []fleet.Chat{}
			for _, c := range chats.ActiveChats() {
				out = append(out, fleet.Chat{ConversationID: c.ConversationID, StartedAt: c.StartedAt.UnixMilli(),
					WaitingUser: waiting[c.ConversationID]})
			}
			return out
		},
		External: func() ([]fleet.ExtSession, map[float64]string, map[float64]string) {
			ag := agentsSvc.Load()
			if ag == nil {
				return nil, nil, nil
			}
			return fleet.ExternalFromAgentState(ag.State()), ag.ProcCwds(), ag.ProcSessions()
		},
		Emit: func(st fleet.State) { router.Emit("fleet.changed", st) },
		// 只给用户手动关闭空闲的外部 agent 进程用（fleet.closeIdle）
		Kill: nodeproc.KillPid,
		// 内存守护：只动编排器里的标签（纳管的）
		Pressure:     agents.SystemMemory,
		SettingsPath: filepath.Join(userData, "fleet", "settings.json"),
		Freeze: func(id string, pids []int, by string) bool {
			if o == nil {
				return false
			}
			return o.FreezeTab(id, pids, by)
		},
		Thaw: func(id string) bool {
			if o == nil {
				return false
			}
			return o.ThawTab(id)
		},
		Foreground: func() string {
			if o == nil {
				return ""
			}
			return o.ForegroundTab()
		},
		ReclaimIdle: func() []string {
			var out []string
			if o != nil {
				out = append(out, o.ReclaimIdleNow()...)
			}
			if mc := worktreeMainchatRef.Load(); mc != nil {
				out = append(out, mc.ReclaimIdle(2*time.Minute)...)
			}
			return out
		},
		ReclaimIdleAggressive: func() []string {
			var out []string
			if o != nil {
				out = append(out, o.ReclaimIdleAggressive()...)
			}
			if mc := worktreeMainchatRef.Load(); mc != nil {
				out = append(out, mc.ReclaimIdle(30*time.Second)...)
			}
			return out
		},
		JobPids:          nodeproc.JobProcessIDs,
		ManagedUnits:     fleet.BuildExternalManagedUnits,
		AbortTabWithPids: func(id string, pids []int) bool { return o != nil && o.ForceAbortTab(id, pids) },
		TrimUnit: func(u fleet.ManagedUnit, descendantPids []int, r fleet.AbortReason) bool {
			steerMsg := fleet.FormatTrimSteerMessage(r)
			noticeMsg := fleet.FormatTrimNotice(r)
			if u.Kind == "tab" {
				return o != nil && o.TrimTab(u.ID, descendantPids, steerMsg)
			}
			if u.Kind == "mainchat" {
				if mc := worktreeMainchatRef.Load(); mc != nil {
					return mc.TrimMemoryDescendants(u.ID, descendantPids, steerMsg, noticeMsg)
				}
			}
			return false
		},
		AbortUnit: func(u fleet.ManagedUnit, pids []int, r fleet.AbortReason) bool {
			if u.Kind == "tab" {
				if o == nil {
					return false
				}
				canContinue := r.Code != "total_budget" && o.CanAutoContinueMemoryTab(u.ID)
				msg := fleet.FormatAbortMessage(u, r)
				if !canContinue && r.Code != "total_budget" {
					msg = fleet.FormatAbortExhaustedMessage(u, r)
				}
				aborted, wasRunningUserTab, abortMsgID := o.ForceAbortTabWithInfo(u.ID, pids, msg)
				if aborted && wasRunningUserTab && canContinue {
					o.ScheduleMemoryContinueTab(u.ID, abortMsgID, func(attempt, max int) string {
						return fleet.FormatMemoryContinuePrompt(attempt, max, r)
					}, fleetHolding)
				}
				return aborted
			}
			if u.Kind == "mainchat" {
				if mc := worktreeMainchatRef.Load(); mc != nil {
					canContinue := r.Code != "total_budget" && mc.CanAutoContinueMemory(u.ID)
					msg := fleet.FormatAbortMessage(u, r)
					if !canContinue && r.Code != "total_budget" {
						msg = fleet.FormatAbortExhaustedMessage(u, r)
					}
					ok, snap := mc.ForceAbortForMemoryWithSnapshot(u.ID, pids, msg)
					if ok && snap.WasActive && canContinue {
						mc.ScheduleMemoryContinue(u.ID, snap, func(attempt, max int) string {
							return fleet.FormatMemoryContinuePrompt(attempt, max, r)
						}, fleetHolding)
					}
					return ok
				}
			}
			killed := 0
			for _, pid := range pids {
				killed += nodeproc.ForceKillTree(pid)
			}
			return killed > 0
		},
		OnMemoryEvent: func(level, action string, detail map[string]any) {
			log.Printf("[fleet-mem] level=%s action=%s detail=%v", level, action, detail)
		},
		TabMemoryLimitBytes: func() float64 {
			return float64(procbox.ComputeCLIMemoryBytes(uint64(local.TotalMem()), os.Getenv("NOMI_CLI_MAX_MEMORY_MB")))
		},
		TotalMemoryBudgetBytes: func() float64 {
			return float64(procbox.ComputeTotalCLIMemoryBytes(uint64(local.TotalMem()), os.Getenv("NOMI_CLI_TOTAL_MEMORY_MB")))
		},
	})
	var offTasks func()
	if ts != nil {
		offTasks = ts.OnChange(func(string) { s.Changed() })
	}
	if chats != nil {
		chats.OnActiveChange(s.Changed)
	}
	if o != nil {
		o.Events().On("tabs", func(any) { s.Changed() })
	}
	setOnAgentsChanged(s.Changed)
	codinghandlers.RegisterFleet(router, func() codinghandlers.Fleet { return s })
	// 内存紧张时，agent 与后台 Nomi 的任务先排着；不再紧张时马上再排一次队
	if ts != nil {
		ts.Runtime.SetAdmit(func(t tasks.Task) bool {
			if bootReady != nil && !bootReady() {
				return false
			}
			return s.Admit(t)
		})
		ts.Runtime.SetHoldReason(s.HoldReason)
		s.SetOnRelease(func() { go ts.Runtime.Tick() })
	}
	// 给 Nomi 的看板工具：list_agents / pause_agent / resume_agent
	if reg != nil {
		for _, def := range igtools.WithDangerousUnset(s.Tools()) {
			reg.Register(def)
		}
	}
	if crashLoop {
		s.SetBootCrashLoopHold(true)
		log.Printf("[fleet-mem] %s", i18n.T("electron.common.fleet-crash-loop-hold"))
	}
	s.ApplyPolicy()
	policyLive.Store(true)
	fleetSvc.Store(s)
	s.Start()
	return func() {
		if offTasks != nil {
			offTasks()
		}
		s.Close()
	}
}
