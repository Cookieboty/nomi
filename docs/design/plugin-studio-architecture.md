# Nomi 插件化空间产物工作台架构方案（Plugin Kernel v2 + Studio Protocol + Canvas / PPT 插件生态）

> **核心结论**：**可以，而且这是 Nomi 2.6 插件化工作台最自然的演进路径。**
>
> **工程前置铁律**：绝不在主程序里硬编码一个重型 Figma 编辑器，也不让 UI 插件退化成无法与对话/Agent 互通的孤岛 iframe。方案分为严格递进的两层：
>
> 1. **前置底座（必须先做完整）**：升级 **插件内核 v2 与宿主机理解耦体系**（可插拔贡献注册表 `ContributionRegistry`、双向 `MessageChannel` 鉴权 RPC Bridge、`PluginScope` 副作用回收、宿主 6 大工作区扩展面）；
> 2. **通用空间产物微内核 + 垂直插件生态**：宿主沉淀领域无关的 **Studio Protocol**（多页、画框、批注、修订 Diff、跨产物谱系），**类 Figma 无限画布（`nomi-studio-canvas`）**、**AI PPT 工坊（`nomi-studio-slides`）**、后续的分镜/架构白板等全部作为 `.nomiplugin` 插件零侵入接入。

---

## 0. 设计原则与不可违反的仓库约束

对照 [AGENTS.md](../../AGENTS.md) 与 [archguard_test.go](../../apps/desktop-go/internal/archguard/archguard_test.go)，本方案从设计阶段即锁定以下硬边界：

1. **禁止内核重引入 JS 运行时（`TestNoJsrtReintroduced`）**：Go 内核严禁嵌入 JS 引擎，插件服务端逻辑只能通过声明式规范、MCP（stdio/HTTP）、ACP Agent 或已有 `wasm`/`process` Hook 运行；插件前端只运行在受控沙箱容器内。
2. **严守 Go 分层与包边界（`TestBoundaries` / `TestCoreTopLevelLayout`）**：
   - 不新增 `internal/core` 顶层目录；通用 Studio 内核归入 `internal/core/workspace/studio`，插件内核扩展归入 `internal/core/app/plugins`；
   - `internal/bootstrap` 不依赖 `internal/shell/wailsshell`，跨窗口/文件弹窗/资产协议经既有端口注入；
   - 非生成、非测试 Go 单文件严格 `< 1000` 行。
3. **契约单一真相源与凭据零泄漏**：
   - 全部新增 RPC 过程与事件在 `packages/contract/src/app/` 定义并经 `node scripts/go-contract/gen.mjs` 生成 Go 代码，严禁裸写无类型调用；
   - 插件永远拿不到宿主回环 WebSocket 一次性 token、系统钥匙串密钥或任意文件写权限；一切宿主能力通过 **Scoped Plugin Bridge** 按 `manifest.permissions` 逐条校验放行。
4. **Safe Mode 一键熔断**：沿用 `NOMI_SAFE_MODE=1` 与工作台安全模式开关，开启后立即停止向插件派发桥接能力并卸载活跃 Studio 面板，保证主对话随时可用。
5. **开源许可与 UI 一致性**：插件依赖仅允许 MIT/Apache-2.0/BSD/ISC 等开源许可；宿主新增容器与胶囊严格使用 `--cd-*` 设计令牌、zh/en 双语 i18n（并同步 Go 词典）及无原生 `title` 图标按钮规范。

---

## 1. 现状代码审计与插件内核解耦缺口

基于对 `release/2.6.0` 代码基线的直接核查，Nomi 已具备“多标签侧边工作区 + `.nomiplugin` 打包与资产网关 + Bot 编排内核”，但在**支撑类 Figma / PPT 这类富交互对话延伸插件**时，当前插件系统存在 **6 处核心缺口**：

