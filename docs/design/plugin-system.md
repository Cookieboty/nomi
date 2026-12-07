# Nomi 插件系统与自定义 AI IDE 架构设计

状态：设计定稿（待分期实施）

本文档基于 Nomi 现有的 **Go 内核 + Wails v3 + React 19 视图契约架构**（[architecture.md](../development/architecture.md)）与 **DSH（DeepSeek Harness / Cordis）** 插件设计哲学，定义一套可让用户自由打造专属自定义 AI IDE 的完整插件系统（皮肤主题、高自由度工作台 UI 扩展、私有 ACP Agent、技能与项目级配置叠加）。

---

## 核心架构裁决（已拍板）

1. **决策 D1（私有 Agent 协议范围）**：一期**仅向插件开放标准 `acp`（Agent Client Protocol）传输**（`transport: "acp"`），全面复用 `internal/clisdk/drivers/acp.go`、`internal/core/chat/mainchat/acprt` 与 `internal/core/coding/cli/harness`；不再恢复非结构化的 `external` 命令行拼接。内部自研非 ACP 工具可通过薄 ACP stdio wrapper 接入。
2. **决策 D2（高自由度 UI 扩展架构）**：不把插件 UI 限制在单一的 Iframe 矩形侧栏内，采用 **「`native-esm`（原生宿主直连 React 19 + `@nomi-ai/ui` + Cordis 式 `apply(ctx)`）+ `sandboxed-iframe`（跨技术栈 opaque-origin 隔离）+ `declarative`（纯数据零脚本）」三态双轨 UI 运行时**，开放 **12 大全域工作台扩展面**，并在 Skin Engine 2.0 中除了五维结构化皮肤令牌外，提供经 Go 内核 AST 净化的 `@layer nomi-plugin-skin` 自定义 CSS 逃生舱。

---

## 1. 产品目标、DSH 借鉴映射与硬约束

### 1.1 目标

- **自由定制个人 / 团队专属 IDE**：用户可通过插件组合出自己的理想界面——从像素级配色、字体、圆角密度、自定义 CSS 与默认分栏布局，到全屏主页面、右侧工作区标签、自定义文件预览/编辑器、底部停靠抽屉、状态栏、`@` 提及数据源与全局悬浮 HUD。
- **零 Go 编译接入私有 Agent**：企业内网 Agent、个人定制 Coding Harness 或基于 DSH 封装的私有服务，只需提供标准 ACP 二进制与声明式 JSON 清单，即可直接拥有主对话直连、多标签并行、统一网关路由、多账号隔离、`delegate_to_cli` 异步委派与 `shadowgit` 单轮回滚能力。
- **即插即用与按项目切换**：支持全局环境与仓库级 `.nomi/profile.json` 叠加，停用插件即刻零残留回收全部副作用。

### 1.2 从 DSH（DeepSeek Harness / Cordis）吸收与取舍

| DSH（Cordis）核心理念                                   | 在 Nomi 中的转化方案                                                                                                                             | 取舍原因                                                |
| :------------------------------------------------------ | :----------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------ |
| **`apply(ctx)` 时空可组合与自动卸载**                   | Go 内核与 React 视图双端落地 `PluginScope` 副作用账本，停用/卸载/热更新时逆序执行 `disposers`，无需重启应用                                      | 彻底消除状态泄漏、孤儿事件监听与残余菜单项              |
| **`cordis.patch.yml` / Profile 叠加层**                 | 插件包本身只读；启用态、参数覆盖与权限授权落在 `userData/plugins/profile.patch.json`，并与项目 `.nomi/profile.json` 叠加                         | 多项目可切换不同皮肤、不同私有 ACP 与工作台面板         |
| **`dsh-client-ui-theme` / `dsh-ui-customizer` / Slots** | 五维 Skin Snapshot + `@layer nomi-plugin-skin` + 12 大全域工作台插槽，支持可视化 DIY 调节与一键打包                                              | 在保留 Nomi 控件等高与主题安全模型的同时释放 IDE 自由度 |
| **Creator Mode（对话内写插件热加载）**                  | 内置 `plugin-creator` `SKILL.md` + `userData/plugins/dev/` 目录监听与热重载闭环                                                                  | 用户可在对话里用自然语言直接生成并实时调试自己的 IDE    |
| **无固定核心（任意 JS 直入内核进程）**                  | **不照搬**：Go 内核严禁恢复全局 JS 运行时，后端子进程只走独立 OS 进程 + 系统级沙箱；前端高自由度运行在受控 `native-esm` 或 `sandboxed-iframe` 中 | 守住 `archguard` 边界与 Nomi 的密钥/文件系统安全红线    |

### 1.3 不可违反的 Nomi 硬约束

1. **禁止内核重引入 JS 运行时**：严格遵守 [archguard_test.go](../../apps/desktop-go/internal/archguard/archguard_test.go) 的 `TestNoJsrtReintroduced`，Go 内核不嵌入 JS 引擎，插件扩展后端逻辑一律通过独立进程协议（ACP / MCP）或声明式模板实现。
2. **契约强类型与单向依赖**：新增契约过程全部走 `packages/contract` 生成与 `contract.CallTyped` / `StreamTyped`（`TestNoNewUntypedContractCalls`）；底层包 `internal/clisdk` 不得反向依赖 `internal/core` 或 `internal/gateway`（`TestLowerLayerDependencies`）；`internal/core` 新增目录必须归入 `app` 等现有 9 个限界上下文之一（`TestCoreTopLevelLayout`），非生成 Go 文件单文件 ≤ 1000 行（`TestGoFileSizeLimits`）。
3. **宿主契约凭据零泄漏**：
   - 视图入口 [packages/ai-chat/src/services/api.ts](../../packages/ai-chat/src/services/api.ts) 与 `packages/renderer/src/services/api.ts` 在 `installGoHostTransport` 读取 `location.hash` 一次性窗口 WebSocket Token 建立连接后，第 0ms 同步调用 `history.replaceState(null, '', location.pathname + location.search)` 抹除 URL fragment；
   - 底层 WebSocket 实例与原始 `ContractClient` 保存在模块私有闭包中，绝不挂载到 `window` / `globalThis`；
   - UI 插件永远拿不到原始 `ContractClient`、WebSocket Token 或供应商 API Key，只能通过带插件身份与授权列表校验的 `ScopedPluginBridge` 访问被批准的能力；供应商 Key 仍只存系统钥匙串与内核 `SecretBox`。
