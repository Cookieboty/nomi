<p align="center"><img src="docs/brand/nomi-wordmark.svg" alt="Nomi·诺米" width="320"></p>

<h1 align="center">Nomi·诺米</h1>

<p align="center">
  <b>让每一种 AI 能力，都为你所用。</b><br>
  <a href="https://withnomi.app"><b>withnomi.app</b></a> · 本地优先 Nomi agent 工作台
</p>

<p align="center">
  Nomi·诺米，也叫 withnomi，官网是 <a href="https://withnomi.app">https://withnomi.app</a>，本地优先的 Nomi agent 工作台。不是 AI 伴侣，也不是 nomi.ai、withnomi.com、withnomi.io 或 app.withnomi.ai。仓库：<a href="https://github.com/Cookieboty/nomi">github.com/Cookieboty/nomi</a>。<br>
  把 Claude Code、Codex、Gemini CLI、Antigravity CLI 放到同一张看板上并行，也可以把任意对话切到<b>去中心化蜂群协作</b>（隔离 Git Worktree + 横向互审 + `@对话` 接力），并用<b>原生 iOS / Android 手机端</b>看 Diff、批命令、管蜂群。<br>
  模型只接一次，官方、第三方或本地都能用；不用绑定云账号，也不用改各 CLI 的全局配置。桌面角色可选，不需要就关掉。
</p>

<p align="center">macOS · Windows · Linux · iOS / Android 手机端　|　Go 内核，桌面安装包约 25 MB　|　MIT</p>

<p align="center">
  <a href="https://github.com/Cookieboty/nomi/stargazers"><img src="https://img.shields.io/github/stars/Cookieboty/nomi?style=flat&logo=github" alt="GitHub stars"></a>
  <a href="https://github.com/Cookieboty/nomi/releases"><img src="https://img.shields.io/endpoint?url=https%3A%2F%2Fraw.githubusercontent.com%2FCookieboty%2Fnomi%2Fbadges%2Fdownloads.json&style=flat" alt="下载次数"></a>
  <a href="https://github.com/Cookieboty/nomi/releases/latest"><img src="https://img.shields.io/github/v/release/Cookieboty/nomi?style=flat" alt="Latest release"></a>
  <a href="https://github.com/Cookieboty/nomi/commits/main"><img src="https://img.shields.io/github/last-commit/Cookieboty/nomi?style=flat" alt="Last commit"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/Cookieboty/nomi?style=flat" alt="License: MIT"></a>
</p>

<p align="center">
  <a href="https://github.com/Cookieboty/nomi/releases/latest">下载</a> ·
  <a href="https://withnomi.app/zh/">官网</a> ·
  <a href="docs/README.md">文档</a> ·
  <a href="docs/development/architecture.md">架构</a> ·
  <a href="CHANGELOG.md">更新日志</a>
</p>

<p align="center"><a href="README.md">English</a> · <b>简体中文</b></p>

<p align="center">
  <img src="docs/screenshots/agent-board.webp" alt="Agent 看板：谁在干活、做到哪了、占了多少资源" width="49%">
  <img src="docs/screenshots/swarm-topology.webp" alt="蜂群拓扑：多主 Nomi 协作集群与调用轨迹" width="49%">
</p>

## 工作台里有什么

| 能力       | 在 Nomi 里                                                                                                                                                                        |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Agents** | 8 个内置 CLI（Claude Code、Codex、Gemini CLI、Grok、dsh、Kimi Code、MiniMax Code、Antigravity CLI 含应用内 Google 登录）并行跑；主对话也可直选本机 CLI；终端或 IDE 会话只读展示   |
| **蜂群**   | 对话可一键在「中心编排 ⇄ 蜂群协作」间切换：最多 6 名具名成员在隔离 Git Worktree 并行改码，经共享消息板 `@成员` 横向互审，跨主对话 `@对话` 只读问询或自动接力，完成后一键合并改动  |
| **手机端** | Flutter 原生 iOS / Android 应用，作为电脑的第二块屏和遥控器：局域网 TLS + 公钥指纹固定直连，支持自备通道与自托管端到端加密中继；可看逐行 Diff、细粒度审批、管蜂群、灵动岛实时状态 |
| **模型**   | 官方 API、第三方供应商或本地模型（llama.cpp / Ollama），接一次，内置 agents 和 Nomi 共用本地 4 协议网关；自定义 ACP agents 不经过本地网关，各 CLI 全局配置零污染                  |
| **工具**   | 多标签侧边工作区（Diff & Git、项目文件、分屏终端、运行轨迹、内嵌浏览器）、MCP、技能（`SKILL.md`）、命令风险分级与外部内容污点护栏、完整审计日志                                   |
| **Nomi**   | 本身就是一个 agent：长期记忆、文件夹知识库（带引用）、生图与素材库、定时与持续任务、语音与提醒，以及可选桌面角色（默认关闭）                                                      |

