# 移动端 Bot 交互与控制面扩展设计（Mobile Bot Interaction）

> **基线文档**：[Nomi Bot 平台第一期架构与实施方案](bot-platform-2.6.md) · [手机控制面（mobile control plane）](mobile-control-plane.md)
>
> **状态**：设计定稿（待按 P0 / P1 / P2 分期实现）。
>
> **核心决策**：
>
> 1. 移动端底部导航由 3 栏升级为 **4 栏**（`会话 / Bots / 工作台 / 设置`），通过 `hello.methods` 能力探测向后兼容旧版桌面端。
> 2. **P0 即支持纯对话生成轻量级 Bot**（自然语言多轮澄清 + 语音输入 + 示例快捷词 → 预览草案 → 服务端构建规范 2 节点入门 Bot），同时严守移动控制面安全边界。

---

## 1. 设计背景与边界定位

### 1.1 现状缺口

桌面端已在 `2.6.x` 落地完整的有状态持久 Bot 体系：

- **内核引擎**：`apps/desktop-go/internal/core/intelligence/bots/` 实现了 `BotSpec`、`PlaybookDAG`、断点续跑（`bot_runs` / `bot_step_checkpoints`）、人工审批收件箱（`bot_hitl_inbox`）、死信队列（`bot_dlq`）、实体账本（`bot_ledger`）、共享黑板与多协议连接器。
- **桌面交互**：`packages/ai-chat/src/components/Bots/` 与 `apps/desktop-go/internal/core/knowledgehandlers/bot_dialogue.go` 实现了主侧栏 Bot 快捷入口（`SidebarBots`）、`BotChatPanel`（对话轮次与持久运行混合时间线、`auto` / `chat` / 指定任务流的多工作流对话路由、`InboxPanel` 行内审批）、`DagEditor`（X-Ray 透视与单步重放）及轻量 Bot 创建页（`BotCreateView`）。
- **移动端现状**：`apps/mobile` 与 `apps/desktop-go/internal/core/app/mobilecp/protocol.go`（`mobilecp.v1`）目前仅覆盖「会话 / Agents 看板 / 蜂群 / 持续任务 / 文件互传」，尚未接入任何 Bot 数据模型、RPC 方法、推送或界面。

### 1.2 移动端定位与能力边界

遵循 [手机控制面设计](mobile-control-plane.md) 的核心原则——**手机是电脑旁的遥控器与第二块屏，电脑是唯一真相源与执行宿主**。桌面端与移动端各自承担清晰的职责：

| 能力域               | 移动端职责（做深做顺）                                                                               | 桌面端专属（移动端不做）                                |
| -------------------- | ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| **Bot 发现与触发**   | Bot 列表、状态筛选、置顶待审批、手动触发/试跑、Bot 启停开关                                          | 模板库全量编排、跨目录权限策略配置                      |
| **轻量创建（P0）**   | **纯对话生成轻量级 Bot**（多轮对话/语音澄清 → 草案预览 → 创建 2 节点 `manual + llm` Bot）            | 复杂多节点 DAG 编排、外部连接器触发器绑定、多工作流附加 |
| **对话与路由**       | 混合时间线（`DialogueTurn` + `BotRun`）、`auto` 建议确认卡、模式/任务流切换、语音输入                | 工作流结构编辑（`BotWorkflowDialog`）                   |
| **人工审批（HITL）** | 钉底审批卡、污点警示、结构化参数预览与编辑、批准 / 带意见打回 / 中止、全局审批收件箱                 | `SafeOutputs` 白名单与预算护栏设置                      |
| **运行透视与运维**   | 移动端竖屏 X-Ray 步骤时间线、运行中取消、单步重放（P1）、DLQ 重放/忽略（P1）、实体账本只读检索（P1） | `@xyflow/react` 画布编辑、YAML 源码双向编辑             |
| **连接器与协作**     | 只读查看黑板状态与释放卡死租约（P2）                                                                 | Webhook/GitHub/Email 凭据创建与密钥轮换、删除 Bot       |

> [!IMPORTANT]
> **安全与防误操作红线**：
>
> - 移动端**永远不接触**连接器凭据（PAT / IMAP 密码 / Webhook Secret）与原始 `SafeOutputs` / `BudgetPolicy` 修改。
> - 移动端**不开放** `bots.delete`（防口袋误触销毁自动化与历史账本）及任意 `PlaybookDAG` JSON 提交。
> - 外部内容触发或消费过外部数据的 Run（`taintedFromExternal = true`）在手机审批卡上必须强制置顶警示，不允许快捷跳过核对。

---

## 2. 信息架构与四栏导航

### 2.1 导航拓扑

`HomeShell`（`apps/mobile/lib/ui/home_screen.dart`）由当前 3 栏升级为 **4 栏**，所有详情页、对话页、创建页、审批箱与运维页均以全屏推入（隐藏底部导航栏）：

