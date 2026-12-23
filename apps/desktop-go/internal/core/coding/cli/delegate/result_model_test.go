package delegate

import (
	"testing"

	tasks "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/taskmodel"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestFinalizeAndResultFromTaskCarryModelInfo(t *testing.T) {
	e := newTaskEnv(t, util.NewObj("autoApprove", true), newFakeTasks())
	h := e.svc.d.Harness.(*fakeHarness)
	h.tabs = append(h.tabs, util.NewObj(
		"id", "tab-model-1",
		"backend", "codex",
		"lastServedRef", "provider/Tifa-6.1-sol",
		"reasoningEffort", "xhigh",
	))

	// 1. 同步 finalize：优先使用 turnModel，带出 responseModel 与 reasoningEffort
	task := &bgTask{
		o: util.NewObj(
			"taskId", "tab-model-1",
			"cli", "codex",
			"goal", "检查目录",
			"cwd", e.dir,
			"sourceCwd", e.dir,
			"startedAt", float64(1000),
			"turnModel", "provider/Tifa-6.1-sol",
			"responseModel", "tifa-6.1-sol-2026",
			"reasoningEffort", "high",
			"status", "running",
		),
	}
	res := e.svc.finalize(task, "done", "已完成检查", "", "", util.NewObj("model", "fallback-model"), "")
	if got := util.Str(res.Get("model")); got != "provider/Tifa-6.1-sol" {
		t.Fatalf("finalize model = %q, want provider/Tifa-6.1-sol", got)
	}
	if got := util.Str(res.Get("responseModel")); got != "tifa-6.1-sol-2026" {
		t.Fatalf("finalize responseModel = %q, want tifa-6.1-sol-2026", got)
	}
	if got := util.Str(res.Get("reasoningEffort")); got != "high" {
		t.Fatalf("finalize reasoningEffort = %q, want high", got)
	}

	// 2. 后台 resultFromTask：从快照读取 model 与 reasoningEffort，缺快照时从关联 tab 回退
	cli := "codex"
	tabID := "tab-model-1"
	snapModel := "provider/gpt-6.3-astra"
	snapEffort := "xhigh"
	rec := &tasks.Record{
		Task: tasks.Task{
			ID:       "task_m1",
			Status:   tasks.StatusDone,
			Goal:     "后台检查",
			Executor: tasks.ExecutorSpec{Kind: "cli", Cli: &cli},
			Origin:   tasks.Origin{CreatedAt: 1000},
		},
		Attempts: []tasks.Attempt{{
			ID:        "att_1",
			StartedAt: 1000,
			Snapshot:  tasks.ExecutionSnapshot{Model: &snapModel, ReasoningEffort: &snapEffort},
			Carrier:   &tasks.Carrier{TabID: &tabID},
			Result:    &tasks.AttemptResult{Summary: "ok"},
		}},
	}
	bgRes := e.svc.resultFromTask(rec)
	if got := util.Str(bgRes.Get("model")); got != snapModel {
		t.Fatalf("resultFromTask model = %q, want %q", got, snapModel)
	}
	if got := util.Str(bgRes.Get("reasoningEffort")); got != snapEffort {
		t.Fatalf("resultFromTask reasoningEffort = %q, want %q", got, snapEffort)
	}

	recFallback := &tasks.Record{
		Task: tasks.Task{
			ID:       "task_m2",
			Status:   tasks.StatusDone,
			Goal:     "后台回退检查",
			Executor: tasks.ExecutorSpec{Kind: "cli", Cli: &cli},
			Origin:   tasks.Origin{CreatedAt: 1000},
		},
		Attempts: []tasks.Attempt{{
			ID:        "att_1",
			StartedAt: 1000,
			Carrier:   &tasks.Carrier{TabID: &tabID},
			Result:    &tasks.AttemptResult{Summary: "ok"},
		}},
	}
	bgFallback := e.svc.resultFromTask(recFallback)
	if got := util.Str(bgFallback.Get("model")); got != "provider/Tifa-6.1-sol" {
		t.Fatalf("resultFromTask fallback model = %q, want provider/Tifa-6.1-sol", got)
	}
}