| 审计维度                       | 当前代码现状（`release/2.6.0` 基线）                                                                                                                                                                                                                                                                                                                                                                   | 为何尚不足以支撑 Figma / PPT 插件                                                                                            | 插件内核 v2 解决方向                                                                                                                             |
| :----------------------------- | :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------- | :----------------------------------------------------------------------------------------------------------------------------------------------- |
| **1. 前端通信通道**            | [`PluginSlotFrame.tsx`](../../packages/ai-chat/src/components/PluginSlots/PluginSlotFrame.tsx#L38-L75) 仅在加载时发一次单向 `postMessage({ type: 'nomi:plugin-init' })`，且目标源为 `'*'`                                                                                                                                                                                                              | 插件**无法调用宿主**读写画布/评论、**无法收听 Agent 增量输出**、**无法把选中画框回注到主对话输入框**                         | 引入基于 **`MessageChannel` 私有端口的双向 JSON-RPC 2.0 `ScopedPluginBridge`**                                                                   |
| **2. 工作区级插件页面**        | [`usePluginPagesHost.tsx`](../../packages/ai-chat/src/components/PluginPages/usePluginPagesHost.tsx) 仅渲染左侧栏全局 `workbench.page`；[`sideTabs.ts`](../../packages/ai-chat/src/utils/sideTabs.ts#L27-L42) 的 `WorkspacePage` 只有内置 7 类，[`NewTabPage.tsx`](../../packages/ai-chat/src/components/SideWorkspace/NewTabPage.tsx) 无插件磁贴                                                      | 画布无法作为某个具体会话/项目的右侧或铺满标签（参考图中平级多标签 + 分栏对比），也无法随会话切换自动保活/还原                | 在 `contributes` 新增 **`studios`**；扩展 `WorkspacePage` 为 `plugin-studio`，直接复用分栏/铺满/向右拆分                                         |
| **3. Slot 声明与宿主落地脱节** | [`PluginSlotHost.tsx`](../../packages/ai-chat/src/components/PluginSlots/PluginSlotHost.tsx#L12-L37) 声明了 `workspace.tab`、`composer.pill`、`conversation.toolRenderer`、`selection.action` 等 24 个槽位名，但宿主实际只挂载了少数面板                                                                                                                                                               | 插件无法把「打开画布入口」「产物缩略预览卡」「画框引用胶囊」优雅融入对话流与输入栏                                           | 沉淀 **6 大真实可接入的宿主扩展面**，其中对话与输入框保持语义化渲染（宿主渲染标准卡片/胶囊，不强塞 20 个零碎 iframe）                            |
| **4. 后端贡献消费硬编码**      | [`plugin_contribution_consumers.go`](../../apps/desktop-go/internal/bootstrap/plugin_contribution_consumers.go#L16-L90) 硬编码同步 MCP / Bot / Connector / Character；[`manifest.go`](../../apps/desktop-go/internal/core/app/plugins/manifest.go#L48-L61) 缺 `studios`/`commands`；[`plugins/service.go`](../../apps/desktop-go/internal/core/app/plugins/service.go) 缺 `PluginScope` 与插件 KV 存储 | 每新增一种贡献类型都要改 `bootstrap` 组合根；插件卸载/停用缺乏逆序资源清理账本；插件 UI 配置与轻量草稿无法按插件作用域持久化 | 抽象 Go 侧 **`ContributionRegistry`** + **`PluginScope` 逆序清理** + **插件隔离 KV** + **`PluginBridgeRouter` 统一鉴权路由**                     |
| **5. 产物资产与本地导出沙箱**  | `plugin://` 只提供插件包自身静态文件且 `CSP connect-src 'none'`；[`contributions.go`](../../apps/desktop-go/internal/core/app/plugins/contributions.go#L13) 单贡献文件硬限 `512KB`；无项目产出资产授权访问与原生另存导出桥接                                                                                                                                                                           | 画布内若需展示“会话/Agent 生成的本地图片、HTML/React 构建产物、字体”，或导出 PNG / `.pptx` / PDF 时会被 CSP 与沙箱阻断       | 保持 `connect-src 'none'` 不变，新增宿主代理 **`studio-asset://<docId>/...`**（`EvalSymlinks`+会话鉴权）与 **`bridge:studio.export`** 原生保存流 |
| **6. SDK 与开发者工具链**      | [`packages/plugin-sdk/src/types.ts`](../../packages/plugin-sdk/src/types.ts) 滞后于 Go `manifest.go`（缺少 `bots`/`connectors` 字段），且没有任何运行期 Bridge 客户端封装与类型声明                                                                                                                                                                                                                    | 第三方或内部开发 Studio 类插件需要手写脆弱的 `window.addEventListener('message')` 协议细节                                   | 提供 `@nomi-ai/plugin-sdk/client`（类型安全 `createPluginClient()`、`defineStudioClient()`）与清单严格校验                                       |

> **关键认知**：只要把上述 **6 处插件内核与宿主解耦缺口**补齐，后续做 Figma 画布、PPT 工坊、思维导图或代码架构看板时，**宿主几乎不需要再写一行特定领域代码**。

---

## 2. 插件内核 v2 与宿主机理解耦设计（前置必达底座）

```mermaid
flowchart TB
  subgraph HostUI["React 19 宿主工作台 (packages/ai-chat)"]
    SW["SideWorkspace<br/>分栏 / 铺满 / 向右拆分 / 拖拽排序"]
    SB["Sidebar<br/>项目 & 会话产物角标"]
    CV["Conversation<br/>StudioArtifactCard 统一产物卡"]
    MI["MessageInput<br/>ArtifactContextChip 引用胶囊"]
    NT["NewTabPage<br/>动态 Studio 入口"]
    BR["ScopedPluginBridge Host<br/>MessageChannel + 权限门禁 + 保活池"]
  end

  subgraph PluginSandboxes["沙箱插件运行时 (plugin:// opaque/strict CSP)"]
    Canvas["nomi-studio-canvas.nomiplugin<br/>无限点阵画布 · 大纲 · Pin评论 · 排版"]
    Slides["nomi-studio-slides.nomiplugin<br/>PPT 故事板 · 母版 · 演讲备注 · 放映导出"]
    Future["未来扩展插件<br/>分镜 / 白板 / 数据看板"]
  end

  subgraph GoKernel["Go 内核 (apps/desktop-go)"]
    PM["app/plugins<br/>Manifest v1.1 · ContributionRegistry<br/>PluginScope 账本 · KV · BridgeRouter"]
    StudioCore["workspace/studio<br/>Document / Page / Item / Comment<br/>Revision Diff · 双轨存储"]
    Proto["foundation/assetproto<br/>plugin:// · studio-asset://"]
    AI["Agent / Context MCP / Bot DAG<br/>studio_* 统一工具集"]
  end

  Canvas & Slides & Future <== "MessageChannel JSON-RPC 2.0" ==> BR
  BR --> SW & CV & MI & NT
  BR == "contract: plugins.bridgeCall" ==> PM
  PM --> StudioCore
  PM -. "分派贡献" .-> AI
  AI <--> StudioCore
  StudioCore -->|"studio.summaryChanged"| SB
  StudioCore <--> Proto
```

### 2.1 清单规范扩展（Manifest Schema v1.1 · 向后兼容 v1）

保留 `schemaVersion: 1` 完整兼容旧包，在 `apps/desktop-go/internal/core/app/plugins/manifest.go` 与 `packages/plugin-sdk/src/types.ts` 对齐扩展以下字段（并由 CLI/校验器单测守住双向一致）：

```ts
export interface PluginStudioContrib {
  /** 领域标识，如 "ui-canvas" | "slides-ppt" | "storyboard" */
  studioType: string;
  /** 贡献唯一 ID，如 "main-canvas" */
  id: string;
  /** 多语言展示标题 */
  title: Record<string, string>;
  /** 相对插件根目录的 SVG 图标（内核净化 script/on*） */
  icon?: string;
  /** 沙箱 HTML 入口，解析为 plugin://<pluginId>/<entry> */
  entry: string;
  /** 支持关联打开或导入的工作区文件后缀（如 [".fig.json", ".nomi.canvas"]） */
  fileExtensions?: string[];
  /** 插件自声明支持的空间能力（宿主用于动态显隐交互按钮，非安全边界） */
  capabilities?: Array<'multiPage' | 'pinComment' | 'revisions' | 'handoffIn' | 'handoffOut' | 'export'>;
}

export interface PluginCommandContrib {
  id: string;
  title: Record<string, string>;
  /** 可选快捷键或斜杠别名，供 CommandPalette / NewTabPage 聚合 */
  category?: string;
}

export interface PluginContributes {
  // ...既有 themes / styles / backgrounds / layouts / characters / agents / skills / mcpServers / hooks / uiSlots / bots / connectors
  studios?: PluginStudioContrib[];
  commands?: PluginCommandContrib[];
}
```

#### 新增细粒度 Bridge 权限枚举（接入 `ComputeTrustTier`）

以下权限归类为 `TierSandboxed`（不提升至 `native`，但安装/首次授权时清晰展示给用户）：

- `bridge:studio.read`：读取绑定到当前/项目内有权限的 Studio Document、Page、Item、Revision 与 Annotation；
- `bridge:studio.write`：移动/调整 Item 布局、新增/更新 Page 与 Edge、创建/回复/解决 Annotation（批注）；
- `bridge:studio.export`：请求宿主弹出系统「保存文件」对话框并写入导出的二进制/文本交付物（PNG/SVG/HTML/PPTX/PDF）；
- `bridge:chat.attach`：将选中的产物引用胶囊（`ArtifactContextRef`）注入当前对话或侧边聊天输入栏；
- `bridge:chat.send`：经用户确认动作后（点击“派给 Nomi 按评论修改”按钮）发起对话或侧边聊天轮次；
- `bridge:kv`：读写隔离在 `pluginId`（可选叠加 `docId`/`projectId`）命名空间下的插件 KV 状态（如画布视口、缩放比例、面板偏好）；
- `bridge:bots.trigger`：将待处理的批注或选中产物集合通过契约触发已配置的 Bot 模板/运行（受 `bots.trigger` 安全治理）。

### 2.2 Go 内核侧解耦：`ContributionRegistry` + `PluginScope` + `PluginBridgeRouter`

1. **以声明式 `ContributionRegistry` 取代硬编码转发**
   - 在 `internal/core/app/plugins/registry.go`（新增文件，保持单文件 `< 300` 行）定义通用的 `ContributionConsumer` 接口：
     ```go
     type ContributionConsumer interface {
         Kind() string
         Sync(ctx context.Context, active []InstalledPlugin) error
     }
     ```
   - `bootstrap` 启动时把 `mcp`、`bots`、`connectors`、`characters`、`skills`、`hooks`、`studios` 各自注册为独立 consumer；`PluginManager` 在启停/热重载/Safe Mode 切换时自动按注册表驱动同步，并记录 **`PluginScope` 逆序清理钩子**（类似 Cordis/DSH 的 `disposers`，停用即零残留卸载）。
2. **新增 `PluginBridgeRouter`（`internal/core/app/plugins/bridge.go`）**
   - 所有 UI 插件向内核发起的写操作与敏感读操作，统一走强类型契约过程 `plugins.bridgeCall(input)`（`surfaces: ['chat']`）；
   - `PluginBridgeRouter` 对每条调用严格执行 6 道门禁：
     1. 检查全局 **Safe Mode** 是否开启（开启即拒绝）；
     2. 校验 `pluginId` 已安装、已启用且 `Error == ""`；
     3. 校验调用实例的 **Window Token + Mount Nonce**（防止跨 iframe 伪造 `pluginId`）；
     4. 校验请求 method 对应的 `manifest.Permissions` 是否已声明并获用户授权；
     5. 按 `studio.Scope` / `core/projects` 校验该文档是否属于当前项目/会话授权范围；
     6. 执行强类型 JSON Schema 入参校验与频率限流，随后转发给 `workspace/studio`、`chat`、`bots` 或 `export` 服务。
3. **新增插件隔离 KV（`internal/core/app/plugins/kv.go`）**
   - 按 `pluginId + scopeKey` 存储 JSON（单插件配额上限如 `10MB`、单键 `512KB`），卸载插件时可选清理，彻底解放插件记住视口/网格偏好对 `localStorage` 的污染与跨源丢失问题（因为 `sandbox="allow-scripts"` 不带 `allow-same-origin` 时根本没有可靠 `localStorage`！）。

### 2.3 前端运行时解耦：双向 `ScopedPluginBridge`（`MessageChannel` JSON-RPC 2.0）

**安全性与隔离**：保持 [`PluginSlotFrame.tsx`](../../packages/ai-chat/src/components/PluginSlots/PluginSlotFrame.tsx#L69) 的 `sandbox="allow-scripts"`（**不给 `allow-same-origin`**，确保插件无法触碰宿主 DOM、cookie、IndexedDB 或 `location.hash`），但废除广播式的 `postMessage('*', ...)` 裸传模式，改用 **`MessageChannel` 私有端口握手**：

```mermaid
sequenceDiagram
  autonumber
  participant Host as "Host (PluginSlotFrame / ScopedPluginBridge)"
  participant Frame as "Plugin Iframe (sandbox=allow-scripts)"
  participant Bridge as "Go Kernel (PluginBridgeRouter)"

  Host->>Host: "生成 mountNonce + MessageChannel (port1, port2)"
  Host->>Frame: "onLoad -> postMessage({ type: 'nomi:bridge-handshake', nonce, initPayload }, '*', [port2])"
  Frame->>Frame: "保存 port2，丢弃全局 window listener"
  Frame->>Host: "port2 -> RPC request: studio.getDocument({ docId })"
  Host->>Host: "校验 port1 来源、mountNonce 与 Safe Mode"
  Host->>Bridge: "contract.plugins.bridgeCall({ pluginId, mountId, method, params })"
  Bridge->>Bridge: "校验 plugin Enabled / Permissions / ProjectScope"
  Bridge-->>Host: "返回 StudioDocument JSON"
  Host-->>Frame: "port1 -> JSON-RPC response"
  Note over Bridge,Frame: "当 Agent 调用 studio_upsert_items 修改画框后"
  Bridge-->>Host: "contract event: studio.docChanged"
  Host-->>Frame: "port1 -> push event: studio.event(patch)"
```

#### 标准 Host ↔ Plugin Bridge 协议表

| 方向          | Method / Event                                                        | 所需权限                       | 用途说明                                                                                 |
| :------------ | :-------------------------------------------------------------------- | :----------------------------- | :--------------------------------------------------------------------------------------- |
| Plugin → Host | `studio.listDocs` / `studio.getDoc`                                   | `bridge:studio.read`           | 获取当前会话/项目关联文档（含 Page、Item、Revision Diff 标记、Annotations）              |
| Plugin → Host | `studio.patchItems` / `studio.updatePages` / `studio.upsertEdges`     | `bridge:studio.write`          | 更新画框坐标、分页分组、排布顺序、连线流、局部结构化字段（支持批量事务）                 |
| Plugin → Host | `studio.addComment` / `studio.replyComment` / `studio.resolveComment` | `bridge:studio.write`          | 新增或回复带 `itemId + anchor(x, y, selector?)` 的定点批注                               |
| Plugin → Host | `studio.acceptRevision` / `studio.getRevisionDiff`                    | `bridge:studio.read` / `write` | 审阅通过「有改动」的画框（更新 baselineHash，清除“有改动”角标）或查看历史版本快照        |
| Plugin → Host | `studio.readAssetUrl`                                                 | `bridge:studio.read`           | 为文档关联资源换取短期、文档级作用域的 `studio-asset://` 只读 URL 或 Base64/Text 内容    |
| Plugin → Host | `studio.handoff`                                                      | `bridge:studio.write`          | 把当前选中 Item 集合/结构化摘要交接给另一类已安装 Studio 插件（例如 Canvas → PPT）       |
| Plugin → Host | `chat.attachContext`                                                  | `bridge:chat.attach`           | 向主会话或侧边聊天输入框插入一枚「产物引用胶囊」（支持替换或追加）                       |
| Plugin → Host | `chat.sendPrompt`                                                     | `bridge:chat.send`             | 用户显式点击「让 AI 按评论修订」等动作时，带上胶囊发送提示词给当前会话或后台 Agent       |
| Plugin → Host | `export.saveFile`                                                     | `bridge:studio.export`         | 宿主弹出原生 Save Dialog 并安全写入 Base64/UTF-8 内容（带文件扩展名白名单校验）          |
| Plugin → Host | `ui.confirm` / `ui.prompt` / `ui.openTab`                             | 无（内置受控 UI）              | 复用宿主 `confirmDialog` 风格弹窗（遵循不许 `window.confirm` 约定）或切换/打开工作区标签 |
| Plugin → Host | `kv.get` / `kv.set`                                                   | `bridge:kv`                    | 持久化插件视图状态（缩放、网格显示、当前过滤模式等）                                     |
| Host → Plugin | `event: theme.changed`                                                | 公开                           | 实时下发最新 `--cd-*` 主题令牌，插件与主界面同步明暗与主色                               |
| Host → Plugin | `event: context.changed`                                              | 公开                           | 通知插件当前绑定的 `sessionId` / `projectId` / `docId` 变化                              |
| Host → Plugin | `event: studio.docChanged`                                            | `bridge:studio.read`           | 增量推送 Agent / Coding CLI / Bot 刚刚写入或修改的画框与评论                             |
| Host → Plugin | `event: visibility.changed`                                           | 公开                           | 通知标签隐藏/激活，供画布暂停或恢复高频渲染/动画循环                                     |

### 2.4 宿主 UI 的 6 大真实解耦扩展面

为实现参考图级别的融合度（而不破坏主包可维护性），宿主 UI 明确开放 **6 个标准扩展点**：

1. **会话级工作区标签（`SideWorkspace` + `sideTabs.ts`）**：
   - `WorkspacePage` 新增 `{ kind: 'plugin-studio', id: string, pluginId: string, studioType: string, docId: string, title?: string }`；
   - **天然获得所有成熟交互**：分栏对照对话、双击铺满全屏（参考图右上角切换效果）、向右拆分（`--side-split`）、标签拖拽排序、快捷键切换、以及切走隐藏保活（iframe 实例留在保活池，滚动与缩放状态不丢）。
   - 同时支持从会话标签打开或按项目打开；若未来需要，也可沿 `chatWindow.detachTab` 支持独立弹出窗口查看画布。
2. **新标签页动态磁贴（`NewTabPage.tsx`）**：
   - 将当前硬编码的 `NewTabSection` 扩展为自动收集已启用插件的 `contributes.studios`（例如自动出现「新建 UI 画布」「新建 PPT 工坊」磁贴，若已绑项目则列出现有文档）。
3. **输入栏「产物引用胶囊」（`MessageInput` + `ArtifactContextChip`）**：
   - 沿用 Nomi 既有的选区引用胶囊设计模式：无论是 Canvas 框选的 `3 个画框 + 2 条评论`，还是 PPT 插件选中的 `第 4-6 页大纲`，均由宿主在输入框渲染统一的 **ArtifactContextChip**（可悬停预览缩略图与评论列表、`×` 移除）；
   - 发送消息时，宿主把胶囊引用的**结构化 `StudioItem` 元数据 + 未解决评论 + 源码/DSL 路径**作为精确上下文块拼接发给模型，模型无需自己“盲猜画框在哪”。
4. **对话消息流中的统一产物卡（`Conversation` → `StudioArtifactCard`）**：
   - 当 Agent 或 Bot 调用 `studio_*` 工具产出或批量修改了画框/幻灯片时，不在每条消息里直接嵌一堆卡顿的 iframe，而是由宿主渲染标准、轻量的 **`StudioArtifactCard`**（显示“已生成 8 个画框 / 已更新 2 页 PPT” + 缩略预览 + 「在画布中查看 / 查看改动」按钮），点击直接打开或聚焦对应 `plugin-studio` 标签并定位到相应 Item。
5. **左侧栏项目与会话角标聚合（`Sidebar`）**：
   - 参考图中项目旁的 `13 · 9`（产物总数 · 待审评论数）与会话旁的 `3` + 图标，直接由宿主通过订阅 `studio.summaryChanged` 事件并在 `Sidebar` 行内统一绘制徽章与快速入口图标。这样既保证了视觉等高与性能，又完全不让第三方插件去操作侧栏 DOM。
6. **跨插件交接菜单（`studio.handoff`）**：
   - 宿主根据所有已启用插件的 `capabilities`（如 `handoffIn`），自动为支持 `handoffOut` 的插件提供「发送到其他 Studio → PPT 工坊 / …」菜单动作；选中数据经宿主 `studio.handoff` 转交目标插件新建或追加文档，并保持来源 `derivedFrom` 谱系链接。

### 2.5 `@nomi-ai/plugin-sdk` 升级

在 `packages/plugin-sdk` 新增子路径导出 `@nomi-ai/plugin-sdk/client`（零第三方重依赖，仅标准浏览器 API）：

- `connectNomiHost(options)`: 自动完成 `nomi:bridge-handshake`、`MessagePort` 建连、超时重试、事件分发，返回强类型 `NomiPluginClient`；
- `defineStudioPlugin(handlers)`: 封装生命周期（`onInit`, `onThemeChange`, `onDocPatch`, `onVisibilityChange`），直接消费 `tokens.css` 同步来的 CSS 变量以适配 Nomi 明暗主题。

---

## 3. 通用空间产物微内核（`internal/core/workspace/studio`）

之所以把 Figma 画布和 PPT 工坊放在同一个架构里讨论，是因为它们在内核层完全共享同一份**空间产物图谱模型**。

### 3.1 领域无关的统一数据模型

```text
StudioDocument
├── id: string                     // e.g. "doc_01J..."
├── studioType: string             // "ui-canvas" | "slides-ppt" | ...
├── title: string
├── projectId?: string             // 绑定项目 ID（决定是否随项目目录落盘）
├── sessionId?: string             // 创建/主关联会话 ID
├── themePreset?: string           // 插件可读的全局风格提示（如品牌色/字体）
├── pages: StudioPage[]            // 多页面/章节（如 "2 新建会话、Agent 与模型"）
├── items: Record<string, StudioItem>
├── edges: StudioEdge[]            // 编排连线：交互跳转流 / 叙事关系 / 衍生关系
├── annotations: StudioAnnotation[]// 定点批注（评论），支持解决闭环
└── headRevision: number
```

其中核心单元 **`StudioItem`**（在 UI 画布里是一个画框 Artboard，在 PPT 里是一张 Slide，在架构图里是一个节点组）：

| 字段                           | 类型                                                                        | 作用                                                                                          |
| :----------------------------- | :-------------------------------------------------------------------------- | :-------------------------------------------------------------------------------------------- |
| `id` / `pageId`                | `string`                                                                    | 唯一 ID 与所属页面 ID                                                                         |
| `title`                        | `string`                                                                    | 画框名 / 幻灯片标题（大纲搜索、引用胶囊展示用）                                               |
| `group` / `variant`            | `string?`                                                                   | 矩阵分组维度（如 `group: "New session"`, `variant: "iOS-Dark"` 或 `variant: "cover-slide"`）  |
| `layout`                       | `{ x, y, w, h, order, zIndex }`                                             | 空间位置、尺寸与大纲排序；“自动排版”仅更新此字段（轻量增量）                                  |
| `contentType`                  | `'html' \| 'svg' \| 'image' \| 'markdown' \| 'slide-json' \| 'custom-json'` | 决定预览载体与宿主缩略图/摘要提取方式                                                         |
| `payloadRef`                   | `string`                                                                    | 指向内部内容文件（如 `items/<id>.html` 或 `items/<id>.json`），避免把超大 HTML 塞进主清单索引 |
| `currentHash` / `baselineHash` | `string`                                                                    | **「有改动」自动计算依据**：`currentHash != baselineHash` 即代表“AI 改过但用户尚未确认”       |
| `provenance`                   | `{ sessionId?, messageId?, botRunId?, derivedFromItemIds? }`                | 溯源字段：知道是谁改的、从哪个旧产物衍生而来                                                  |
| `thumbnailRef`                 | `string?`                                                                   | 缩略图资源引用（低缩放 LOD 渲染、大纲悬浮、引用胶囊共用）                                     |

**`StudioAnnotation`（统一批注模型）**：

- 字段：`id`, `itemId`, `author` (`'user' | 'agent'`), `anchor` (`{ xPct, yPct, selector?, elementText? }`), `body`, `status` (`'open' | 'resolved'`), `replies[]`, `resolvedByRunId?`；
- **「有评论」筛选依据**：任意 `status == 'open'` 的批注聚合即自动点亮该 Item 的“有评论”状态及项目徽章计数。

### 3.2 双轨存储策略与路径安全

1. **有项目上下文（`projectId != ""`）**：
   - 经 `core/projects` 实时解析并校验项目根目录，落盘于 **`<projectRoot>/.nomi/studios/<docId>/`**：
     - `manifest.json`（Document + Pages + Items 元数据 + Edges + Annotations）
     - `items/<itemId>.(html|json|md|svg)`
     - `assets/*`（截图、缩略图、局部图片）
     - `revisions/<rev>.patch.json`（轻量历史版本，支持 Diff 回退）
   - 优势：天然兼容 Git 版本管理与团队共享，Agent/Coding CLI 也能直接按项目路径读取源码级产物（如把 UI 画框 HTML/React 组件转成正式前端代码）。
2. **无项目（全局草稿/临时对话）**：
   - 落盘于 `userData/studios/<docId>/`，结构完全一致，后续绑定项目时支持一键迁移归档。
3. **并发写与 `assetproto` 资产协议**：
   - 所有来自插件、Agent 工具、MCP 的写操作统一在 Go `studio.Service` 内经互斥锁/乐观版本号（`expectedRevision`）串行提交，防止多 Agent 并行改画框覆盖彼此坐标；
   - 在 `foundation/assetproto` 新增 `studio-asset://<docId>/<relPath>`，强制 `EvalSymlinks` 逃逸校验与权限作用域核查。

### 3.3 面向 AI 运行时 / Coding CLI / Bot 的统一 Studio 工具集

无论用户正在使用 **Nomi 主对话**、**Claude Code / Codex 等外部 Coding Agent（经 Context MCP）**，还是 **Nomi Bot DAG 工作流**，看到的都是同一组强类型 Studio 工具：

| 工具名                                                  | 核心能力                                                              | 典型场景                                           |
| :------------------------------------------------------ | :-------------------------------------------------------------------- | :------------------------------------------------- |
| `studio_list_docs` / `studio_create_doc`                | 列出/新建指定 `studioType` 文档并绑定当前会话/项目                    | “帮我建一个 UI 画布整理移动端设置页方案”           |
| `studio_get_outline`                                    | 返回文档分页结构、Item 列表、各 Item 的改动/评论统计（低 token 消耗） | Agent 先看清全局有哪些页和哪几页有未解决评论       |
| `studio_get_items`                                      | 按 `itemIds` 读取完整 payload（HTML/Slide DSL）与绑定批注坐标         | 定点修改前精确读取当前画框源码与用户批注位置       |
| `studio_upsert_items`                                   | 批量写入或局部更新多个画框/幻灯片（自动写 Revision 并标记 `dirty`）   | Agent 一口气生成 iOS/Android × Light/Dark 8 个画框 |
| `studio_arrange_layout`                                 | 按网格、横向对比列、分组自动重排 `x, y`（无需重写内容 payload）       | 新增一批画框后自动整齐矩阵排布                     |
| `studio_list_annotations` / `studio_resolve_annotation` | 读取 `open` 评论；修改完成后标为 `resolved` 并记录摘要                | 实现「评论驱动 AI 批处理修订 → 自动消警」闭环      |
| `studio_link_items`                                     | 建立/维护 `StudioEdge`（交互流跳转或内容衍生谱系）                    | 把登录页画框的按钮连线到首页画框                   |

---

## 4. 两大标杆首方插件与产物二次编排设计

### 4.1 插件一：`nomi-studio-canvas`（类 Figma UI 与多模态产物无限画布）

100% 打包为 `.nomiplugin`（`studioType: "ui-canvas"`，`permissions: ["bridge:studio.read", "bridge:studio.write", "bridge:studio.export", "bridge:chat.attach", "bridge:chat.send", "bridge:kv"]`）。

#### 核心产品功能（全覆盖参考图并升级 AI 编排能力）

- **无限点阵画布视口**：平移（空格拖拽/触控板）、滚轮缩放到光标、底部控制条（`适合宽度`、百分比缩放如 `14%`、`一键整理矩阵`）。
- **页面与画框大纲浮窗**：左上可展开/搜索的大纲浮窗（支持固定或收起），展示页数与画框总数（如 `2 个页面 · 172 个画框`），顶部提供 **三态过滤器**：
  - `全部`：展示全部画框；
  - `有改动`：筛选 `currentHash !== baselineHash` 的画框，可查看改动前后对比并点「接受改动」归档；
  - `有评论`：聚焦仍有未解决 Pin 批注的画框，可一键打包为对话上下文让 AI 修订。
- **顶部模式切换（`查看中` / `评论` / `编排`）**：
  - `查看中`：专注浏览与交互试用；支持按 `group`（页面状态）× `variant`（`iOS / Android` × `Light / Dark`）矩阵对照；
  - `评论`：点击任意画框内部位置落下 Pin 标记（在安全允许时记录参考 DOM selector 或相对百分比坐标 `(xPct, yPct)` + 截图标注），支持多线程回复；
  - `编排`：支持画框拖拽挪位、框选多选、新建/重命名 Page、复制/删除画框、拖拽画框连线（生成跳转流/原型线），以及轻量文案/CSS 变量直改。
- **200+ 画框高性能虚拟化与双重隔离方案（关键工程设计）**：
  - 若同屏有 172 个高保真 HTML 界面，全部挂活 DOM/iframe 浏览器必定崩溃；因此插件前端必须采用 **三级 LOD 渲染引擎**：
    1. **视口外卸载**：基于四叉树/视口边界计算，仅渲染当前可见区域 ±200px 内的画框卡片；
    2. **低缩放比例（`< 35%`）静态化**：缩小时自动降级为轻量图片/Canvas 缩略图快照（`thumbnailRef`），丝滑实现参考图里 14% 缩放俯瞰 172 个画框不掉帧；
    3. **高缩放交互帧 LRU 上限 + 双重隔离**：同时活跃的真实 HTML 预览 `iframe` 严格上限（如最多 8~12 个，优先当前选中/悬停画框），且 HTML 帧采用 `srcdoc` + `sandbox=""`（无 `allow-same-origin`、禁止内嵌脚本外联），彻底隔离 Agent 生成 HTML 对画布插件本身的 XSS 风险。
- **双向赋能主对话与代码生成**：
  - 框选画框 → **「问 Nomi / 按选区微调」**（经 `chat.attachContext` 生成胶囊）；
  - 选中 1~N 个 UI 画框 → **「交给 Coding Agent 实现正式代码」**（Coding Agent 通过 `studio_get_items` 直接读取结构化 HTML/Tailwind 规范并在项目仓库写组件）。

### 4.2 插件二：`nomi-studio-slides`（AI PPT 编排工坊）

作为**第二个零宿主改动**的独立 `.nomiplugin`（`studioType: "slides-ppt"`），直接证明协议通用性：

- **100% 复用宿主底座**：直接复用 `SideWorkspace` 多标签/分栏对照、`pages` 分章节大纲、`全部 / 有改动 / 有评论` 审阅闭环、Pin 批注让 AI 单页润色、以及项目/会话角标。
- **插件内专有交互**：
  - 双视图切换：**胶片序列视图**（类似 Keynote/Figma Slides，适合顺叙事节奏与拖拽换页） ↔ **故事板画布视图**（适合跨章节全局俯瞰结构）；
  - **Slide JSON DSL + 母版体系（Slide Master）**：结构化版式（封面、目录、双栏对比、指标卡、Mermaid/图表插槽、图文混排）与统一主题 Token（切换一套母版即全套几十页换肤）；
  - **演讲者备注与全屏演示**：每页自带 Speaker Notes（AI 可一并生成讲稿），支持键盘翻页全屏预览；
  - **多格式交付导出**：在沙箱插件前端使用 MIT 许可库（如 `pptxgenjs`）在内存生成标准 `.pptx` 字节流（或经无脚本 HTML 打印视图生成 PDF），通过 Bridge `export.saveFile` 由宿主弹出系统保存框落盘。

### 4.3 跨插件产物编排与 Bot 平台协同

1. **对话多产物聚合 → 进入画布**：主对话里零散生成的多个卡片、代码原型或设计建议，可点击“收集到画布”，由 Agent/宿主创建 `StudioDocument` 并排成可对比的矩阵。
2. **UI 画布 → PPT 汇报工坊（跨插件 Handoff）**：在 `nomi-studio-canvas` 框选 6 个核心版本对比画框 → 点击「发送到 PPT 工坊」→ 宿主调用 `studio.handoff` 创建 `slides-ppt` 文档，附上这些画框的缩略图、名称与改动摘要作为素材，并拉起对话/Agent 生成整套产品评审 PPT。
3. **与 Nomi Bot DAG + Blackboard 联动**：
   - 在现有 [`bot-platform-2.6.md`](bot-platform-2.6.md) 体系上，后续仅需增加一个轻量节点 `studio_op`（或在 Agent 节点挂载 `studio_*` 工具），即可实现：
     - **「评论批量修订 Bot」**：定时或手动扫描项目内所有 `有评论` 画框，并发派发独立子 Agent 逐个修改，修改后写回文档等待用户点「有改动」验收；
     - **「周报/发布 PPT 自动生成 Bot」**：GitHub/Release Bot 把发布记录写入共享 Blackboard，再触发 Slides Bot 自动排版一版发布演示文稿放进 Studio 供人类审批微调。

---

## 5. 安全红线、性能预算与 `archguard` 合规矩阵

### 5.1 安全红线设计

| 威胁向量                                                     | 防御机制（在 Go 内核 + 宿主运行时强制实施）                                                                                                                                                                                |
| :----------------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **恶意/第三方插件窃取宿主 WebSocket Token 或 API Key**       | 保持 `api.ts` 闭包隔离与 `sandbox="allow-scripts"`（无 `allow-same-origin`）；Bridge RPC 运行在受限 `MessagePort` 上，Go 侧验证 Window Token + Mount Nonce + `manifest.Permissions`，绝不透传密钥或危险控制权              |
| **Agent 生成的 HTML 画框含恶意脚本（XSS 攻击画布插件）**     | 双重沙箱：`nomi-studio-canvas` 自身在独立 iframe 沙箱运行，其内部渲染用户/Agent 生成的 HTML Frame 时再套一层 `sandbox`（默认禁用高危脚本与同源访问）与严格 `CSP default-src 'none'`（仅允许 `studio-asset://` 只读媒体）   |
| **插件越权读写本机任意文件或目录逃逸**                       | 插件永远不传真实本机绝对路径；一切资源经 `studio-asset://<docId>/...` 与 `core/projects` 校验、`filepath.EvalSymlinks` 解析真路径且限制在绑定目录内；导出必须经过宿主交互式 Save Dialog                                    |
| **失控插件通过 `chat.sendPrompt` 静默消费 Token / 外发信息** | `bridge:chat.send` 默认受频率限制（如每分钟上限）且**必须由用户在插件内可审计的交互事件触发，或经过宿主一次确认**：外部 Bot 触发的改动写回带 `Tainted` 溯源标记                                                            |
| **损坏或高占用的插件拖垮 Nomi 主对话**                       | Safe Mode (`Ctrl/Cmd+Shift+Alt+0` / `NOMI_SAFE_MODE=1`) 秒级断开全部 Bridge 与 UI 插件；`SideWorkspace` 保活池设活跃数量上限（如 LRU 保留最近 3 个 Studio iframe），后台非可见标签发送 `visibility.changed=false` 暂停绘制 |

### 5.2 `archguard` 与工程规范合规清单

| 规范条目                        | 具体落实方式                                                                                                                                                                       |
| :------------------------------ | :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestCoreTopLevelLayout`        | Go Studio 内核放在 **`apps/desktop-go/internal/core/workspace/studio`**，Bridge/KV/Registry 放在 **`internal/core/app/plugins`**，零新增 `internal/core/*` 顶层目录                |
| `TestGoFileSizeLimits`          | 从一开始按职责拆分：`studio/{model,store,assets,service,tools}.go`、`plugins/{registry,bridge,kv}.go`，确保每个非测试 Go 文件 strictly **< 600 行**（远低于 1000 行红线）          |
| `TestNoNewUntypedContractCalls` | `studio.*` 与 `plugins.bridgeCall` 全量写入 `packages/contract/src/app/` 并运行 `gen.mjs` 生成 Go 强类型过程                                                                       |
| `TestNoJsrtReintroduced`        | Go 内核零 JS 运行时，Slide JSON / PPTX / 画布引擎全在浏览器沙箱或开源包层处理                                                                                                      |
| i18n 与文案隔离                 | 宿主通用扩展点（卡片、胶囊、入口菜单、`Studio` 通用错误码）写入 `packages/i18n` zh/en 并同步 Go；Canvas / PPT 插件自身 UI 文案留在插件包 `locales/{zh,en}.json` 内，不污染全局词典 |
| 开源许可合规                    | 严选 MIT/Apache-2.0 组件（如 PPT 导出 `pptxgenjs` MIT），通过 `pnpm check:licenses` 门禁                                                                                           |

---

## 6. 分期实施路线（独立可审、可回滚）

遵循每个里程碑独立可交付、独立可回滚的原则，建议按 **M0 → M4** 五个阶段推进：

| 里程碑                                                    | 范围与核心交付物                                                                                                                                                                                                                                                                                                                                                                         | 验收标准（DoD）                                                                                                                                                                              |
| :-------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **M0：插件内核 v2 与宿主机理解耦（硬前置）**              | • Go：`plugins/registry.go`（`ContributionRegistry` 接管原硬编码消费）、`PluginScope` 逆序卸载、`plugins/kv.go`、`plugins/bridge.go`（`PluginBridgeRouter`）<br/>• 契约：`plugins.bridgeCall` / `plugins.kvGet/Set`、`Manifest v1.1`（`studios`/`commands`/新权限）<br/>• 前端：`ScopedPluginBridge`（`MessageChannel` JSON-RPC 2.0 握手与保活池）、`@nomi-ai/plugin-sdk/client`         | 不依赖任何具体 Studio 业务插件：使用一个 50 行的 Echo/KV 测试插件即可验证**双向 RPC 鉴权、权限拒绝、KV 隔离与 Safe Mode 秒级熔断**；现有全部 `.nomiplugin` 与 Bot 模板消费行为 100% 向后兼容 |
| **M1：通用 Studio 微内核与宿主 6 大扩展面**               | • Go：`internal/core/workspace/studio`（Document/Page/Item/Annotation/Revision 存储、`.nomi/studios/` 与 `userData` 双轨、Scoped `studio-asset://`、`export.saveFile`、`studio_*` Agent & Context MCP 工具）<br/>• 前端：`WorkspacePage` 支持 `plugin-studio`、`NewTabPage` 动态磁贴、`MessageInput` `ArtifactContextChip`、`Conversation` `StudioArtifactCard`、`Sidebar` 项目/会话角标 | 跑通端到端最小闭环：Agent 调用工具写入多个 Item → 对话出现产物卡 → 点击在右栏打开 Studio 插件标签 → 在插件里新建批注并点“添加到对话”插入引用胶囊 → 分栏与铺满/向右拆分切换正常               |
| **M2：首方插件 `nomi-studio-canvas` v1（类 Figma 画布）** | • 独立插件包 `plugins/nomi-studio-canvas`（可热挂载开发、打包为 `.nomiplugin`）<br/>• 无限点阵画布、缩放/适配/矩阵自动排版、大纲浮窗（`全部`/`有改动`/`有评论` + 搜索）、HTML/React/SVG/Image 三级 LOD 渲染（200+ 画框流畅）、Pin 评论与接受 Diff、导出 PNG/HTML                                                                                                                         | 完整对标并超越参考图核心体验：单文档载入 170+ 画框帧率稳定、轻量化低缩放缩略图渲染无卡顿、Pin 评论驱动主对话/Coding Agent 定点修改闭环跑通                                                   |
| **M3：产物编排增强与 Bot 平台联动**                       | • Canvas 画框间连线（交互原型流）、页面级重组、文本/样式 Token 轻编辑<br/>• 跨插件 `studio.handoff` 总线<br/>• Bot 平台新增 `studio_op` 节点，支持「批注批量自动修订 Bot」与 HITL 验收门                                                                                                                                                                                                 | 可在画布内完成多框重排、连线、局部轻编辑，并用 Bot 对十余条未解决评论进行受控批量修订                                                                                                        |
| **M4：首方插件 `nomi-studio-slides`（AI PPT 工坊）**      | • 独立 `.nomiplugin`：`studioType: "slides-ppt"`<br/>• 胶片序列 + 故事板双视图、Slide JSON DSL 与母版换肤、演讲备注、全屏放映、`.pptx`/PDF 导出<br/>• 与 `nomi-studio-canvas` 打通「UI 方案一键转汇报 PPT」                                                                                                                                                                              | 宿主**零特殊代码改动**即安装启用；能从零生成、按评论逐页修改、并接收 Canvas 选区一键派生出可下载的 `.pptx` 文件                                                                              |

---

## 7. 待确认的 3 项产品拍板（进入 M0/M1 开发前确认）

1. **首期 UI 画布（`nomi-studio-canvas`）的默认内容载体**：
   - **推荐 A**：以 **HTML / Tailwind / React 实时预览帧 + 图片 / SVG** 为主（AI 生成保真度最高，与代码项目天然互通，如参考图中的 iOS/Android/macOS 界面方案）；
   - **备选 B**：自定义矢量 JSON 场景图（自由绘图/钢笔能力强，但 AI 生成稳定性与前端自研图形引擎成本高一个量级）。
2. **首期“产物继续编排”的手动编辑边界**：
   - **推荐 A**：空间编排（拖拽/矩阵排版/分组分页/原型连线）+ Pin 定点批注驱动 AI 修改 + 文本/主题 Token 轻编辑；
   - **备选 B**：在 M2 同步引入完整图层属性面板（坐标/阴影/圆角/布尔运算）。
3. **默认落盘与插件分发方式**：
   - **推荐 A**：绑定项目时默认落盘在 `<project>/.nomi/studios/<docId>/`（Git 可跟踪），未绑定项目落盘 `userData/studios/`；`nomi-studio-canvas` 与 `nomi-studio-slides` 既可随安装包作为内置官方插件默认启用，也可独立更新与停用。

---

## 8. 2.6.0 落地状态与 2.6.x 演进边界

### 8.1 2.6.0 已落地与加固基线

1. **Custom Agent 内核级解析与幂等 Fallback**：
   - 托管对话通过 `customAgentId` 与 `customAgentVars` 由 Go 内核权威解析系统提示词、per-turn 模型覆盖及 `fallbackChainId`，杜绝前端覆盖提示词或篡改模型配置；per-turn fallback 仅作用于尚无字节流输出的单轮幂等安全边界，避免半截响应重跑产生重复副产物。
2. **External Agent 网关隔离与进程树治理**：
   - `ext.<id>` 的 HTTP / ACP 驱动统一经网关 SSRF 拨号守卫校验目标地址；子进程执行剥离宿主敏感环境变量，并通过独立进程组在取消或超时时清理整棵子进程树，进程输出流设置上限防内存放大。
3. **Studio 双轨存储并发与定向事件广播**：
   - 文档绑定的 `projectId` 由内核实时校验所有权，防止跨项目路径越权；`studio.Service` 采用按 `docId` 分片互斥锁与内存轻量索引缓存加速 `list/getOutline`。
   - `studio.docChanged` 按活跃前端挂载状态精准定向下发；`plugin://` 与 `studio-asset://` 协议注入严格 CSP 阻断未授权外联与内联脚本逃逸，并强制执行 `EvalSymlinks` 边界核验。
4. **Host ↔ Plugin Bridge 握手与作用域隔离**：
   - 每次插件挂起桥接要求一次性 `handshakeToken` 校验，支持同窗口多 Studio 实例并发挂载且互不覆盖消息句柄；后端强制校验 `docId` 所属活跃挂载范围与已授予 `bridge:studio.*` 权限。

### 8.2 规划至 `2.6.x` 的演进项

- **Custom Agent 细粒度运行时策略**：针对 `ToolScope` 与 `MemoryPolicy` 的运行时逐工具过滤及多 Agent `Squad` 协作编排。
- **首方 Studio 插件商业级深化**：`nomi-studio-canvas` 三级 LOD 超大图层性能调优与自由排版进阶交互，`nomi-studio-slides` 复杂母版及 `.pptx`/PDF 商业级导出引擎持续打磨。
