# Nomi 2.6.0 统一插件与工作台深度定制架构

本文档定义 Nomi 2.6.0 引入的**统一插件内核（`.nomiplugin`）**、**不受约束的工作台外观与动态背景引擎**，以及面向 **Agents A+B+C** 的全周期扩展体系。

## 1. 核心设计原则

1. **统一打包格式（`.nomiplugin`）**：普通用户从「工作台定制工坊」导出的一键套装与开发者编写的全栈插件使用同一套目录结构与 `manifest.json` 规范（zip 打包，后缀 `.nomiplugin`）。
2. **分级信任（Tiered Trust）**：
   - `safe`（Tier 0 · 纯资产）：Theme Tokens、静态/视频/内置 Shader 背景、Layout 预设、角色包、Custom Agent 预设、Skills。零代码执行，静态校验即生效。
   - `sandboxed`（Tier 1 · 沙箱扩展）：自定义 CSS Snippets、HTML/Canvas/GLSL 动态背景、UI 插槽（`iframe`）、WASM Hook（`wazero`）、MCP 工具。运行在 CSP / iframe / WASM 沙箱内，隔离宿主 DOM 与密钥存储。
   - `native`（Tier 2 · 本机原生）：外部 CLI / ACP Agent 子进程与本机命令 Hook 需要显式授权。进程启动路径负责工作目录校验、环境变量过滤及进程管控，具体策略随运行时和平台而异。
3. **安全红线**：
   - 任何插件永远拿不到宿主 WebSocket 的 `dangerous` 控制令牌或系统钥匙串密钥。
   - 沙箱 HTML 背景与 UI 插件通过 `plugin://` 或 `workbench-asset://` 加载，服务端响应强制带 `X-Content-Type-Options: nosniff`，HTML 页面强制注入 `Content-Security-Policy: default-src 'self' 'unsafe-inline' 'unsafe-eval' blob: data:; connect-src 'none';`，阻断网络外泄。
   - **Safe Mode 熔断**：支持环境变量 `NOMI_SAFE_MODE=1`、快捷键 `Ctrl/Cmd+Shift+Alt+0` 及设置开关一键禁用全部自定义 CSS、动态背景与 UI 插件，保证工作台随时可恢复。

---

## 2. `.nomiplugin` 包规范（Schema v1）

```text
my-workbench-pack.nomiplugin (zip)
├── manifest.json          # 插件元数据、权限声明、settingsSchema、contributes 入口
├── themes/*.json          # 主题包定义
├── styles/*.css           # CSS Snippets（注入工作台样式层）
├── backgrounds/*          # 背景媒体、GLSL Shader、HTML 场景
├── layouts/*.json         # 工作台布局预设
├── characters/*/          # 角色包（沿用 @nomi-ai/character-contract）
├── agents/*               # Custom Agent 预设 / 声明式 ACP & HTTP Driver
├── skills/*/SKILL.md      # 技能指令
├── mcp/*.json             # MCP Server 配置
├── hooks/*                # 声明式规则 / WASM / 子进程 Hook
└── ui/*                   # 沙箱 UI 插槽前端页面
```

### `manifest.json` 字段说明

| 字段             | 必填 | 说明                                                                                                                                                 |
| ---------------- | ---- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `schemaVersion`  | 是   | 固定 `1`                                                                                                                                             |
| `id`             | 是   | 唯一插件 ID，正则 `^[a-z0-9][a-z0-9._-]{1,63}$`                                                                                                      |
| `version`        | 是   | 语义化版本号（如 `1.0.0`）                                                                                                                           |
| `name`           | 是   | 多语言显示名 `{ "zh": "...", "en": "..." }`                                                                                                          |
| `description`    | 否   | 多语言简介                                                                                                                                           |
| `author`         | 否   | 作者名称                                                                                                                                             |
| `minNomiVersion` | 否   | 最低兼容的 Nomi 版本                                                                                                                                 |
| `permissions`    | 否   | 权限声明列表，如 `ui:css`、`ui:slots`、`background:sandbox-html`、`agent:define`、`cli:spawn`、`hooks:wasm`、`hooks:process`、`network:hosts:<host>` |
| `settingsSchema` | 否   | JSON Schema（object properties），前端自动渲染配置表单（Valves 模式）                                                                                |
| `contributes`    | 否   | 贡献点清单：`themes`、`styles`、`backgrounds`、`layouts`、`characters`、`agents`、`skills`、`mcpServers`、`hooks`、`uiSlots`                         |

---

## 3. 原始分期路线

下表保留设计阶段的交付目标。实际发布基线见第 4 节。