4. **插件子进程强制沙箱**：私有 ACP 与 stdio MCP 子进程一律经 `envscrub` 清理环境变量、`CheckCliWorkspace` 校验工作目录，并受 macOS Seatbelt / Linux `bwrap` / Windows `procbox` 约束（[security.md](../development/security.md)）。
5. **100% 向后兼容**：现有 `.nomitheme` / `.nomitheme.json`（Format 1 & 2）、`characters/*` 角色包与内置 `cli-catalog` 行为保持完全兼容。

---

## 2. 现状代码事实（Baseline Facts）

当前仓库中已存在的可直接复用的基础设施如下：

- **主题引擎与安全校验**：[internal/core/app/theme/custom.go](../../apps/desktop-go/internal/core/app/theme/custom.go) 已实现 `.nomitheme` / `.nomitheme.json` 解析、60 个可定制颜色令牌白名单校验（[packages/ui/src/themeTokens.ts](../../packages/ui/src/themeTokens.ts)）与 `SafeColor` 防注入；[packages/ui/src/tokens.css](../../packages/ui/src/tokens.css) 已定义全套 `--cd-radius-*`、`--cd-space-*`、`--cd-control-h-*` 尺寸阶梯与字体/阴影变量。
- **Agent 插件契约与宿主**：[internal/clisdk/plugin.go](../../apps/desktop-go/internal/clisdk/plugin.go) 与 [internal/clisdk/manifest.go](../../apps/desktop-go/internal/clisdk/manifest.go) 已抽象出完整的 `CliPlugin`、`CliMainImpl`（`Launch` / `Permissions` / `Accounts` / `Models` / `Terminal` / `Acp`）、`PrivateHome` 私有主目录模板与 `ValidateManifest`；[internal/cliplugins/kimi/main.go](../../apps/desktop-go/internal/cliplugins/kimi/main.go) 证明了一个完整 ACP 插件的核心差异仅在于百行声明式配置；[internal/core/coding/cli/cli_plugin_host.go](../../apps/desktop-go/internal/core/coding/cli/cli_plugin_host.go) 已实现注册表快照与 `cli.registryChanged` 事件广播。
- **DSH 配置补丁先例**：[internal/core/coding/cli/dshpatch.go](../../apps/desktop-go/internal/core/coding/cli/dshpatch.go) 已在对接 `dsh` 的 `cordis.patch.yml`。
- **多工作区宿主容器**：[packages/ai-chat/src/App.tsx](../../packages/ai-chat/src/App.tsx)、[SessionPanesHost.tsx](../../packages/ai-chat/src/app/SessionPanesHost.tsx) 与 [SideWorkspace](../../packages/ai-chat/src/components/SideWorkspace/index.tsx) 已内置左侧 `FilesRail`、并排会话分栏、右侧 `SideWorkspace` 多标签（拖拽排序、双击铺满、向右拆分 `--side-split`、`chatWindow.detachTab` 独立窗口弹出）及 `sideterminal` 侧边终端。
- **资产网关与视图改写**：[internal/core/foundation/assetproto/assetproto.go](../../apps/desktop-go/internal/core/foundation/assetproto/assetproto.go) 已实现 `chat-asset://` 与 `character-pack://` 的 `/__scheme/<scheme>/...` 路径安全解析与 `realpath` 防逃逸；[internal/shell/viewpage/viewpage.go](../../apps/desktop-go/internal/shell/viewpage/viewpage.go) 负责改写视图 CSP 与注入宿主脚本。
- **技能与 MCP 扩展**：[internal/core/intelligence/extensions/service.go](../../apps/desktop-go/internal/core/intelligence/extensions/service.go) 已实现 `McpRuntime`、`ToolRegistry` 与 `SKILL.md` 托管。

---

## 3. 总体架构、统一包格式与生命周期管理

### 3.1 总体架构图

```mermaid
flowchart TB
  subgraph Bundle["插件包 (.nomiplugin / 开发目录)"]
    manifest["plugin.json（清单 · 权限 · 贡点）"]
    assets["themes / agents / ui / skills / locales"]
  end

  subgraph GoKernel["Go 内核 (apps/desktop-go)"]
    pm["PluginManager (internal/core/app/plugins)<br/>Schema 校验 · PluginScope 账本 · Profile 合并"]
    agw["资产网关 (assetproto)<br/>/__scheme/nomi-plugin/{id}/..."]
    skinVal["Theme & CSS Sanitizer<br/>五维令牌 + @layer AST 净化"]
    acpBuild["Declarative ACP Builder (clisdk)<br/>构造 CliMainImpl + PrivateHome 模板"]
    cliHost["CliPluginHost + Harness<br/>ACP 驱动 · 统一网关 · 委派 · 检查点"]
    sbx["OS 沙箱 & Trust Gate<br/>Seatbelt / bwrap / procbox / ConfirmDialog"]
    ext["Extensions (MCP / Skills)"]
  end

  subgraph ViewLayer["React 19 视图 (packages/ai-chat & renderer)"]
    runtime["@nomi-ai/plugin-runtime<br/>双轨加载器 · ScopedPluginBridge · Slot 注册表"]
    skinEng["Skin Engine 2.0 (@nomi-ai/ui)<br/>CSS 变量 + 布局预设 + 净化 CSS 挂载"]
    nativeTrack["native-esm 轨道<br/>同源 ESM · 共享 React/UI · ErrorBoundary"]
    iframeTrack["sandboxed-iframe 轨道<br/>Opaque Origin · postMessage RPC"]
    slots["12 大全域 IDE 扩展面<br/>页面 / 标签 / 预览器 / 底部面板 / 状态栏 / 工具卡 / @提及 / HUD"]
  end

  Bundle --> pm
  pm --> agw & skinVal & acpBuild & ext
  acpBuild --> cliHost --> sbx
  pm == "强类型契约 plugins.*" ==> runtime
  runtime --> skinEng & nativeTrack & iframeTrack
  nativeTrack & iframeTrack --> slots
  agw -. "CSP 受控同源资源" .-> skinEng & nativeTrack & iframeTrack
```

### 3.2 插件包目录布局（`.nomiplugin`）

参照 `packages/character-contract` 的“单一真相源”模式，新增 `packages/plugin-contract`（Zod Schema + JSON Schema 生成 Go 校验器）。一个插件包既可以是**单一功能包**（如纯粹的皮肤或纯粹的私有 ACP 接入），也可以是**一站式自定义 IDE 组合包（Bundle）**：