```mermaid
flowchart TB
    subgraph Tabs["底部四栏导航 (HomeShell)"]
        T1["会话\nSessionsTab"]
        T2["Bots (红点角标)\nBotsTab"]
        T3["工作台\nWorkbenchTab"]
        T4["设置\nSettingsTab"]
    end

    T2 --> BCreate["BotQuickCreateScreen\n(P0 纯对话生成轻量 Bot)"]
    T2 --> BInbox["BotInboxScreen\n(全局 HITL 审批收件箱)"]
    T2 --> BChat["BotChatScreen\n(混合时间线 + 路由 + 钉底审批)"]
    T2 --> BBoards["BlackboardsScreen\n(P2 共享黑板监视)"]

    BCreate -->|"创建成功直达"| BChat
    BChat --> BTimeline["BotRunTimelineSheet\n(竖屏 X-Ray 检查点)"]
    BChat --> BDetail["BotDetailSheet\n(启停 / 触发器 / 任务流)"]
    BDetail --> BRuns["BotRunsScreen\n(运行历史)"]
    BDetail --> BDlq["BotDlqScreen\n(P1 死信队列)"]
    BDetail --> BLedger["BotLedgerScreen\n(P1 实体账本只读)"]
    BRuns --> BTimeline

    T3 -. "待处理横幅聚合\n(会话确认 + Bot 审批)" .-> BInbox
```

### 2.2 向后兼容与能力探测

- Flutter 端在收到 `hello` 响应后检查 `hello.methods` 是否包含 `bots.list`：
  - **支持 Bot**：底部显示 4 栏（`会话 / Bots / 工作台 / 设置`）。
  - **旧版桌面端**（无 `bots.list`）：自动降级为原 3 栏（`会话 / 工作台 / 设置`），不展示灰掉的空入口。
- **`Bots` 栏角标**：当存在待处理 HITL 审批（`inbox.length > 0`）或未处理死信（P1 起 `dlqOpenCount > 0`）时显示强调色圆点或数字徽标。

### 2.3 工作台联动与深链接路由

- **工作台待处理汇聚**：`WorkbenchTab` 顶部的 `_PendingApprovalsBanner` 同时统计「会话待确认数」与「Bot 待审批数」：
  - 仅有一类待办时，点击直接进入对应列表/收件箱；
  - 两类同时存在时，弹出紧凑的选择 Sheet（`会话待确认 (m)` / `Bot 待审批 (n)`），一步直达。
- **工作台快捷工具区**：在 `WorkbenchTab` 增加「Bot 审批收件箱」快捷入口卡片（有待审批时置前提示）。
- **深链接约定**：
  - `nomi-phone://needs-you`：保持推送零内容隐私规则；点击后由手机端检查当前待办，若仅有一个待审批 Bot Run（或单个待确认会话）则直达该页面，否则直达全局待办/收件箱。
  - `nomi-phone://bot/<botId>`：直达指定 Bot 的 `BotChatScreen`（供 App 内实时提示、iOS 灵动岛与 Android 通知快捷打开）。
  - `nomi-phone://bot-inbox`：直达 `BotInboxScreen`。

---

## 3. 核心页面与交互设计

视觉全面沿用 `apps/mobile/lib/ui/theme.dart` 的 `NomiColors` / `NomiType` / `Space` / `Radii` / `Motion` 令牌：浅色底 `#faf9f6` / 深色底 `#141414`，圆角 `20`（`Radii.lg`）浮卡配 `subtleShadow` / `cardBorder`，日落橙强调色 `#9d3f29` / `#f08a5d` 仅用于待审批警示、选中态、主按钮与发送键，不引入渐变背景。

### 3.1 Bots 一级列表页（`BotsTab`）

```text
┌───────────────────────────────────────┐
│ [● My-MacBook · 局域网]  🔍  📥(2)  ➕ │  <- DeviceCapsule + 搜索 + 全局审批箱 + 新建
├───────────────────────────────────────┤
│ [全部 5] [运行中 1] [待审批 2] [已停用]│  <- 状态筛选胶囊（对齐 SessionsTab）
├───────────────────────────────────────┤
│ ⚡ 等你审批 (2)              全部 >   │  <- 仅 inbox > 0 时置顶展示
│ ┌───────────────────────────────────┐ │
│ │ 🟠 GitHub 协作助手 · 2 分钟前      │ │
│ │ 拟在 #128 发表评论 · 含外部数据    │ │
│ │                 [ 查看并处理 → ]   │ │
│ └───────────────────────────────────┘ │
│                                       │
│ 我的 Bots                             │
│ ┌───────────────────────────────────┐ │
│ │ [头像●] 会议纪要助手         10:24 │ │  <- 头像右下角状态点：运行/审批/停用
│ │         手动 · 2 个任务流          │ │
│ │         已整理 3 条待办事项…       │ │
│ ├───────────────────────────────────┤ │
│ │ [头像]  GitHub 协作助手      09:00 │ │
│ │         GitHub 轮询 · 每日巡检     │ │
│ │         ⚠ 1 条待审批              │ │
│ └───────────────────────────────────┘ │
└───────────────────────────────────────┘
```

**交互细节**：

1. **顶栏操作**：左侧沿用 `DeviceCapsule`（点击切换已配对电脑/查看连接路径）；右侧依次为搜索切换（展开同 `SessionsTab` 胶囊搜索框，按名称/描述/触发类型实时过滤）、全局审批收件箱按钮（带未读数角标）、`➕` 创建轻量级 Bot。
2. **状态筛选胶囊**：`全部`、`运行中`、`待审批`、`失败`（含失败 Run 或未处理 DLQ）、`已停用`。
3. **防误触设计**：桌面 `BotsHubView` 卡片右上角放了启停 `Switch`，但手机单手竖屏滑动极易误碰。移动端列表行**不放直接切换开关**，将启停控制收进 `BotDetailSheet`；列表卡片点击直接进入 `BotChatScreen`。
4. **空状态**：
   - 未连接电脑：复用 `cannotReach` 离线提示卡片与缓存只读提示。
   - 电脑上暂无 Bot：展示简洁图标空状态、主按钮「对话创建第一个 Bot」，并附脚注说明「复杂多步骤流程与外部连接器可在电脑端 Bot 编排创建」。