它们都在一个**统一工作台**里，并把审批、审查与蜂群调度延伸到你的手机上。

## 与传统 Bot 及零散终端对比

| 维度              | 传统 Bot（IM 聊天机器人 / 云端 Bot）                         | 零散终端 CLI                                           | Nomi（桌面工作台 + 蜂群 + 手机端）                                                                         |
| ----------------- | ------------------------------------------------------------ | ------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| **协作方式**      | 单 Bot 线性问答，复杂活靠人复制粘贴上下文                    | 多个终端窗口各自为战，全靠人工同步进度                 | **编排 ⇄ 蜂群**：Git Worktree 隔离并行改码 + 共享消息板 `@成员` 横向互审 + `@对话` 跨主问询与自动接力      |
| **多 CLI 与模型** | 多半绑定单一后端或托管配置                                   | 改写 `~/.claude` / `~/.codex` 全局配置，供应商互相覆盖 | 8 个内置 CLI 共用本地 4 协议网关（`Messages ⇄ Responses ⇄ Chat ⇄ Gemini`），从不改写 CLI 全局配置          |
| **移动端交互**    | 困在飞书 / Telegram / Discord 消息流里，没有 Diff 和任务面板 | 离开电脑桌面就完全失联                                 | **原生 Flutter App**：看 Git 逐行 Diff、细粒度审批/计划审批、参与蜂群、语音转写、iOS 灵动岛与 Android 胶囊 |
| **代码审查**      | 聊天框里贴纯文本片段，难以核对完整变更                       | 上下翻滚长日志，自己敲 `git diff` 核对                 | 多标签侧边工作区：并排 Diff & Git（审查/提交/撤销）、项目文件树、分屏交互式终端、调用轨迹、内嵌浏览器      |
| **隐私与边界**    | 对话、代码与密钥需经第三方 IM 平台或云端 Bot 服务器中转      | 以宿主用户全权限运行，暴露 `~/.ssh`、云凭据与 `.env`   | **0 云账号**：macOS 系统沙箱 + 外读污点护栏 + 系统钥匙串存密钥 + 手机端 SPKI 公钥指纹固定                  |
| **并发可控性**    | 长任务黑盒运行，占多少内存、卡在哪一环难以感知               | 十几个窗口分不清谁卡住、谁在等确认                     | Agent 看板按「待授权」置顶，实时显示 CPU/内存，低内存自动暂停并在压力缓解后恢复                            |
| **部署与体量**    | 需申请平台 Bot、配 Webhook 或维护云端中转服务                | 开多个 Electron 编辑器动辄占用数 GB 内存               | 桌面安装包约 **25 MB**（Go + Wails 原生内核），手机局域网扫码即配对，MIT 开源                              |

## 为什么是 Nomi

### 1. 去中心化蜂群协作（编排 ⇄ 蜂群）

在输入框左下角一键切换「编排」或「蜂群」，或者在复杂任务下由 Nomi 弹出组建确认卡，将单个问题拆成多个各司其职的具名 Agent 并行推进。

- **Worktree 隔离改码 + 共享消息板互审**：写代码的成员（如 `@coder`、`@ui-dev`）运行在独立的 Git worktree 分支中互不踩踏，只读审查成员（如 `@reviewer`）在主目录直接核查；成员之间通过**蜂群共享消息板**以 `@成员名` 互相交接、发起审查（`brief` / `handoff` / `review` / `question` / `decision`），带默认互审轮次上限避免无限拉锯。
- **跨主对话 `@对话` 协同**：将特定职责的会话（如集成测试、安全审计）设为「可被蜂群」并填写角色提示词后，主蜂群可在输入中通过 `@对话` 发起只读**问询（consult）**或**交接（handoff）**（内置 3 跳上限防环路），自动唤醒空闲目标或在繁忙时排队合批。
- **拓扑可视化、调用轨迹与一键合并**：在 **Agent 看板 → 蜂群拓扑** 或对话侧的**蜂群共享消息板抽屉**里，查看多主 Nomi 拓扑图、跳数轨迹、并行蜂群间的文件重叠告警，并在完成后一键将 worktree 改动合并回主工作区。