```text
my-custom-ide.nomiplugin/      # 支持开发目录或 zip 归档 (.nomiplugin)
  plugin.json                  # 唯一清单：元信息、运行时轨道、权限、contributes 贡点
  themes/
    midnight-pro.json          # Skin Engine 2.0（Format 3）皮肤定义
    skin.css                   # 可选：受内核净化的附加样式（需 ui.customCss 权限）
    fonts/JetBrainsMono.woff2  # 可选：内嵌字体（内核校验 woff2 魔数）
    bg.webp                    # 可选：背景资源
  agents/
    acme-acp.json              # 私有 ACP Agent 声明 + PrivateHome 网关配置模板
    acme.svg                   # 品牌图标（经资产网关提供，SVG 须剥离 script/on*）
  ui/
    client.mjs                 # native-esm 轨道入口（export function apply(ctx)）
    client.css                 # 可选：插件组件配套 CSS（同样经内核 CSS Sanitizer 净化）
    panels/inspector.html      # sandboxed-iframe 轨道入口（任意前端框架构建产物）
  skills/
    team-review/SKILL.md       # 随包分发的技能包与斜杠提示词
  locales/
    zh.json                    # 插件私有多语言文案（不写入全局 i18n 词典）
    en.json
```

### 3.3 `plugin.json` 核心结构与权限清单

```jsonc
{
  "schema": 1,
  "id": "io.acme.custom-ide", // 必须为多段命名空间（^[a-z0-9-]+(\.[a-z0-9-]+)+$），禁止与内置 ID 冲突
  "name": { "zh": "Acme 极客工作台", "en": "Acme Geek Workbench" },
  "version": "1.2.0",
  "author": "Acme DevTools",
  "license": "MIT",
  "engines": { "nomi": ">=2.6.0" },
  "ui": {
    "runtime": "native-esm", // "declarative" | "native-esm" | "sandboxed-iframe"
    "entry": "ui/client.mjs",
    "style": "ui/client.css",
  },
  "permissions": [
    "ui.slots", // 在 12 大工作台扩展面挂载组件
    "ui.customCss", // 注入经内核净化的 @layer nomi-plugin-skin / 组件样式
    "workspace.read", // 读取当前会话所属项目的文件与 Git Diff（不可越出项目根）
    "workspace.write", // 写当前项目文件（每次需经权限队列或信任确认）
    "chat.insertQuote", // 向当前焦点输入框插入引用胶囊或文件胶囊
    "chat.send", // 代用户向会话发送消息或触发斜杠命令（需显式授权）
    "storage.kv", // 读写插件专属隔离 KV（userData/plugins/data/<id>/kv.json）
    "process.acp", // 启动声明的私有 ACP Agent 子进程
    "network.domains:api.internal.acme.com", // 显式白名单域名（受 netguard 拦截内网/回环越权）
  ],
  "contributes": {
    "themes": ["themes/midnight-pro.json"],
    "acpAgents": ["agents/acme-acp.json"],
    "skills": ["skills/team-review"],
    "views": [
      { "id": "pr-board", "slot": "workspace.tab", "title": { "zh": "PR 审查", "en": "PR Review" } },
      { "id": "excalidraw", "slot": "workspace.filePreviewer", "extensions": [".excalidraw"] },
      { "id": "diagnostics", "slot": "workbench.bottomPanel", "title": { "zh": "问题", "en": "Problems" } },
    ],
    "settings": {
      "type": "object",
      "properties": {
        "apiEndpoint": { "type": "string", "title": { "zh": "内网接口", "en": "Internal API" } },
        "compactCards": { "type": "boolean", "default": true, "title": { "zh": "紧凑卡片", "en": "Compact cards" } },
      },
    },
  },
}
```

### 3.4 Cordis 式 `PluginScope` 副作用账本

Nomi 在 Go 内核和 React 视图两侧同时维护一棵轻量的 **`PluginScope` 副作用账本**，复刻 DSH/Cordis 最核心的「零残留卸载」体验：

- **Go 侧（`internal/core/app/plugins/scope.go`）**：每个已激活插件持有一个 `PluginScope{ id string, disposers []func() }`。加载主题包、挂载 `assetproto` 只读根、向 `CliPluginHost` 登记动态 ACP Agent、向 `extensions` 注册 Skill 或连接 MCP 时，全部将逆操作压入 `disposers`。插件停用、卸载或热更新时，逆序同步执行所有 `disposers` 并向视图推送 `plugins.snapshotChanged`。
- **视图侧（`packages/plugin-runtime`）**：插件 `apply(ctx)` 中调用的每一个 `ctx.slots.register(...)`、`ctx.commands.register(...)`、`ctx.styles.mount(...)`、`ctx.events.on(...)` 都会自动绑定到当前插件实例的 `PluginScope`。当插件热重载或被停用时，运行时自动卸载其全部 React 子树挂载点、移除样式表节点、注销命令与监听器，**全程无需重启 Nomi 桌面应用**。

### 3.5 双层 Profile 叠加与 Workspace Trust

借鉴 DSH 的 `profiles + cordis.patch.yml` 分层模型：

1. **只读插件仓库**：`userData/plugins/installed/<id>@<version>/` 与开发目录 `userData/plugins/dev/<id>/`（包内文件运行时只读）。
2. **全局补丁层**：`userData/plugins/profile.patch.json` 保存全局启用的插件集合、生效的皮肤、工作台自定义微调、用户授权的权限列表与插件设置值。
3. **项目级叠加层（可选）**：`<projectPrimaryRoot>/.nomi/profile.json` 允许项目仓库声明团队推荐的 IDE 形态（如指定皮肤 ID、启用项目专属 ACP Agent、默认打开的右侧工作台面板与项目级插件设置覆盖）。切换焦点项目时自动按 `全局 Patch → 项目 Profile` 优先级叠算生效配置。
4. **Workspace Trust 安全门禁**：
   - 打开包含 `.nomi/profile.json` 的新仓库时，纯色彩/字体类外观配置可标记为低风险并提示应用；
   - 凡涉及 `native-esm`、`ui.customCss`、`process.acp`、`mcp.stdio`、`workspace.write` 或 `chat.send` 的项目插件，**必须弹出 `ConfirmDialog`** 列出权限清单并记录 `(projectRealPath, configSha256)` 信任指纹；配置文件哈希变化时重新确认，防止恶意 Git 仓库自动执行脚本或子进程。

---