---

### 3.2 P0 纯对话生成轻量级 Bot（`BotQuickCreateScreen`）

与桌面 `BotCreateView` 的「表单填写 + 展开高级配置」不同，手机小屏打字成本高，P0 采用**纯对话引导生成**体验：用户像聊天一样描述需求（支持语音听写），桌面 LLM 自动澄清或生成 Bot 草案，用户在消息流内确认预览卡即可创建并开始使用。

#### 界面线框

```text
┌───────────────────────────────────────┐
│ ←  对话创建 Bot            [跳过直接填]│  <- 左返回；右上角可选极简手动表单兜底
├───────────────────────────────────────┤
│        想让这个 Bot 帮你做什么？       │
│  说说它的用途、回复风格或常用场景     │
│                                       │
│  [✨ 会议纪要助手] [✨ 通用助理]      │  <- 快捷示例胶囊（对齐桌面 starter 示例）
│  [✨ 随身助教]     [✨ 今日计划助手]  │
│                                       │
│               每天帮我把零散笔记整理成 │  <- 用户自然语言描述（或语音转写）
│               三条重点和待办清单       │
│                                       │
│ [🤖] 没问题，我已经为你生成好草案：    │
│ ┌───────────────────────────────────┐ │
│ │ [头像 ▾]  笔记整理助手       [改名]│ │  <- Bot 草案预览卡（流内可微调）
│ │ 整理零散笔记为 3 条重点与待办清单  │ │
│ │ ▸ 角色设定与系统提示词（可展开编辑）│ │
│ │ ℹ 仅对话与手动触发 · 电脑端可扩展  │ │
│ │ [       创建并开始对话       ]    │ │  <- 实心强调色主按钮（直接 enabled=true）
│ └───────────────────────────────────┘ │
├───────────────────────────────────────┤
│ ┌──────────────────────────┬───┬────┐ │
│ │ 描述你想创建的 Bot…       │ 🎙 │ ➤  │ │  <- 胶囊输入 + 语音听写 + 发送
│ └──────────────────────────┴───┴────┘ │
└───────────────────────────────────────┘
```

#### 对话生成与确认流

```mermaid
sequenceDiagram
    actor User as 手机用户
    participant UI as BotQuickCreateScreen
    participant Relay as mobilecp.v1
    participant LLM as 桌面内核 (Complete)
    participant Store as bots.Service

    User->>UI: 点击快捷场景或发送/语音描述需求
    UI->>Relay: bots.draftFromChat(messages[], language)
    Relay->>LLM: 系统提示约束：返回追问 或 结构化草案 JSON
    alt 需求不明确（最多追问 1-2 轮）
        LLM-->>Relay: {reply: "focused question", draft: null}
        Relay-->>UI: 展示追问气泡，用户继续补充或直接点选建议
    else 信息足够生成草案
        LLM-->>Relay: {reply, draft: {name, description, systemPrompt, icon, starterPrompts, needsDesktopNote?}}
        Relay-->>UI: 流内渲染「Bot 草案预览卡」
    end
    User->>UI: 可选微调名称/头像/提示词，或继续对话修改草案
    User->>UI: 点击「创建并开始对话」
    UI->>Relay: bots.createSimple(name, description, systemPrompt, icon, modelRef?)
    Relay->>Store: 服务端构造标准 2 节点 starter DAG (manual -> llm) 并启用
    Store-->>Relay: 返回已脱敏 BotSummary
    Relay-->>UI: 关闭创建页，pushReplacement 进入 BotChatScreen
```

#### 关键约束与降级体验

1. **服务端安全构建（核心护栏）**：
   - 客户端只向 `bots.createSimple` 提交 `{name, description, systemPrompt, icon, modelRef?}`，**禁止传递原始 `PlaybookDAG`、`Triggers` 或 `CapabilityGrant`**。
   - Go 服务端按与桌面 `buildNewBotSpec` / `createStarterDag`（`packages/ai-chat/src/components/Bots/botDefaults.ts`）完全一致的规范拼装 2 节点入门图：
     - 节点 `n_trigger`（`type: "trigger"`, `config: { kind: "manual" }`）→ 边 `e_starter_1` → 节点 `n_reply`（`type: "llm"`, `config: { prompt: "{{ trigger.payload.message }}", system: systemPrompt, model?: modelRef }`）。
     - `enabled: true`，`capabilities` 保持最小空授权（不绑定任何外部连接器、不授权本地工作目录）。
   - 该结构天然满足桌面 `useBotDialogue.ts` 中的 `simple` 判定条件，在电脑端打开时也会以纯对话 Bot 形态无缝衔接、不强行弹出复杂路由栏。
2. **超出轻量能力的诚实降级**：
   - 若用户在对话中提到「监控 GitHub Issue」「收发邮件」「定时每天九点」「修改本地代码库」，`bots.draftFromChat` 提示词要求模型**诚实说明**：手机端先为其创建可随时对话使用的轻量版 Bot，同时在草案卡展示 `needsDesktopNote` 提示（「定时触发、外部连接器与代码工作流需在电脑端 Bot 编排中补充」），绝不编造虚假的自动化能力。
