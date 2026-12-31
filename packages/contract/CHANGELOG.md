# @nomi-ai/contract

## 0.10.0

### Minor Changes

- 9e1ca34: feat(desktop,contract): add cross-machine relay host switching, static key links and headless nomi-daemon

### Patch Changes

- a345bba: perf(desktop,ai-chat): optimize startup latency, transport resilience, composer UX and render performance

## 0.9.4

### Patch Changes

- 4b7f3d2: fix(plugins,gateway): harden plugin secret capture, balance host guard, and conversation export redaction

## 0.9.3

### Patch Changes

- feat(usage,provider): 重做个人中心订阅面板并支持三方供应商 Coding Plan 多窗口配额。

## 0.9.2

### Patch Changes

- feat(ui,desktop-go): 新增 SSH 远程项目（从 ~/.ssh/config 选择或自定义连接、测试连接、浏览远程目录），重做 SSH 项目对话框，输入区上下文栏改为运行环境 / 项目 / 分支三栏；拦截空白区域的原生右键菜单。

## 0.9.1

### Patch Changes

- 6a5cb86: fix(desktop): 修复 Bot 粘贴、拖入文件时会话错位和流式回复重连丢字的问题，支持读取会话中的 XLSX、DOCX 附件。修复 Codex 兼容性、续聊模型选择、移动端中继退出和知识库检索一致性问题。

## 0.9.0

### Minor Changes

- ca3da5b: feat(chat): 默认开启 AI 生成的 Tab 续聊提示，可在隐私设置中关闭。Codex 和 Claude Code 可通过当前登录账号独立生成下一句，按 Tab 填入草稿。生成失败时保留本地提示。

## 0.8.2

### Patch Changes

- bcfa193: fix(bots): 同一 Bot 有多个运行或排队任务时可选择要中止的任务。中止后，迟到的步骤更新不会恢复运行。手动文件夹授权按工作流隔离，支持在设置中单独撤销。旧开发版中未区分工作流的额外授权需重新确认。

## 0.8.1

### Patch Changes

- 22a442d: feat(bots): Bot 可保存任务计划，在需要登录、验证或个人决定时暂停并接续原任务。手动运行可按授权搜索知识库与记忆、管理提醒、操作内置浏览器并在项目中新建 Word、Excel 和 PDF。支持定时读取公开网页、配对手机审批与失败提醒。Bot 网页任务可在隐藏原生 WebView 中后台运行，仅在登录、验证码、文件传输或敏感授权时请求用户接管。
- feat(bots): 统一 Bot 对话卡片与 X-Ray 流程回放视图，新增详情抽屉、实时流式状态与有效耗时持久化、多项目冲突保留分支与重试操作，并隔离一般型 Bot 沙箱与 Office 导出。
- a6654c7: feat(bots): 完善多项目 worktree 编排与统一审核落盘，加固 Computer Use 会话租约、隔离沙箱与来源授权校验，保持委派 CLI 的自动模式策略，并优化 Windows 流式更新节流与代码块语法高亮兼容性。

## 0.8.0

### Minor Changes

- a83c8a3: feat: 插件市场新增可选的产物库，重做统一产物库与右侧会话产物面板，支持文档、空间画板与生成图片按会话或项目同库管理；普通会话可保存回答、引用指定版本、继续修改原件并对比版本差异。

### Patch Changes

- fadb35d: feat: 新会话支持按项目仓库查看改动、切换或新建分支，同一工作树的多个文件夹合并显示。产物保存失败可重试，历史预览校验版本，自动清理辅助进程前复核进程身份。

## 0.7.4

### Patch Changes

- a1c2836: 工作台插件统一从插件市场安装。重装或替换版本后，已打开的插件页面和画板会自动重新连接，保留已保存的文档和插件设置。旧版插件需要在市场重新安装，换源或增加权限后需要重新授权。

## 0.7.3

### Patch Changes

- 56d2c38: feat(bots): Reuse local GitHub CLI sign-in and linked accounts for GitHub workflows. Create missing connectors directly from workflow previews, browse accessible repositories, choose what to poll, and select workflows with Ctrl/Cmd+Enter without sending the draft. Use Ctrl/Cmd+Shift+Enter to run.
- 50aab60: feat(bots): Choose a CLI or built-in model in one shared picker for Bot creation and workflow generation, and personalize Bots with animated CLI pixel pets and multi-angle 3D portraits on transparent backgrounds.
- 50aab60: feat(bots): Give each Bot multiple workflows, conversational history and intent-based task suggestions. Preview a workflow example without starting a run or requesting approval. Show the generated response during review and after approval instead of internal receipts.
- 50aab60: feat(bots): Choose a model and track elapsed time while workflow generation is protected from accidental dismissal. Preview and edit workflows, browse templates by scenario and jump from failed runs to the relevant settings.
- fa75d20: fix(workbench): harden 2.6 plugin permissions, studio bridge scopes, bot governance, and workbench UI architecture
- f5dba84: feat(chat): move the CLI-mode toggle into the sidebar user menu, show the computer name at the bottom, and remove the empty-chat prompt cards
- 57a1799: Wire managed-conversation custom agents and prompt hooks via runtimeSend systemExtra, register enabled external agent drivers into mainchat as ext.<id> (exec/HTTP/ACP/stream-json), and fire turn:finished hooks after chat turns.
- 0bde712: Apply custom-agent per-turn model overrides (without runtimeSwitch), auto-fire remaining lifecycle hooks, execute WASM hooks via wazero, and host the remaining sandboxed UI slot surfaces.
- 4df31a9: Resolve custom-agent fallbackChainId as provider/model for per-turn fallback retry, auto-fire file:changed via inotify on project roots, and mount UI slots inside their matching controls.
- 27a0013: Prevent duplicate Bot deliveries on retry, resume interrupted runs after stale leases expire, and preserve schedule cursors when admission fails. Keep the previous plugin version and Studio revision available after a failed write.

## 0.7.2

### Patch Changes

- dc8166f: fix(desktop): 蜂群首次启动报 Invalid output、历史会话缺原件时整轮失败

  - swarm 快照的 preferredCLIs / workers / board / mentions / changedFiles 保持 `[]`，不再因为
    `append([]T(nil), 空...)` 变成 JSON null 而让 `swarm.start` 输出校验失败；顺手补契约侧回归测试
  - 加附件索引之前的历史会话，图片 / 文件引用找不到原件时降级成一行说明，其余内容照常发送；
    老图还留在 chat/images 下时补登记后照旧能看

