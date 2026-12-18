# 浏览器 Agent Runtime 方案

## 结论

现有原生浏览器适合人工查看和接管，经过本轮改造后也可以承载后台 Agent 操作。浏览器页面保持为 Wails 的顶层原生 WebView，Bot 会话增加隐藏运行状态。用户工作区不再因为普通网页操作而切页，系统鼠标和键盘也不参与 DOM 操作。

后台运行遇到登录、验证码、扫码、文件选择、个人判断或敏感授权时，Bot 会在当前步骤暂停。界面收到接管事件后打开对应网页。用户完成处理并继续后，Bot 从原步骤继续，之前的点击、输入和提交不会重放。

## 两种运行模式

### 后台 Agent WebView

- 创建隐藏的原生 WebView。
- 页面加载、DOM 读取和受控点击通过 WebView 脚本执行。
- 页面是否显示与页面是否可操作分开管理。
- 不调用系统鼠标和键盘。
- 通过 browserWindow.assist 推送 opening、reading、acting、verifying 和 handoff 状态。
- 写操作仍经过现有确认、授权、审计和结果核验。

### 用户接管

- 只在登录、验证码、扫码、文件传输和敏感判断处打开侧栏页面。
- 接管事件带有任务对应的 URL 和请求标识。
- 用户点击继续或停止后，原任务继续等待或结束。
- 接管完成后不创建第二个任务，也不从头执行 Agent 节点。

## 当前代码边界

- `apps/desktop-go/internal/core/app/browserwindow` 管理会话、占用、后台页面和接管。
- `apps/desktop-go/internal/shell/browserwindow.go` 增加后台 WebView 能力接口。
- `apps/desktop-go/internal/shell/wailsshell` 在 Windows、macOS 和其它平台复用现有原生 WebView，仅改变显示策略。
- `apps/desktop-go/internal/ai/runtime/igtools/browser_page.js` 在 Agent 操作前短暂高亮目标模块，并返回控件的矩形信息。
- `packages/ai-chat/src/hooks/useBrowserAssist.ts` 只在接管时打开页面，后台 open 事件不会切换用户页面。
- `packages/contract/src/app/shell.ts` 为接管和 Agent 状态增加契约字段。

## 第二阶段已完成

- 后台 Bot 会话按运行实例隔离。多个后台 Bot 可以同时运行，各自拥有独立页面。
- 可见对话浏览器仍保留共享接管面的串行保护，避免聊天窗口之间互相覆盖。
- 后台会话携带运行 ID，运行面板可以显示打开、读取、执行、核对和等待用户等阶段。
- Bot 上下文取消后释放对应的后台 WebView，应用退出时也会统一关闭残留页面。
- 接管事件与运行 ID关联，用户可以从运行列表看到当前网页操作正在进行的任务。
- 工作进度保存经过校验和脱敏的公开入口 URL。应用重启或原生 WebView 丢失后，Bot 只会重开入口并重新读取页面，不会重放中断前的点击、输入、提交、上传或下载。
- 入口 URL 会清除账号密码、片段和常见的 token、auth、code、session、password、secret、key 等查询参数。不会保存页面正文、Cookie、表单值、密码或验证码。

## 当前状态

当前原生 WebView 后台执行、人工接管、任务隔离、取消清理以及应用重启后的等待中接管重建已经达到可联调状态。应用重启后，待处理的持久化 Bot Inbox 会通过 `RestoreHandoff` 重新构建隐藏页并在对话窗口连上后补发新的接管请求，且复用任务原有的 `tab` 键与脱敏后的公开入口地址（从不保存或恢复 Cookie、表单值、正文或旧请求标识）。用户从网页或 Bot 收件箱/配对手机处理后，运行从原节点继续并重新读取页面核验结果，旧操作不会重放。

Windows / macOS 原生子视图或子窗口当前仍需在对话窗口创建后再附着 WebView，未连接前待恢复接管会在 `browserwindow.Manager` 排队等待首连触发。Playwright 子进程执行器、跨平台真实窗口自动化测试与下载目录隔离仍属于后续工作。

## Web Agent 参考和集成判断

### Playwright

参考项目：[Microsoft Playwright](https://github.com/microsoft/playwright)

Playwright 适合作为后台浏览器执行器。它支持独立 BrowserContext、无头运行、页面生命周期管理和稳定的 DOM 操作。若后续需要跨站点隔离、下载目录、网络拦截和多页面编排，建议把 Playwright 作为可选的后台执行后端。

### Playwright MCP

参考项目：[microsoft/playwright-mcp](https://github.com/microsoft/playwright-mcp)

Playwright MCP 提供 Agent 友好的快照、元素引用、操作工具和持久化上下文思路。它适合借鉴工具接口和页面状态表示，也可以作为独立外部 Agent 驱动接入。当前不建议把 MCP 进程直接替换 Nomi 的 Go 工具层，因为权限、审计、人工接管和任务恢复仍应由 Nomi 内核掌握。

### agent-browser

参考项目：[vercel-labs/agent-browser](https://github.com/vercel-labs/agent-browser)

agent-browser 的快照、元素引用、守护进程和会话管理适合作为现有 browser_page.js 的设计参考。它适合在未来做一个 Node 侧浏览器执行器，Go 内核通过本地协议调用，视图继续只接收脱敏后的状态。

### Stagehand

参考项目：[browserbase/stagehand](https://github.com/browserbase/stagehand)

Stagehand 的 observe、act 和 extract 抽象适合处理结构变化较大的页面。它可以作为复杂页面的可选兜底，使用前仍应经过 Nomi 的 URL 守卫、敏感字段识别、审批和结果验证。模型驱动动作不应绕过现有安全边界。

### LangGraph

参考项目：[langchain-ai/langgraph](https://github.com/langchain-ai/langgraph)

LangGraph 更偏向任务编排、恢复和人工介入。Nomi 已经有 Go DAG、暂停恢复和移动审批链路，因此第一阶段没有必要再引入一套编排引擎。

## 推荐的后续路线

1. 保留当前原生 WebView，完成后台会话和用户接管闭环。
2. 用 Playwright 增加可选后台执行器，优先支持隔离上下文、下载、网络等待和多页面。
3. 借鉴 Playwright MCP 和 agent-browser 的快照与引用格式，统一现有页面读取结果。
4. 在复杂页面上评估 Stagehand 作为受控兜底。
5. 继续由 Nomi 内核负责授权、人工暂停、敏感字段、审计、恢复和取消。

## 验收标准

- Bot 自动读取和操作网页时，用户当前聊天页面不切换。
- Bot 操作不抢系统鼠标和键盘焦点。
- 普通页面操作完成后，Bot 能提供可读的阶段状态。
- 目标控件在用户可见时短暂闪烁，减少用户对操作位置的疑惑。
- 登录、验证码、扫码、文件选择和敏感授权会暂停并提示用户。
- 用户完成接管后从原步骤继续，旧操作不会重放。
- 页面关闭、应用重启、任务取消和用户拒绝都能释放后台 WebView。应用重启后只以安全公开入口和任务原有的 `tab` 键重建等待中的接管页面并生成新的请求标识，不恢复敏感查询参数、Cookie、表单值或旧页面正文。
- 定时 Bot 和外部触发 Bot 继续遵守写操作审批策略。