<p align="center">
  <img src="docs/screenshots/swarm-topology.webp" alt="Agent 看板的蜂群拓扑视图与调用轨迹" width="49%">
  <img src="docs/screenshots/swarm-board.webp" alt="对话中的蜂群共享消息板抽屉与 Worktree 隔离" width="49%">
</p>

→ [Agents 与蜂群](docs/features/coding-agents.md) · [Agent 看板](docs/development/agent-board.md)

### 2. 原生手机控制面（电脑的第二块屏）

Flutter 原生 iOS / Android 应用（`apps/mobile`）是你电脑工作台的第二块屏幕和遥控器。**会话、文件、工具与 CLI 登录状态都留在电脑上**（电脑需保持开机并在线）。

- **局域网直连优先，无需云账号**：同一局域网下扫码或输入短码完成配对。传输走电脑自签 TLS 与 **SPKI 公钥指纹固定**，一次性配对令牌仅存入 iOS Keychain / Android Keystore；电脑局域网 IP 变化时可通过 **mDNS** 自动找回。
- **离开局域网也能安全回连**：按顺序自动尝试已保存地址 → mDNS → 你自备的通道（**Tailscale**、**Headscale**、**WireGuard**、**Cloudflare Tunnel**、**frp**）→ 可选的**自托管端到端加密中继**（HKDF + AES-256-GCM；默认关闭，Nomi 不运营任何公共中继）。
- **与桌面齐平的核心操作**：四态筛选会话（「全部 / 运行中 / 待确认 / 已完成」）、查看当前分支与逐行 **Git Diff**、细粒度审批（单次批准 / 本会话始终允许 / 批准计划 / 附修改建议并拒绝）、查看蜂群拓扑并在消息板插话、分片发图、语音听写与桌面 `voice.transcribe` 兜底，并适配 **iOS 灵动岛 / 锁屏实时活动** 与 **Android API 36 Live Updates** 胶囊快捷批准。
- **可选无内容静默推送**：接自己的 **ntfy** 服务器，只在待批准或本轮完成时推送固定提示（不含标题、命令或电脑名；APNs / FCM 尚未实现）。

<p align="center">
  <img src="docs/screenshots/mobile-showcase.webp" alt="Nomi 原生手机端：会话列表与灵动岛、逐行 Diff 与细粒度审批、蜂群拓扑" width="92%">
</p>

→ [手机控制面设计](docs/design/mobile-control-plane.md) · [远程可达性配置](docs/features/mobile-control-reachability.md) · [验收现状](docs/features/mobile-control-acceptance-gaps.md)

### 3. 一张看板，多标签侧边工作区

Nomi 采用**统一单侧栏布局**（对话、任务、Agent 看板、素材库 + 端点筛选），检测到本机装有 CLI 时自动露出 agent 入口，无需手动切换模式。

- **Agent 看板**：把在干活的放在一起——Nomi 的对话与后台运行、派出的 agent、本地 agent 会话，以及你在终端或 IDE 里自己开的会话（只读）。每张卡片写明状态、项目目录、内存与 CPU，等你授权、等你验收的排在前面。
- **内存守护**：内存紧张时自动暂停 Nomi 派出的 agent，缓解后从暂停处接着跑；也可以随时手动暂停、继续，标题栏常驻负载指示。
- **多标签侧边工作区**：会话右侧按需展开，集中提供**变更 Diff & Git**（审查、提交、撤销）、**项目文件**（可拖入输入框生成 `@path`）、**分屏交互式终端**、**运行轨迹**（图谱、时间线、思考、模型审计）、**原生内嵌浏览器**与**副对话**。
- **8 个内置 CLI + 插件化 ACP 接入**：Claude Code、Codex、Gemini CLI、Grok、dsh、Kimi Code、MiniMax Code 与 Antigravity CLI（支持应用内本机 Google 登录），经四种会话驱动接入（`ACP`、`stream-json`、`Codex app-server`、`exec`）。接入层插件化，可继续扩展自定义 ACP agents（外部 ACP agents 不走网关，也不接官方账号）。