3. **快速模型选择**：草案预览卡支持可选点击「执行模型」（复用现有的 `sessions.modelCatalog` 列表），默认继承桌面默认对话模型，不强制用户选择。
4. **本地快捷示例兜底**：即使网络抖动或用户想 1 秒体验，点击顶栏或空态预设示例（如「通用助理」「会议纪要助手」「随身助教」「今日计划助手」）可直接预填首条草案，无需等待额外一轮对话即可点击创建。

---

### 3.3 Bot 对话与运行页（`BotChatScreen`）

复刻桌面 `BotChatPanel.tsx` 的双轨时间线与对话路由心智，并适配单手拇指操作热区：

```text
┌───────────────────────────────────────┐
│ ← [头像] GitHub 协作助手     🕒   ⓘ   │  <- 顶栏：运行历史 + Bot 详情
│          运行中 · 第 2 / 4 步         │
├───────────────────────────────────────┤
│   ── ⏰ 定时触发 · 今日 09:00 ──      │  <- 后台触发 Run 的轻量事件分隔条
│ [头像] 今日共新增 4 条 Issue，其中…   │
│        主流程 · 3 步 · 4.2s  [详情 >] │  <- 点击弹出竖屏 X-Ray 步骤时间线
│                                       │
│               帮我看看 #128 怎么修    │  <- 用户气泡（右对齐浅强调底）
│ [头像] 这个问题与连接器超时有关，需要 │  <- auto 模式下先答疑不擅自跑流
│        我启动「代码修复」任务流吗？   │
│        ┌───────────────────────────┐  │
│        │ ▶ 运行「代码修复」        │  │  <- 仅最新轮次可点击确认执行
│        └───────────────────────────┘  │
├═══════════════════════════════════════┤
│ 🟠 需要你批准 · GitHub 评论    1 / 2  │  <- 【钉底 HITL 审批卡】
│ ⚠ 含外部数据，请核对目标与参数        │
│ 仓库：nomi-ai · 动作：github.comment  │
│ 预览：修复了 IMAP 超时…   [改参数 >] │
│ [  打回…  ]     [    批准执行    ]    │
├───────────────────────────────────────┤
│ [✨ 自动识别 ▾]  [▶ 运行任务] [✨ 示例]│  <- 路由条（仅 routing=true 显示）
│ ┌──────────────────────────┬───┬────┐ │
│ │ 给 GitHub 协作助手发消息… │ 🎙 │ ➤  │ │  <- 选中任务流后发送键变为 ▶
│ └──────────────────────────┴───┴────┘ │
└───────────────────────────────────────┘
```

**交互规则**：

1. **统一时间线**：按时间戳升序混排 `DialogueTurn`（轻量对话/路由建议）与 `BotRun`（实际执行记录），与桌面 `BotChatPanel` 一致。
   - **手动触发 Run**：渲染用户消息气泡 + Bot 回复（全宽无气泡 Markdown，复用 `apps/mobile/lib/ui/markdown.dart`）。
   - **后台/事件触发 Run**（`schedule` / `github` / `email` / `webhook` / `blackboard_watch` / `bot_event`）：无用户气泡，顶部渲染一行居中浅灰胶囊「触发来源图标 + 来源名称 + 时间」，清晰区分「你问的」和「电脑后台自动跑出来的」。
2. **对话路由控制条（`routeBar`）**：
   - 当 Bot 为 2 节点入门图且无附加 `workflows`（`routing == false`）时**隐藏路由条**，界面与普通对话完全一致。
   - 当 `routing == true` 时，在输入框上方展示横向轻胶囊条：
     - **模式胶囊**：显示当前模式（`自动识别` / `仅聊天` / 已选任务流名）。点击弹出 **BottomSheet** 列表，每个任务流展示名称 + 适用场景描述（`description`）。
     - **快捷运行（`▶ 运行任务`）**：若当前已选中任务流或仅有 1 个任务流，用输入框草稿（可空）直接触发；若有多个任务流则弹出任务流选择 Sheet 一键触发。
     - **示例预览（`✨ 示例`，P1）**：调用 `bots.example` 展示「输入示例 + 预期结果」只读预览卡，带「填入输入框」按钮（对齐 `BotChatExample.tsx`）。
   - 选中具体任务流时，发送图标切换为实心 `▶`（对齐桌面 `IconPlayerPlay`），提示语切换为「输入任务内容，发送后运行工作流…」。
3. **运行状态与异常反馈**：
   - **运行中（`queued` / `running`）**：流底部展示脉冲圆点 + 当前运行状态/步骤提示 +「中止」按钮。
   - **批处理/防抖缓冲**：当 `schedulePolicy.mode` 为 `batch` 或 `reactive` 且发送后暂未生成 Run 时，在输入区上方显示柔和提示条「消息已加入队列，等待合并处理」。
   - **Bot 已停用**：隐藏/禁用输入动作，显示「Bot 尚未启用」提示条与「立即启用」按钮（若触发 `enable-blocked-missing-connector` 错误，引导前往电脑端绑定连接器）。
   - **运行失败 / 取消**：失败卡片展示精炼错误信息；对手动触发的 Run 提供「编辑后重试」（将原输入回填至输入框）；若为模型/连接器/权限配置问题，明确提示「请在电脑端检查设置或工作流」。

---

### 3.4 钉底 HITL 审批交互与全局审批收件箱

桌面 `InboxPanel.tsx` 直接平铺 JSON 文本框与 4 个按钮，手机端拆分为「**钉底摘要卡 + 按需弹层**」：

