# Bot 跨项目开发编排与桌面软件操作架构方案（Bot Orchestrator & Computer Use Spec · v1.1）

> **基线文档**：[Nomi Bot 平台第一期架构与实施方案](bot-platform-2.6.md) · [移动端 Bot 交互与控制面扩展设计](mobile-bot-interaction.md) · [浏览器 Agent Runtime 方案](../development/browser-agent-runtime.md) · [自动化与桌面能力](../features/automation.md)
>
> **状态**：**v1.1 设计定稿**（分两波交付：第一波先落地 **M1 + M2** 跨项目 Nomi/CLI 开发编排，第二波按 **M3a → M3b → M3c** 独立落地 Computer Use 本地软件操作）。
>
> **v1.1 审阅修订摘要**：在已有设计底座之上，吸收 UFO「CLI / API 优先、GUI 兜底」的混合执行思路、OpenAI / Anthropic「隔离运行 + 动作后回读核验 + 人工确认」安全原则，以及 OSWorld / Windows Agent Arena「按最终状态断言的可复现跨平台验收」与 Temporal「幂等收据 + 资源租约恢复（不重放非确定性事件流）」思想，完善以下核心约束：
>
> 1. **分波交付节奏**：第一波先落地 **M1 + M2（跨项目 Nomi / Coding CLI 开发编排）** 并完成端到端验收；第二波再按 **M3a（结构化无焦点操作 + 桌面租约仲裁）→ M3b（绑定观测 ID 的截图与坐标点击）→ M3c（跨平台隔离桌面无人值守）** 独立交付。
> 2. **Nomi 开发会话呈现与单向引用投影（方案 A）**：Bot 调用 `delegate_to_nomi` 开发项目时，关联会话**同时在主界面左侧对话列表（`convstore`）与任务看板（`tasks`）可见**（带 `Bot · <Bot 名称>` 来源标记）。编排状态以 `BotRun` 为唯一事实源，`convstore` 自治管理子会话消息流与 Studio 产物以保留用户随时点进插话接管能力，`BotRun` 仅持久化 `(runId, nodeId) -> (taskId, conversationId)` 引用指针；侧栏与任务看板上的 `Bot · <Bot 名称>` 状态徽标作为 `BotRun` 状态的只读投影渲染。不承诺展示模型完整内部 CoT 推理，标准可见轨迹固定展示**阶段进度（Phase）+ 工具调用与结果摘要 + `bot_plan`/`bot_decide` 决策摘要 + Studio 产物 / Worktree Diff**。
> 3. **写前锁定项目集与「联合审批、独立应用、统一状态」（方案 A）**：首次写入前由计划步先确定目标项目集合，**取消「单仓直写中途升级多仓」分支**；凡未绑定单项目、目标仓库 `>= 2`、或目标仓库存在脏改动 / 活跃写者，从第 1 次写操作起统一进 `bot-<runShortId>` 隔离 Worktree。完成自测后通过一张 `bot.multi_project_review` 联合审批卡一次批准，再**逐仓独立预检 `baseHead` 并独立应用落盘**，每仓独立维护状态（`isolated` → `prechecked` → `applied` | `conflict_preserved` | `aborted`），多仓汇总呈现统一聚合状态（`all_applied` / `partially_applied` / `aborted`）；单仓冲突不强行回滚已落盘的其它仓库，保留冲突仓 Worktree 供用户定位处理。
> 4. **底层 `ComputerPolicy` 策略对象 + 前端双开关**：底层 `CapabilityGrant` 持久化结构化 `ComputerPolicy`（`allowAx`、`allowPointer`、`allowedApps`、`requireIsolation`、`maxActionsPerStep`），前端「Bot 设置 → 手动对话能力」保持 **「操作本机应用（无焦点界面读写）」** 与 **「应用截图与鼠标坐标点击」** 两个简洁开关。
>
> **工程纪律**：严格遵守 `AGENTS.md` 与 `apps/desktop-go/internal/archguard/archguard_test.go` 分层约束——不新增 `internal/core` 顶层目录、非测试 Go 单文件 `< 1000` 行、强类型契约经 `node scripts/go-contract/gen.mjs` 生成、CSS Modules + `var(--cd-*)` 设计令牌、图标按钮不加原生 `title`、文案双语同步 `packages/i18n` 与 `apps/desktop-go/internal/core/i18n/locales` 且产品名统一走 `@nomi-ai/types` 的 `brand.appName`。

---

## 1. 现状根因与 `archguard` 代码落点映射

### 1.1 当前底座中的 5 个关键卡点

Nomi 内核已经具备多项目注册表（`core/projects`）、CLI / Nomi 委派（`coding/cli/delegate`）、自适应 Git Worktree 与 CoW 依赖挂载（`adaptive_worktree.go`）、工作区非侵入式检查点（`coding/shadowgit`）、带 `SnapshotID` + `RefInfo` 防顶替校验的 Computer Use 执行器（`workspace/computer`）与持久 Bot 引擎（`intelligence/bots`）。当前无法实现「Bot 驱动 Nomi 跨项目开发 + 操作本地软件」，主要卡在以下 5 处边界限制：