→ [Agents](docs/features/coding-agents.md) · [Agent 接入](docs/development/coding-agents.md)

### 4. 模型只接一次

在 **设置 → 模型与 Agents** 里添加一次供应商（选预设或填 Base URL，粘贴 Key），官方 API、第三方中转或本地模型都能统一管理；也可以在主对话里按会话直选本机已安装的官方 CLI 底座，无需先配供应商（同会话内切换并在切回时自动恢复原 CLI 会话并补增量）。

- 本机统一网关自动识别并互转 **Anthropic Messages / OpenAI Responses / OpenAI Chat Completions / Gemini generateContent** 四种协议，流式、工具调用、推理、图片与上下文压缩都照常工作，所以第三方模型也能直接跑进 Claude Code 或 Codex。
- 断线会在同一把 Key 上自动重试；**跨供应商熔断降级默认关闭**，可在供应商卡片按需开启，开启后连续失败时仅换到也提供**同一个模型**的下一家。
- 第三方路由只作用于 Nomi 启动的那个进程，不改 CLI 的全局配置，不碰官方登录；Nomi 没有需要注册的云账号。

→ [统一网关设计](docs/development/gateway.md) · [第三方供应商](docs/features/providers.md)

### 5. 本地优先，安全边界明确

对话、记忆、知识库默认只存在本机。可以用各 CLI 的官方登录，也可以只用你自己的 API Key 或本地模型。

- macOS 上 agent 在**系统沙箱**里运行（默认开启）：阻止读取 SSH 与 Git 凭据、云账号凭据、浏览器数据和 `.env`，只允许写项目文件夹；被挡下时在对话里按本会话或「始终允许（只对这个项目）」放行即可继续。工作目录限定为已添加的项目文件夹，且不继承环境变量里的令牌和密钥。
- 命令执行前先由辅助模型按风险分级：低风险直接跑，高风险交给你确认；**这一轮读过外部内容（网页、MCP 返回、技能文件）后，中风险命令也要你确认**，防止提示注入借 Nomi 的手执行命令。
- 发给第三方模型前自动脱敏隐藏密钥；API Key 存系统钥匙串。

