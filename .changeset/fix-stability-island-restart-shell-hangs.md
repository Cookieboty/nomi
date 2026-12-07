---
'@nomi-ai/contract': patch
---

fix(desktop): prevent island freeze, restart deadlock, shell pipe hangs, and Windows console popups (#504, #505 / 稳定性与进程管理修复)

Fixes UI freezes after repeated Dynamic Island notifications, startup deadlocks when restarting after a hang, subagent/shell pipe hangs and races, Windows console window popups during tool execution, and swarm issues #504/#505. Also splits `acprt`/`codexrt` runtime files to satisfy `TestGoFileSizeLimits`.

修复多次弹出灵动岛后界面卡死、运行中卡死后重启停在启动屏、子任务执行 shell 时管道与 stdin 假死及并发竞态、Windows 执行工具弹出终端窗口，以及蜂群 #504/#505 问题，并拆分 `acprt`/`codexrt` 运行时文件满足架构文件行数上限。