1. **钉底审批卡（`BotApprovalCard`）**：
   - 固定悬浮于 `BotChatScreen` 输入框上方（沿用 `SessionScreen`「审批卡钉在输入框上方」原则），一次专注一张卡片；有多条待审批时右上角展示 `1 / n` 与左右切换箭头，或点「全部」跳转 `BotInboxScreen`。
   - **并行审批与稳定选择**：同批次全部待审批项处理完，本轮才继续；按 `item.id` 保持选中项，列表重排不切换，选中项移除后稳定回退。通知目标稍后到达时首次选中，用户手动翻页后取消待定位。
   - **污点强制警示**：当 `provenance.tainted == true` 时，橙黄色警示条固定显示在标题下方，提示「此操作使用了外部数据，请核对目标与参数」。
   - **人类可读的拟执行摘要**：优先解析结构化 `impactDiff` 为键值摘要（如 `github.comment` 展示仓库/编号/正文摘要；`email.send` 展示收件人/主题/正文预览；`webhook.send` 展示目标 URL/方法），其余情况展示 `provenance.summary` 与折叠的 JSON 预览。
   - **只读完整详情**：「查看全部」打开可滚动、可选中文本的详情弹层，完整展示手机收到的摘要、`impactDiff` 与审批元信息，不受卡片预览行数限制；服务端裁剪的投影仍不代表完整原参数。
   - **三档动作分层**：
     - **主操作行（两个等宽按钮）**：左「打回…」（描边，打开打回意见 Sheet，支持快捷短语与语音输入，提交 `reject_with_feedback`）；右「批准执行」（实心日落橙，提交 `approve`；若用户修改过参数则变为「按修改批准」，提交 `edit_payload`）。
     - **次级动作「查看 / 修改参数」**：点击打开参数编辑 **BottomSheet**。优先展示表单字段编辑器（带「切换原始 JSON」与「恢复原值」），提交前按桌面同款规则校验：**不得删除原有参数字段**（防止内核合并修改时静默保留旧值）。`impactDiffClipped == true` 时禁用编辑并提示到桌面端编辑，不得将裁剪投影作为完整参数回填。
     - **危险动作「中止此次运行」**：收入卡片右上角 `⋮` 菜单，点击后弹出二次确认弹窗再提交 `abort`，防止单手误触终止整条工作流。
2. **全局 HITL 审批收件箱（`BotInboxScreen`）**：
   - 聚合所有 Bot 的待审批项，每张卡片标注所属 `Bot 名称 + 触发来源 + 时间`，支持在列表内直接展开处理或跳转对应 `BotChatScreen`。

---

### 3.5 移动端 X-Ray 步骤时间线（`BotRunTimelineSheet`）

手机窄屏不移植 `@xyflow/react` 节点画布，改用**垂直步骤时间线 BottomSheet**（高度 85% 可拖拽，或推入全屏二级页）：

- **顶部 Run 概览**：Bot 名称、工作流名、状态徽章（运行中 / 等待审批 / 已完成 / 失败 / 已取消 / 已进死信）、触发来源、污点标识、总耗时、总 Token；运行中顶部提供「中止运行」按钮。
- **垂直时间线**：按执行顺序排列 `StepCheckpoint` 节点：
  - 左侧轨道：节点类型图标（12 类标准节点映射 Material rounded 图标）+ 状态色圆点（成功绿 / 运行中脉冲橙 / 等待审批橙 / 失败红 / 跳过灰）。
  - 主行信息：节点名称（`label`）、节点类型标签、耗时（ms）、Token 数。
  - 点击展开详情：`命中端口`、`步骤输入`、`步骤输出`、`错误信息`（等宽字体区块，带一键复制）。
  - **单步重放（P1）**：对已结束 Run 的任意已完成/失败步骤，底部展示「从此处重放」按钮（带确认弹窗），调用 `bots.replayStep` 生成新 Run 并刷新时间线。

---

### 3.6 Bot 详情抽屉与运维子页

点击 `BotChatScreen` 右上角 `ⓘ` 弹出 `BotDetailSheet`（对应桌面 `BotSettingsDrawer.tsx` 的移动端精简版）：

- **身份与启停**：大尺寸 `BotAvatar`、Bot 名称、描述、**启用/停用 Switch**（服务端校验外部触发器是否已绑定连接器，未绑定则返回结构化错误并在界面提示原因）。
- **只读运行摘要**：调度模式（`serial / concurrent / batch / reactive`）、已配置的触发器列表（图标 + 描述，如 `定时 · 每 60 分钟` / `GitHub · 轮询`）、附加任务流列表（点击右侧 `▶` 可直接试跑对应工作流）。
- **只读运行基座**：仅在 `BotSummaryView.runtime` 有效时展示 Nomi / CLI 及非空的模型、模型引用、CLI、来源、账号 ID、推理强度；缺失时省略该分组，不推断默认基座。
- **运维入口分组（`GroupedSection`）**：
  - `运行历史` → `BotRunsScreen`（按全部/运行中/失败筛选，点击任一 Run 打开 `BotRunTimelineSheet`）。
  - `失败任务 (DLQ)`（P1，有未处理项时带红色数字）→ `BotDlqScreen`（查看失败节点、错误码、重试次数与载荷预览；支持编辑 JSON 载荷后「重放此任务」或「归档忽略」）。
  - `实体账本 (Ledger)`（P1）→ `BotLedgerScreen`（关键词搜索 + 状态筛选的只读条目列表，查看 `entityKey / status / title / version / data`）。
