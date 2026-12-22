package bootstrap

// 持续任务的 agent 执行接线：核心适配器位于 internal/core/intelligence/tasks/taskshost。

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks/taskshost"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

// b8Tasks：持续任务服务（main 里装好后赋值；复用会话时判断上一个任务是否结束）
var b8Tasks *tasks.Service

func newTaskCliHarness() taskshost.CliHarness {
	return taskshost.CliHarness{Orch: func() *harness.Orchestrator { return harnessOrch }}
}

// taskCliDeps：agent 执行者的依赖（worktree / git / 委派提示词与汇报格式复用 delegate）
func taskCliDeps(d *desktop.Service) tasks.CliDeps {
	return taskshost.BuildCliDeps(taskshost.DepsConfig{
		Harness:             newTaskCliHarness(),
		Desktop:             d,
		ResolvePreset:       taskPresetResolver,
		ExternalGitRepoBusy: externalGitRepoBusy,
		CloseStaleTabs:      closeStaleDelegatedTabs,
		TaskNotReusable:     taskNotReusable,
		Claims:              delegateClaims,
		Edits:               delegateEdits,
	})
}

func taskDirOk(d *desktop.Service, dir string) bool {
	return taskshost.DirOk(d, dir)
}

func taskApplyWorktree(d *desktop.Service) func(iso tasks.CliIsolation, files []string, title string) tasks.WorktreeApply {
	return func(iso tasks.CliIsolation, files []string, title string) tasks.WorktreeApply {
		return taskshost.ApplyWorktree(d, iso, files, title)
	}
}

// taskPresetResolver：档位 id → 当前档位的执行配置（执行、就绪快照与复用标识共用同一套解析）
func taskPresetResolver(presetID string) *tasks.CliPresetSpec {
	if svc := delegateSvc.Load(); svc != nil {
		return svc.ResolvePresetForTask(presetID)
	}
	return nil
}

func taskReuseKey(t tasks.Task, cwd string, spec *tasks.TaskRunSpec) string {
	return taskshost.ReuseKey(taskPresetResolver, t, cwd, spec)
}

// taskBusy：委派标签上一个任务还没结束（运行中、等验收、要返工……）
func taskBusy(id string) bool {
	if b8Tasks == nil {
		return true
	}
	rec := b8Tasks.Runtime.Get(id)
	return rec != nil && !retiredTaskStatus(rec.Task.Status)
}

// taskNotReusable：上一个任务还没结束，或者最终失败了（失败会话不再拿来复用给新任务）
func taskNotReusable(id string) bool {
	if b8Tasks == nil {
		return true
	}
	rec := b8Tasks.Runtime.Get(id)
	return rec != nil && (rec.Task.Status == tasks.StatusFailed || !retiredTaskStatus(rec.Task.Status))
}

func installedClis() []string {
	return taskshost.InstalledClis(newTaskCliHarness())
}
