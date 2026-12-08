---
'@nomi-ai/desktop-go': patch
---

fix(chat): 托管主对话禁用子代理 / 工作流 / 后台任务工具，模型不再因派出子代理而整轮失败

托管 Claude 运行时对子代理与后台任务事件一律 fail closed，但模型（尤其非官方模型）在大任务上会主动调用 Task 等工具派出子代理，结果这一轮被 `subagent events unsupported` / `background work/hooks unsupported: task_started` 终止。现在启动时用 `--disallowedTools` 禁用 Task、Workflow、ListAgents、SendMessage、TaskStop 以及 Monitor、ScheduleWakeup、CronCreate / CronDelete / CronList，让模型直接用 Bash / Read 完成工作；MCP 工具只在没有桥接时继续整体禁用。