| 阶段                    | 范围                                | 核心落点                                                                                                                                                                                                                                                                                                                                                                 |
| ----------------------- | ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Phase 1（本里程碑）** | 统一插件内核 + 不受约束的工作台定制 | `assetproto`（`plugin://`、`workbench-asset://`）、`internal/core/app/plugins`、`internal/core/app/workbench`、`shell.*` 契约与 handlers、前端 `WorkbenchRuntime`（语义锚点 `data-nomi-part` + 自定义 CSS + 布局引擎 + Safe Mode）、多层动态背景合成器（图/视频/WebGL Shader/HTML 沙箱 + 作用域绑定）、「工作台定制」Studio UI 与 `.nomiplugin` 导入/导出/开发目录热挂载 |
| **Phase 2**             | Agents A + B 深度定制               | `Custom Workbench Agents`（可视化人设/模型路由/工具/MCP/记忆策略 + 团队委派）；声明式外部 `ACP / CLI / HTTP Agent Driver` 加载器（自动接网关 `nomi-tab-` 与沙箱）                                                                                                                                                                                                        |
| **Phase 3**             | Agents C + UI 插槽生态              | `internal/core/hooks`（声明式规则 + `wazero` WASM + 外部进程）打通 Provider / Filter / Tool Hook / Evaluator；10+ 沙箱 UI Slots 与 `workbench.canvas` 全屏自定义画布                                                                                                                                                                                                     |
| **Phase 4**             | 开发者工具链与开放市场              | `@nomi-ai/plugin-sdk` + CLI 热重载；去中心化 Marketplace（官方源 + 第三方源 + 权限审计 + 版本更新）                                                                                                                                                                                                                                                                      |

---

## 4. 2.6.0 实施落定与安全治理说明

本节补充记录 `2.6.0` 在 Go 内核与视图侧的实际落定基线：

1. **默认未授予（Deny-by-Default）权限模型与提权治理**：
   - 插件首次安装或启用时不自动授予高危权限（`ui:css`、`ui:slots`、`background:sandbox-html`、`agent:define`、`cli:spawn`、`hooks:wasm`、`hooks:process`、`network:hosts:*`），运行时由各执行引擎强制校验已授予权限。
   - 插件升级若引入新的权限声明，内核自动将其禁用并标记待重审，待用户通过 `confirmDialog` 逐项确认后方可重新启用。
2. **Manifest 锁定与供应链安全校验**：
   - Hook 与外部 Agent 的运行时类型、目标端点、`allowLoopback` 开关及进程命令/参数全量锁定于插件包声明的贡献配置中（入口由 `manifest.json` 指定），禁止通过用户配置或运行时参数覆盖及拼接 Shell。
   - Marketplace 安装强制要求 HTTPS 来源、`64` 位 hex `sha256` 校验与 DNS 解析后私网/回环地址阻断；下载后的包以 `manifest.json` 校验插件 ID 和市场条目所声明的版本。解包限制压缩包大小、条目数和总解压体积，并拒绝符号链接。
3. **贡献注册与激活**：
   - Go 侧可注册的领域贡献通过 `ContributionConsumer.Sync(ctx, active, scope)` 同步启用快照。`PluginScope` 记录需要清理的资源。视图侧根据插件列表渲染 UI 插槽和页面。
   - 插件贡献的角色包仅登记进角色候选目录，绝不静默替换用户当前激活角色。
4. **按需文件监听、有界 Hook 池与前端短路机制**：
   - `filewatch` 由启用的 `file:*` Hook 或 `filewatch` Bot 触发监听需求，无需求时暂停扫描；生命周期异步 Hook 通过 `4-worker / 64-slot` 有界协程池与 `5s` 单次超时隔离执行，WASM Hook 按模块 SHA-256 复用已编译实例。
   - `prompt:beforeBuild` 与 `prompt:afterBuild` 统一接入托管与非托管对话路径：无启用规则时执行 `0-RPC` 本地短路，任意规则返回 `blocked` 时通过 `PromptHookBlockedError` 硬阻断发送。
   - 工作台「插件」设置页接入按需点击加载「工作台插件市场」（与「角色包市场」严格区分命名），并完善卸载时关联自定义图层清理与宿主重连后状态全量重拉。

5. **插件包提交与回滚**：
   - 内核先在独立的 `installed/<id>@<packageRevision>/` 目录准备插件包，其中 `packageRevision` 是内部生成的标识。原子替换 `registry.json` 后才发布新版本和授权状态。注册表写入失败时保留原版本并清理本次候选目录。
   - 旧注册记录仍可解析到 `installed/<id>/`。卸载先持久化注册表变更，再清理托管目录和插件 KV。开发挂载继续引用用户提供的目录。
   - 进程若在清理目录前退出，可能有未被注册表引用的目录残留。运行时只加载注册表指向的版本。