- dc8166f: feat(chat): 侧栏与项目行都能导入会话；perf(chat): 新建会话先切视图

  - 「导入会话」入口从顶部挪到项目行（导进那个项目），侧栏单独留一个按钮把手上的归档导入成普通会话；
    CLI 端点归档导入后建同端点标签，并把归档历史灌成标签消息
  - CLI 标签已起过 session 时，「待带入前文」照样带上
  - 新建会话先切视图，flush 与托管默认项写入挪到后台，不再等磁盘才跳转

- 37cdbbe: feat(chat,cli,ext,projects): 2.5.22 修复与体验升级（#506, #507, #525, #537-#541, Codex 图片附件）

  - 修复托管 Codex（app-server）运行时拦截图片附件的问题，恢复原生 `localImage` 图片发送与临时文件清理
  - 新增 Cursor Agent（ACP）内置执行端接入，屏蔽新版 Grok Build CLI 同名 `agent` 命令误识别（#506）
  - 完善 #507 第三方模型选择器 `gateway === null` 边界判断
  - 优化 MCP 扩展面板体验：拆出可搜索/筛选的工具详情弹窗、支持内联修改信任级别（免重连）与批量应用信任级别，去掉内嵌滚动陷阱（#525）
  - 升级项目管理：支持创建/编辑一次多选文件夹（#537）、项目内规则（`AGENTS.md` 等）与项目级技能管理标签页（#538）、项目颜色标记与全界面透出（#539）；无可用最近目录时直接打开系统文件夹选择器
  - 将「插件市场」独立为设置页一级菜单并支持从供应商插件直接「去配置」，「扩展 / MCP」聚焦本地 MCP 与技能；将设置按钮移至会话栏底部（保留顶部悬浮菜单其余内容）
  - 修复侧栏「已置顶」分区对比度与边框视觉问题（#540）
  - 修复退出时系统托盘重建与关停队列竞争导致的 2.5s 假死/超时（#541），并异步合并托盘更新、保护关闭态 `InvokeSync` 与记录 Go 崩溃日志（`crash.log`）
  - 修复 Windows 与 macOS Agents 安装/更新失败，以及 Agents 页支持多 CLI 并发安装/更新
  - 修复 Windows / Linux 上 Wails `OriginInfo.IsMainFrame` 导致外链点击无反应的问题
  - 修复项目 Skill 删除/改名软链校验、同名静默覆盖、改名前置体积校验与回滚，以及 `mainchat.Registry.Close` 超时释放与手机推送 `turnAt` 过期淘汰

## 0.7.1

### Patch Changes

- 39d762b: feat(contract,i18n): 为更新状态补充安装阶段、传输速率/体积字段与标题栏/安装中双语文案
- 31b0bdd: perf(contract): 将 conversations.runtimeChanged 与 conversations.state / runtimeState 纳入生产轻校验名单

## 0.7.0

### Minor Changes

- 8468513: feat(contract): add scoped conversation attachment upload, read, full ZIP archive, and cleanup procedures.

### Patch Changes

- 2d77716: perf(contract): add conversations.messages to APP_LARGE_RESULT_PROCEDURES for lean validation in production
- fix(chat): import conversation ZIP archives into the project selected at the import entry point instead of losing the workspace context.
- 869506c: feat(contract,i18n,ui): add provider balance/discovery and compaction insert procedures, locales, and brand icon updates

## 0.6.1

### Patch Changes

- 172955f: 首屏分页加载会话消息（display 瘦身 + 字节预算），向上翻页真实拉取更早历史；发送/压缩再取 full（含 steps）。
- dad5a76: 修复 Nomi 全底座与蜂群模式转后台、会话历史分页与全量对齐、网关路由失败静默回退 ollama 报 404 问题；精简侧栏会话状态点，并以全屏弹窗打开设置。另补 #521 清空当前对话确认与结果提示、#523 Antigravity 官方/第三方/未配置/未知登录态文案与契约字段、#524 新建对话菜单隐藏未安装 CLI 相关文案。

## 0.6.0

### Minor Changes

