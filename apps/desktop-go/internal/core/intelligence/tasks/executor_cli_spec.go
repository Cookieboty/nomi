package tasks

import "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/taskmodel"

// TaskRunSpec：一次执行实际用的 agent 与来源 / 账号 / 模型 / 思考深度
type TaskRunSpec = taskmodel.TaskRunSpec

// ResolveTaskRunSpec：转发至 core/foundation/taskmodel
func ResolveTaskRunSpec(resolve func(string) *CliPresetSpec, ex *ExecutorSpec) (TaskRunSpec, bool) {
	return taskmodel.ResolveTaskRunSpec(resolve, ex)
}

// ResolvePresetCli：按 presetId 解析对应 CLI 名称（tasks.Update 脱离档位时回填 cli 用）
func (e *cliExecutor) ResolvePresetCli(presetID string) string {
	if presetID == "" || e.d.ResolvePreset == nil {
		return ""
	}
	if ps := e.d.ResolvePreset(presetID); ps != nil {
		return ps.Cli
	}
	return ""
}
