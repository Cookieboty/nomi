# @nomi-ai/i18n

## 0.5.21

### Patch Changes

- a345bba: perf(desktop,ai-chat): optimize startup latency, transport resilience, composer UX and render performance
- 9e1ca34: feat(desktop,contract): add cross-machine relay host switching, static key links and headless nomi-daemon

## 0.5.20

### Patch Changes

- 2652803: feat(desktop): streamline AI reply layout, card image lightbox, edge-hover sidebar, compact composer chips, and context vial popover

## 0.5.19

### Patch Changes

- 4b7f3d2: fix(plugins,gateway): harden plugin secret capture, balance host guard, and conversation export redaction

## 0.5.18

### Patch Changes

- feat(usage,provider): 重做个人中心订阅面板并支持三方供应商 Coding Plan 多窗口配额。

## 0.5.17

### Patch Changes

- feat(ui,desktop-go): 新增 SSH 远程项目（从 ~/.ssh/config 选择或自定义连接、测试连接、浏览远程目录），重做 SSH 项目对话框，输入区上下文栏改为运行环境 / 项目 / 分支三栏；拦截空白区域的原生右键菜单。

## 0.5.16

### Patch Changes

- fdc55de: feat(media): 按模型能力路由万相、千问与 Gemini 新版生图协议，新增视频生成工具（Seedance / 万相文生与图生视频）、对话视频播放与 HTTP Range 拖动支持。

## 0.5.15

### Patch Changes

- a73a776: feat(fleet,mainchat): 内存守护升级为两层自愈：优先仅强杀超限工具子进程并保留 CLI 主进程注入降并发提示继续执行；需整树强杀时先原子围栏落盘明确中止原因（不再覆盖为重启文案或误标已停止生成），并在冷却且内存缓解后有界自动续跑完成剩余任务。

## 0.5.14

### Patch Changes

- 588ea3f: fix(ai-chat): 修复 Nomi 会话与变更视图的一组问题：导出 Markdown/JSON 包含全部历史而不只是已加载的分页；失败、仅预览和剪贴板写入不再计入「已更改」文件；中途补充在压缩与分叉后仍保留；子目录打开 Git 仓库时能显示增删数并查看 Diff；CRLF 文件在 Diff/编辑间切换不再误标未保存、保存不擅自改换行；分叉「全部轮次」不再被 40 轮上限截断；按 ↑ 找回带附件的提问不再露出内部标记并沿用新附件；`replaceAll` 多处替换的行数统计反映实际替换次数（拿不到次数时提示统计不完整）。

## 0.5.13

### Patch Changes

- feat(desktop): 升级跨平台 CLI 内存治理（三平台真实物理/交换内存采集、进程组孤儿捕获、Linux 独立 scope 隔离、全路径托管与双预算熔断、崩溃防孤儿账本与循环保护），新增工作区素材批量导入空间画板与委派后台结果移交，完善 CLI 分级授权选项与移动端 Bot 交互。

## 0.5.12

### Patch Changes

- fix(chat,bots,plugins): 统一 Bot 附件归属与无头 CLI 附件读取、校验工作流可执行步骤并优化控制台与插件空间画板加载；按会话去重非破坏性授权并收紧浏览器接管权限；修复托管会话准备期取消竞态、ACP 启动失败分类及运行时友好错误提示。

## 0.5.11

### Patch Changes

- ca3da5b: feat(chat): 默认开启 AI 生成的 Tab 续聊提示，可在隐私设置中关闭。Codex 和 Claude Code 可通过当前登录账号独立生成下一句，按 Tab 填入草稿。生成失败时保留本地提示。
- ca3da5b: fix(chat): 输入框的 Tab 补全优先提示本轮明确的下一步，过滤否定结论、代码示例和截断的长句。Esc 只收起当前会话的提示。

## 0.5.10

### Patch Changes

- bcfa193: fix(bots): 同一 Bot 有多个运行或排队任务时可选择要中止的任务。中止后，迟到的步骤更新不会恢复运行。手动文件夹授权按工作流隔离，支持在设置中单独撤销。旧开发版中未区分工作流的额外授权需重新确认。

## 0.5.9

### Patch Changes

- 22a442d: feat(bots): Bot 可保存任务计划，在需要登录、验证或个人决定时暂停并接续原任务。手动运行可按授权搜索知识库与记忆、管理提醒、操作内置浏览器并在项目中新建 Word、Excel 和 PDF。支持定时读取公开网页、配对手机审批与失败提醒。Bot 网页任务可在隐藏原生 WebView 中后台运行，仅在登录、验证码、文件传输或敏感授权时请求用户接管。
- feat(bots): 统一 Bot 对话卡片与 X-Ray 流程回放视图，新增详情抽屉、实时流式状态与有效耗时持久化、多项目冲突保留分支与重试操作，并隔离一般型 Bot 沙箱与 Office 导出。
- a6654c7: feat(bots): 完善多项目 worktree 编排与统一审核落盘，加固 Computer Use 会话租约、隔离沙箱与来源授权校验，保持委派 CLI 的自动模式策略，并优化 Windows 流式更新节流与代码块语法高亮兼容性。

## 0.5.8

### Patch Changes

- a83c8a3: feat: 插件市场新增可选的产物库，重做统一产物库与右侧会话产物面板，支持文档、空间画板与生成图片按会话或项目同库管理；普通会话可保存回答、引用指定版本、继续修改原件并对比版本差异。
- fadb35d: feat: 新会话支持按项目仓库查看改动、切换或新建分支，同一工作树的多个文件夹合并显示。产物保存失败可重试，历史预览校验版本，自动清理辅助进程前复核进程身份。

## 0.5.7

### Patch Changes

- a1c2836: 工作台插件统一从插件市场安装。重装或替换版本后，已打开的插件页面和画板会自动重新连接，保留已保存的文档和插件设置。旧版插件需要在市场重新安装，换源或增加权限后需要重新授权。

## 0.5.6

### Patch Changes

- 667f1c7: Fix Codex MCP approval labels and duplicate responses. Show browser connection failures and expired computer actions in chat and prompt Codex to stop retrying them.
- e8be4c7: Fix session links to generated folders on Windows and add safe, read-only folder browsing in the chat workspace.

## 0.5.5

### Patch Changes

- 56d2c38: feat(bots): Reuse local GitHub CLI sign-in and linked accounts for GitHub workflows. Create missing connectors directly from workflow previews, browse accessible repositories, choose what to poll, and select workflows with Ctrl/Cmd+Enter without sending the draft. Use Ctrl/Cmd+Shift+Enter to run.
- 50aab60: fix(bots,chat): Restrict parallel connector steps to automatic reads, stop external writes when the journal is unavailable, and recover approved steps after a restart. Show editable action parameters in both chat and the approval inbox. Retain the original custom agent prompt and model when retrying an interrupted turn.
- 50aab60: feat(bots): Choose a CLI or built-in model in one shared picker for Bot creation and workflow generation, and personalize Bots with animated CLI pixel pets and multi-angle 3D portraits on transparent backgrounds.
- 50aab60: feat(bots): Give each Bot multiple workflows, conversational history and intent-based task suggestions. Preview a workflow example without starting a run or requesting approval. Show the generated response during review and after approval instead of internal receipts.
- 50aab60: feat(bots): Create a Bot from a preset or a short description, review automation settings before enabling, and edit starter messages or retry failed messages without losing the draft.
- 50aab60: feat(bots): Choose a model and track elapsed time while workflow generation is protected from accidental dismissal. Preview and edit workflows, browse templates by scenario and jump from failed runs to the relevant settings.
- fa75d20: fix(workbench): harden 2.6 plugin permissions, studio bridge scopes, bot governance, and workbench UI architecture
- f5dba84: feat(chat): move the CLI-mode toggle into the sidebar user menu, show the computer name at the bottom, and remove the empty-chat prompt cards
- 57a1799: Wire managed-conversation custom agents and prompt hooks via runtimeSend systemExtra, register enabled external agent drivers into mainchat as ext.<id> (exec/HTTP/ACP/stream-json), and fire turn:finished hooks after chat turns.
- 748b93f: Keep conversation sections together, open Bot creation in the main area from a separate sidebar section, and show only enabled Bots in the sidebar and search. Confirming a generated workflow creates and enables it in one step. The workflow dialog has a single close action.