- **底部脚注**：明确提示「编辑工作流节点、配置连接器凭据或删除 Bot 请前往电脑端」。

---

## 4. 跨端实时同步、推送、头像与离线策略

### 4.1 增量推送替代轮询

桌面 `BotChatPanel.tsx` 当前通过 1.5 秒定时轮询 `getRunDetail` 更新运行态；移动端受蜂窝流量与电量约束，**不在列表与闲置页做高频轮询**，改为在现有已鉴权 `mobilecp.v1` WebSocket 上推送轻量事件：

- `bots.changed`：Bot 列表增删改、启停状态变化（触发刷新或局部更新摘要）。
- `bots.runUpdated`：携带 `{botId, runId, status, workflowId, currentNodeId?, currentNodeLabel?, updatedAt}`，驱动列表状态点与 `BotChatScreen` 进度行实时刷新，仅在用户停留在 `BotChatScreen` / `BotRunTimelineSheet` 时按需调用 `bots.runDetail`。
- `bots.inboxChanged`：携带 `{pendingCount, botId, itemId?}`，实时驱动底栏红点、置顶待审批与钉底审批卡。
- `bots.dlqChanged`（P1）：携带 `{openCount, botId}`，更新红点与运维页。

### 4.2 后台推送（ntfy）与系统实时活动

- **ntfy 零内容推送**：沿用 `apps/desktop-go/internal/core/app/mobilecp/push.go` 的隐私铁律。当 `bots.Service` 新增状态为 `pending` 的 HITL 审批项时，通过后挂钩调用 `mobilecp.Service` 推送 `PushApproval`（「有操作在等你批准」，Click = `nomi-phone://needs-you`），**不附带任何 Bot 名称、收件人、仓库或正文内容**，遵守全局 5 秒节流。
- **App 内提醒与灵动岛**：复用 `LiveActivityController`（`apps/mobile/lib/platform/live_activity.dart`）与 `NomiApp` 的 `ReminderNotice` 流：
  - 手机端支持 `session.reminder.kind ∈ {approval, turnDone, botFailure}`；`botFailure` 可仅带 `botId` / `itemId`，无需 `sessionId`。
  - App 在前台时，收到提醒弹出 SnackBar「查看」；Bot 提醒跳转对应 Bot，并按 `itemId` 定位审批项或失败任务（DLQ），条目已不存在时仍打开该 Bot。
  - App 在后台时，系统通知按 `(sessionId, kind, botId, itemId)` 在 5 秒内去重，保留不同 Bot、条目和提醒类型；点击携带 `kind` / `itemId` 路由到对应 Bot。
  - App 退后台或保活开启时，将 Bot 运行中数与待审批数并入灵动岛 / Android Live Updates 聚合快照。

### 4.3 Bot 头像跨端一致性与帧大小控制

桌面 `packages/ai-chat/src/components/Bots/BotAvatar.tsx` 共有 5 类头像格式，移动端按下表映射：

| 桌面 `icon` 格式                     | 移动端渲染策略                                                                                                                                                                                                               | 协议帧保护                |
| ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- |
| `sprite:<c>:<s >`（或空值回退）      | Flutter `CustomPainter` 精确复刻 `BOT_AVATAR_PALETTE`（6 色）× `BOT_AVATAR_SHAPES`（6 条 SVG Path）与双眼表情                                                                                                                | 仅传短字符串（< 20 字节） |
| `nomi:<n>` / 品牌图标                | 复用 `apps/mobile/lib/ui/brand_svgs.dart` 与奶油底 `#FCEFE1`                                                                                                                                                                 | 仅传短字符串              |
| `clay:<id>` / `pets:<id>`            | 打包桌面同款静态图集 `clay.webp` / `pets.png` 至 `apps/mobile/assets/bots/` 按裁切框显示                                                                                                                                     | 仅传预设 ID               |
| `data:image/...`（用户上传自定义图） | **`bots.list` 严禁内联大体积 base64**（防触及 `mobilecp.v1` `256 KiB` 单帧上限）。列表仅返回 `avatarKind: "custom"` + `avatarHash`，移动端优先回退显示确定性 `sprite`，P1 可选通过 `bots.avatarGet` 按需拉取缩略图并本地缓存 | 单帧安全                  |

### 4.4 离线只读降级

- 在 `apps/mobile/lib/core/` 增加轻量持久化缓存：保存最近一次在线同步的 `BotSummary[]` 与最近打开过的若干 Bot 时间线快照（仅存脱敏摘要，不存任何凭据）。
- 断线时（`Phase.offline`）：所有展示页展示「离线 · 电脑要开着（只读缓存）」状态条；发送对话、触发运行、批准/打回、启停切换、重放按钮全部置灰禁用并提示需连回电脑。

---

## 5. `mobilecp.v1` 协议规范与架构落点

### 5.1 新增白名单 RPC 方法与事件

所有方法均归入 `apps/desktop-go/internal/core/app/mobilecp/protocol.go` 白名单并经设备 token 鉴权，错误码复用 `BAD_INPUT` / `UNAUTHORIZED` / `FORBIDDEN` / `NOT_FOUND` / `UNAVAILABLE` / `INTERNAL`。

#### 展示 DTO 的可选字段