1. **工具开关互斥断层**：在 [`BotSettingsDrawer.tsx`](file:///d:/self_git/nomi-ai/packages/ai-chat/src/components/Bots/BotSettingsDrawer.tsx) 打开任意「手动对话能力」（如知识库搜索、内置浏览器）后，`capabilities.allowedTools` 变成非空列表；而 [`nodes_exec.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/intelligence/bots/nodes_exec.go) 在 `len(AllowedTools) > 0` 时直接以它覆盖全量工具列表，**导致工程读写与委派工具（`fs_*`、`workspace_run`、`delegate_to_cli`）被意外清空**。
2. **顶层 Bot 被禁调 `delegate_to_nomi` 且缺少不可伪造调用链**：[`service_dispatch.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate/service_dispatch.go) 只要检测到 `desktop.BackgroundFrom(c.sig) != nil` 就直接拒绝，把「顶层 Bot 总控」与「已被派出的后台 Nomi 子任务」混为一谈；同时 [`schema.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate/schema.go) 的 `delegate_to_nomi` 缺少 `projectId` / `cwd` / `background` 参数，`delegate_followup` 也尚不支持续聊 Nomi 会话。
3. **`delegate_to_cli` 与 `workspace_run` 单项目锁死**：[`service_exec.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate/service_exec.go) 只按 `c.ec.ProjectID` 取单一 `ws := b.WorkspaceOf(ctxProject)` 校验 `cwd`。即使 `BackgroundRun.ProjectIDs` 已授权全部登记项目，Bot 在同一轮向第二个项目传 `cwd` 仍会报 `cwd_outside_workspace`。
4. **Computer Use 缺少会话租约仲裁与像素观测绑定**：[`deskcomputer.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools/deskcomputer.go) 对 `desktop.BackgroundFrom(ctx) != nil` 一刀切拒绝；[`computer/service.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/workspace/computer/service.go) 目前仅有命令级短锁 `headed sync.Mutex`，缺少跨调用方的 `ComputerSessionBroker` 会话租约，像素坐标点击 `computer_click_xy` 也尚未绑定 `ObservationID`；[`computer_wiring.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/bootstrap/computer_wiring.go) 的 `stopComputer()` 也尚未联动中止活跃 Bot Run。
5. **跨项目状态与外部资源生命周期分散**：`WorkProgress` 尚未记录跨仓库 Worktree 状态机，缺少一张统一的 `bot_resource_leases` 资源登记表在崩溃恢复或取消时成批清理临时 Worktree、WebView、子任务与桌面会话租约。

### 1.2 模块落点映射

| 模块层级         | 精确路径                                                                                      | 职责与改动边界                                                                              |
| ---------------- | --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| Bot 引擎与账本   | `apps/desktop-go/internal/core/intelligence/bots/`                                            | 能力分组与 `ComputerPolicy`、跨仓状态 `WorkProgress`、`bot_resource_leases`、联合审批与节点 |
| 委派与隔离服务   | `apps/desktop-go/internal/core/coding/cli/delegate/`                                          | 不可伪造 `CallProvenance`、Nomi 多轮续聊、多项目路由、多仓独立预检应用与 Worktree 回收      |
| 持久化会话与任务 | `apps/desktop-go/internal/core/chat/convstore/`、`internal/core/intelligence/tasks/`          | 自治消息流 + `BotRun` 引用指针、只读 `Bot · <名称>` 投影徽标                                |
| 桌面执行与仲裁   | `apps/desktop-go/internal/core/workspace/computer/`                                           | `ComputerSessionBroker`、像素 `ObservationID` 校验、跨平台 `DesktopIsolationProvider` 接口  |
| 桌面工具与装配   | `apps/desktop-go/internal/ai/runtime/igtools/`、`apps/desktop-go/internal/bootstrap/`         | `workspace_run` 多项目授权路由、`WithBotComputer` 注入、`stopComputer` 联动 `CancelRun`     |
| 契约与类型生成   | `packages/contract/src/app/knowledge/botSchemas.ts`、`apps/desktop-go/internal/contract/gen/` | `CapabilityGrant` 新字段、联合审批与桌面接管类型，执行 `go-contract/gen.mjs` 生成           |
| 前端控制台与设置 | `packages/ai-chat/src/components/Bots/`、`packages/ai-chat/src/components/Sidebar/`           | 分组开关、双开关 UI、标准四元轨迹展示、联合 Diff 状态卡、桌面接管与紧急停止联动             |
| 手机端控制面     | `apps/desktop-go/internal/core/app/mobilecp/`                                                 | 只读同步多仓变更统计/测试摘要/应用状态与联合审批动作（不传源码全文）                        |

---

## 2. 整体拓扑与执行分层

```mermaid
flowchart TB
    User["用户（桌面工作台 / 配对手机）"]
    Bot["Bot 持久化总控 (intelligence/bots)<br/>PlaybookDAG · WorkProgress · Ledger · Blackboard · ResourceLeases"]
    Guard["安全与控制面<br/>CallProvenance · PermissionBroker · ComputerSessionBroker · 全局紧急停止"]

    subgraph Exec["四大受控执行面（UFO 混合路由：API/CLI 优先 → AX 次之 → 像素兜底）"]
        NomiSess["可见 Nomi 开发会话 (delegate_to_nomi)<br/>convstore 自治 + BotRun 单向引用投影"]
        CliSess["Coding Agent 会话 (delegate_to_cli)<br/>Claude Code / Codex / Gemini 标签"]
        MultiRepo["跨项目 Worktree 组<br/>写前锁项目集 · 逐仓独立应用 · 统一状态"]
        GuiRuntime["GUI 自动化与验收<br/>隐藏 WebView（已落地） + M3a/M3b/M3c Computer Use"]
    end

    User <-->|"手动触发 / 联合审批 / 插话接管"| Bot
    Bot --> Guard
    Guard --> NomiSess
    Guard --> CliSess
    Guard --> MultiRepo
    Guard --> GuiRuntime
```

> [!IMPORTANT]
> **安全与恢复总原则**：
>
> - **混合执行优先序**：遵循 UFO「API/CLI 优先、GUI 兜底」策略——凡是能用工程读写、`workspace_run`、应用 CLI / URI / 脚本完成的开发与验证动作，优先走结构化工具；只有无编程接口的 GUI 状态检查与交互才走浏览器 WebView 或无焦点 AX，像素坐标点击永远作为最后兜底。
> - **幂等恢复而非重放事件流**：本地桌面工具与 LLM 具有强非确定性，Nomi **不引入**重放完整历史事件流的机制；继续以 `bot_step_checkpoints` + `WorkProgress.Receipts` 幂等收据 + `bot_resource_leases` 资源登记表为核心，重启后只恢复安全元状态、回收孤儿租约并继续未完成步骤。
> - **外部/定时运行硬隔离**：`schedule`（定时）、`webhook` / `github` / `email`（外部触发）及携带 `TaintedFromExternal = true` 的运行**绝不自动获得**可见 Nomi 开发委派、个人工具或宿主机真实桌面控制权。

---

## 3. 能力授权模型重构（解耦个人能力与工程/委派能力）

### 3.1 `CapabilityGrant` 与 `ComputerPolicy` 结构演进

在 `apps/desktop-go/internal/core/intelligence/bots/types.go` 与 `packages/contract/src/app/knowledge/botSchemas.ts` 的 `CapabilityGrant` 中，将过去混合在 `allowedTools` 里的权限拆分为正交的能力组（保留旧配置零迁移兼容），并把 M3 桌面权限收口为结构化 `ComputerPolicy` 对象：

```go
type ComputerPolicy struct {
	AllowAx           bool     `json:"allowAx,omitempty"`
	AllowPointer      bool     `json:"allowPointer,omitempty"`
	AllowedApps       []string `json:"allowedApps,omitempty"`
	RequireIsolation  bool     `json:"requireIsolation,omitempty"`
	MaxActionsPerStep int      `json:"maxActionsPerStep,omitempty"`
}

type CapabilityGrant struct {
	ScheduledPage       string            `json:"scheduledPage,omitempty"`
	ProjectID           string            `json:"projectId,omitempty"`
	AllowedPaths        []string          `json:"allowedPaths,omitempty"`
	AllowedTools        []string          `json:"allowedTools,omitempty"`
	ProjectOps          *bool             `json:"projectOps,omitempty"`
	Delegation          *bool             `json:"delegation,omitempty"`
	Computer            *ComputerPolicy   `json:"computer,omitempty"`
	AllowedCustomAgents []string          `json:"allowedCustomAgents,omitempty"`
	Connections         []ConnectionGrant `json:"connections,omitempty"`
	SafeOutputs         []SafeOutputRule  `json:"safeOutputs,omitempty"`
}
```

- **`BotSettingsDrawer` 界面呈现**：虽然底层存储扩展性完整的 `ComputerPolicy` 对象（预留后续按应用白名单或步数预算收窄权限的能力），设置抽屉界面上只展示你拍板的两个简洁开关——**「操作本机应用（无焦点界面读写）」**（绑定 `computer.allowAx`）与 **「应用截图与鼠标坐标点击」**（绑定 `computer.allowPointer`）。

### 3.2 工具裁剪与防越权矩阵

| 开关分组（`BotSettingsDrawer`）           | 底层授权字段 / 工具集                                                                           | 需绑定/发现项目 | 手动干净运行（`manual && !Tainted`）      | 定时 / 外部 / 污点运行  |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------- | --------------- | ----------------------------------------- | ----------------------- |
| **工程读写与命令**（默认随项目）          | `projectOps`：`fs_*`、`workspace_run`、`nomi_list_projects`                                     | 是              | 按多项目边界放行，写/命令走确认           | 仅受限白名单 Paths      |
| **委派开发会话**（第一波 M1/M2）          | `delegation`：`delegate_to_nomi`、`delegate_to_cli`、`delegate_status/followup/stop`            | 是              | `CallProvenance` 放行 `0 -> 1`，走确认    | 禁止写项目委派          |
| **知识库 / 记忆 / 提醒 / 内置浏览器**     | `allowedTools`：`kb_search`、`memory_search`、`reminder_*`、`browser_*`                         | 否              | 显式 opt-in，互不挤压工程与委派工具       | 禁止                    |
| **新建 Office 文档**                      | `allowedTools`：`office_create`                                                                 | 是（主目录）    | 显式 opt-in，禁止覆盖原文件               | 禁止                    |
| **操作本机应用（无焦点界面读写）**（M3a） | `computer.allowAx`：`computer_status/list_apps/snapshot/click/type/set_value/press/scroll/wait` | 否              | 显式 opt-in，经 `SessionBroker` + 黑名单  | 仅 `M3c` 隔离提供者允许 |
| **应用截图与鼠标坐标点击**（M3b）         | `computer.allowPointer`：`computer_screenshot`、`computer_locate`、`computer_click_xy`          | 否              | 独立 opt-in，强确认 + 本地模型 + 观测绑定 | 仅 `M3c` 隔离提供者允许 |

> [!NOTE]
> 当工作流 DAG 中的 `Agent` 节点显式声明了 `cfg["tools"]` 时，节点级白名单仍作为**最小权限上界**生效（`allowed = grantTools ∩ nodeTools`），不会因全局开关被扩大。

---

## 4. 第一波 · M1 详细设计（Bot 驱动可见 Nomi 会话与 Coding CLI）

### 4.1 不可伪造的调用链上下文（`CallProvenance`）

替代单纯的整数计数，在 `apps/desktop-go/internal/core/coding/cli/delegate/` 与 `bots` 之间通过非导出 Go `context` key 传递不可变调用链上下文 `CallProvenance`（模型 JSON 参数无法修改或伪造）：

```go
type CallProvenance struct {
	RootKind          string   // "bot" | "chat" | "cli"
	BotID             string
	RunID             string
	NodeID            string
	Depth             int
	Tainted           bool
	AllowedProjectIDs []string // 每跳只减不增
}
```

- **单向约束规则**：
  - 顶层干净手动 Bot（`TriggerKind == "manual" && !TaintedFromExternal`）进入节点时注入 `Depth = 0`、`Tainted = false` 与已解析的 `AllowedProjectIDs`，允许调用 `delegate_to_nomi` 与 `delegate_to_cli`。
  - 向下派单到后台 Nomi 或 CLI 标签时，子上下文强制继承并收敛：`Depth = parent.Depth + 1`、`Tainted = parent.Tainted || subTainted`、`AllowedProjectIDs = parent.AllowedProjectIDs ∩ targetProject`。
  - `delegateToNomi` 检测到 `prov.Depth >= 1`、`prov.Tainted` 或 `c.ec.CallerTabID != ""` 时一律返回 `delegation_depth` 拒绝再派单，同时杜绝权限放大与污点逃逸。
  - 每次派单与 `followup` 前通过 `WithLiveBotGrant` 实时复核 Bot 是否仍启用且未撤回 `delegation` 授权。

### 4.2 `delegate_to_nomi` 与 `delegate_followup` 扩展

扩展 [`schema.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate/schema.go)（同步更新 `delegate` Schema 字面匹配单测）：

1. **`delegate_to_nomi` 新增可选参数**：
   - `projectId`（string，可选）：目标项目 ID，必须在 `CallProvenance.AllowedProjectIDs` 内；
   - `cwd`（string，可选）：目标工作目录，必须是已授权项目根目录或其子目录；
   - `background`（boolean，可选）：人工对话默认 `true`，**在 Bot 上下文中默认 `false`（同步等待本轮完成）**，同时支持 Bot 显式传 `true` 并发向多个项目扇出任务并用 `delegate_status` 汇聚。
   - **StepClock 挂起**：Bot 同步等待被委派会话执行期间，调用 `bots.PauseStepForUser(ctx)` 暂停单步短超时，父 Run 取消信号仍即时穿透。
2. **`delegate_followup` 支持 Nomi 会话**：
   - 返回值除 `taskId` 外同时返回持久会话标识 `conversationId`；
   - 当 `delegate_followup` 收到对应 Nomi 委派任务的 `taskId` 时，向同一 `conversationId` 追加新一轮消息继续执行（例如带着编译报错或浏览器验收失败摘要让原 Nomi 会话接着修复）。

### 4.3 `BotRun` 单向引用投影与可见轨迹契约（决策 2 · 方案 A）

1. **事实源分工（`BotRun` SSOT + `convstore` 自治消息流）**：
   - **编排事实源**：`BotRun` 与 `WorkProgress` 是任务生命周期、步骤进度、跨仓状态与审批的唯一事实源（SSOT）。`BotRun` 只持久化引用指针 `(runId, nodeId) -> (taskId, conversationId)`，不把整段对话历史反向抄进 `bots.db`。
   - **消息流与产物自治**：`delegate_to_nomi` 在 `convstore` 中建立真实会话并写入静态来源标识 `botOrigin: { botId, botName, runId, nodeId }` 与 `projectId`；消息收发、手动插话与 Studio 产物继续由 `convstore` 自治管理。
   - **只读 UI 投影**：主界面左侧对话列表与任务看板（`tasks`）上展示的 `Bot · <名称>` 运行态徽标（运行中 / 等审批 / 已完成）直接投影自 `BotRun` 实时状态；若用户在主界面点进该会话并主动发送消息，会话轮次互斥锁使后续 `delegate_followup` 排队或提示该会话已由用户人工接管，防止并发写乱上下文。
2. **标准四元轨迹契约**：
   - 不承诺展示模型完整内部 CoT 推理（兼容不透出或加密原始推理链的上游供应商）。
   - Bot 运行记录、X-Ray 面板与接管摘要统一以 **① 阶段进度（Phase）+ ② 工具调用与结果摘要 + ③ `bot_plan` / `bot_decide` 决策摘要 + ④ Studio 产物 / Worktree Diff** 作为标准可审计轨迹（模型若返回公开 thinking 块仅作为附加折叠内容，不作强依赖）。

### 4.4 轻量资源租约登记表（`bot_resource_leases`）

为确保长任务在异常退出、超时、取消或重启后不残留孤儿外部资源，在 `apps/desktop-go/internal/core/intelligence/bots/store.go` 新增一张轻量资源登记表 `bot_resource_leases`：

- **字段**：`(lease_id, run_id, node_id, resource_kind, resource_id, meta_json, acquired_at, released_at)`。
- **登记资源类型**：`webview`（后台浏览器页）、`worktree`（隔离工作树路径与分支）、`delegated_task`（派生 Nomi 任务）、`cli_tab`（派生 CLI 标签）、`computer_session`（桌面会话租约）。
- **回收闭环**：资源创建前先登记租约、正常释放后标记 `released_at`；当 `CancelRun`、`ResolveInbox` 中止、Run 超时或应用启动崩溃扫描发现终态/失租 Run 仍持有未释放租约时，按 `resource_kind` 分发给对应宿主管家（`browserwindow` / `delegate` / `computer.SessionBroker`）幂等回收。

---

## 5. 第一波 · M2 详细设计（跨 Project 协同修改、隔离 Worktree 事务组与联合审批）

### 5.1 多项目工作区路由解锁

改造 [`service_exec.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate/service_exec.go)、`delegateToNomi` 与 `igtools` 工程工具：

- **解析顺序**：显式 `projectId` > 显式 `cwd` 归属项目 > 上下文默认项目 `ec.ProjectID`。
- **实时项目校验**：结合 `CallProvenance.AllowedProjectIDs` 与 `core/projects` 实时目录校验，确认目标路径属于已授权项目且不在系统/敏感目录黑名单中。
- **`workspace_run` 与 `fs_*`**：允许 `workspace_run` 接收可选 `projectId` 或 `cwd`（必须落在 `AllowedProjectIDs` 任一合法根目录下），使 Bot 能在同一轮内先后进入仓库 A 跑 `go test ./...`、进入仓库 B 跑 `pnpm typecheck`。

### 5.2 写前锁定项目集与隔离 Worktree 组（决策 3 · 方案 A）

```mermaid
sequenceDiagram
    participant Bot as "Bot Run (bot-run123)"
    participant Plan as "写前项目集锁定"
    participant RepoA as "项目 A (backend)"
    participant RepoB as "项目 B (frontend)"
    participant HITL as "联合审批卡 (bot.multi_project_review)"

    Bot->>Plan: 首次写前声明目标项目集 [RepoA, RepoB]
    Plan->>RepoA: 创建 worktree bot-run123 + 登记 bot_resource_leases
    Plan->>RepoB: 创建 worktree bot-run123 + CoW 依赖 + 登记租约
    par 并行开发与验证
        Bot->>RepoA: Nomi / Codex 会话修改契约并跑单测
        Bot->>RepoB: Nomi / Claude 会话适配调用并跑 typecheck
    end
    Bot->>HITL: 汇总各仓变更文件数与测试结果
    alt 用户批准并应用
        HITL->>RepoA: 独立预检 baseHead -> 应用改动 (status = applied)
        HITL->>RepoB: 独立预检 baseHead -> 冲突则保留 worktree (status = conflict_preserved)
    else 按反馈继续 / 中止
        HITL-->>Bot: 保留隔离 worktree 续修，或一键销毁全部临时 worktree
    end
```

1. **写前锁定项目集（取消单仓直写中途升级多仓）**：
   - 在任何跨项目写入发生前，由 Bot 先通过计划步（`bot_plan` / 显式目标项目集声明）锁定本轮要改动的项目集合，并登记进 `WorkProgress`。
   - **隔离判定统一简洁**：只要本次目标项目集合 `>= 2` 个仓库、Bot 未绑定单项目、或目标 Git 仓库存在未提交改动 / 活跃写者（`ExternalBusy`），从**第 1 次写操作起统一使用 `bot-<runShortId>` 隔离 Worktree**（非 Git 目录走快照事务）。**不再保留**“首仓先原地直写、同轮中途再把首仓包装进跨仓事务”的混合状态机。
   - 若执行中模型临时尝试写入锁定集合之外的新项目，需先暂停交由用户确认扩展项目集或重新规划隔离，确保事务边界在写入前明确。

2. **每仓独立状态机与 `WorkProgress` 元数据**：
   ```go
   type ProjectWorktreeTx struct {
       ProjectID    string   `json:"projectId"`
       ProjectName  string   `json:"projectName"`
       RepoRoot     string   `json:"repoRoot"`
       Mode         string   `json:"mode"`   // "worktree" | "snapshot"
       Status       string   `json:"status"` // "isolated" | "prechecked" | "applied" | "conflict_preserved" | "aborted"
       BaseHead     string   `json:"baseHead,omitempty"`
       WorktreePath string   `json:"worktreePath,omitempty"`
       Branch       string   `json:"branch,omitempty"`
       ChangedFiles []string `json:"changedFiles,omitempty"`
       TestSummary  string   `json:"testSummary,omitempty"`
       Error        string   `json:"error,omitempty"`
   }
   ```

### 5.3 「联合审批、独立应用、统一状态」审批卡（`bot.multi_project_review`）

当跨项目开发自测完成后，Bot 生成 `TargetAction: "bot.multi_project_review"` 的 HITL 审批项：

- **`ImpactDiff` 结构**：包含每个项目的 `projectId`、`projectName`、`mode`、`status`、`changedFiles`（仅相对路径与增删统计）、`testSummary`，以及聚合状态 `aggregateStatus`（`pending` | `all_applied` | `partially_applied` | `aborted`）。
- **三种决议语义（无跨仓伪 2PC）**：
  - `approve`（批准并应用）：对每个处于 `isolated` 的仓库**独立执行**：预检主工作区 `HEAD` 与工作区干净度 → 未冲突则应用该仓改动并释放其 Worktree 租约（标记 `applied`）；若某个仓库在等待期间被用户改出冲突，**仅把该仓标为 `conflict_preserved` 并完整保留其 Worktree 与分支供人工处理，绝不强行补偿回滚其它已安全落盘的仓库**。整体汇总状态清晰展示为 `all_applied` 或 `partially_applied`。
  - `reject_with_feedback`（按反馈继续修）：保留所有项目 Worktree，将用户反馈写入 `WorkProgress`，Bot 调用 `delegate_followup` 在原 Worktree 内继续修正。
  - `abort`（中止并清理）：逐仓销毁所有临时 Worktree 并释放 `bot_resource_leases`，全部标为 `aborted`。
- **移动端适配（`mobilecp`）**：配对手机展示各仓改动文件数、测试结论、逐仓状态及聚合状态，支持发起 `approve` / `reject_with_feedback` / `abort`（不传输源码正文）。

### 5.4 DAG「项目开发节点」配置增强

在 `NodeAgent`（`apps/desktop-go/internal/core/intelligence/bots/nodes_agent.go`）与前端 `DagEditor` 节点属性面板增加两个可选字段：

- `projectId`：显式绑定目标项目（或留空使用 `{{vars.projectId}}` / 自动发现）；
- `driver`：`builtin`（内置 Agent 工具） | `nomi`（可见 Nomi 会话） | `claude` | `codex` | `gemini`。

---

## 6. 第二波（独立交付）· M3 详细设计（Computer Use 本地软件操作）

> [!IMPORTANT]
> **分三小步渐进落地**：M3 在 M1 + M2 验收完成后独立推进，并严格按 **M3a（结构化无焦点操作 + `ComputerSessionBroker`）→ M3b（绑定 `ObservationID` 的截图与坐标点击）→ M3c（跨平台 `DesktopIsolationProvider` 无人值守隔离桌面）** 顺序交付。

### 6.1 `ComputerPolicy` + 双开关 + UFO 混合路由

在 `BotSettingsDrawer` 的「手动对话能力」中展示两个独立开关，内核 Runner 通过非导出 context key 注入 `WithBotComputer(ctx, policy)`：

1. **M3a · 「操作本机应用（无焦点界面读写）」**（`computer.allowAx`）：
   - 开放 `computer_status`、`computer_list_apps`、`computer_snapshot`、`computer_click`、`computer_type`、`computer_set_value`、`computer_press`、`computer_scroll`、`computer_wait`。
   - 全程经 `agent-desktop` 无障碍树按 `@ref` 操作，**不移动真实鼠标、不抢系统键盘焦点**。
2. **M3b · 「应用截图与鼠标坐标点击」**（`computer.allowPointer`）：
   - 开放 `computer_screenshot`、`computer_locate`、`computer_click_xy`。
   - 每次截屏外发与物理点击走强制确认，并严格遵守「仅本地模型可读文件」策略。
3. **混合执行引导**：系统提示词与工具描述明确引导 Bot **优先使用文件工具 / `workspace_run` / 应用 CLI 或 URL 协议**；仅当目标软件无编程接口时使用 `M3a` 无障碍树操作；仅在自绘/Canvas 读不到元素时才请求 `M3b` 截图与坐标点击。

### 6.2 `ComputerSessionBroker`（桌面互斥仲裁器）

在 `apps/desktop-go/internal/core/workspace/computer/` 新增 `SessionBroker`，统一仲裁 **前台 Nomi 对话**、**CLI `nomi-computer` MCP** 与 **Bot Run** 之间的桌面控制权，并向 `bot_resource_leases` 登记 `computer_session` 租约：

- **两级租约模型**：
  - **共享无焦点租约（AX by `App/BundleID`）**：无焦点 `computer_snapshot` / `@ref` 操作按目标应用身份互斥（同一时间不允许两个任务同时操作同一个应用的界面，不同应用可并发或串行排队）。
  - **全局独占指针租约（Global Pointer Lock）**：任何 `computer_screenshot`（全屏）、`computer_locate` 与 `computer_click_xy` 必须申请宿主机全局独占租约，防止多个任务同时抢占鼠标或相互遮挡截图画面。
- **最高优先级抢占**：用户前台手工切入或全局紧急停止（`⌘⇧.` / `Ctrl+Shift+.` / 底部停止条）立即抢占并吊销正在进行的 Bot 桌面租约；[`computer_wiring.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/bootstrap/computer_wiring.go) 的 `stopComputer()` 同步调用 `Bots.Service.CancelRun` 中止活跃的桌面操作 Bot Run 并撤回待决确认卡。
- **硬黑名单复用**：密码管理器、钥匙串、银行支付类应用、用户禁止应用及 **Nomi 自身窗口**继续由 `computer/guard.go` 无条件硬拒绝，任何策略开关不可覆盖。

### 6.3 动作绑定 `ObservationID`、目标身份、前置条件与预期结果

基于现有的 `SnapshotID` + `RefInfo{App, BundleID, WindowID, Role, Name}` 与 `observe()` 动作后回读机制，补齐以下全动作验证契约：

1. **结构化动作（`M3a`）**：继续强校验 `@<ObservationID>:e<N>`、`BundleID` 与控件身份防顶替，动作后默认回读界面（`observe()`）对照预期状态；若仍出现目标漂移、系统权限弹窗或敏感输入字段（密码/验证码/支付），立即暂停转入人工接管。
2. **像素坐标点击（`M3b · computer_click_xy`）**：`computer_screenshot` 与 `computer_locate` 返回带有效期 `expiresAt` 的 `observationId`（绑定当时的前台应用身份 `bundleId`、窗口 `windowId` 与窗口边界矩形 `bounds`）。调用 `computer_click_xy` 必须携带该 `observationId`；执行前核验目标窗口仍在对应位置且未切换应用/未超时，否则直接返回 `STALE_OBSERVATION` 要求重新观测，**严禁盲点屏幕**。
3. **Bot 桌面人工接管（`bot.desktop_handoff`）**：遇到登录、2FA、系统权限授权弹窗或连续定位失败时，Bot 暂停并生成 `bot.desktop_handoff` 审批卡（`PauseStepForUser` 挂起计时，`BotRunsPanel` 显示实时阶段状态，仅落盘脱敏应用名）。用户处理完点继续后，Bot 必须重新执行 `computer_snapshot`（或新观测）核验界面结果，**绝不重放旧点击或旧输入**。

### 6.4 跨平台 `DesktopIsolationProvider` 与 M3c 无人值守边界

把现有 [`sandbox.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/core/workspace/computer/sandbox.go) 抽象为跨平台隔离提供者接口（不卡死 M3a/M3b 交付）：

```go
type IsolationCapabilities struct {
	Supported      bool
	Headless       bool
	SupportsPointer bool
	Reason         string
}

type DesktopIsolationProvider interface {
	Kind() string // "macos-vz" | "linux-xvfb" | "none"
	Capabilities(ctx context.Context) IsolationCapabilities
	List(ctx context.Context) ([]SandboxInfo, error)
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Exec(ctx context.Context, name string, args ...string) ([]byte, error)
}
```

- **定时 / 外部触发 Bot 准入铁律**：宿主机真实桌面（`RequireIsolation == false`）**永久禁止**定时或外部触发 Bot 运行；仅当宿主 `DesktopIsolationProvider.Capabilities().Supported == true` 且存在已就绪的隔离桌面环境时，设置页才允许为定时 Bot 开启沙箱桌面运行（`M3c`）。macOS 对接 `agent-desktop sandbox` VM，Linux 后续可扩展 Xvfb / 嵌套 Wayland 合成器提供者，Windows 如未提供轻量隔离环境则在设置页明确提示平台能力限制，不影响 M3a / M3b 正常使用。

---

## 7. 分波实施路线图与分层验证矩阵

### 7.1 交付里程碑

| 波次       | 阶段    | 核心交付项                                                                                                                                                                                                                                                                     | 关键回归与状态机测试                                                                                                                                                                |
| ---------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **第一波** | **M1**  | 1. 拆分 `CapabilityGrant`（`projectOps` / `delegation` / `allowedTools`），修复能力互斥<br>2. 不可伪造 `CallProvenance`、`delegate_to_nomi` 项目参数/同步等待/`followup`、`bot_resource_leases`<br>3. `BotRun` 引用指针 + `convstore` 自治 + `Bot · <名称>` 投影徽标与四元轨迹 | - 工具裁剪矩阵单测（个人开关不挤掉工程/委派，定时/污点零越权）<br>- `CallProvenance` 深度/交集收窄/不可伪造单测<br>- `bot_resource_leases` 取消与崩溃回收单测                       |
| **第一波** | **M2**  | 1. 多项目工作区路由（`delegate_to_cli` / `delegate_to_nomi` / `workspace_run` / `fs_*`）<br>2. 写前锁项目集 + `bot-<runShortId>` Worktree 组（无单仓升级混合分支）<br>3. `bot.multi_project_review`（联合审批、独立预检应用、统一聚合状态）与 DAG 节点增强                     | - 跨 2+ 仓库并行委派与各自单测验证<br>- 局部冲突故障注入（1 仓 `applied` + 1 仓 `conflict_preserved` -> `partially_applied`）<br>- `DagEditor`、`InboxPanel` 与 `mobilecp` 契约测试 |
| **第二波** | **M3a** | `ComputerPolicy.allowAx` 开关、`WithBotComputer`、`ComputerSessionBroker`（按应用互斥）与 `stopComputer()` 联动 `CancelRun`                                                                                                                                                    | - 准入矩阵（手动 Bot / 定时 / 污点）、AX 互斥抢占、紧急停止快捷键中止 Bot Run 测试                                                                                                  |
| **第二波** | **M3b** | `ComputerPolicy.allowPointer` 独立开关、`computer_click_xy` 绑定 `ObservationID` + 窗口几何/过期检验、`bot.desktop_handoff` 闭环                                                                                                                                               | - `ObservationID` 窗口切走/过期拒执行单测、`bot.desktop_handoff` 暂停挂起与重启不重放测试                                                                                           |
| **第二波** | **M3c** | `DesktopIsolationProvider` 跨平台接口、macOS `agent-desktop sandbox` 适配与定时 Bot 隔离沙箱准入                                                                                                                                                                               | - `Capabilities()` 降级提示测试、定时 Bot 未绑定活跃隔离桌面硬拒绝测试                                                                                                              |

### 7.2 分层验收体系

1. **第一层 · PR CI 确定性门禁（必跑，零真机依赖）**：
   - 全量 Go 单测与架构守卫（`go vet ./... && go test ./...`）、TS 契约生成检查（`node scripts/go-contract/gen.mjs --check`）、`vitest` 夹具测试（覆盖部分仓冲突状态机、租约恢复、`CallProvenance` 不可伪造、像素 `ObservationID` 失效）及全仓规范门禁：
     ```bash
     pnpm --filter @nomi-ai/contract build
     node scripts/go-contract/gen.mjs --check
     cd apps/desktop-go && go vet ./... && go test ./...
     pnpm typecheck && pnpm lint && pnpm format:check
     pnpm check:i18n && pnpm check:frontend && pnpm check:character-leak && pnpm changelog:check
     ```
2. **第二层 · 跨平台桌面真机端到端验收（`NOMI_TEST_DESKTOP_E2E=1`，借鉴 OSWorld / Windows Agent Arena）**：
   - 沿用现有 [`browser_eval_windows_test.go`](file:///d:/self_git/nomi-ai/apps/desktop-go/internal/shell/wailsshell/browser_eval_windows_test.go) 的环境变量门控，构建一组可复现本地夹具场景（双 Git 仓库联调、本地轻量测试应用、含登录/弹窗接管页），在 macOS、Windows 与 Linux（X11/Wayland）真机环境运行；
   - **按最终状态断言**（仓库文件 Diff、单测退出码、目标应用写入结果、Worktree 零残留与审计日志完整性），不依赖脆弱的像素坐标轨迹比对。