## 0.5.4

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

## 0.5.3

### Patch Changes

- 39d762b: feat(contract,i18n): 为更新状态补充安装阶段、传输速率/体积字段与标题栏/安装中双语文案

## 0.5.2

### Patch Changes

- 869506c: feat(contract,i18n,ui): add provider balance/discovery and compaction insert procedures, locales, and brand icon updates
- fix(chat): shorten the conversation import label to “Import conversation (ZIP)” and reject non-ZIP selections.

## 0.5.1

### Patch Changes

- 47754c7: fix(ai-chat): 运行轨迹视口虚拟化新增 `ui.devtools.trace-virtualized`（长会话搜索不再卡）
- dad5a76: 修复 Nomi 全底座与蜂群模式转后台、会话历史分页与全量对齐、网关路由失败静默回退 ollama 报 404 问题；精简侧栏会话状态点，并以全屏弹窗打开设置。另补 #521 清空当前对话确认与结果提示、#523 Antigravity 官方/第三方/未配置/未知登录态文案与契约字段、#524 新建对话菜单隐藏未安装 CLI 相关文案。

## 0.5.0

### Minor Changes

- 942bfc7: feat(plugins): move third-party model providers into plugin marketplace and add sponsored slots (新增插件市场架构、迁出三方聚合预设并支持赞助扩展位)

  Moves third-party multi-model platforms (`openrouter`, `siliconflow`, `opencode-go`, `amux`, `routerone`) out of built-in presets into a declarative Plugin Marketplace (`plugin-catalog/` + `examples/plugins/providers/`) with SHA256/40-char commit verification, local developer directory import, automatic legacy user migration on startup, and reviewed sponsored provider slots (`sponsored_gen.json`). Built-in presets now focus exclusively on official first-party vendors, local runtimes, and custom endpoints.

  借鉴 Hermes `plugin-catalog` 设计将第三方聚合供应商迁入通用插件市场（新增扩展面板「插件市场」Tab 与添加供应商直达弹窗），支持 40 位 Commit SHA 锁定及 SHA256 校验安装、本地目录导入调试与升级老用户自动激活迁移；内置预设仅保留官方厂商、本地服务及带有效期与角标的付费赞助扩展位。

### Patch Changes