- **`BotSummaryView.runtime`**：`bots.list` 的 Bot 摘要（下表记为 `BotSummary`）可带只读运行摘要对象：`kind ∈ {nomi, cli}`，以及可选字符串字段 `modelRef`、`cli`、`source`、`accountId`、`model`、`reasoningEffort`。对象缺失或 `kind` 缺失 / 未知时省略整个摘要；只下发展示字段，不下发密钥或其他凭据。
- **`BotInboxItemView.impactDiffClipped`**：审批 DTO（下表记为 `BotInboxItem`）的可选布尔值，缺失视为 `false`；`true` 表示 `impactDiff` 是服务端裁剪投影，手机端不得作为完整可编辑参数回填，须禁用编辑并提示到桌面端编辑。

#### P0（核心闭环 + 纯对话轻量创建）

| 方法 / 事件          | 方向    | 入参 / 载荷要点                                        | 返回 / 推送要点                                                                                        | 安全与校验约束                                                                                                                     |
| -------------------- | ------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- |
| `bots.list`          | Req/Res | `{}`                                                   | `{bots: BotSummary[], pendingInboxCount, openDlqCount}`                                                | 不返回节点详细 Prompt/环境变量/连接器配置，仅返回展示摘要、触发类型列表、工作流列表（`id/name/description`）及状态计数             |
| `bots.timeline`      | Req/Res | `{botId, limit?}`                                      | `{bot: BotSummary, routing, dialogue: DialogueTurn[], runs: BotRunSummary[], inbox: BotInboxItem[]}`   | `limit` 上限受控（默认 50，防超 `256 KiB` 帧限制），超长文本截断并标记 `truncated`                                                 |
| `bots.chat`          | Req/Res | `{botId, message, chatOnly?}`                          | `{turn: DialogueTurn}`                                                                                 | 复用 `answerBot` 逻辑；Bot 未启用返回 `BAD_INPUT` / `FORBIDDEN`；仅做对话与建议工作流，不直接执行外部动作                          |
| `bots.trigger`       | Req/Res | `{botId, message?, workflowId?}`                       | `{run?: BotRunSummary, buffered?: bool}`                                                               | 手动触发运行；`batch`/`reactive` 进缓冲时返回 `buffered: true`                                                                     |
| `bots.cancelRun`     | Req/Res | `{runId}`                                              | `{cancelled: bool}`                                                                                    | 仅允许取消处于 `queued` / `running` 的 Run                                                                                         |
| `bots.runDetail`     | Req/Res | `{runId}`                                              | `{run: BotRunSummary, checkpoints: StepCheckpointSummary[]}`                                           | 检查点 `inputJson` / `outputJson` 单字段做长度截断保护，避免单帧超 256 KiB                                                         |
| `bots.inboxList`     | Req/Res | `{botId?}`                                             | `{items: BotInboxItem[]}`                                                                              | 列出状态为 `pending` 的 HITL 审批项，含 `provenance`、`impactDiff`、`allowedActions`                                               |
| `bots.resolveInbox`  | Req/Res | `{id, action, feedback?, payload?}`                    | `{item: BotInboxItem}`                                                                                 | 严格校验 `action ∈ {approve, reject_with_feedback, edit_payload, abort}` 且在 `allowedActions` 内；`edit_payload` 禁止遗漏原参数键 |
| `bots.setEnabled`    | Req/Res | `{botId, enabled}`                                     | `{enabled: bool}`                                                                                      | 启用前服务端校验是否存在未绑定连接器的外部触发器，缺连接器返回 `BAD_INPUT`                                                         |
| `bots.draftFromChat` | Req/Res | `{messages: [{role, content}], language?}`             | `{reply, ready, draft?: {name, description, systemPrompt, icon, starterPrompts[], needsDesktopNote?}}` | 限制历史轮次（最多 10 轮）与输入长度；引导词强制约束 LLM 声明能力边界                                                              |
| `bots.createSimple`  | Req/Res | `{name, description?, systemPrompt, icon?, modelRef?}` | `{bot: BotSummary}`                                                                                    | **服务端硬编码构建 2 节点 `manual + llm` starter DAG**，忽略/拒绝任何多余能力声明，`enabled` 置为 `true`                           |
| `bots.changed`       | Push    | —                                                      | `{reason, botId?}`                                                                                     | 仅推送给已鉴权连接                                                                                                                 |
| `bots.runUpdated`    | Push    | —                                                      | `{botId, runId, status, workflowId?, stepLabel?, updatedAt}`                                           | 节流推送，避免高频刷帧                                                                                                             |
| `bots.inboxChanged`  | Push    | —                                                      | `{pendingCount, botId?, itemId?}`                                                                      | 同步驱动手机红点与钉底审批卡                                                                                                       |

#### P1（排障运维补齐）

| 方法 / 事件       | 方向    | 入参 / 载荷要点                   | 返回 / 推送要点                 |
| ----------------- | ------- | --------------------------------- | ------------------------------- |
| `bots.replayStep` | Req/Res | `{runId, nodeId}`                 | `{run: BotRunSummary}`          |
| `bots.dlqList`    | Req/Res | `{botId?}`                        | `{items: BotDlqItemSummary[]}`  |
| `bots.replayDlq`  | Req/Res | `{id, payload?}`                  | `{run: BotRunSummary}`          |
| `bots.dismissDlq` | Req/Res | `{id}`                            | `{dismissed: bool}`             |
| `bots.ledgerList` | Req/Res | `{botId, query?, limit?}`         | `{records: BotLedgerSummary[]}` |
| `bots.example`    | Req/Res | `{botId, workflowId?, language?}` | `{input, result}`               |
| `bots.dlqChanged` | Push    | —                                 | `{openCount, botId?}`           |