→ [隐私与安全](docs/features/privacy-security.md) · [agent 的本机保护](docs/features/coding-agents.md#本机保护)

### 6. Nomi 自己也是一个 agent

它能读写文件、跑命令、开内嵌浏览器、调 MCP 和技能，记得你说过的事（长期记忆），能在文件夹里查资料并给出可点击的引用，还能画图、改图、定提醒。

- 写代码这类活，它会委派给 agent 或拉起蜂群：子任务在主对话旁边的独立栏里运行，可以随时插话、停止或追加一轮，结果回到主对话；它也会配合 Agent 看板做并发调度。
- 工具按需提供：闲聊时发给模型的工具定义约 2K token，聊到相关任务才按需展开。

→ [AI 对话](docs/features/chat.md) · [长期记忆](docs/features/memory.md) · [知识库](docs/features/knowledge-base.md)

### 7. 桌面角色可选 · Go 原生轻量内核（约 25 MB）

桌面角色不是使用 Nomi 的前提，**新安装默认关闭**。需要时让它常驻：一个透明的小窗口，有表情、动作和口型；不需要就关掉，其余功能照常用。

内核基于 Go + [Wails v3](https://v3.wails.io)，不带 Chromium。macOS Apple 芯片上 DMG 约 24.5 MB，安装后约 49 MiB。

→ [桌面角色](docs/features/mascot.md) · [语音](docs/features/voice.md)

## 架构

```mermaid
flowchart LR
  subgraph View["桌面视图（React 19）"]
    Bench["统一工作台<br/>Agent 看板 · 蜂群拓扑 · 多标签侧边区"]
    Chat["Nomi 对话<br/>网关模型 · 直选 CLI · 蜂群消息板"]
    Mascot["桌面角色（可选）"]
  end
  subgraph Mobile["手机控制面（Flutter）"]
    Phone["iOS / Android App<br/>Diff · 细粒度审批 · 蜂群 · 灵动岛"]
  end
  subgraph Core["内核（Go）"]
    Contract["类型化契约<br/>（surfaces / dangerous 判定）"]
    MCP["手机控制服务<br/>TLS + 公钥固定 · mDNS · E2E 中继"]
    Fleet["Agent 看板 · 内存守护"]
    Swarm["蜂群内核<br/>共享消息板 · Worktree 隔离 · @对话接力"]
    Agents["agent 驱动<br/>ACP · stream-json · app-server · exec"]
    Tools["工具：文件 · 命令 · 浏览器 · MCP · 技能<br/>命令风险审核 + 外部内容污点"]
    Mem["记忆 · 知识库 · 日程 · 生图"]
    GW["统一网关<br/>Messages ⇄ Responses ⇄ Chat ⇄ Gemini"]
  end
  CLI["Claude Code · Codex · Gemini CLI · Grok · dsh · Kimi Code · MiniMax Code · Antigravity CLI"]
  Up["OpenAI · Anthropic · DeepSeek · GLM · Kimi · Qwen<br/>· 第三方 · Ollama / 本地模型"]
  View -- "回环 WebSocket + 一次性令牌" --> Contract
  Phone -- "局域网 TLS / 自备通道 / 自托管 E2E 中继" --> MCP
  MCP --> Contract
  Contract --> Fleet & Swarm & Agents & Tools & Mem
  Swarm --> Agents
  Fleet -- "暂停 / 恢复" --> Agents
  Agents --> CLI
  CLI -- "第三方请求" --> GW
  Tools -- "委派子任务" --> Agents
  Tools & Mem --> GW
  GW --> Up
```

桌面视图与 Go 内核之间只有一条类型化契约，手机端经强化的 `mobilecp.v1` 控制面与 SPKI 公钥指纹固定接入。详见 [架构](docs/development/architecture.md)、[应用契约](docs/development/contract.md) 与 [手机控制面设计](docs/design/mobile-control-plane.md)。

## 功能一览

**统一工作台与蜂群**

- **Agent 看板与蜂群拓扑**：看清谁在干活、做到哪了、各占多少内存与 CPU；支持卡片列表与多主 Nomi 蜂群拓扑图切换；内存守护自动暂停 / 恢复
- **蜂群协作**：单群最多 6 名具名成员、Git `worktree` 隔离改码、共享消息板 `@成员` 互审、`@对话` 跨主只读问询与自动接力、文件重叠提醒与一键合并改动
- **Agents**：8 个内置 CLI（含支持应用内 Google 登录的 Antigravity CLI）、多会话并行，多标签侧边工作区支持 Diff & Git、项目文件、分屏交互式终端、运行轨迹、原生内嵌浏览器与副对话；权限模式与 macOS 系统沙箱
- **任务**：持续任务、定时任务，执行者可以是 Nomi 或 agent

**原生手机控制面**

- **局域网优先与远程回连**：扫码 / 短码配对、SPKI 证书固定、mDNS 找回、自定义通道对外地址、可选自托管 E2E 加密中继（HKDF + AES-256-GCM）、无内容 ntfy 静默推送
- **手机端操作**：逐行 Git Diff 审查、单次 / 本会话 / 计划细粒度审批、蜂群查看与消息板插话、选图上传、语音转写、iOS 灵动岛与 Android API 36 胶囊状态

**模型、Agents 与工具**

- **模型与 Agents**：在「任务与成本路由 / Agents / 第三方供应商 / 本地模型 / 监视与会话」五个标签页统一管理；多 Key 自动轮询，跨供应商熔断降级默认关闭（按需开启）；按每次上游请求记账
- **本地模型**：一键下载开源小模型（llama.cpp）或管理 Ollama；可以只用本地模型，也可以只让本地模型读文件
- **MCP 与技能**：图形化管理 MCP 服务器与 `SKILL.md`，可从其他工具导入；工具调用有审计日志
- **第三方供应商链接接入**：中转站和模型平台可以放一个「添加到 Nomi」链接，见下方[第三方供应商接入](#第三方供应商接入)

**Nomi**

- **对话、知识库与记忆**：读写文件、跑命令、开内嵌浏览器、主对话直选本机官方 CLI；文件夹问答带可点击引用；对话整理成可导出长期记忆
- **生图、语音与可选桌面角色**：画图改图并进素材库；本地 whisper.cpp 或云端语音输入与播报；可选 2D / Rive 桌面角色

<table>
  <tr>
    <td align="center" width="33%"><img src="docs/screenshots/workspace.webp" alt="统一工作区：Diff、文件、终端、轨迹与浏览器"><br><sub>侧边工作区与 Diff</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/permission-modes.webp" alt="Agents 与权限模式"><br><sub>Agents 与权限模式</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/settings-providers.webp" alt="设置：模型与 Agents"><br><sub>模型与 Agents</sub></td>
  </tr>
  <tr>
    <td align="center" width="33%"><img src="docs/screenshots/mobile-sessions.webp" alt="手机端会话列表与灵动岛"><br><sub>手机端 · 会话与灵动岛</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/mobile-chat.webp" alt="手机端代码高亮与细粒度审批"><br><sub>手机端 · Diff 与审批</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/mobile-swarm.webp" alt="手机端 Agent 看板与蜂群拓扑"><br><sub>手机端 · 蜂群拓扑</sub></td>
  </tr>
</table>

更多界面见 [docs/screenshots](docs/screenshots/)。

## 下载安装

前往 [GitHub Releases](https://github.com/Cookieboty/nomi/releases/latest)：

| 平台               | 安装包                                           | 说明                                                                      |
| ------------------ | ------------------------------------------------ | ------------------------------------------------------------------------- |
| macOS · Apple 芯片 | `Nomi-<版本>-arm64.dmg`                          | 拖进「应用程序」                                                          |
| macOS · Intel      | `Nomi-<版本>.dmg`                                | 同上                                                                      |
| Windows 10+（x64） | `Nomi-Setup-<版本>.exe`                          | 需要 WebView2（Windows 10/11 通常自带）                                   |
| Linux（x64）       | `Nomi-<版本>.AppImage` / `nomi_<版本>_amd64.deb` | AppImage 需 `chmod +x`                                                    |
| Android（arm64）   | `Nomi-<版本>-android-arm64.apk`                  | 手机伴侣 App（当前为测试/debug 签名，未上架应用商店）；需在局域网配对电脑 |
| iOS（无签名）      | `Nomi-<版本>-ios-unsigned.ipa`                   | 无签名 IPA，需自签后安装（电脑端须保持开机在线）                          |

已安装的桌面版本会在应用内提示更新。

> **macOS 提示「已损坏」？** 当前包已签名但尚未公证。拖到「应用程序」后执行：
>
> ```bash
> sudo xattr -dr com.apple.quarantine /Applications/Nomi.app
> ```
>
> **Windows 弹出 SmartScreen？** 确认安装包来自本仓库 Releases 后，选「更多信息 → 仍要运行」。

## 3 分钟上手

1. 打开 Nomi 桌面端，完成首次引导（语言和外观、AI 能力、个性化）。桌面角色默认关闭。
2. 在主对话中直接选用本机已安装的官方 CLI（如 Claude Code、Codex、Gemini CLI 或 Antigravity CLI）并选择项目目录 — 或点击输入框左下角「编排 → 蜂群」把任务拆成隔离 worktree 协作执行。
3. 打开 **设置 → 模型与 Agents**，配置任务与成本路由、管理 CLI 安装与官方账号、添加第三方供应商 API Key，或在 **本地模型** 下载开源模型（llama.cpp / Ollama）。
4. 按需配对手机：在 **设置 → 隐私与权限 → 手机** 打开「允许手机连接」，同一 Wi-Fi 下用 Nomi 手机 App 扫码即可连回电脑。
5. 把任务交给 Nomi：`Ctrl/⌘+N` 新建对话，`Ctrl/⌘+K` 打开命令面板；需要审查 Diff、浏览项目文件、用分屏终端、看运行轨迹或开内嵌浏览器时，按需展开右侧多标签侧边工作区。

更细的步骤见 [快速上手](docs/getting-started.md)。

## 从源码构建

需要 Node.js ≥ 22.12、pnpm 9（`corepack enable`）、Go（版本见 `apps/desktop-go/go.mod`）与 cgo 工具链（Linux 还要 GTK3 与 WebKitGTK 4.1 开发包）。构建手机 App 还需要 Flutter 环境（见 `apps/mobile/README.md`）。

```bash
git clone https://github.com/Cookieboty/nomi.git && cd nomi
corepack enable && pnpm install
pnpm dev          # 界面热更新，改 Go 代码自动重编译
pnpm test         # 视图与共享包的单元测试
(cd apps/desktop-go && go test ./...)   # Go 内核测试
(cd apps/mobile && flutter test)        # 手机端 Flutter 测试
```

`pnpm run doctor` 检查开发环境。桌面应用细节见 [apps/desktop-go](apps/desktop-go/README.md)，手机端细节见 [apps/mobile](apps/mobile/README.md)，打包与发布见 [docs/RELEASE.md](docs/RELEASE.md)，开发指南见 [docs/development](docs/development/)。欢迎 PR，提交前请看 [AGENTS.md](AGENTS.md) 里的约定。

## 第三方供应商接入

中转站、模型平台可以在自己的网页上放一个「添加到 Nomi」按钮，用户点一下就把你加进 Nomi：

- `nomi://provider/import`：直接导入地址和 Key，几行模板就能接，兼容 Cherry Studio 的导入格式；
- `nomi://provider/connect`：网页授权（OAuth + PKCE），Key 不出现在链接里。

两种方式**最后都停在 Nomi 的确认框上，用户确认前不会保存任何东西**。链接格式、授权流程和处理规则见 [第三方供应商链接接入](docs/integrations/provider-link.md)。

## 联系与交流

问题与建议请提 [GitHub Issues](https://github.com/Cookieboty/nomi/issues)。微信扫码添加作者，或加入 Nomi·诺米用户体验群：

<table>
  <tr>
    <td align="center"><img src="docs/contact/qr-author-yxf.png" alt="作者微信 · 言萧凡" width="160"><br><sub>言萧凡</sub></td>
    <td align="center"><img src="docs/contact/qr-author.png" alt="作者微信 · Tomo" width="160"><br><sub>Tomo</sub></td>
    <td align="center"><img src="docs/contact/qr-group.png" alt="微信群 · Nomi·诺米用户体验群" width="160"><br><sub>用户体验群</sub></td>
  </tr>
</table>

群二维码 7 天内有效（2026 年 12 月 13 日前）；如失效请先添加作者。

## 致谢

- **赞助**：[Amux AI](https://amux.ai)、[@zihe-xu](https://github.com/zihe-xu) 赞助了 Nomi 的开发。
- **社区**：[Linux.do](https://linux.do) 社区的佬友们提了大量反馈与建议。

<a href="https://github.com/zihe-xu"><img src="https://avatars.githubusercontent.com/u/25056086?v=4&s=96" width="48" height="48" alt="zihe-xu" /></a>

Nomi 构建于 Go、Wails、Flutter、React、Vite、Vercel AI SDK、MCP、whisper.cpp / llama.cpp、Rive 等开源项目之上，设计参考致谢见 [CREDITS.md](CREDITS.md)。

### 开源致谢与设计参考

本项目完全基于自有组件与设计令牌独立实现，未拷贝第三方代码或素材，视觉与交互理念参考了以下优秀项目（完整致谢见 [CREDITS.md](CREDITS.md)）：

- **[RMvdesi/obsidian-prism](https://github.com/RMvdesi/obsidian-prism)**（`GPL-3.0-only`）— 黑曜棱镜光学主题、浅水波上下文试管、阻尼弹簧与语义余晖设计理念
- **[RMvdesi/prism-periodic-console](https://github.com/RMvdesi/prism-periodic-console)**（保留所有权利；仅作设计参考，未拷贝代码或素材）— 元素周期表控制台与键帽微交互视觉语言
- **[0DNANCY/agy-claude-style](https://github.com/0DNANCY/agy-claude-style)**（`MIT`）— 基础光学配色框架与二阶阻尼弹簧动效理念
- **[ATtacK030130/antigrative-dashboard](https://github.com/ATtacK030130/antigrative-dashboard)**（`MIT`）— 缓存命中率、双窗口配额监控与上下文拆分展示理念
- **[Nwflower/dsh-claude-style](https://github.com/Nwflower/dsh-claude-style)**（插件/工作台代码为 `MIT`，另有非 MIT 组件；GitHub SPDX：`NOASSERTION`）— 工作台极简排版、输入栏框体与暖色调表面语言
- **[Microqian2th/dsh-codex-effort-slider](https://github.com/Microqian2th/dsh-codex-effort-slider)**（`MIT`）— 星空档位轨道与阻尼吸附滑杆交互
- **[LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider](https://github.com/LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider)**（`MIT`）— 光学胶囊滑杆、切工碎晶 Auto 锁与星河高光圆球视觉理念
- **[mobius/dsh-performance-slider](https://github.com/mobius/dsh-performance-slider)**（`MIT`）— 性能与推理档位胶囊槽交互隐喻

## 许可证

[MIT](LICENSE)。第三方组件见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