- 5d4cf35: feat(harness): 文件右键菜单统一（添加到当前对话 / 复制 / 删除只在侧边栏 / 复制文件地址 / 打开文件所在位置）；文件可拖到系统磁盘（新增 `workspaceDragOut` 原生拖拽与 `workspaceDragUrl` 兜底，以及 `workspaceReveal`、`workspaceClipboardFiles`、`workspaceTrash`）；去掉「剪切文件」文案
- 2350f3b: fix(chat): managed main Steer — honest insert/queue UX and queue-only fallback (#502 / 托管主对话运行中插入与排队提示)

  Adds `capabilities.steer` and the `conversations.runtimeSteer` procedure so the view can insert a message into a running managed turn (Enter) while Ctrl/⌘+Enter still queues until the turn ends. Backends that cannot take a mid-turn insert report `capabilities.steer` as unsupported, the composer then honestly shows queue-only copy and sends as a queue instead of pretending the message was inserted; `accepted: false` (turn already finished / backend refuses) also falls back to queueing. Pending messages can switch between queue and insert, and stopping to send now uses the explicit "Stop and send now" control instead of Esc. Updates the pending/steer copy in both languages.

  新增 `capabilities.steer` 与 `conversations.runtimeSteer` 契约：托管的进行中主对话可以用 Enter 插入一条消息，Ctrl/⌘+Enter 仍按排队处理到本轮结束。不支持中途插入的底座会如实显示「仅排队」提示并按排队发送，不假装插进去了；返回 `accepted: false`（本轮已结束或后端不收）同样回退为排队。待发消息可在排队与插入之间切换，打断本轮改用「停止并立即发送」按钮而不是 Esc。同步更新中英文提示文案。

- 576c7db: feat(sidebar): global Pinned section, clearer live/unread states, manual mark read/unread (#503 / 侧栏全局「已置顶」分区、运行与未读状态更醒目、手动标记已读/未读)

  Adds `harness.tabMarkUnread` and an `unreadAt` field on `conversations.runtimeUpdateMeta` so a conversation's unread state is stored in its metadata (CLI tab or Nomi conversation) instead of only in memory: manual "Mark as unread / read" now survives switching conversations and restarting the app, and is cleared when the conversation is opened. Pinned conversations are collected into a collapsible "Pinned" section at the top of the sidebar (sorted by pin time, deduplicated from their project groups, with a project-name badge), running / queued rows show a spinner and row highlight, unread rows get a bold title and an end-of-row dot, and errors get a high-contrast warning badge. Adds the "Mark as unread" / "Mark as read" strings in both languages.

  新增 `harness.tabMarkUnread` 与 `conversations.runtimeUpdateMeta` 的 `unreadAt`：会话未读状态写进元信息（CLI 标签或 Nomi 对话），不再只在内存里。手动「标记为未读 / 已读」切走会话、重启应用都还在，点开会话时清掉。置顶的会话集中到侧栏顶部可折叠的「已置顶」分区（按置顶时间排序、从项目组去重、带项目名角标）；运行中 / 排队显示转圈与行高亮，未读标题加粗并在行尾显示圆点，出错显示高对比度警示角标。中英文同步新增「标记为未读 / 标记为已读」。

## 0.4.0

### Minor Changes

- 7dabf29: feat(mobilecp): support QR pairing over self-hosted relay and redesign mobile connection settings (支持经中继跨网扫码配对并重新设计手机连接设置页交互与文案)
- 5b89e17: feat(swarm): add decentralized swarm collaboration APIs and desktop/mobile UI copy (新增去中心化蜂群协作契约与桌面/手机相关文案)

## 0.3.14

### Patch Changes

- feat(i18n): 贡献者纪念卡设置文案

## 0.3.13

### Patch Changes

- 33a45a1: feat(usage): 用量分析总览、顶栏今日消耗与账号订阅额度文案

## 0.3.12

### Patch Changes

- 799ee0d: feat(mobile): 新增「实验性功能」菜单与手机连接方式 Tabs，支持手机端底座切换、新建会话及重连上限控制

  Adds the "Experimental features" settings menu with "Connection methods" tabs and QR pairing, adds mobile session runtime switching and creation, fixes unmanaged/CLI mirror message sending, and caps automatic reconnects at 3 attempts before staying offline.

- 29738aa: feat(mobilecp): 设置 → 隐私与权限 → 手机新增「对外公布的地址（可选）」：填 Tailscale / Headscale /
  WireGuard / Cloudflare Tunnel / frp 这类自建通道给出的主机名或 IP，配对链接就改用它（留空 = 本机局域网
  IPv4），并显示当前链接公布的地址与可达路径。手机页常驻「电脑要保持开机联网」的提示。

  Adds an "Advertised address (optional)" field under Settings → Privacy & Permissions → Phone so
  pairing links can use a host from a user-run channel (Tailscale / Headscale / WireGuard / Cloudflare
  Tunnel / frp); empty falls back to the LAN IPv4. The current pairing host and its reachability are
  shown, plus a persistent keep-awake hint.

- 0091c26: feat(mobilecp): 设置 → 隐私与权限 → 手机新增「让已配对的手机在局域网里找到这台电脑（mDNS）」开关，
  只在「允许手机连接」开着时显示，跟着 `MobileCpState.discoverable` 走。广告里只有地址、电脑名与证书
  公钥，没有配对密钥或设备凭据；新手机仍然要用配对链接，浏览器里的手机页用不上，原生外壳可以。

  Adds a "Let paired phones find this computer on the LAN (mDNS)" switch under Settings → Privacy &
  Permissions → Phone, shown only while "Allow phone connections" is on and bound to
  `MobileCpState.discoverable`. The announcement carries no pairing secret or device credentials; new
  phones still need a pairing link, and only native shells can browse mDNS.

- 2bf0124: feat(mobilecp): 已鉴权连接上的双向文件传输（单文件 25 MiB）。

  新增手机协议 `files.info` / `files.put.*` / `files.list` / `files.get.chunk`，以及状态里只读的
  `fileTransfer`（电脑「Nomi Mobile/From Phone」与「To Phone」路径）。文件只走已经配对并鉴权的
  连接，不经网盘或 Nomi 服务器；超限明确报错，不截断。设置页展示落盘位置。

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

## 0.3.11

### Patch Changes

- fix(i18n): 补充引用评论占位与模型列表加载文案

## 0.3.10

### Patch Changes

- docs(credits): 开源致谢从设置「关于」迁到 README / CREDITS.md
- feat(chat): 新增会话导出（Markdown / JSON；思考与工具轨迹默认关闭，勾选后可能含工具入参出参；桌面端系统保存框，内容上限 12MB）

## 0.3.9

### Patch Changes

- refactor(models): 精简模型高级配置与全局上下文档位。模型页去掉显示协议、全局档位、严格模式和请求体上限界面，模型详情去掉标准窗口与默认长上下文开关；会话上下文滑杆保留。升级后旧的全局 contextTier 与模型级 longContext / ctxStandard 不再生效；严格模式不再进入运行时配置（状态里仍可能残留字段）；已保存的请求体上限仍生效但界面不可再改
- feat(theme): 收敛内置纯色主题并还原四款棱镜配色。选择器不再列出浅色/深色（仍作自定义主题基底），默认改为雪花石膏；纸白与奶油迁到雪花石膏，冷雾迁到水晶，暖墨迁到炭灰，石墨迁到黑曜，已保存的浅色/深色分别迁到雪花石膏/黑曜；跟随系统浅色为雪花石膏、深色为黑曜，图片主题为黑曜

## 0.3.8

### Patch Changes

- feat(cli): 满血接入 Antigravity、加速模型发现并过滤非文本模型
- feat(ui): 升级光学棱镜视觉、浅水波试管并修复 Grok 模型发现
- feat(usage): 订阅额度窗口展示由已用改为剩余百分比

## 0.3.7

### Patch Changes

- fix(runtime): 修复冷启动后已安装的 CLI 执行底座需手动刷新才出现的问题，加快会话内切换执行底座，并去掉模型菜单中重复的第三方供应商行

## 0.3.6

### Patch Changes

- 9125f96: feat(ui): 新增 Agents 模式与 CLI 模式，右上角一键切换。默认 Agents 模式只保留 Nomi 的功能、可以自由切换底座，看板只能派出 Nomi（后台任务，由 Nomi 自己调度）；CLI 模式即原来的工作台（CLI 的图形界面），看板还能直接开 Claude Code、Codex。Nomi 派出的 agent 只在 Nomi 里打开，从看板、通知打开独立 CLI 会话时自动切到 CLI 模式
- 4d69529: fix(tasks): 修复托管会话（CLI 底座）无法发送 Nomi 后台任务的问题，改由内核单写者在空闲会话中写入任务记录（`tasks.handoffFromChat` 新增可选幂等键 `messageId`）

## 0.3.5

### Patch Changes

- 24c53e5: fix(sandbox): Linux 沙箱挡下的访问也弹授权请求；项目在数据目录里时给出明确报错
- fa97f49: feat(providers): 新增 RouterOne 第三方供应商预设与官方标识

## 0.3.4

### Patch Changes

- 7885dae: feat(acp): 完整接入 ACP 会话更新（计划、工具、diff、终端、子 agent）、按原生选项审批、动态斜杠命令与会话 resume/list；新增 harness.tabCommands 与 harness.listAcpSessions
- 7885dae: fix(permissions): 受管会话未指定权限档时默认 auto（含 Antigravity 等仅交互底座），未知档位回落逐项确认；Kimi 与 Grok 的档位名称和原生含义对齐

## 0.3.3

### Patch Changes

- ca362e3: feat(chat): 主区可并排打开跨项目会话；左侧项目/会话列表与右侧文件区全局唯一，打开文件会覆盖同一文件区。

## 0.3.2

### Patch Changes

- 386d751: fix(antigravity): 将 Antigravity 收口为纯人工交互薄客户端并打磨官方 ACP 协议实现

## 0.3.1

### Patch Changes

- b00c72c: 首用引导可直接选择本机 CLI 作为进入路径：除「配供应商再选模型」外，检测到可执行文件的 CLI 可点选为后续对话的默认底座，点选不结束引导、不切换会话；登录不在引导里验证，没有可执行文件的 CLI 只展示状态、不可选。
- eb42c70: 增加仅聊天窗口可用的托管对话契约、generation/turn 定向停止、运行时状态事件和明确的能力降级文案；发送、切换、迁移与审批保留危险操作权限检查。
- a520a7e: 为托管运行时增加 runtimeResolve 与可选会话的 capabilities/choices 合同，并补充本机 Claude 首用、缺失可执行文件、未验证登录、无项目和恢复未知的中英说明。

## 0.3.0

### Minor Changes

- c6854cb: feat(i18n): Agent 空会话的就地引导新增中英文案：输入框上方的引导卡片（「选择模型」/「去配置」）、模型按钮待选态与发送守卫提示。/ New zh/en strings for the inline guidance on an empty Agent conversation: the card above the composer ("Choose a model" / "Set up"), the model button's pending state and the send guard notice.
- c6854cb: feat(side-workspace): 新契约过程 `sideTerminal.open / write / resize / sync / close / closeAll`（按标签 id 建交互式 PTY，`write` 上限 65536 字节）；终端分屏、清屏、切换目录、重启、关闭确认等界面文案新增中英文案。/ New contract procedures `sideTerminal.open / write / resize / sync / close / closeAll` for the built-in terminal (one interactive PTY per tab id, `write` capped at 65536 bytes); the terminal UI strings (split, clear, change directory, restart, close confirmation) gain their zh/en entries.

### Patch Changes

- c6854cb: feat(i18n): 后台委派结束的轻提示新增中英文案（「某某的委派任务已停止」/「N 个委派任务已停止」）。/ New zh/en strings for the brief notice raised when a background delegation is cancelled, including the merged "N delegations stopped" form.
- c6854cb: feat(gateway): 熔断降级开关进入契约：`gateway.setOptions` 接受 `failoverEnabled`，`gateway.state()` 返回它；「三方供应商」卡片右上角的开关、说明与「开启熔断降级后才会自动换供应商」提示新增中英文案。/ The circuit-breaker switch becomes part of the contract: `gateway.setOptions` accepts `failoverEnabled` and `gateway.state()` reports it; the switch in the Third-Party Providers card header, its tooltip and the updated provider-order hint gain their zh/en strings.
- c6ec11b: fix(harness): 空会话的来源与模型自动纠偏，发送前先做配置预检。还没说过话的 Agent 标签会在账号登录、供应商配置或模型目录变化后自己回到可用的来源（官方账号 → 本机登录 → 第三方模型，反向也可），已失效的第三方模型选择会被清掉并顺手换成新的默认；多供应商又没有默认模型时进入显式待选态，不再盲选第一家，也不再为它预热进程。真正发消息前统一预检一次，缺账号 / 缺本机登录 / 没选模型会直接给出可读原因（新增两条文案）而不是把请求发出去撞墙。切标签时顺手清掉上一条从未使用过的瞬态空标签（连同进程与临时文件），标签快照里也不再出现它。/ Empty Agent tabs now reconcile their own source and model after sign-in, provider or catalog changes (official → local sign-in → third-party and back), drop third-party picks that no longer exist, and wait for an explicit model choice instead of silently taking the first provider when several are configured without a default — those tabs are no longer prewarmed. Sending runs a preflight first and reports a readable reason (two new messages) when an account, local login or model is missing, and switching tabs silently discards the previous never-used empty tab along with its process and temp files.
- 6ad9c12: chore(i18n): 设置「模型与 Agents」里的「三方模型」标签改称「三方供应商」（英文 Third-Party Providers）。这一页实际管的是供应商、Key 与模型，和旁边的「本地模型」并列时两边不再是「模型 / 模型」；模型选择器里「尚未在『三方模型』或『本地模型』中启用任何模型」的提示同步改词。/ The "Third-Party Models" tab under Settings → Models & Agents is now "Third-Party Providers": the page manages providers, keys and models, and the sibling "Local Models" tab no longer reads as a duplicate, with the matching empty-state hint updated too.
- c6854cb: feat(i18n): 待发列表的图片缩略图说明与「停止并发送」按钮新增中英文案。/ New zh/en strings for the image thumbnails shown on pending messages and the "Stop and send" action.
- c6854cb: fix(i18n): 待发消息没发出去时的提示（带原因）与「重试」按钮新增中英文案。/ New zh/en string for the notice shown when a queued message could not be sent, with its reason (the retry button reuses the existing Retry label).
- c6854cb: chore(i18n): 移除变成死 key 的 `ui.chat-settings.back-to-chat` 与 `back-to-chat-esc`（关闭设置仍可用 Esc）。/ Drop the now-dead `ui.chat-settings.back-to-chat` and `back-to-chat-esc` keys (Esc still closes settings).
- c6854cb: fix(i18n): 内置终端键盘输入没能完整送达时的可见提示新增中英文案。/ New zh/en string for the visible notice shown when terminal keyboard input could not be fully delivered.

## 0.2.2

### Patch Changes

- 93daf02: fix(i18n): 统一 agent 的措辞：中文正文、注释与文档一律用 agent（中文名词不分单复数），专有栏目名「Agents」「CLI Agents」「Agents 与账号」保留复数；英文沿用语法单复数，标题用「Agents」、正文用「agents」、指代个体用「each agent」。CLI 分组文案为「CLI Agents」。 Unify the agent wording: Chinese body copy, comments and docs use "agent" throughout (Chinese nouns carry no plural), while proper section names keep the plural ("Agents", "CLI Agents", "Agents & accounts"); English keeps its grammatical number — "Agents" in headings, "agents" in body copy, and natural phrasing such as "each agent" for a single one. The CLI group is labelled "CLI Agents".
- 9d1f087: fix(i18n): 续跑时执行配置与档位不一致的提示改为通用措辞：不再点名某个 agent、不再带占位符，也不再描述会发送账号或模型；说明已做的工作保留在工作目录、把档位改回上次的配置后点「继续」或新建任务。 Reword the "execution settings changed" message shown when a task resumes: it no longer names a specific agent, carries no placeholders and no longer hints at sending credentials; it says the work is kept and to restore the previous preset settings and choose Continue, or start a new task.
- 35ca37e: feat(i18n): 新增两条中英文提示：定时任务的执行档位已不存在或读取不到（`electron.common.task-config-preset-unavailable`），以及续跑时任务的执行配置（agent / 来源 / 账号 / 模型 / 思考深度）与上次不一致、不能接着旧标签跑（`electron.common.task-config-carrier-cli-changed`）。 Add two zh/en messages: a scheduled task's preset no longer exists (`electron.common.task-config-preset-unavailable`), and a resumed attempt whose preset now resolves to a different agent / source / account / model / effort than the previous one (`electron.common.task-config-carrier-cli-changed`).

## 0.2.1

### Patch Changes

- 5fe61e1: fix(workspace): 新增浏览器标签原生子视图的 `browserWindow.*` 契约（show / setRegion / navigate / reload / close / closeAll / sync，以及 loaded / closed 事件，仅限对话窗口调用）和相关中英文文案。 Add the `browserWindow.*` contract for the browser tab's native child view (show / setRegion / navigate / reload / close / closeAll / sync, plus loaded / closed events; chat window only) and the related zh/en strings.
- b27ece0: feat(cli): 新增 `cli.launcherGet` / `cli.launcherSet` / `cli.launcherTest`（仅限对话窗口，设置与测试标为 dangerous）以及本机登录、自定义启动命令的文案。 Add `cli.launcherGet` / `cli.launcherSet` / `cli.launcherTest` (chat window only; set and test are dangerous) and strings for local sign-in and custom launch commands.
- 61aa211: fix(chat): 新增「这一轮还没回复完 Nomi 就重启了」的中英文提示文案。Add the zh/en string for the card shown when a reply was interrupted by an app restart.
- 2958f64: feat(i18n): 补「极简」会话详细程度模式相关的中英文词条。

  zh/en copy for the "minimal" conversation detail mode.

- ebd40bf: fix(chat): 新增输入框被文件预览挡住时的中英文说明和「回到原会话」按钮文案。Add the zh/en notice shown when a file preview blocks the composer, and the "Return to conversation" button label.
- 1e23f1e: fix(chat): 新增中途插入消息在对话记录里的标记文案（「你加入了」已有；补上重启后跟进的中英文）。Add the zh/en label used when a mid-turn follow-up is recovered after a restart.
- 2958f64: feat(i18n): 补侧栏项目多 CLI 共享与悬停详情弹窗相关的中英文词条。

  zh/en copy for cross-CLI project sharing and the hover detail popover.

## 0.2.0

### Minor Changes

- 40ee48a: 右栏「改动」可以自己提交和推送了：提交区移到面板底部，写好提交信息点「提交改动」（或 ⌘↩）即可，不必再让助手代劳。有已暂存的内容时只提交已暂存的，否则提交当前列表里的文件；每个文件和分组都能暂存 / 取消暂存。提交钩子照常运行，被拒时显示 git 的输出并保留提交信息；提交后可以撤销（改动回到已暂存）。
  分支栏显示上游分支，可以检查远端、拉取（只快进，分叉时不合并）、推送（从不强推；没有上游时推到同名分支并设为上游）。勾上「提交后推送」对「让助手提交」同样生效。
- 3e9c99b: 右栏「改动」新增两个按钮：提交区的「✨」用辅助模型根据要提交的改动写提交信息，照着仓库最近的提交风格（请求经网关，受外发保护；开了「仅本地模型可读文件」时同样遵守）；未暂存的文件可以「放弃改动」，确认后改动存进 git stash 而不是直接丢掉，提示里可以一键撤销，已暂存的部分不受影响。
- a613d29: 右栏「改动」认得 worktree 了：同一仓库有多个 worktree（委派任务的隔离目录、agent 开的 worktree、自己 git worktree add 的）时，分支栏下面可以切换，改动、提交、拉取、推送都针对选中的那个。助手改的文件落在别的 worktree 里时会提示，一键切过去；在那边「让助手提交」时，指令里会写明 worktree 的路径。
- 863dad7: 设置 → 外观新增「我的主题」：填强调色、背景、表面、文字 4 个颜色（或一次粘贴一组）即可新建主题，其余颜色自动推导并做对比度修正，编辑时实时预览；可以浅色、深色各配一套跟随系统切换，逐个调整颜色，加背景图；支持导入、导出主题包（`.nomitheme.json`，带背景图时为 `.nomitheme`）。
- c7f967c: feat(core): Nomi conversation workspaces. `ChatOptions.extra.cwd` reaches tools as `ToolExecContext.cwd` and is validated in the core (`PermissionBroker.workspaceOf`: a directory the user chose via `knownDir`, not a filesystem root, the home folder or its ancestors, Documents / Desktop / Downloads themselves, system folders or deny-listed paths); unknown workspaces are dropped. Desktop file tools use `guardIn` / `authorizeIn` inside a workspace and fall back to the user's granted scopes with the original authorization outside it (`guardWorkspaceOrGranted`, never auto-approved), `workspace_run` (`requiresWorkspace`, hidden by `toAiSdkToolSet` without a workspace) runs commands with the CLI tabs' environment, timeout, output cap and abort, and `delegate_to_cli` inherits the workspace. `HarnessOrchestrator` gets `autoApprove` (default on, `harness.permissionDefaults({ autoApprove })`, `HarnessTabsState.autoApprove`): new tabs default to `bypass` and keep it across restarts; tabs on the old default migrate once. Nomi's chosen workspaces now enter the recent-directory list. The default working directory is `<documents>/nomi`, created on first use; a persisted main-tab cwd equal to the old default (Documents) migrates to it.
- 12a9200: 将多语言词典集中到 `@nomi-ai/i18n`，按语言、项目和模块管理稳定 key；移除中文原文 key 与旧兼容映射，并增加缺失翻译、占位符、重复基准文案与死 key 检查。

### Patch Changes

- bf74f72: fix(security): `harness.messageAgent` 标为 dangerous，且仅限对话窗口调用；补充命令审核会发送命令全文、以及没有系统沙箱时不会自动执行命令的文案。/ Mark harness.messageAgent as dangerous and chat-window-only, and add strings that command review sends the full command and that commands are not auto-run without an OS sandbox.
- 1ec2af9: feat(contract): Agent 看板的契约：新增 `fleet.state`、`fleet.archive` 与 `fleet.changed` 事件（受管与外部 agent、占用与整机负载）；补上看板与负载指示的中英文案。/ Agent board contract: adds `fleet.state`, `fleet.archive` and the `fleet.changed` event (managed and external agents, usage and machine load); zh / en copy for the board and the load indicator.
- 5a60967: fix(agent): `/agent 名字 需求` 直接派出 agent，派不出去时说明原因，不再由对话模型回一句当作已经交出。`NOMI_USE_MOCK_CLI=1` 从 `apps/desktop-go` 启动也能找到仓库里的假 CLI；假 CLI 不提供更新到正式版。新建任务的代码目录菜单不再被对话框挡住，新建任务默认改为手动运行。 / `/agent name request` starts the agent directly, and a failed handoff is explained instead of a normal reply that looks like success. `NOMI_USE_MOCK_CLI=1` finds the repo mocks when the app starts from `apps/desktop-go`. Mock CLIs are not offered an update to a real release. The code-folder menu in a new task is no longer hidden behind the dialog, and a new task defaults to run manually.
- 3cf04b1: feat(chat): 问题卡的契约事件与中英文文案（ai.userQuestion、看板「等你回答」）。/ Contract events and zh/en copy for the question card (ai.userQuestion, agent-board waiting state).
- 4d33393: fix(privacy): the IPC transport gains a `prepareChat` hook that runs in the main process before a chat request is sent, plus the messages for blocked attachments (see attachment-outbound-guard).
- 5c7fbe9: fix(ui): 恢复旧主题 id paper → cream 的映射，新增图片主题选图失败的提示文案（详见 background-image-review-fixes）。
- 632d3ed: 对话窗口可以拖入 / 粘贴任意文件，拖到对话区任意位置都能放下：图片仍作图片附件；其他文件显示为文件卡片，点开可预览内容。
  发送时 200KB 以内的文本文件连内容一起发给模型，二进制或更大的文件只发本机路径；已发送的消息里同样显示为卡片。
- cdfac34: Claude Code 的默认思考档位：initialize 响应里没有默认档位，改为读 CLAUDE_CODE_EFFORT_LEVEL 与设置里保存的 effortLevel 标在滑杆上；都没有时说明「由 Claude Code 按模型决定」，不再显示空滑杆。
- 13364fa: 修复 agent 委派的审批恢复：计划批准后的执行继续由任务系统跟踪，支持取消、后续审批、用量统计和完成回报；临时发送失败保留审批入口，计划完成后的执行确认仍可操作。关闭标签结束对应任务，过期和重复审批不会重新启动执行。
- d386961: feat(cli): context compaction for Codex and Grok tabs.

  - While the CLI compacts on its own, the tab shows "compacting context" and the context meter resets afterwards (Codex app-server `contextCompaction` items; Grok `auto_compact_*` over ACP and streaming-json).
  - `/compact` now works in Codex and Grok tabs: Nomi sends the CLI's own compaction request (Codex `thread/compact/start`, Grok `x.ai/compact_conversation`) instead of passing the text to the model, and replies "Context compacted". An empty session says there is nothing to compact; Codex in its per-turn `exec` fallback says manual compaction needs app-server; a Grok without the extension gets `/compact` as before.
  - Gemini's ACP does not report compaction, so its meter still only follows `usage_update`.

- 6448028: agent 可以同时安装 / 更新：装 Claude Code 时不再禁用 Codex 等其他助手的按钮。只有往同一位置执行的 `npm install -g` 会排队（并发会互相覆盖），排队时日志里会提示「等另一个 npm 安装完成后继续」。
- a98d631: feat(contract): 桌面设置多了受保护文件夹 `protectedPaths` 与放行的环境变量 `cliEnvAllow`，新增 `desktop.protectFolder`、`desktop.unprotectPath`、`desktop.setCliEnvAllow`；补上相应的中英文案。/ Desktop settings gain `protectedPaths` and `cliEnvAllow`, with new `desktop.protectFolder`, `desktop.unprotectPath` and `desktop.setCliEnvAllow`; matching zh / en copy.
- 996e717: feat(chat): strings for switching a tab to its default source from the model button, and a clearer third-party → official confirmation (see cli-model-button-source-switch).
- ba7efe1: feat(contract): 新增 `harness.sandboxReply`（回答沙箱授权请求：session / always / deny）、`desktop.setCliSandbox`、`desktop.removeCliSandboxAllow`；标签状态多了 `sandboxPending`，标签列表状态多了 `sandbox`（on / off / unsupported），桌面状态多了 `cliSandbox`、`cliSandboxSupported`、`cliSandboxAllow`；补上相应的中英文案。/ Adds `harness.sandboxReply` (answer a sandbox request: session / always / deny), `desktop.setCliSandbox` and `desktop.removeCliSandboxAllow`; tab state gains `sandboxPending`, the tabs state gains `sandbox` (on / off / unsupported) and the desktop state gains `cliSandbox`, `cliSandboxSupported` and `cliSandboxAllow`; matching zh / en copy.
- 9165114: feat(contract): 沙箱授权请求多了 `read`（读单个密钥文件）；沙箱「始终允许」的项可带 `project`；任务授权多了可选的 `sandbox`（预先允许的类别）；补上相应的中英文案。/ Sandbox requests gain `read` (a single secret file); "Always allow" entries can carry `project`; task grants gain an optional `sandbox` list of pre-allowed categories; matching zh / en copy.
- 6cf63e7: fix(cli): group titles for the model button when a conversation's original provider differs from the default (see cli-session-keeps-provider).
- 7ad369f: fix(cli): copy for stopping external CLI processes before removing an official account, and drop the unused "reasoning effort can't be set here" string (see cli-thirdparty-effort-login).
- 4070aab: Composer: type @ to insert a workspace-relative path (directories end with /).
- 4070aab: 运行中可以继续发消息，不会打断这一轮：Enter 把消息插入这一轮（下一个工具步骤交给 agent / Nomi），Ctrl/⌘+Enter 排队到这一轮结束再发。消息先显示在输入框上方的待发列表里，交出去之前可以撤回修改或删除；在输入框按 Esc 停止这一轮并把待发消息合成一条马上发出。插入的消息显示在回复中间。Claude Code、Codex、Grok 与 Nomi 对话支持插入，Gemini、dsh 暂时只能排队。Node 版与 Go 版一致。
- 13364fa: fix(i18n): Computer Use 的「允许」和「始终允许」文案改为：授权之后付款、发送、删除、系统设置和按坐标点击不再询问；密码管理器和银行类应用仍然拒绝。
- c0bc9ac: feat(chat): 上下文档位的契约字段与中英文文案

  网关选项增加 contextTier。模型设置里的档位说明，以及未识别模型按 256K 估算的提示，中英文都写上。

- d7938e0: 精简新会话欢迎区的中英文提示，补充模型配置入口的标题文案。
- df95d1b: refactor(core): per-instance `CoreScope` (locale, verbose logging, private root, `CliTrace`) replaces module-level state; `ContractError` is matched by name and code; `persona.systemPrompt` returns the kernel-built prompt. `personaSchema` gains an optional `pronoun`, with `personaPronoun` / `pronounForms` helpers and neutral 它 / it defaults.
- 74a9875: feat(chat): strings for deleting agent sessions (see delete-cli-sessions).
- 496f39e: feat(tts): Edge 实时朗读相关设置与提示文案（音色、语速、试听、联网/失败提示）。
- 6448028: 侧栏底部的 agent 信息卡精简为三行：端图标、名称与计费标签（订阅档位或「API 密钥」）；最吃紧的一个额度窗口；今日花费与最近活动。版本、登录方式、全部额度窗口、运行数与「新会话默认」移到点开后的详情抽屉；刷新按钮只在悬停 / 聚焦时出现。「新标签默认」改称「新会话默认」。
- c1fd479: fix(models): English/Chinese copy for the optional test-model field on the custom provider inline form (#161).
- 1ec2af9: feat(contract): 新增 `fleet.pause`、`fleet.resume`、`fleet.setAutoPause`，看板状态带上内存压力；补上内存守护的中英文案。/ Adds `fleet.pause`, `fleet.resume` and `fleet.setAutoPause`, and the board state carries memory pressure; zh / en copy for the memory guard.
- 1ec2af9: feat(contract): 看板卡片的 `paused.by` 多了 `nomi`（Nomi 暂停的），新增 `held`（内存紧张时在待进行里排队）；补上排队、派出者等中英文案。/ Board cards' `paused.by` gains `nomi` (paused by Nomi) and a new `held` flag (waiting in To do while memory is low); zh / en copy for queueing, the dispatcher and more.
- 6448028: 精简功能，让 Nomi 更专注：

  - 移除笔记（笔记库、笔记工具、知识库里的「我的笔记」来源）。
  - 移除日历同步（系统日历、本地日历、.ics 导入导出、订阅链接、CalDAV、日历工具）；设置分区改名为「日程」，提醒 / 定时任务 / 主动聊天 / 免打扰在同一页。
  - 移除截图提问（框选截图、`Ctrl/⌘+Alt+A` 全局快捷键与 `Ctrl/⌘+Shift+S`）、屏幕记忆（定时截屏与 OCR）和剪贴板历史；启动时清掉旧版本留下的屏幕记录与剪贴板历史。粘贴 / 拖入图片提问和 AI 读写剪贴板保留；快捷键设置不再有「全局快捷键」标签。
  - 提醒只走一个渠道：Nomi 在桌面时只用她的气泡；关掉 Nomi 后用灵动岛，灵动岛不可用时用系统通知，不再重复弹出。去掉了单独的「同时发送系统通知」开关。

- 843ea26: feat(ui): 图片主题所需的共享主题色、半透明 token、文案与语音面板样式（详见 global-background-image）。
- cdfac34: 修复界面卡顿：翻译每次都要重新合并整张词典（几千条），模型页展开「各档模型 / 更多」、切换下拉等操作要几百毫秒；词典改为按语言缓存，模型页展开从约 300ms 降到约 10ms。下拉菜单的说明过长时省略显示，不再出现横向滚动条；「新标签默认用」的说明精简为「不经 Nomi」。
- 0211be6: fix(i18n): 补齐 MCP 授权、会话字号与图片主题蒙版的中英文文案。/ Adds Chinese and English strings for MCP authorization, conversation text size and the image-theme mask.
- 8d9ceed: fix(i18n): renaming a conversation to `__proto__` (or `constructor`, `toString`…) no longer crashes the chat window. Translation only uses the dictionary's own string entries and returns unknown text unchanged (#142).
- cdfac34: 修复词典迁移后残留的裸 key：「助手」模式按钮、语音识别语言、屏幕记忆跳过原因、知识库索引进度、提醒星期按钮、桌面操作确认提示等处不再显示 key；诺米语音不再朗读 key；批准计划后发给 agent 的跟进消息、内置技能文件改为翻译后的正文；屏幕记忆默认排除词与默认唤醒词恢复为中文原词，重新能匹配中文窗口标题与语音。
- 83ac8f9: `IconButton` 不再写原生 title，也不再接受 `title` prop：图标按钮的可访问名只走 aria-label（docs/development/frontend-standards.md「无障碍与提示」）；清掉只用于悬停提示的中英文案 key。
- 92ab896: feat(ui): "OK" / "Please confirm" strings for the in-app confirm dialog (see in-app-confirm-dialogs).
- 3594ab1: feat(ui): strings for the in-app date / time picker (see in-app-date-time).
- 65304a3: feat(workspace): strings for the new-tab page, show/hide tabs, the Open file tab, and the in-app browser tab.
- 5da0b31: fix(i18n): 灵动岛与 agent 监视的说明改成「结束时提示一次、中途不播报」，并说明工作台在屏幕上时只弹等你处理和报警；删掉不再使用的进度汇总与卡住提醒文案。
- 0211be6: feat(contract): 新增 `ext.mcpAuthorize`（dangerous）与 `ext.mcpClearAuthorization`；MCP 状态多了 `authorization-required`，服务条目可带 `oauthClientId`、`auth`、`hasAuthorization`；流式 `reasoning` 块可带可选的 `phase: start | end`。/ Adds `ext.mcpAuthorize` (dangerous) and `ext.mcpClearAuthorization`; MCP status gains `authorization-required`, server entries can carry `oauthClientId`, `auth` and `hasAuthorization`; streamed `reasoning` chunks take an optional `phase: start | end`.
- 51a4f3f: 设置「模型」页内联添加供应商的中英文文案（先配置好供应商、从某供应商选 Nomi 对话的模型），删除旧「添加供应商」对话框与「一键填好」提示条不再使用的文案。
- cdfac34: 精简「新标签默认用」里「默认」一项的说明：「不经 Nomi，用 {CLI} 自己的登录 / 自带配置」。
- e916b9e: fix(tasks): 去掉预算拦截：任务的 `budget` 只剩 `maxRetries`，删除预算相关的文案。 / Remove budget interception: a task's `budget` only keeps `maxRetries`, and the budget strings are removed.
- ab0a3db: feat(chat): 契约与文案：确认卡片的「这个对话里不再询问」。/ Contract and copy for "Don't ask again in this conversation" on confirmation cards.
- 568c407: Nomi 对话的上下文按模型优化：每轮带多少历史改为按实际路由到的模型的上下文窗口计算（为回答预留输出空间），不再固定 8K token；用到输入预算的 95% 时，发送前自动把较早的对话压缩成摘要（同其它 CLI），对话里显示一条可展开的「已压缩」分隔线；`/compact` 可随时手动压缩。新增契约查询 `gateway.nomiContext`。Node 版与 Go 版一致。

  工具循环每轮的步数上限从 5 步放宽到 20 步，读写文件等多步任务不再中途停下。

- 9a46790: Nomi 对话的文件工具补齐增删改查：新增 `fs_edit`（按原文逐处替换，不用重写整个文件）、`fs_mkdir`、`fs_move`（移动 / 重命名）、`fs_copy`，都可撤销；`fs_write_text` 新建文件时会一并新建缺失的上级文件夹（只在已授权的范围内）；访问未授权位置失败时提示模型先请用户授权文件夹。Node 版与 Go 版一致。
- 6448028: 修复已经配了模型，欢迎屏和「开始使用」清单仍提示「添加模型」：改为按统一网关判断 Nomi 对话的模型（与主进程同一口径）。已添加模型但还没选给 Nomi 对话时，提示「选择模型」而不是「添加模型」。
- f2a3fe3: 删除新手引导「外观与启动」步骤不再使用的文案，更新欢迎介绍与语言标签。
- 6448028: 新增「职业与兴趣」引导步骤的中英文文案。
- 6448028: 新手引导 5 步新版的中英文文案（关于你、选择供应商 / 模型、还差一步、全部设好了、步骤介绍），删除声音一步、说话语气与旧模型状态等不再使用的文案。
- 9e5b580: feat(contract): `gateway.upsertProvider` 的 `keys` / `newKeys` 可带 `note`（Key 备注，最多 200 字，空串清除）；补上 Key 备注、Agent 看板关闭标签与批量关闭空闲进程、提醒合并分隔符的中英文案。/ `gateway.upsertProvider` `keys` / `newKeys` accept `note` (a key note, up to 200 characters, empty clears it); zh / en copy for key notes, closing tabs and idle processes in bulk on the Agent board, and the merged-reminder separator.
- 0b1cd1a: fix(i18n): 新增问题卡答复失败的提示文案。
- 496f39e: feat(tts): 「朗读 AI 回复」开关与统一「朗读语速」相关文案。
- d46f07e: feat(updates): add What's new / release-notes strings (show-after-update checkbox, section titles, history link) used by the post-update panel (see release-notes-after-update).
- db80457: refactor(tts): 删除内置语音模型下载相关文案，新增「诺米提示语音」与实时朗读引擎（无 / Edge / Azure / OpenAI）文案。
- ab388c2: feat(cli): drop the "External CLI" settings page and error copy (see remove-external-cli).
- 496f39e: refactor(tts): 移除 Fish / legacy 旧音色相关设置与许可文案。
- 010c6a1: feat(cli): copy for running agents without the local sign-in (no official account yet, third-party only), and drop the unused "this computer's sign-in" strings (see remove-local-sign-in).
- 6448028: 工作台去掉顶部的对话标签条与「精简 / 全量」界面模式（设置和新手引导里的这一项一并移除）：会话统一在侧栏切换（当前会话在侧栏高亮），对话区顶部不再显示会话标题，只留工作目录与改动栏按钮。侧栏里正在运行 / 排队的会话在时间位置显示「进行中」/「排队中」，Nomi 主对话回复时也算进行中。快捷键保留：`Ctrl+Tab` / `Ctrl+Shift+Tab` 切换会话、`Ctrl/⌘+T` 按当前端和目录新开、`Ctrl/⌘+Shift+W` 关闭、`Ctrl/⌘+Shift+R` 在侧栏里重命名当前会话。
- 3197adc: feat(contract): 增加对话窗口专用的文件预览、目录、修订保存与外部资源契约，补齐预览与图片操作的主题令牌和中英词条。
- 6841bef: Chat usage chunks and agent messages can include `responseModel`: the model name an upstream provider returned when it is not the model that was requested. The turn footer explains that name in both languages.
- 1a30b01: feat(updates): add the "Restart to update" string used by the new update entry points (see restart-update-entry-points).
- 1ec2af9: fix(i18n): 沙箱授权类别的说明写清各自包含什么。/ Sandbox grant category descriptions say what each one covers.
- 145cb39: fix(chat): Nomi 发送前还在准备（压缩上下文、召回记忆等）时切到另一个会话，这一轮的请求不再带上那个会话的 id 和工作区：会话与工作区在发起时就固定，随请求显式带给内核；准备期间原会话被删除则不发送，也不会把消息显示到新会话里（#184）。
- 1ec2af9: feat(i18n): 会话详情栏的中英文案。/ zh / en copy for the session details column.
- 1ec2af9: feat(i18n): 会话详情「任务」列表与展开按钮的中英文案。/ zh / en copy for the session details task list and the show-more button.
- d7938e0: 移除设置目录品牌头后不再使用的中英文副标题词条。
- 6448028: 设置从 13 个分区精简为 7 个：通用（含快捷键、语音、截图提问、通知 / 灵动岛标签）、模型与供应商（含本机模型）、agents、用量与质量（用量与费用 + 对比 / 趋势 / 请求明细）、知识与记忆（含日程）、扩展 · MCP、隐私与权限（含数据导出）。去掉「知识 · 记忆 · 日程」抽屉和单独的截图提问、本机管理弹窗：侧栏图标、快捷键与命令面板都直接打开设置里对应的标签。
- 53a474c: feat(chat): 新增弹出的侧边聊天在窗口之间交接内容用的契约（`chatWindow.handoffPut` / `chatWindow.handoffTake`，只在内存里），以及「新侧边聊天」「侧边聊天 N」的文案。/ Add the contract for handing a popped-out side chat's content between windows (`chatWindow.handoffPut` / `chatWindow.handoffTake`, memory only), plus the "New side chat" and "Side chat N" strings.
- b7cf717: feat(i18n): 新增选中文字工具条（添加到对话 / 在侧边聊天中提问）和侧边聊天的文案。/ Add strings for the text-selection toolbar (add to chat / ask in side chat) and the side chat.
- 85b017c: feat(chat): 新增标签弹出窗口的契约（`chatWindow.detachTab` / `detachedTabs` / `dockTab`，事件 `chatWindow.detachedChanged` / `chatWindow.tabDocked`），以及标签排序、向右拆分、在新窗口打开、放回主窗口和子任务悬停卡片的文案。/ Add the contract for popping side tabs out into their own window (`chatWindow.detachTab` / `detachedTabs` / `dockTab`, events `chatWindow.detachedChanged` / `chatWindow.tabDocked`), plus strings for tab reordering, split right, open in new window, move back to main window and the sub-task hover card.
- 342aaa9: feat(i18n): 新增对话旁标签区的文案（主会话标签、关闭、铺满 / 回到分栏、打开菜单）。/ Add strings for the tab area beside the chat (main-chat tab, close, maximize / restore, open menu).
- 6448028: 新用户引导：侧栏在还没有对话时显示「开始使用」清单——添加模型、安装 agent（Claude Code / Codex 一键安装）、开始第一个对话，每一步按真实状态打勾；能用之后再推荐截图提问、知识库文件夹、导入 MCP 与技能。有了对话或点「×」后不再出现。助手模式还没配模型时，欢迎屏的快捷问题换成「添加模型」按钮，不会一点就报错。
- d7938e0: 增加导航状态色令牌，补充 DeepSeek Harness 完整名称，并更新侧栏显示设置说明。
- c6d6b2c: fix(sidebar): 「其他对话」与「新建会话失败」的文案。 / Strings for "Other chats" and "Couldn't create the conversation".
- 429d2b1: fix(sidebar): 「展开显示」改为「再显示 N 条」。 / "Show more" becomes "Show N more".
- 79641ea: feat(chat): "No matching model" for `/model` completion; drops the hint about entering a full model id (see slash-model-popover, cli-model-no-custom-id).
- d7938e0: feat(i18n): 补充开屏动画的启动状态与跳过按钮中英文文案。
- 4e2760c: `tasks.trace` 读出后台 Nomi 最近一次执行的工具步骤，供子任务侧栏使用。补上进程内子代理和后台 Nomi 在侧栏里的说明文案，并去掉不再使用的子任务输入框占位。 / `tasks.trace` returns the latest background-Nomi attempt's tool steps for the sub-task side panel. Add the side-panel notes for in-process subagents and background Nomi, and drop the unused sub-task composer placeholder.
- 18b4428: feat(contract): 新增 `harness.messageAgent`（在子任务侧栏里直接对 CLI 子代理说话，结果带 `via` / `reason` / 关联标签 `tabId`）；`tasks.followUp` 接受 `images`（最多 8 张，可以只带图片）；补上直接对子代理说话的中英文案，删掉「后台 Nomi 追问只能发文字」。/ Add `harness.messageAgent` (message a CLI subagent directly from the side panel; the result carries `via` / `reason` / the linked `tabId`); `tasks.followUp` accepts `images` (up to 8, images alone are fine); zh / en copy for direct subagent messages, and drop the "text-only follow-ups" notice.
- f053e05: feat(contract): `tasks.trace` 列出每次执行（`attempts`，追问的原话在 `note`）和正在跑的那次写到一半的快照（`live`）；新增 `tasks.steer`（运行中插话）、`tasks.followUp`（结束后追问）和 `tasks.live` 事件（正文增量、工具步骤、插话）；补上侧栏追问与实时更新的中英文案。/ `tasks.trace` lists every attempt (`attempts`, with the follow-up text in `note`) plus a snapshot of the running one (`live`); add `tasks.steer` (interject while running), `tasks.followUp` (follow up after it ends) and the `tasks.live` event (text deltas, tool steps, interjections); zh / en copy for side-panel follow-ups and live updates.
- 88bcadc: feat(contract): `delegate.completed` 的结果可带 `followUp`（委派结束后在子任务里接着跑的一轮）；补上子任务面板的中英文案。/ `delegate.completed` results can carry `followUp` (a later turn in the sub-task after the delegation finished); zh / en copy for the sub-task pane.
- 332abab: 右栏「生成提交信息」在 Nomi 自己还没选模型时，改用当前 agent 标签的第三方模型；两边都没有可用模型时明确提示去「设置 → 模型」选一个。
- 11d32fa: feat(chat): Chinese and English copy for the per-model thinking-depth slider (see thinking-depth).
- 9fdb8d3: feat(mascot): 删除 83 条已下线的诺米台词文案（中英文）。
- 2d5f553: fix(updates): add the "new version is still being published" message (see update-release-pending).
- 2b714ef: agents（Claude Code / Codex / Grok）没有登录或登录已失效时，额度卡片不再显示红色的「没有登录或登录已失效，已清除旧额度」报错。
- 4070aab: 工作台新增「执行轨迹」开发者工具：助手消息操作栏打开右侧抽屉，查看这一轮的时间线与耗时、工具调用的参数与输出、经过网关的模型请求（可看请求与响应正文）和 agent 子进程的原始收发，方便排查工具调用和任务执行问题。agent 标签与 Nomi 对话都支持，Node 版与 Go 版一致。
- fb84243: fix(security): `workspace_run` confirms with `force: { dialog: true }`, so auto-approve and remembered approvals no longer skip it and plan mode blocks it; the confirm preview cap goes from 4000 to 16000 characters so the full command is shown. The tool description, the workspace system hint and the auto-approve setting copy now state that commands aren't confined to the workspace (see workspace-run-always-confirm).
- d7938e0: 补充内容区背景、阴影及分隔线主题令牌，更新单按钮显示设置说明。
- cdfac34: 修复 agent 切换工作目录后仍显示旧会话上下文的问题：新目录会清空可见转录，选择带上前文时只把前文一次性传给新会话，并将待带入提示移到对话区顶部。修复从侧栏新建 Nomi 会话时异步创建未完成就改写旧条目的问题，旧会话会保留并新增一条会话记录。CLI 会话镜像现在按原生会话 ID 与本机历史去重，并同步最新标签标题。
