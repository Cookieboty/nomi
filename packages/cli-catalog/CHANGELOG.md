# @nomi-ai/cli-catalog

## 0.1.7

### Patch Changes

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

## 0.1.6

### Patch Changes

- feat(cli): 满血接入 Antigravity、加速模型发现并过滤非文本模型
- feat(ui): 升级光学棱镜视觉、浅水波试管并修复 Grok 模型发现

## 0.1.5

### Patch Changes

- 7885dae: feat(acp): 完整接入 ACP 会话更新（计划、工具、diff、终端、子 agent）、按原生选项审批、动态斜杠命令与会话 resume/list；新增 harness.tabCommands 与 harness.listAcpSessions

## 0.1.4

### Patch Changes

- 386d751: fix(antigravity): 将 Antigravity 收口为纯人工交互薄客户端并打磨官方 ACP 协议实现

## 0.1.3

### Patch Changes

- 780cb0e: fix(model-switch): 模型胶囊按底座清单的品牌去重图标，不重复画同一个模型品牌的图标

  - `@nomi-ai/ui` 新增 `modelBrandIsNative`：只比较模型认出的品牌 id 与底座自家模型的品牌 id，不做底座 → 品牌的表单
  - `@nomi-ai/cli-catalog` 清单新增 `branding.modelBrand`（纯展示元数据，界面信息 `BUILTIN_RENDERER` 里透传为 `brand`），7 个自带官方模型的底座在清单里各写一次；Antigravity 未声明自家模型品牌，因此不写，也不做这项去重
  - 模型胶囊的自家品牌改从清单读，删掉原来写在模型切换组件里的底座 → 品牌对应表：底座自己的模型（Claude Code、Codex、Grok、Gemini、dsh、Kimi Code、MiniMax Code）只留底座图标，别家的模型、认不出厂商的模型、没有自家品牌的底座（含 Antigravity）照常画图标
  - 回归测试直接读各清单的真实 `branding.modelBrand` 与模型 id 跑判定，不重写一张品牌表

## 0.1.2

### Patch Changes

- b00c72c: 把应用内本机官方登录管理做成清单能力位，仅 Antigravity 打开；视图与内核按能力判断，不再按 CLI 名字分支。

## 0.1.1

### Patch Changes

- 2958f64: fix(cli): 清单给 Grok 补上「自动」档，映射到 CLI 的 acceptEdits；此前没有这一档，选「自动」会掉回逐项确认。

  The manifest now gives Grok an `auto` tier mapped to the CLI's acceptEdits; without it, picking "auto" fell back to asking every time.

## 0.1.0

### Minor Changes

- 4070aab: 运行中可以继续发消息，不会打断这一轮：Enter 把消息插入这一轮（下一个工具步骤交给 agent / Nomi），Ctrl/⌘+Enter 排队到这一轮结束再发。消息先显示在输入框上方的待发列表里，交出去之前可以撤回修改或删除；在输入框按 Esc 停止这一轮并把待发消息合成一条马上发出。插入的消息显示在回复中间。Claude Code、Codex、Grok 与 Nomi 对话支持插入，Gemini、dsh 暂时只能排队。Node 版与 Go 版一致。
- 0cede0d: 移除 Gemini 的官方账号：Google 已不再让 Gemini CLI 用个人 Google 账号登录（Code Assist for individuals）。Gemini 不再提供 Google 账号登录、多账号和切换账号，来源只剩「Gemini 自己的配置」（终端里 `~/.gemini` 配的 API Key、Vertex AI 或企业版授权）和第三方供应商；旧版本保存的 Gemini 账号与 Nomi 账号目录里的登录凭据在升级时删除，终端里的 `~/.gemini` 不动。Gemini 没有可用认证时，提示改配 API Key 或选第三方模型。

### Patch Changes

- ab388c2: docs(cli-catalog): drop the external CLI mention from the interject capability note (see remove-external-cli).
- d7938e0: 增加导航状态色令牌，补充 DeepSeek Harness 完整名称，并更新侧栏显示设置说明。