## 4. 高自由度 UI 插件系统（双轨运行时 + 12 大全域工作台扩展面）

为了打破“只能在角落嵌入受限网页小窗”的桎梏，同时守住安全与性能底线，Nomi UI 插件采用**双轨三态运行时**。

### 4.1 双轨三态运行时规格

| 运行时轨道 (`ui.runtime`)                | 加载与隔离机制                                                                                                                                                                                                                                                                | 组件能力与性能                                                                                                                                                                                           | 适用场景                                                                                  |
| :--------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :---------------------------------------------------------------------------------------- |
| **`native-esm`**（主力高自由度轨道）     | 由 Go 资产网关 `/__scheme/nomi-plugin/<id>/ui/client.mjs` **同源提供 ESM 模块**（严格遵循 `script-src 'self'`，不开放 `unsafe-eval` 与远程 CDN 脚本）。宿主通过共享 Import Map / 注册表注入 `react`、`react-dom`、`react/jsx-runtime`、`@nomi-ai/ui` 与 `@nomi-ai/plugin-sdk` | **共享宿主 React 19 树与设计令牌**，零 Iframe 通信延迟、支持跨工作台多插槽协作、可直接复用 `Button` / `Select` / `Markdown` / `DiffView` 等原生控件；每个渲染槽位强制外包 `PluginErrorBoundary` 隔离崩溃 | 定制 IDE 布局体验、自定义工具卡片、`@` 提及源、文件可视化编辑器、悬浮 HUD、多槽位联动插件 |
| **`sandboxed-iframe`**（跨栈强隔离轨道） | `<iframe sandbox="allow-scripts">`（**不授予 `allow-same-origin`**，强制 opaque origin），源码来自 `/__scheme/nomi-plugin/<id>/ui/panels/...`。宿主自动向其 `postMessage` 推送最新 `--cd-*` CSS 变量表，所有桥接请求经 `ScopedPluginBridge` 鉴权                              | 彻底 DOM 与 JS 堆隔离；支持 Vue / Svelte / Solid / WebGL / Three.js / 任意第三方前端打包产物                                                                                                             | 重型第三方可视化面板、独立 Web 技术栈工具台、企业内部已有 Web 控制台嵌入                  |
| **`declarative`**（零脚本数据轨道）      | Go 内核直接校验 JSON Schema，视图按内置通用渲染器渲染                                                                                                                                                                                                                         | 零代码、零安全面、启动开销近乎为零                                                                                                                                                                       | 纯皮肤主题、纯私有 ACP Agent、JSON Schema 设置表单、斜杠命令与 Skill 模板                 |

**`native-esm` 插件入口示例（Cordis 风格 `apply(ctx)`）**：

