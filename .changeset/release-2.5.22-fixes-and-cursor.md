---
'@nomi-ai/cli-catalog': patch
'@nomi-ai/contract': patch
'@nomi-ai/desktop-go': patch
'@nomi-ai/i18n': patch
'@nomi-ai/ui': patch
---

feat(chat,cli,ext,projects): 2.5.22 修复与体验升级（#506, #507, #525, #537-#541, Codex 图片附件）

- 修复托管 Codex（app-server）运行时拦截图片附件的问题，恢复原生 `localImage` 图片发送与临时文件清理
- 新增 Cursor Agent（ACP）内置执行端接入，屏蔽新版 Grok Build CLI 同名 `agent` 命令误识别（#506）
- 完善 #507 第三方模型选择器 `gateway === null` 边界判断
- 优化 MCP 扩展面板体验：拆出可搜索/筛选的工具详情弹窗、支持内联修改信任级别（免重连）与批量应用信任级别，去掉内嵌滚动陷阱（#525）
- 升级项目管理：支持创建/编辑一次多选文件夹（#537）、项目内规则（`AGENTS.md` 等）与项目级技能管理标签页（#538）、项目颜色标记与全界面透出（#539）
- 修复侧栏「已置顶」分区对比度与边框视觉问题（#540）
- 修复退出时系统托盘重建与关停队列竞争导致的 2.5s 假死/超时（#541），并异步合并托盘更新、保护关闭态 `InvokeSync` 与记录 Go 崩溃日志（`crash.log`）
- 修复 Windows 与 macOS Agents 安装/更新失败：支持带空格路径（如 `C:\Program Files\nodejs\npm.cmd`）与 `.exe`/`.bat` 自更新白名单、识别 Windows 全局 `.cmd` shim、注入非交互式 npm 环境变量、修复 `cursor` 安装目录识别并在超时后整组回收子进程树