#### P2（多 Bot 协作观察）

| 方法 / 事件                | 方向    | 入参 / 载荷要点  | 返回 / 推送要点                                                         |
| -------------------------- | ------- | ---------------- | ----------------------------------------------------------------------- |
| `blackboards.list`         | Req/Res | `{}`             | `{boards: BlackboardSummary[]}`                                         |
| `blackboards.entries`      | Req/Res | `{boardId}`      | `{entries: BlackboardEntrySummary[], leases: BlackboardLeaseSummary[]}` |
| `blackboards.releaseLease` | Req/Res | `{boardId, key}` | `{released: bool}`                                                      |

### 5.2 代码落点与 `archguard` 合规约束

严格遵守 `apps/desktop-go/internal/archguard/archguard_test.go`（不新增 `internal/core` 顶层目录、非测试 Go 文件 `< 1000` 行、`mobilecp` 不直接依赖 `intelligence/bots` 具体包）：

| 端                           | 文件路径                                                                                                                                                                                           | 职责                                                                                                                            |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| **Go 控制面门面**            | `apps/desktop-go/internal/core/app/mobilecp/bots.go`                                                                                                                                               | 定义窄接口 `botsExtensions`、脱敏 DTO、参数校验与 RPC 处理函数；不引入 `bots` 包                                                |
| **Go 协议白名单**            | `apps/desktop-go/internal/core/app/mobilecp/protocol.go`                                                                                                                                           | 注册 P0/P1/P2 方法至 `methods` 表与 `dispatch` 分发                                                                             |
| **Go 宿主接线**              | `apps/desktop-go/internal/bootstrap/mobilecp_bots.go`                                                                                                                                              | 参照 `mobilecp_fleet_swarm_tasks.go`，将 `bots.Service` + `CompleteFunc` + 订阅事件桥接到 `mobilecp.Service` 与 `ntfy` 审批推送 |
| **Go 对话草案复用**          | `apps/desktop-go/internal/core/knowledgehandlers/bot_dialogue.go` / `intelligence/bots/`                                                                                                           | 抽取可复用的 `answerBot` 与轻量草案生成辅助，避免重复实现路由提示词                                                             |
| **Flutter 核心模型与客户端** | `apps/mobile/lib/core/bot_models.dart`、`apps/mobile/lib/core/client.dart`                                                                                                                         | Bot/Run/Inbox/Draft 数据模型、本地只读缓存、`bots.*` RPC 与推送事件监听                                                         |
| **Flutter 导航与入口**       | `apps/mobile/lib/ui/home_screen.dart`、`apps/mobile/lib/ui/app.dart`、`apps/mobile/lib/ui/strings.dart`                                                                                            | 4 栏能力探测、工作台待审批聚合、深链接路由、双语文案                                                                            |
| **Flutter Bot 视图层**       | `apps/mobile/lib/ui/bots_screen.dart`、`bot_quick_create_screen.dart`、`bot_chat_screen.dart`、`bot_approval_card.dart`、`bot_run_timeline_sheet.dart`、`bot_detail_sheet.dart`、`bot_avatar.dart` | 列表页、纯对话创建页、混合时间线对话页、钉底审批与改参弹层、竖屏 X-Ray、详情抽屉与跨端头像绘制                                  |

---

## 6. 分期里程碑与验收门禁

| 阶段                            | 核心交付                                                                                                                                                                                                                                                                                                                             | 验收门禁                                                                                                                                                                                                                                                                                                                                             |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **M1 / P0：核心闭环与轻量创建** | 1. Go `mobilecp/bots.go` + `bootstrap/mobilecp_bots.go` 落地 P0 11 个方法与 3 个推送事件，联动 `PushApproval`。<br>2. Flutter 4 栏导航（带旧主机 3 栏回退）、`BotsTab`、纯对话 `BotQuickCreateScreen`、`BotChatScreen`（混合时间线 + 路由 + 钉底 HITL 审批）、`BotRunTimelineSheet`、`BotDetailSheet`、离线缓存与 `BotAvatar` 绘制。 | 1. Go：`go vet ./...`、`go test -race ./internal/core/app/mobilecp/... ./internal/bootstrap/...` 覆盖鉴权、参数校验、未绑定连接器启停拦截、`createSimple` 权限边界、256 KiB 截断与 `archguard`。<br>2. Flutter：`flutter test`（扩充 `fake_server.dart` 与 UI harness 覆盖 3/4 栏探测、纯对话创建流、HITL 审批改参/打回/中止、污点警示与离线只读）。 |
| **M2 / P1：排障运维与体验对齐** | 单步重放（`bots.replayStep`）、DLQ 死信页面、实体账本只读检索、「举个例子」预览、iOS 灵动岛 / Android Live Updates Bot 状态联动。                                                                                                                                                                                                    | Go 单步重放与 DLQ 单元测试；Flutter DLQ 重放与账本搜索 Widget 测试；真机深链接唤醒验证。                                                                                                                                                                                                                                                             |
| **M3 / P2：多 Bot 协作观察**    | 共享黑板列表、条目与租约监视、紧急释放租约。                                                                                                                                                                                                                                                                                         | 租约释放并发安全测试；移动端黑板监视只读与释放交互测试。                                                                                                                                                                                                                                                                                             |