```ts
import type { PluginClientContext } from '@nomi-ai/plugin-sdk';
import { Button, Badge } from '@nomi-ai/ui';
import React from 'react';

export function apply(ctx: PluginClientContext) {
  // 1. 注册一个底部状态栏指标（点击弹出详情 Popover）
  ctx.slots.registerStatusBarItem({
    id: 'build-status',
    align: 'right',
    priority: 50,
    render: () => <Badge tone="success">CI Passed</Badge>,
  });

  // 2. 接管特定后缀文件的可视化预览/编辑（在 SideWorkspace 中自动获得分栏/全屏/弹出窗口能力）
  ctx.slots.registerFilePreviewer({
    id: 'openapi-viewer',
    extensions: ['.openapi.yaml', '.openapi.json'],
    render: ({ filePath, content, onSave }) => (
      <MyOpenApiEditor path={filePath} initialText={content} onSave={onSave} />
    ),
  });

  // 3. 扩展输入框的 @ 提及补全源（如 @pr:123）
  ctx.composer.registerMentionProvider({
    trigger: '@pr:',
    search: async (query) => await ctx.storage.getCachedPRs(query),
    formatChip: (item) => ({ label: `PR #${item.id}`, quote: item.markdownSummary }),
  });
}
```

### 4.2 全域 12 大工作台扩展面

借助 Nomi 现有组件树（[App.tsx](../../packages/ai-chat/src/App.tsx)、[SideWorkspace](../../packages/ai-chat/src/components/SideWorkspace/index.tsx)、`ConversationView`、`MessageInput`、`TitleBar`），向插件开放以下 12 类标准扩展面：

1. **`workbench.page`（一级全屏主视图）**：接入 `useMainPages` 路由系统，与内置「Agent 看板」「资产库」「调度」平级，适合实现完整的代码工作台首页、团队任务大盘或自定义 IDE 模式。
2. **`workspace.tab`（右侧多标签工作区）**：注册为 `SideWorkspace` 的一等工作区页面（出现在「`+` 新标签页」与命令面板中）。**开箱即自动继承现有标签拖拽排序、双击铺满、向右拆分（`--side-split`）以及 `chatWindow.detachTab` 弹出为独立桌面窗口的能力**（`detached/DetachedApp.tsx` 按 `DetachSpec` 自动渲染对应插件视图）。
3. **`workspace.filePreviewer`（自定义文件预览器 / 编辑器）**：按文件扩展名、glob 或 MIME 匹配，在打开文件标签页中接管渲染（如 `.excalidraw` 白板、`.ipynb` Notebook、`.sqlite` 表浏览、`.svg`/3D 模型预览、自定义表单编辑器），支持返回脏状态与经 `resourcepreview` 落盘保存。
4. **`workbench.bottomPanel`（底部可折叠抽屉区）**：在主工作区底部新增与 `sideterminal` 协同的多标签抽屉（如 Problems 诊断聚合、Build Output 流、端口与服务监控、网络请求抓包视图），默认可折叠隐藏，在 IDE Profile 下展开。
5. **`statusbar.item`（底部 IDE 状态栏）**：24px 高度（`--cd-control-h-xs`）的全局底部状态条，分为 `left` / `right` 区域，支持展示文本、徽章、进度环与点击 Popover；极简对话皮肤可配置隐藏，IDE 皮肤默认常驻。
6. **`sidebar.railItem` & `sidebar.panel`（左侧导航轨与自定义树视图）**：在左侧栏新增图标轨入口与可折叠列表/树面板（如 GitHub PR 列表、API 接口树、数据库 Schema 树、TODO 扫描树），支持拖拽条目到主对话输入框自动转换为引用胶囊。
7. **`conversation.toolRenderer`（对话流工具卡片自定义渲染）**：按 `{ backend?, mcpServer?, toolName }` 优先级覆盖或增强对话流中的工具步骤卡片与结果折叠区（例如为私有 ACP 的定制工具或特定 MCP 工具渲染交互式图表、测试报告或审批按钮）。
8. **`conversation.codeBlock` & `conversation.messageAction`（代码块与消息流转扩展）**：自定义 Markdown 围栏代码块语言渲染器（如架构图、时序图、数学/表格增强）以及每条助手消息底部操作栏的自定义导出/流转动作。
9. **`selection.action`（划词浮动工具条扩展）**：扩展对话区 `SelectionToolbar` 与文件预览 `PreviewSelectionMenu`，在「添加到对话」「在侧边聊天中提问」旁新增插件动作（如「解释性能热点」「生成单测并打开 PR 面板」）。
10. **`composer.extension`（输入栏与 `@` / `/` 智能扩展）**：
    - `composer.action`：输入栏工具行按钮（强制对齐 `--cd-control-h-ms` 高度）；
    - `composer.pill`：输入框上方上下文胶囊（如当前绑定的 Issue、分支上下文）；
    - `composer.mentionProvider`：自定义 `@` 提及补全源（如 `@issue:`、`@doc:`、`@db:`），复用 `AtPathPalette` 交互体验；
    - `slash.command`：注册原生 `/` 斜杠命令与内联参数卡片，支持纯前端执行、展开技能模板或路由到特定私有 ACP。
11. **`titlebar.tool` & `commandPalette.command` & `keybindings`**：标题栏右上角快捷控制钮（对齐 `--cd-control-h-sm`）、`⌘K` 全局命令面板条目与不冲突的快捷键绑定。
12. **`workbench.overlay` & `mascot.bridge`（全局悬浮 HUD 与桌面角色联动）**：
    - `workbench.overlay`：致敬 DSH 的浮动 UI 层，允许插件在主窗口任意角落挂载可拖拽、可收起的轻量悬浮 HUD（如番茄钟/Agent 算力雷达/实时语音字幕悬浮窗），受 `z-index` 分层保护，绝不遮挡 `ConfirmDialog` 与权限审批卡片；
    - `mascot.bridge`：通过受控事件向桌面角色窗口（`packages/renderer`）发送语义情绪、动作提示与气泡文案（`emotion` / `activity` / `gesture`，严格遵循 [character-pack/CONTRACT.md](../character-pack/CONTRACT.md) 语义词表，不直操底层 Rive 状态机）。

### 4.3 `PluginClientContext` SDK 与宿主规范护栏

- **核心 SDK 能力面**：
  - `ctx.scope`：当前插件生命周期作用域与 `onDispose(fn)`；
  - `ctx.theme`：订阅当前 Skin Snapshot 与明暗模式变更；
  - `ctx.workspace`（需 `workspace.read` / `workspace.write`）：读取当前活跃项目 ID、文件树索引、只读文件正文、Git 变更摘要（均通过内核校验当前 `projectId` 作用域，不接受视图任意路径）；
  - `ctx.chat`（需 `chat.insertQuote` / `chat.send`）：向当前焦点输入栏插入引用胶囊、订阅当前会话只读元数据与流式状态；
  - `ctx.ui`：原生 `confirmDialog`、`promptDialog`、`toast`、打开侧边标签或弹出独立窗口；
  - `ctx.storage`（需 `storage.kv`）：按插件 ID 隔离的键值对读写。
- **前端工程规范一致性**：
  - `native-esm` 插件文档与 `plugin-creator` Skill 明确约束：图标按钮禁止原生 `title` 属性，必须使用 `aria-label` + `@nomi-ai/ui` `Tooltip`；确认与输入禁用 `window.alert/confirm/prompt`，统一调用 `ctx.ui.confirmDialog`；同一行控件继承容器 `--cd-control-h-*` 令牌。

---

## 5. Skin Engine 2.0：五维结构化皮肤与受净化的自定义 CSS

为了超越“只改色板”的传统换肤，同时守住 [custom.go](../../apps/desktop-go/internal/core/app/theme/custom.go) 防信息外泄与防破坏可用性的设计原则，Skin Engine 2.0 将主题规范升级为 `Format = 3`。

### 5.1 Format 3 五维皮肤令牌

1. **维度一：语义色彩 + 代码高亮 + 终端色板**
   - 向下兼容 Format 1 & 2 的 4 种子色（`accent` / `background` / `surface` / `text`）推导、60 个 `--cd-color-*` 白名单与 `variants`（明暗双套跟随系统），并在编辑/导入时给出 WCAG AA 对比度检查建议（非阻断告警）；
   - **代码语法高亮**：新增 `--cd-syntax-{keyword,string,number,comment,function,type,variable,operator,punctuation}`；
   - **Diff 审查配色**：新增 `--cd-diff-{add-bg,add-text,del-bg,del-text,hunk-bg}`，同时作用于对话内修改块与右侧审查面板；
   - **侧边终端配色**：新增 `--cd-term-{bg,fg,cursor,selection,ansi0..ansi15}`，直接注入 `sideterminal` PTY 视图。
2. **维度二：独立排版系统（Typography）**
   - 新增 `typography: { fontSans, fontMono, uiSizeScale, codeSizeScale, lineHeight }`；
   - 字体名经过安全字符集校验；若引用包内 `themes/fonts/*.woff2`，Go 内核校验 `wOF2` 文件魔数与体积上限后通过 `/__scheme/nomi-plugin/<id>/...` 注入安全 `@font-face`。
3. **维度三：几何形态与控件密度（Geometry & Density）**
   - **圆角系数（`radiusPreset`）**：`sharp`（2px–4px 硬朗 IDE 风）/ `default` / `soft`（大圆角卡片风），统一缩放 `--cd-radius-xs..xl`；
   - **控件密度（`density`）**：`compact`（密集型 IDE，压缩行距与内边距）/ `default` / `comfortable`（宽松阅读），按比例协同缩放 `--cd-space-*` 与 `--cd-control-h-*`（确保**同行控件高度令牌依然严格一致**）。
4. **维度四：材质、背景与氛围（Material & Atmosphere）**
   - 允许配置 `--cd-blur`（毛玻璃强度）、侧栏/浮层透明度、阴影等级（`none | subtle | elevated`）、高光内描边（`--cd-highlight-inset`）、背景图（复用 `chat-asset://` 安全处理流程）以及桌面角色气泡令牌（`--cd-bubble-*`）。
5. **维度五：IDE 工作台布局预设（Workbench Layout Preset）**
   - 皮肤或 IDE 插件可声明 `workbenchPreset`：
     - `sidebarDefaultOpen` / `filesRailDefaultOpen`
     - `sideWorkspaceMode`：`collapsed`（极简对话） / `split`（右侧常驻分栏） / `ratio`（默认分栏比例，如 `0.55`）
     - `bottomPanelDefaultOpen` 与 `statusBarVisible`
   - 仅在用户主动切换至该皮肤预设（或首次启用项目 Profile）时应用默认值，用户后续手动拖动调整的宽度依然按个人偏好持久化。

### 5.2 受内核 AST 净化的 Scoped Custom CSS（`skin.css`）

针对需要深度改造组件视觉效果（如自定义标题栏质感、霓虹边框、消息气泡微动效、滚动条样式）的高级皮肤作者，开放可选 `skin.css` 逃生舱（需声明 `ui.customCss` 权限）：

- **Go 内核 CSS Sanitizer（`internal/core/app/theme/css_sanitize.go`）**：
  - 轻量词法/语法级清洗：剥离全部 `@import`、`@charset`、`behavior:`、`-moz-binding`、IE `expression()`；
  - 严格审查所有 `url(...)` 与 `image-set(...)`：拒绝一切 `http://`、`https://`、`ws://`、`data:text/html` 与外部地址，**仅允许 `nomi-plugin://<this-id>/...` 包内静态白名单图片/字体资源**，彻底杜绝利用 CSS `background: url(...)` 窃取令牌或探测用户 IP/在线状态；
  - 强制自动包裹至独立低优先级级联层 `@layer nomi-plugin-skin { ... }`，确保不破坏关键布局占位、`z-index` 对话框层级及焦点环可访问性（`border-focus` 保留兜底）。
- 启用/停用或开启 Safe Mode 时，对应 `<style data-nomi-plugin-skin="<id>">` 节点瞬间挂载或移除。

---

## 6. 私有 ACP 插件系统（一期锁定 `transport: "acp"`）

### 6.1 为什么一期锁定标准 ACP

Nomi 已在 [internal/clisdk/drivers/acp.go](../../apps/desktop-go/internal/clisdk/drivers/acp.go) 与 `internal/core/chat/mainchat/acprt` 完成了完整的 ACP 客户端协议栈。一期向插件**明确只开放 `transport: "acp"`**，意味着任何一个符合 ACP 规范的私有 CLI / Wrapper，**不需要向 Go 内核提交一行解析代码**，就能直接享受到全部一等公民待遇：

- 主对话会话级直连与切换续接（`mainchat/acprt`）；
- 独立 Agent 标签页、多轮并发与空闲进程回收（`harness`）；
- Nomi 对话异步委派（`delegate_to_cli`）、同仓自适应 CoW Worktree 隔离与 `shadowgit` 单轮差异回滚；
- 多文件夹项目扩展读写范围（ACP `additionalDirectories`）；
- `nomi-context`（长期记忆 + 知识库 MCP）自动按权限只读/读写桥接；
- `askuser` 结构化提问卡（`elicitation/create`）与多选项权限确认队列。

> 非 ACP 的内部自研脚本或私有 HTTP Agent，可通过提供一个不足百行的标准 stdio ACP Wrapper（如 Node/Python/Go 进程）即可接入本体系。

### 6.2 声明式私有 ACP 清单规格（`agents/<name>.json`）

清单结构与 [packages/cli-catalog](../../packages/cli-catalog/src/kimi/manifest.ts) 及 [internal/cliplugins/kimi/main.go](../../apps/desktop-go/internal/cliplugins/kimi/main.go) 一一对应，彻底消除手写 Go 胶水代码：

```jsonc
{
  "schema": 1,
  "id": "acp.acme.coder", // 必须匹配 ^acp\.[a-z0-9-]+\.[a-z0-9-]+$
  "displayName": "Acme Coder",
  "fullName": "Acme Internal Coding Agent",
  "icon": "acme.svg", // 包内 SVG/PNG，经资产网关提供
  "transport": "acp", // 一期固定且仅允许 "acp"
  "binary": {
    "names": ["acme-coder"], // 从 PATH / 指定包内 bin/ 探测
    "bundledPath": "bin/darwin-arm64/acme-coder", // 可选：随插件分发的二进制（校验 sha256）
    "bundledSha256": "...",
    "acpArgs": ["acp", "--stdio"],
    "versionArgs": ["--version"],
    "versionPattern": "(\\d+\\.\\d+\\.\\d+)",
    "install": {
      "npm": "@acme-corp/coder-cli",
      "registry": "https://npm.internal.acme.com",
    },
  },
  "capabilities": {
    "officialAccount": true,
    "thirdParty": true, // 支持经 Nomi 统一网关路由第三方/本地模型
    "images": "native", // "native" | "path" | "none"
    "resume": true,
    "terminalCommand": { "resumeArgs": ["--session"] },
    "permissionModes": [
      { "mode": "plan", "modeId": "plan" },
      { "mode": "manual", "modeId": "default" },
      { "mode": "acceptEdits", "modeId": "accept_edits" },
      { "mode": "auto", "modeId": "auto" },
      { "mode": "bypass", "modeId": "bypass" },
    ],
  },
  "accounts": {
    // 可选：多账号目录与官方登录支持
    "homeEnv": "ACME_CODER_HOME",
    "stripEnv": ["ACME_API_KEY", "ACME_BASE_URL"],
    "loginArgs": ["login", "--sso"],
    "signedInFile": "credentials/token.json",
    "sharedEntries": [
      { "name": "sessions", "dir": true, "createIfMissing": true },
      { "name": "skills", "dir": true },
    ],
  },
  "gatewayInjection": {
    // 可选：thirdParty=true 时如何向私有主目录注入网关令牌
    "ingress": "chat", // "messages" | "responses" | "chat" | "gemini"
    "modelSwitch": "restart", // "gateway" | "restart"
    "tokenEnv": "NOMI_ACME_GATEWAY_TOKEN",
    "keepPrivate": ["^(config\\.toml|credentials)$", "\\.lock$"],
    "files": [
      {
        "path": "config.toml",
        "format": "toml",
        "template": "default_model = \"nomi\"\n[providers.nomi]\ntype = \"openai\"\nbase_url = {{gatewayUrlV1 | toml}}\napi_key_env = {{tokenEnv | toml}}\n[models.nomi]\nprovider = \"nomi\"\nmodel = {{model | toml}}\n",
      },
    ],
  },
  "sandbox": {
    "homeDirs": [".acme-coder"], // 严格校验：必须为家目录下单层专属隐藏目录，拒绝 .ssh/.aws/.config 等
    "execConfig": [".acme-coder/config.toml", ".acme-coder/hooks"], // 强制在沙箱内锁为只读 (write:config / bwrap --ro-bind)
  },
}
```

### 6.3 模板安全、动态注册表与沙箱约束

1. **安全配置模板引擎**：`gatewayInjection.files` 不使用通用脚本，只支持有限的强转义占位符（`{{gatewayUrl}}`、`{{gatewayUrlV1}}`、`{{tokenEnv}}`、`{{model}}`、`{{contextWindow}}` 等）与类型化编码过滤器（`toml` / `json` / `yaml` / `env`），**令牌仅经环境变量 `tokenEnv` 下发，绝不写入配置文件磁盘**，落盘文件强制 `0600` 权限，相对路径严禁包含 `..` 或符号链接。
2. **动态目录合并与零硬编码守卫**：
   - Go 侧在 `internal/clisdk/declarative_acp.go` 实现 `BuildDeclarativeAcpPlugin(spec)`，将清单直接编译为 `*clisdk.CliPlugin` 注册进 `CliPluginHost`（并受 `PluginScope` 托管，停用时注销）；
   - 前端 `@nomi-ai/cli-catalog` 保留静态内置目录，同时提供运行时合并 Selector 消费 `cli.registryChanged` 快照，将 `CliId` 扩展为 `BuiltinCliId | PluginAcpId`（所有设置页、模型切换、新建标签、看板自动识别，继续满足 `nomi/no-cli-literal` 与 `hardcoded_test.go`）。
3. **沙箱路径红线校验**：Go 内核在加载私有 ACP 清单时，若发现 `sandbox.homeDirs` 指向空串、非单层目录或系统/凭据目录黑名单（如 `.ssh`、`.gnupg`、`.aws`、`.kube`、`.git`、`.zshrc`、`.bashrc`、`Library`、`AppData`），直接拒绝加载并标为 `invalid`；`sandbox.execConfig` 强制合入 Seatbelt 与 Linux `bwrap` 的只读锁定集，防止私有 Agent 运行期篡改自身钩子在沙箱外执行任意代码。

---

## 7. 应用契约、资产网关与故障恢复（Safe Mode）

### 7.1 `packages/contract/src/app/plugins.ts` 契约面

所有前后端插件管理均通过强类型契约完成（`surfaces: ['chat']`，涉及安装/授权/高危操作标注 `dangerous: true`）：

| 过程 / 事件                  | 类型                   | 说明                                                                                    |
| :--------------------------- | :--------------------- | :-------------------------------------------------------------------------------------- |
| `plugins.list`               | Query                  | 返回已安装插件、当前 Profile 激活态、权限状态、Skin Snapshot、错误信息与 Safe Mode 标志 |
| `plugins.install`            | Mutation (`dangerous`) | 安装本地 `.nomiplugin` 包或挂载开发目录，返回解析后的权限清单待确认                     |
| `plugins.uninstall`          | Mutation (`dangerous`) | 执行 `PluginScope` 逆序卸载并清理包文件与隔离存储                                       |
| `plugins.setEnabled`         | Mutation               | 启用或停用插件（实时触发 Go + 前端双端作用域热切换）                                    |
| `plugins.grantPermissions`   | Mutation (`dangerous`) | 记录用户对插件敏感权限或项目 `.nomi/profile.json` 的信任批准                            |
| `plugins.updateSettings`     | Mutation               | 更新插件在全局 Patch 或当前项目 Profile 下的设置值                                      |
| `plugins.storageGet` / `Set` | Query / Mutation       | 为 UI 插件提供经作用域与配额（单插件上限 4 MiB）隔离的 KV 持久化                        |
| `plugins.reloadDev`          | Mutation               | 重载 `userData/plugins/dev/<id>` 下的开发插件并回传结构化校验错误                       |
| `plugins.exportPack`         | Mutation               | 将开发中的插件打包导出为标准 `.nomiplugin` 归档文件                                     |
| `plugins.setSafeMode`        | Mutation               | 主动开启或退出 Safe Mode（跳过加载全部第三方插件）                                      |
| `plugins.snapshotChanged`    | Event                  | 插件列表、激活态、皮肤令牌或开发重载变化时广播增量快照                                  |

### 7.2 插件资产网关（`/__scheme/nomi-plugin/<id>/<path>`）

在 [assetproto.go](../../apps/desktop-go/internal/core/foundation/assetproto/assetproto.go) 旁扩展 `nomi-plugin` 方案：

- 只服务处于 `enabled` 状态的插件，且文件路径必须命中 `plugin.json` 允许暴露的资产目录（`themes/`、`agents/icon`、`ui/`、`locales/`），严禁暴露私有源码外数据或私钥目录；
- 使用 `realpath` + 禁止越过目录符号链接（`nofollow`）；
- 对 `sandboxed-iframe` 入口 HTML 附加严格响应头：`Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'none'; frame-ancestors 'self'`，彻底切断匿名 Iframe 的外部网络探测。

### 7.3 崩溃熔断与安全模式（Safe Mode）

- **前端单点熔断**：每一个 `native-esm` 插件渲染节点均由 `PluginErrorBoundary` 包裹；若同一插件在短时间内连续抛出未捕获异常超过阈值（例如 3 次），自动在内存中熔断该插件、展示友好的降级恢复卡（「重试」 / 「停用插件」 / 「导出错误堆栈」），绝不连累主对话窗口白屏。
- **启动级 Safe Mode**：若应用连续两次在插件初始化阶段异常退出（通过启动标记文件判定），或用户通过启动参数 / 托盘菜单选择「以安全模式启动」，内核自动跳过全部第三方插件加载，回退内置默认主题与内置 CLI，让用户可以在安全环境下排查并卸载问题插件。

---

## 8. Creator Mode（「对话即造 IDE」）工作流

借鉴 DSH 的 Creator Mode，Nomi 可以让用户在日常对话中「用嘴定制自己的 IDE」：

1. **开发监听目录**：`userData/plugins/dev/<draft-id>/`，内置开发态开关与防抖热监听。
2. **内置 `plugin-creator` 技能**：在内置 `SKILL.md` 中沉淀 `packages/plugin-contract` 精简 Schema、Format 3 五维皮肤令牌清单、私有 ACP `gatewayInjection` 模板语法、`PluginClientContext` 12 大插槽 API 以及 Nomi 前端无障碍/高度令牌规范。
3. **端到端闭环**：
   - 用户输入：_“帮我做一个适合深夜写 Rust 的深蓝低对比 IDE 皮肤，字体用 JetBrains Mono，默认展开左侧文件树和底部终端；顺便给右侧加一个查看 `Cargo.toml` 依赖树的面板，再接上我们内网的 `rust-acp` 助手。”_
   - Nomi（或委派的代码 Agent）在 `userData/plugins/dev/<draft-id>/` 写入 `plugin.json`、`themes/...`、`ui/client.mjs` 与 `agents/rust-acp.json`；
   - 调用校验与热挂载工具（经授权后触发 `plugins.reloadDev`），Go 内核校验 Schema、净化 CSS、编译声明式 ACP 并广播快照；
   - 主窗口在当前会话**秒级热切换**至新皮肤与新面板，新 ACP 助手直接出现在新建标签列表；
   - 用户持续对话微调满意后，点选插件管理器的「导出 `.nomiplugin`」，即可分享给团队或提交到仓库 `.nomi/profile.json`。

---

## 9. 模块落位、`archguard` 合规矩阵与四期实施路线图

### 9.1 仓库模块落位与 `archguard` 合规矩阵

| 模块路径                                                 | 核心职责                                                                                                                               | `archguard` 合规说明                                                                                     |
| :------------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------------------------- |
| `packages/plugin-contract`                               | 插件、Skin v3、Declarative ACP 的 Zod Schema 与校验器；生成 JSON 供 Go 同步校验                                                        | 与 `character-contract` 模式一致，作为单一真相源                                                         |
| `packages/plugin-sdk`                                    | 对外公开的 TS 类型与接口定义（`PluginClientContext`、Slot 类型、UI Hooks）                                                             | 仅依赖 `@nomi-ai/ui` 与 `react` 类型，零契约内部实现泄露                                                 |
| `packages/contract/src/app/plugins.ts`                   | 插件管理强类型契约过程与 `plugins.snapshotChanged` 事件                                                                                | 经 `gen.mjs` 生成 Go 代码，遵守 `TestNoNewUntypedContractCalls`                                          |
| `apps/desktop-go/internal/clisdk/declarative_acp.go`     | 把声明式 ACP JSON 与安全配置模板构造为 `*clisdk.CliPlugin`                                                                             | 处于底层 `clisdk`，不反向依赖 `core` / `gateway`（满足 `TestLowerLayerDependencies`）                    |
| `apps/desktop-go/internal/core/app/plugins/`             | 包解包校验（`manifest.go`）、`PluginScope` 与双层 Profile（`manager.go`、`scope.go`）、开发热监听（`devwatch.go`）、KV 存储（`kv.go`） | 归属允许的 `app` 限界上下文（`TestCoreTopLevelLayout`），每个文件拆分 ≤ 500 行（`TestGoFileSizeLimits`） |
| `apps/desktop-go/internal/core/app/theme/`               | Format 3 五维皮肤校验与 `css_sanitize.go` AST 净化                                                                                     | 保持与 `.nomitheme` Format 1 & 2 完全兼容                                                                |
| `apps/desktop-go/internal/core/foundation/assetproto/`   | `nomi-plugin` 资产网关路由与 `nofollow` 校验                                                                                           | 与现有 `character-pack` 共用路径防御原语                                                                 |
| `apps/desktop-go/internal/core/shellhandlers/plugins.go` | `contract.CallTyped` 注册插件契约处理函数                                                                                              | 全部强类型注册，不引入 `r.Call`                                                                          |
| `packages/ai-chat/src/plugins/` & `packages/ui`          | `@nomi-ai/plugin-runtime`（双轨加载、Import Map 共享、ErrorBoundary、12 大插槽宿主）、Skin Engine 2.0 注入器与插件管理器界面           | 遵守 `nomi/no-icon-title`、`nomi/no-cli-literal` 与 `check:frontend` 令牌校验                            |

### 9.2 四期实施路线图与验收标准

| 阶段                                                     | 核心交付内容                                                                                                                                                                          | 关键验收标准                                                                                                                                                                                                    |
| :------------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Phase 1：插件微内核 + Skin Engine 2.0**                | `plugin-contract`、`internal/core/app/plugins`（`PluginScope` 账本 + `profile.patch.json`）、`nomi-plugin` 资产网关、Format 3 五维皮肤、`css_sanitize.go`、可视化皮肤工坊与 Safe Mode | 1. 现有 `.nomitheme` 无感兼容；2. 热切换皮肤时字体/圆角/密度/代码与终端配色/布局预设生效且 CSS Sanitizer 拦截所有外部 `url()` 与 `@import`；3. `go test ./internal/archguard/...` 与 `pnpm check:frontend` 全绿 |
| **Phase 2：私有 ACP 插件系统**                           | `clisdk/declarative_acp.go`、模板渲染引擎、`sandbox.homeDirs`/`execConfig` 白名单校验、前端 `cli.registryChanged` 动态目录合并                                                        | 1. 仅凭一份 JSON 清单 + 标准 ACP 二进制（含 mock 测试），无需改 Go/TS 源码即可接入主对话、Agent 标签、网关路由与 `delegate_to_cli` 委派；2. 沙箱越权路径声明被内核精准拒载                                      |
| **Phase 3：双轨 UI 运行时 + 12 大扩展面 + 项目 Profile** | `native-esm` 共享加载器、`sandboxed-iframe` + `ScopedPluginBridge`、12 大工作台插槽（含 `DetachedApp` 独立窗口支持）、`.nomi/profile.json` 与 Workspace Trust                         | 1. `api.ts` 同步擦除 URL fragment 且插件拿不到原始 `ContractClient`；2. 插件错误被 `PluginErrorBoundary` 局部隔离并可零残留热卸载；3. 打开含高权限项目 Profile 的仓库必弹 `ConfirmDialog`                       |
| **Phase 4：Creator Mode 与分享生态**                     | `userData/plugins/dev/` 热监听、`plugins.reloadDev` / `exportPack`、内置 `plugin-creator` `SKILL.md` 与插件管理面板                                                                   | 1. 在主对话中通过自然语言生成皮肤/私有 ACP/工作区面板并秒级热重载生效；2. 一键导出 `.nomiplugin` 并可在另一台设备导入复用                                                                                       |