- 5d4cf35: feat(harness): 文件右键菜单统一（添加到当前对话 / 复制 / 删除只在侧边栏 / 复制文件地址 / 打开文件所在位置）；文件可拖到系统磁盘（新增 `workspaceDragOut` 原生拖拽与 `workspaceDragUrl` 兜底，以及 `workspaceReveal`、`workspaceClipboardFiles`、`workspaceTrash`）；去掉「剪切文件」文案
- 2350f3b: fix(chat): managed main Steer — honest insert/queue UX and queue-only fallback (#502 / 托管主对话运行中插入与排队提示)

  Adds `capabilities.steer` and the `conversations.runtimeSteer` procedure so the view can insert a message into a running managed turn (Enter) while Ctrl/⌘+Enter still queues until the turn ends. Backends that cannot take a mid-turn insert report `capabilities.steer` as unsupported, the composer then honestly shows queue-only copy and sends as a queue instead of pretending the message was inserted; `accepted: false` (turn already finished / backend refuses) also falls back to queueing. Pending messages can switch between queue and insert, and stopping to send now uses the explicit "Stop and send now" control instead of Esc. Updates the pending/steer copy in both languages.

  新增 `capabilities.steer` 与 `conversations.runtimeSteer` 契约：托管的进行中主对话可以用 Enter 插入一条消息，Ctrl/⌘+Enter 仍按排队处理到本轮结束。不支持中途插入的底座会如实显示「仅排队」提示并按排队发送，不假装插进去了；返回 `accepted: false`（本轮已结束或后端不收）同样回退为排队。待发消息可在排队与插入之间切换，打断本轮改用「停止并立即发送」按钮而不是 Esc。同步更新中英文提示文案。

- 942bfc7: feat(plugins): move third-party model providers into plugin marketplace and add sponsored slots (新增插件市场架构、迁出三方聚合预设并支持赞助扩展位)

  Moves third-party multi-model platforms (`openrouter`, `siliconflow`, `opencode-go`, `amux`, `routerone`) out of built-in presets into a declarative Plugin Marketplace (`plugin-catalog/` + `examples/plugins/providers/`) with SHA256/40-char commit verification, local developer directory import, automatic legacy user migration on startup, and reviewed sponsored provider slots (`sponsored_gen.json`). Built-in presets now focus exclusively on official first-party vendors, local runtimes, and custom endpoints.

  借鉴 Hermes `plugin-catalog` 设计将第三方聚合供应商迁入通用插件市场（新增扩展面板「插件市场」Tab 与添加供应商直达弹窗），支持 40 位 Commit SHA 锁定及 SHA256 校验安装、本地目录导入调试与升级老用户自动激活迁移；内置预设仅保留官方厂商、本地服务及带有效期与角标的付费赞助扩展位。

- 576c7db: feat(sidebar): global Pinned section, clearer live/unread states, manual mark read/unread (#503 / 侧栏全局「已置顶」分区、运行与未读状态更醒目、手动标记已读/未读)

  Adds `harness.tabMarkUnread` and an `unreadAt` field on `conversations.runtimeUpdateMeta` so a conversation's unread state is stored in its metadata (CLI tab or Nomi conversation) instead of only in memory: manual "Mark as unread / read" now survives switching conversations and restarting the app, and is cleared when the conversation is opened. Pinned conversations are collected into a collapsible "Pinned" section at the top of the sidebar (sorted by pin time, deduplicated from their project groups, with a project-name badge), running / queued rows show a spinner and row highlight, unread rows get a bold title and an end-of-row dot, and errors get a high-contrast warning badge. Adds the "Mark as unread" / "Mark as read" strings in both languages.

  新增 `harness.tabMarkUnread` 与 `conversations.runtimeUpdateMeta` 的 `unreadAt`：会话未读状态写进元信息（CLI 标签或 Nomi 对话），不再只在内存里。手动「标记为未读 / 已读」切走会话、重启应用都还在，点开会话时清掉。置顶的会话集中到侧栏顶部可折叠的「已置顶」分区（按置顶时间排序、从项目组去重、带项目名角标）；运行中 / 排队显示转圈与行高亮，未读标题加粗并在行尾显示圆点，出错显示高对比度警示角标。中英文同步新增「标记为未读 / 标记为已读」。

### Patch Changes

- 5e08e77: fix(desktop): prevent island freeze, restart deadlock, shell pipe hangs, and Windows console popups (#504, #505 / 稳定性与进程管理修复)

  Fixes UI freezes after repeated Dynamic Island notifications, startup deadlocks when restarting after a hang, subagent/shell pipe hangs and races, Windows console window popups during tool execution, and swarm issues #504/#505. Also splits `acprt`/`codexrt` runtime files to satisfy `TestGoFileSizeLimits`.

  修复多次弹出灵动岛后界面卡死、运行中卡死后重启停在启动屏、子任务执行 shell 时管道与 stdin 假死及并发竞态、Windows 执行工具弹出终端窗口，以及蜂群 #504/#505 问题，并拆分 `acprt`/`codexrt` 运行时文件满足架构文件行数上限。

## 0.5.0

### Minor Changes

- 7dabf29: feat(mobilecp): support QR pairing over self-hosted relay and redesign mobile connection settings (支持经中继跨网扫码配对并重新设计手机连接设置页交互与文案)
- 5b89e17: feat(swarm): add decentralized swarm collaboration APIs and desktop/mobile UI copy (新增去中心化蜂群协作契约与桌面/手机相关文案)

## 0.4.1

### Patch Changes

- 888a5aa: fix(workspace): 同一目录下多个 Git 仓库时，右栏按仓库分段显示，并避免恢复检查点时误删嵌套仓库

## 0.4.0

### Minor Changes

- ea7a7b2: 手机控制面新增可选的推送提醒（默认关）：`mobileCp.setPush` / `mobileCp.testPush` 与
  `MobileCpState.push`。只发到用户自己的 ntfy 主题（https://主机/主题），正文只有「有操作在等你批准」
  「一个会话这一轮完成了」这类固定提示，不带会话内容；访问令牌只存系统钥匙串。设置页新增「推送提醒（可选）」
  分组与 zh/en 文案。APNs / FCM 只能经用户自己的中继，这一版未提供。
- 0b0123e: feat(mobilecp): 可选的自托管中继进入契约与设置页（默认关）。新增 `mobileCp.setRelay`
  （`{ enabled, url, accessSecret? }`，打开时必须是合法的 `wss://`，`ws://` 只给本机回环测试）与
  `MobileCpState.relay`（开关、地址、是否存了访问口令、应连 / 已连的手机邮箱数、最近一次失败的类别）；
  设备可带公开的 `relayMailbox`。访问口令只进系统钥匙串，状态里永远没有口令与中继密钥。设置 → 隐私与
  权限 → 手机在「允许手机连接」开着时显示中继分组与 zh/en 文案：中继只转发端到端加密的密文，不是
  真相源、不是必需的托管服务，电脑仍然要开着；配对不能经中继进行。

  Adds the optional self-hosted relay (off by default) to the contract and settings: `mobileCp.setRelay`
  (`wss://` required to enable; `ws://` only on loopback for local testing) and `MobileCpState.relay`
  (switch, address, whether an access secret is stored, mailbox worker counts and the last error class).
  The access secret lives only in the system keychain. The settings page explains that the relay only
  forwards end-to-end encrypted ciphertext, is never the source of truth, and pairing never goes through it.

### Patch Changes

- 1d81b33: feat(mobilecp): 新增 `mobileCp.setAdvertisedHost`，配对链接可改用用户自备通道（Tailscale / Headscale /
  WireGuard / Cloudflare Tunnel / frp）给出的主机名或 IP；`MobileCpState` 增加 `advertisedHost`、
  `pairingHost` 与 `pairingReachability`。认证、`mobilecp.v1` 协议与 TLS 公钥固定都不变。

  Adds `mobileCp.setAdvertisedHost` so the pairing link can advertise a host from a user-provided
  channel, plus `advertisedHost` / `pairingHost` / `pairingReachability` on `MobileCpState`. Auth,
  the `mobilecp.v1` protocol and TLS key pinning are unchanged.

- ac0eec6: feat(mobilecp): 新增 `mobileCp.setDiscoverable`，`MobileCpState` 增加 `discoverable`：允许手机连接时
  是否用 mDNS 广告控制服务（只给已配对的手机刷新电脑的 host:port）。广告里没有配对密钥、设备 token 与
  私钥，不是凭据；认证、`mobilecp.v1` 协议与 TLS 公钥固定都不变。

  Adds `mobileCp.setDiscoverable` and `discoverable` on `MobileCpState`: whether to advertise the control
  service over mDNS when phone access is on (paired phones only). The advertisement carries no pairing
  secret, device token or private key and is not a credential; auth, the `mobilecp.v1` protocol and TLS
  key pinning are unchanged.

- 2bf0124: feat(mobilecp): 已鉴权连接上的双向文件传输（单文件 25 MiB）。

  新增手机协议 `files.info` / `files.put.*` / `files.list` / `files.get.chunk`，以及状态里只读的
  `fileTransfer`（电脑「Nomi Mobile/From Phone」与「To Phone」路径）。文件只走已经配对并鉴权的
  连接，不经网盘或 Nomi 服务器；超限明确报错，不截断。设置页展示落盘位置。

- 46ed72b: feat(mobilecp): 设置页可开关「允许手机连接」、显示配对二维码/链接并撤销已配对设备（默认关闭）。

  设置 → 隐私与权限 → 手机：默认关闭「允许手机连接」，开启后可生成配对二维码/链接，
  并可撤销已配对设备；新增 `mobileCp.*` 应用契约与中英文案。隐私与安全说明补充手机控制面
  默认关闭、未开启时只听回环，开启后局域网连接必须认证、链接当口令、令牌可撤销。

  Settings → Privacy & permissions → Phone: "Allow phone connections" is off by default; when
  enabled it shows a pairing QR code/link and lets you revoke paired devices. Adds the
  `mobileCp.*` app contract and zh/en copy, and documents the off-by-default phone control plane
  in the privacy & security docs.

- edf6f55: feat(mobilecp): 短码配对必须由电脑确认这台手机后才签发令牌。

  新增 `mobileCp.shortCode` / `cancelShortCode` / `confirmPair` / `rejectPair`，以及手机协议
  `pair.offer`。短码 5 分钟有效、最多 5 次猜错，不进状态与日志；不能经中继配对。设置页可显示
  短码并确认 / 拒绝待配对手机。现有 `nomi-phone://pair#` 链接保留。

## 0.3.4

### Patch Changes

- feat(chat): 新增会话导出（Markdown / JSON；思考与工具轨迹默认关闭，勾选后可能含工具入参出参；桌面端系统保存框，内容上限 12MB）

## 0.3.3

### Patch Changes

- refactor(models): 精简模型高级配置与全局上下文档位。模型页去掉显示协议、全局档位、严格模式和请求体上限界面，模型详情去掉标准窗口与默认长上下文开关；会话上下文滑杆保留。升级后旧的全局 contextTier 与模型级 longContext / ctxStandard 不再生效；严格模式不再进入运行时配置（状态里仍可能残留字段）；已保存的请求体上限仍生效但界面不可再改
- feat(theme): 收敛内置纯色主题并还原四款棱镜配色。选择器不再列出浅色/深色（仍作自定义主题基底），默认改为雪花石膏；纸白与奶油迁到雪花石膏，冷雾迁到水晶，暖墨迁到炭灰，石墨迁到黑曜，已保存的浅色/深色分别迁到雪花石膏/黑曜；跟随系统浅色为雪花石膏、深色为黑曜，图片主题为黑曜

## 0.3.2

### Patch Changes

- feat(cli): 满血接入 Antigravity、加速模型发现并过滤非文本模型
- feat(ui): 升级光学棱镜视觉、浅水波试管并修复 Grok 模型发现

## 0.3.1

### Patch Changes

- 4d69529: fix(tasks): 修复托管会话（CLI 底座）无法发送 Nomi 后台任务的问题，改由内核单写者在空闲会话中写入任务记录（`tasks.handoffFromChat` 新增可选幂等键 `messageId`）

## 0.3.0

### Minor Changes

- 7885dae: feat(acp): 完整接入 ACP 会话更新（计划、工具、diff、终端、子 agent）、按原生选项审批、动态斜杠命令与会话 resume/list；新增 harness.tabCommands 与 harness.listAcpSessions

## 0.2.2

### Patch Changes

- fix(chat): 修复托管对话观察超时、ACP 工具展示与长上下文切换，加固工具参数与事件缓冲

## 0.2.1

### Patch Changes

- eb42c70: 增加仅聊天窗口可用的托管对话契约、generation/turn 定向停止、运行时状态事件和明确的能力降级文案；发送、切换、迁移与审批保留危险操作权限检查。
- a520a7e: 为托管运行时增加 runtimeResolve 与可选会话的 capabilities/choices 合同，并补充本机 Claude 首用、缺失可执行文件、未验证登录、无项目和恢复未知的中英说明。

## 0.2.0

### Minor Changes

- c6854cb: feat(side-workspace): 新契约过程 `sideTerminal.open / write / resize / sync / close / closeAll`（按标签 id 建交互式 PTY，`write` 上限 65536 字节）；终端分屏、清屏、切换目录、重启、关闭确认等界面文案新增中英文案。/ New contract procedures `sideTerminal.open / write / resize / sync / close / closeAll` for the built-in terminal (one interactive PTY per tab id, `write` capped at 65536 bytes); the terminal UI strings (split, clear, change directory, restart, close confirmation) gain their zh/en entries.

### Patch Changes

- c6854cb: feat(gateway): 熔断降级开关进入契约：`gateway.setOptions` 接受 `failoverEnabled`，`gateway.state()` 返回它；「三方供应商」卡片右上角的开关、说明与「开启熔断降级后才会自动换供应商」提示新增中英文案。/ The circuit-breaker switch becomes part of the contract: `gateway.setOptions` accepts `failoverEnabled` and `gateway.state()` reports it; the switch in the Third-Party Providers card header, its tooltip and the updated provider-order hint gain their zh/en strings.
- c6854cb: fix(contract): `project.remove` 的输出改为无返回值（以前声明 `null`），Go 侧同步补了契约输出与二次删除的用例。/ `project.remove` now declares no output instead of `null`; the Go side gains contract-output and double-remove tests.

## 0.1.2

### Patch Changes

- 35ca37e: feat(contract): 定时 / 持续任务的 `cli` 执行者在档位模式（`presetId`）下可以不传 `cli`，执行参数由内核按触发时的当前档位解析；显式执行者仍要求 `cli`。补齐公开契约里 `newTabSource` 与 `helperModel` 字段的说明（新会话默认来源与后台辅助请求模型）。 Tasks with a `cli` executor can omit `cli` when `presetId` is set; the kernel resolves the current preset at trigger time. Explicit executors still require `cli`. Also documents the public `newTabSource` and `helperModel` fields (default source for new sessions and the helper model for background requests).

## 0.1.1

### Patch Changes

- 5fe61e1: fix(workspace): 新增浏览器标签原生子视图的 `browserWindow.*` 契约（show / setRegion / navigate / reload / close / closeAll / sync，以及 loaded / closed 事件，仅限对话窗口调用）和相关中英文文案。 Add the `browserWindow.*` contract for the browser tab's native child view (show / setRegion / navigate / reload / close / closeAll / sync, plus loaded / closed events; chat window only) and the related zh/en strings.
- b27ece0: feat(cli): 新增 `cli.launcherGet` / `cli.launcherSet` / `cli.launcherTest`（仅限对话窗口，设置与测试标为 dangerous）以及本机登录、自定义启动命令的文案。 Add `cli.launcherGet` / `cli.launcherSet` / `cli.launcherTest` (chat window only; set and test are dangerous) and strings for local sign-in and custom launch commands.

## 0.1.0

### Minor Changes

- 1ec2af9: feat(contract): Agent 看板的契约：新增 `fleet.state`、`fleet.archive` 与 `fleet.changed` 事件（受管与外部 agent、占用与整机负载）；补上看板与负载指示的中英文案。/ Agent board contract: adds `fleet.state`, `fleet.archive` and the `fleet.changed` event (managed and external agents, usage and machine load); zh / en copy for the board and the load indicator.
- 0e6edc9: GitHub 连接：本机 gh 登录每个主机只能接一个（不能重复添加）；同一个账号再用令牌添加时可以选替换原来的或保留两个；gh 换了账号后，连接会说明当前账号并可以确认改用。
- a98d631: feat(contract): 桌面设置多了受保护文件夹 `protectedPaths` 与放行的环境变量 `cliEnvAllow`，新增 `desktop.protectFolder`、`desktop.unprotectPath`、`desktop.setCliEnvAllow`；补上相应的中英文案。/ Desktop settings gain `protectedPaths` and `cliEnvAllow`, with new `desktop.protectFolder`, `desktop.unprotectPath` and `desktop.setCliEnvAllow`; matching zh / en copy.
- 9ea9699: agent 页可以看到安装 / 更新要用的本机环境：Node.js 版本与路径、npm，以及当前 Node 满足哪些 agent 的最低要求（新增契约查询 `cliUpdate.environment`）。装到用户目录的 agent 不再被 PATH 上更早的旧版本挡住：装好后探测与启动都优先用它，重启后仍然有效；改用全局安装后恢复按 PATH 查找。Node 版与 Go 版一致。
- ba7efe1: feat(contract): 新增 `harness.sandboxReply`（回答沙箱授权请求：session / always / deny）、`desktop.setCliSandbox`、`desktop.removeCliSandboxAllow`；标签状态多了 `sandboxPending`，标签列表状态多了 `sandbox`（on / off / unsupported），桌面状态多了 `cliSandbox`、`cliSandboxSupported`、`cliSandboxAllow`；补上相应的中英文案。/ Adds `harness.sandboxReply` (answer a sandbox request: session / always / deny), `desktop.setCliSandbox` and `desktop.removeCliSandboxAllow`; tab state gains `sandboxPending`, the tabs state gains `sandbox` (on / off / unsupported) and the desktop state gains `cliSandbox`, `cliSandboxSupported` and `cliSandboxAllow`; matching zh / en copy.
- 4070aab: 运行中可以继续发消息，不会打断这一轮：Enter 把消息插入这一轮（下一个工具步骤交给 agent / Nomi），Ctrl/⌘+Enter 排队到这一轮结束再发。消息先显示在输入框上方的待发列表里，交出去之前可以撤回修改或删除；在输入框按 Esc 停止这一轮并把待发消息合成一条马上发出。插入的消息显示在回复中间。Claude Code、Codex、Grok 与 Nomi 对话支持插入，Gemini、dsh 暂时只能排队。Node 版与 Go 版一致。
- aa5a4cb: feat(computer-use): 契约新增 `computer.*`（状态、安装与更新、授权引导、设置、紧急停止、隔离沙箱、谁在操作桌面）与事件 `computer.activity` / `computer.changed`；确认请求的 `rememberGroup` 多了 `computer`。/ The contract adds `computer.*` (state, install and update, permission guide, settings, emergency stop, isolation sandbox, who is operating the desktop) and the `computer.activity` / `computer.changed` events; confirm requests' `rememberGroup` gains `computer`.
- 7abb8a5: `ai.chat.*`：消息新增 `context`（用户消息注入的背景）与 `steps`（上一轮工具循环的原样记录），流式块新增 `steps`；`mem.context` 新增入参 `exclude` 与返回 `ids`。
- 172670d: feat(contract): 新增 `project.*` 过程与 `project.changed` 事件；`harness.tabCwd` 换成 `harness.tabProject`，删除 `harness.setCwd` / `pickCwd` / `tabPickCwd`；`harness.tabCreate` 只收 `projectId`；`harness.gitDiff` 多返回 `gitRoot`。契约版本升到 3.0。
- 7abb8a5: `ai.chat.*` 的 `usage` 新增 `breakdown`（系统提示、工具定义、记忆、用户、助手、工具、思考，加起来等于 `contextTokens`）。
- 863dad7: 设置 → 外观新增「我的主题」：填强调色、背景、表面、文字 4 个颜色（或一次粘贴一组）即可新建主题，其余颜色自动推导并做对比度修正，编辑时实时预览；可以浅色、深色各配一套跟随系统切换，逐个调整颜色，加背景图；支持导入、导出主题包（`.nomitheme.json`，带背景图时为 `.nomitheme`）。
- ccbbfb9: fix(gateway): 故障转移看得见：网关重连 / 换供应商时发 `gateway.retrying`，Nomi 对话等待时显示「ProvA 返回 503，换到 ProvB 继续」；消息底部写实际回答的那一家（不再总写选中的那家）；不到 0.1 秒的耗时照实写，不再显示「0ms」。
- 1ec2af9: feat(contract): 新增 `fleet.pause`、`fleet.resume`、`fleet.setAutoPause`，看板状态带上内存压力；补上内存守护的中英文案。/ Adds `fleet.pause`, `fleet.resume` and `fleet.setAutoPause`, and the board state carries memory pressure; zh / en copy for the memory guard.
- 1ec2af9: feat(contract): 看板卡片的 `paused.by` 多了 `nomi`（Nomi 暂停的），新增 `held`（内存紧张时在待进行里排队）；补上排队、派出者等中英文案。/ Board cards' `paused.by` gains `nomi` (paused by Nomi) and a new `held` flag (waiting in To do while memory is low); zh / en copy for queueing, the dispatcher and more.
- 2029912: 新增「设置 → 外部连接」：可以复用本机 gh 登录或粘贴令牌连接 GitHub（令牌经系统加密保存，Nomi 不读取 gh 的令牌），宽权限会如实提示。任务可以授权只读查看指定仓库的 issue、PR、CI 与通知，对话里也能让 Nomi 查看；Nomi 也能在后台无界面地执行任务，需要你决定的操作会停下来等你批准。
- 25c09ad: feat(contract): 桌面设置多了命令白名单 `commandRules` 与 `desktop.removeCommandRule`，确认请求可带 `rememberRule`。/ Desktop settings gain the `commandRules` allowlist and `desktop.removeCommandRule`, and confirmation requests can carry `rememberRule`.
- a8eb3da: Nomi 的工具授权放进对话窗口：对话窗口开着时，写文件、跑命令等确认以授权卡片显示在输入栏上方（允许 / 拒绝 / 本次运行不再询问 / 查看详情），不再弹到诺米；诺米被关掉时打开对话窗口来问，不再把她叫出来；对话窗口没开时照旧由诺米问。Nomi 需要新文件夹时，对话里显示「请求访问文件夹」卡片（建议的位置、读 / 写、理由）：点「授权」直接生效，「选择其他文件夹…」才打开系统选择框；不存在、不是文件夹或范围太宽的位置不能直接授权。破坏性操作和云端首次发送提示直接展开详情，出现 1 秒后才能确认。Node 版与 Go 版一致。
- 568c407: Nomi 对话的上下文按模型优化：每轮带多少历史改为按实际路由到的模型的上下文窗口计算（为回答预留输出空间），不再固定 8K token；用到输入预算的 95% 时，发送前自动把较早的对话压缩成摘要（同其它 CLI），对话里显示一条可展开的「已压缩」分隔线；`/compact` 可随时手动压缩。新增契约查询 `gateway.nomiContext`。Node 版与 Go 版一致。

  工具循环每轮的步数上限从 5 步放宽到 20 步，读写文件等多步任务不再中途停下。

- c7f967c: feat(core): Nomi conversation workspaces. `ChatOptions.extra.cwd` reaches tools as `ToolExecContext.cwd` and is validated in the core (`PermissionBroker.workspaceOf`: a directory the user chose via `knownDir`, not a filesystem root, the home folder or its ancestors, Documents / Desktop / Downloads themselves, system folders or deny-listed paths); unknown workspaces are dropped. Desktop file tools use `guardIn` / `authorizeIn` inside a workspace and fall back to the user's granted scopes with the original authorization outside it (`guardWorkspaceOrGranted`, never auto-approved), `workspace_run` (`requiresWorkspace`, hidden by `toAiSdkToolSet` without a workspace) runs commands with the CLI tabs' environment, timeout, output cap and abort, and `delegate_to_cli` inherits the workspace. `HarnessOrchestrator` gets `autoApprove` (default on, `harness.permissionDefaults({ autoApprove })`, `HarnessTabsState.autoApprove`): new tabs default to `bypass` and keep it across restarts; tabs on the old default migrate once. Nomi's chosen workspaces now enter the recent-directory list. The default working directory is `<documents>/nomi`, created on first use; a persisted main-tab cwd equal to the old default (Documents) migrates to it.
- 89bbb9f: 新增「任务」：交代一次，Nomi 一直记着。侧栏会话列表上方多了「任务」入口（带「需要你」角标），可以新建按时间运行或手动运行的任务，授权卡片确认后才创建；任务停下来等你时（批准、补充信息、验收、核对）集中在「需要你」里处理，也可以暂停、取消、撤销授权。原来的提醒与定时任务一并列在任务页，点开仍在日程里编辑。
- d3d1914: feat(providers): 第三方供应商链接接入（docs/design/provider-link.md）：网页上的 `nomi://provider/import` 一键导入地址与 Key（兼容 Cherry Studio 的格式），`nomi://provider/connect` 走网页授权（PKCE，Key 不出现在链接里）；「设置 → 模型与供应商」可填网址发起授权。都要在 Nomi 里确认后才保存，同地址的更新已有的第三方供应商。Node 与 Go 两个版本一致。确认框只写能核实的来源（链接导入不显示链接自带的网站名）；开着代理软件 fake-ip 时也能授权；添加后自动拉取模型列表。
- 18b4428: feat(contract): 新增 `harness.messageAgent`（在子任务侧栏里直接对 CLI 子代理说话，结果带 `via` / `reason` / 关联标签 `tabId`）；`tasks.followUp` 接受 `images`（最多 8 张，可以只带图片）；补上直接对子代理说话的中英文案，删掉「后台 Nomi 追问只能发文字」。/ Add `harness.messageAgent` (message a CLI subagent directly from the side panel; the result carries `via` / `reason` / the linked `tabId`); `tasks.followUp` accepts `images` (up to 8, images alone are fine); zh / en copy for direct subagent messages, and drop the "text-only follow-ups" notice.
- f053e05: feat(contract): `tasks.trace` 列出每次执行（`attempts`，追问的原话在 `note`）和正在跑的那次写到一半的快照（`live`）；新增 `tasks.steer`（运行中插话）、`tasks.followUp`（结束后追问）和 `tasks.live` 事件（正文增量、工具步骤、插话）；补上侧栏追问与实时更新的中英文案。/ `tasks.trace` lists every attempt (`attempts`, with the follow-up text in `note`) plus a snapshot of the running one (`live`); add `tasks.steer` (interject while running), `tasks.followUp` (follow up after it ends) and the `tasks.live` event (text deltas, tool steps, interjections); zh / en copy for side-panel follow-ups and live updates.
- 8314ee7: 任务页多了看板视图：按进度（待开始 / 进行中 / 需要你 / 待验收 / 已结束）或按重要程度分列，可按类型筛选。任务可以设重要程度（紧急 / 高 / 中 / 低）和类型（编程、审查、调研、写作、盯着某处、杂事），新建时选，也能在详情里改；没选类型时按执行者自动判断。
- 1735daf: 持续任务可以交给已装好的 agent 执行：在独立的 git worktree 里改代码，审批按授权等级与命令分类判定（授权外直接拒绝、要人的进任务收件箱），完成后进验收，改动由你在验收卡片上点「回填到工作区」再拷回。Nomi 起草任务时也能选 agent 执行。
- 241125e: 持续任务可以由事件触发：网页 / RSS 有变化、GitHub 仓库的 issue / PR 动态或 CI 跑完、文件夹里有新文件、agent 一轮结束、知识库更新。新建的事件任务先只记录发现的事，你在任务详情里选择「处理这些」或打开「以后自动处理」。
- b4f9ec9: 持续任务可以做对外的动作了：在授权里逐项勾选「在 issue / PR 下评论」「从 nomi/ 分支开 PR」，或勾选本机 MCP 服务器的工具（只读之外的都算对外动作，属于最高授权等级）。每个对外动作执行前先记下意图；应用重启后不确定有没有发出去时，GitHub 评论和 PR 会先自动核对，查不了的在任务详情里列出来请你确认。事件触发也可以用 MCP 服务器的只读工具（如邮件、日历），有新条目就算一件事。只接本机（stdio）MCP 服务器。
- 4070aab: 工作台新增「执行轨迹」开发者工具：助手消息操作栏打开右侧抽屉，查看这一轮的时间线与耗时、工具调用的参数与输出、经过网关的模型请求（可看请求与响应正文）和 agent 子进程的原始收发，方便排查工具调用和任务执行问题。agent 标签与 Nomi 对话都支持，Node 版与 Go 版一致。

### Patch Changes

- bf74f72: fix(security): `harness.messageAgent` 标为 dangerous，且仅限对话窗口调用；补充命令审核会发送命令全文、以及没有系统沙箱时不会自动执行命令的文案。/ Mark harness.messageAgent as dangerous and chat-window-only, and add strings that command review sends the full command and that commands are not auto-run without an OS sandbox.
- 5a60967: fix(agent): `/agent 名字 需求` 直接派出 agent，派不出去时说明原因，不再由对话模型回一句当作已经交出。`NOMI_USE_MOCK_CLI=1` 从 `apps/desktop-go` 启动也能找到仓库里的假 CLI；假 CLI 不提供更新到正式版。新建任务的代码目录菜单不再被对话框挡住，新建任务默认改为手动运行。 / `/agent name request` starts the agent directly, and a failed handoff is explained instead of a normal reply that looks like success. `NOMI_USE_MOCK_CLI=1` finds the repo mocks when the app starts from `apps/desktop-go`. Mock CLIs are not offered an update to a real release. The code-folder menu in a new task is no longer hidden behind the dialog, and a new task defaults to run manually.
- 3cf04b1: feat(chat): 问题卡的契约事件与中英文文案（ai.userQuestion、看板「等你回答」）。/ Contract events and zh/en copy for the question card (ai.userQuestion, agent-board waiting state).
- ccbbfb9: feat(desktop): 桌面操作记录保留 30 天并分页显示，活动会话也分页。
- 5e21cdb: fix(character): 角色运行时判断 mapping 是不是 2.0.5 旧模板时带上包声明的表情（`AvatarMapping.set(mapping, expressions)`，`AvatarStage` 传 `character.capabilities.expressions`），与 validatePack 一致：声明了 `tears` 表情、把 `sad` 映射到它的自定义包不再被误判、整张映射被换成默认映射；没声明对应表情的 2.0.5 模板照旧回退。角色包快照（`character.getActivePack`）新增 `expressions`，覆盖包也把声明传给运行时（Node 与 Go 内核相同）。
- 9165114: feat(contract): 沙箱授权请求多了 `read`（读单个密钥文件）；沙箱「始终允许」的项可带 `project`；任务授权多了可选的 `sandbox`（预先允许的类别）；补上相应的中英文案。/ Sandbox requests gain `read` (a single secret file); "Always allow" entries can carry `project`; task grants gain an optional `sandbox` list of pre-allowed categories; matching zh / en copy.
- 2603f92: fix(cli): Codex 等 agent 登录报「device code request failed with status 403 Forbidden」——从 Finder / Dock 启动时 Nomi 拿不到终端配置（如 ~/.zshrc）里的 https_proxy，登录请求直连被官方服务按地区拒绝。现在读登录 shell 时一并读代理变量，加给 agent 的子进程（本机地址不走代理，网关不受影响），官方账号里新增「沿用终端里的代理」开关（默认打开）；登录被 403 拒绝时给出原因、检测到的代理和「沿用终端代理并重试」按钮。
- 7ad369f: fix(cli): `cliAccount.remove` accepts `stopExternal` and reports `ACCOUNT_EXTERNAL_BUSY` with the pids still using the account (see cli-thirdparty-effort-login).
- 16df054: feat(chat): 问题卡的来源加上 Codex 与 ACP。/ The question card's source now includes Codex and ACP.
- c0bc9ac: feat(chat): 上下文档位的契约字段与中英文文案

  网关选项增加 contextTier。模型设置里的档位说明，以及未识别模型按 256K 估算的提示，中英文都写上。

- 7ecf142: feat(contract): `harness.gitBranches` 列出本地分支，`harness.gitCheckout` 切换或新建分支（有会被覆盖的改动时返回 code dirty）。/ `harness.gitBranches` lists local branches and `harness.gitCheckout` switches to or creates a branch (code dirty when uncommitted changes would be overwritten).
- df95d1b: refactor(core): per-instance `CoreScope` (locale, verbose logging, private root, `CliTrace`) replaces module-level state; `ContractError` is matched by name and code; `persona.systemPrompt` returns the kernel-built prompt. `personaSchema` gains an optional `pronoun`, with `personaPronoun` / `pronounForms` helpers and neutral 它 / it defaults.
- 42dc378: feat(contract): 持续任务落地 worktree 的结果多了 `branch`（改动提交到的新分支）；cli 执行器多了可选的 `baseBranch`（基线分支）。/ Landing a task's worktree now returns `branch` (the new branch the changes were committed to), and the cli executor takes an optional `baseBranch`.
- 7200e84: fix(chat): 分叉没有项目的会话时，副本不再被归进当前打开的 Nomi 对话的项目（#308）。
- dd5eec9: feat(contract): 新增只在对话窗口可用的 `migration.chatHistory` 查询，交出 Go 版首启从 Electron localStorage 抽出的 `ai-chat:*` 键（`none` / `ready` / `failed`），供视图幂等导入旧对话（#181）；Node 版内核恒返回 `none`。
- 8559e9f: feat(contract): 新增 `history.deleteTab`（按标签当前的原生会话标识结束进程并删除记录，标为危险操作），供侧栏删除运行中的 agent 会话。/ Add `history.deleteTab` (stops the process and deletes the record by the tab's current native session id, marked dangerous) for deleting running agent sessions from the sidebar.
- 77062be: feat(island): 新事件 `nav.openItemRequested`：灵动岛上点「打开」时对话窗口跳到那一条。/ New event `nav.openItemRequested`: the chat window jumps to the item opened from the Dynamic Island.
- c004b2f: 灵动岛设置契约增加大、中、小尺寸枚举，旧响应默认大，并支持独立更新尺寸。
- 0211be6: feat(contract): 新增 `ext.mcpAuthorize`（dangerous）与 `ext.mcpClearAuthorization`；MCP 状态多了 `authorization-required`，服务条目可带 `oauthClientId`、`auth`、`hasAuthorization`；流式 `reasoning` 块可带可选的 `phase: start | end`。/ Adds `ext.mcpAuthorize` (dangerous) and `ext.mcpClearAuthorization`; MCP status gains `authorization-required`, server entries can carry `oauthClientId`, `auth` and `hasAuthorization`; streamed `reasoning` chunks take an optional `phase: start | end`.
- e916b9e: fix(tasks): 去掉预算拦截：任务的 `budget` 只剩 `maxRetries`，删除预算相关的文案。 / Remove budget interception: a task's `budget` only keeps `maxRetries`, and the budget strings are removed.
- ab0a3db: feat(chat): 契约与文案：确认卡片的「这个对话里不再询问」。/ Contract and copy for "Don't ask again in this conversation" on confirmation cards.
- 6de0750: fix(preview): 文件预览打开超过一小时后，保存会重新核对工作区和文件并换新的保存许可；文件被改过、换过或不再允许写入时不会覆盖，草稿可以复制或确认后放弃（#324）。 / After a file preview has been open for more than an hour, saving re-checks the workspace and the file and issues a new grant when the bytes are unchanged. An external edit, a replaced file, or a revoked permission is not overwritten, and the draft can be copied or discarded (#324).
- 0d9a30d: fix(cli): agent 正在运行时改了项目的文件夹，这一轮结束后按最新的项目同步——主文件夹变了就换工作目录（带上前文），其余文件夹变了就重启常驻进程，下一轮按新的文件夹工作；标签不再用项目或项目被删时也断开旧进程（#309）。
- 9e5b580: feat(contract): `gateway.upsertProvider` 的 `keys` / `newKeys` 可带 `note`（Key 备注，最多 200 字，空串清除）；补上 Key 备注、Agent 看板关闭标签与批量关闭空闲进程、提醒合并分隔符的中英文案。/ `gateway.upsertProvider` `keys` / `newKeys` accept `note` (a key note, up to 200 characters, empty clears it); zh / en copy for key notes, closing tabs and idle processes in bulk on the Agent board, and the merged-reminder separator.
- ab388c2: feat(cli): drop `cli.pluginAdd`, `cli.pluginRemove`, `cli.pluginTest`, the external CLI spec schemas and `harness.tabCreate`'s `pluginId` (see remove-external-cli).
- 010c6a1: feat(cli): official accounts no longer have a `local` flag and `ACCOUNT_LOCAL` is gone; every account is a Nomi-managed config folder (see remove-local-sign-in).
- 3197adc: feat(contract): 增加对话窗口专用的文件预览、目录、修订保存与外部资源契约，补齐预览与图片操作的主题令牌和中英词条。
- 6841bef: Chat usage chunks and agent messages can include `responseModel`: the model name an upstream provider returned when it is not the model that was requested. The turn footer explains that name in both languages.
- 86e2ebd: fix: add an optional source-edit flag to the resource preview open contract while preserving default preview behavior.
- d05e1ea: perf(memory): the local AI gateway process now starts on first use (sending a chat message, opening a CLI tab, enabling terminal commands) instead of at launch. Crash restart and the crash fuse work as before. The main process loads undici only when it makes its first upstream request. The contract IPC server can count a window's in-flight calls (`inflightFor`).
- bb0e8c8: feat(confirm): 确认请求新增 `sessionCommand`，`desktop.confirmAnswer` 新增可选的 `session`（本会话始终执行这条命令）。/ Confirm requests gain `sessionCommand` and `desktop.confirmAnswer` gains an optional `session` flag (always run this command in this conversation).
- 53a474c: feat(chat): 新增弹出的侧边聊天在窗口之间交接内容用的契约（`chatWindow.handoffPut` / `chatWindow.handoffTake`，只在内存里），以及「新侧边聊天」「侧边聊天 N」的文案。/ Add the contract for handing a popped-out side chat's content between windows (`chatWindow.handoffPut` / `chatWindow.handoffTake`, memory only), plus the "New side chat" and "Side chat N" strings.
- 85b017c: feat(chat): 新增标签弹出窗口的契约（`chatWindow.detachTab` / `detachedTabs` / `dockTab`，事件 `chatWindow.detachedChanged` / `chatWindow.tabDocked`），以及标签排序、向右拆分、在新窗口打开、放回主窗口和子任务悬停卡片的文案。/ Add the contract for popping side tabs out into their own window (`chatWindow.detachTab` / `detachedTabs` / `dockTab`, events `chatWindow.detachedChanged` / `chatWindow.tabDocked`), plus strings for tab reordering, split right, open in new window, move back to main window and the sub-task hover card.
- 4e2760c: `tasks.trace` 读出后台 Nomi 最近一次执行的工具步骤，供子任务侧栏使用。补上进程内子代理和后台 Nomi 在侧栏里的说明文案，并去掉不再使用的子任务输入框占位。 / `tasks.trace` returns the latest background-Nomi attempt's tool steps for the sub-task side panel. Add the side-panel notes for in-process subagents and background Nomi, and drop the unused sub-task composer placeholder.
- 88bcadc: feat(contract): `delegate.completed` 的结果可带 `followUp`（委派结束后在子任务里接着跑的一轮）；补上子任务面板的中英文案。/ `delegate.completed` results can carry `followUp` (a later turn in the sub-task after the delegation finished); zh / en copy for the sub-task pane.
- d511566: fix(core): normalize Windows 8.3 short vs long paths in knownDir / samePath / rememberCwd, and use native realpath for desktop workspace checks so quality and e2e-headed no longer fail with workspaceOf / invalid_path (E37). Declare autoApprove on HarnessTabsState.
