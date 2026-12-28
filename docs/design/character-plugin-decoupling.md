# 角色彻底插件化与角色/模板市场设计（Zero-Character Core）

本文档定义 Nomi 桌面应用从「编译期内置官方角色」演进为 **「零内置角色内核（Zero-Character Core）+ `.nomiplugin` 自包含角色插件 + 角色与模板市场」** 的完整架构与实施基线。

> 统一插件内核（分级信任、权限确认、Safe Mode、`TreeSHA256`）见 [plugin-system-2.6.md](./plugin-system-2.6.md)；角色包数据契约见 [character-pack/CONTRACT.md](../character-pack/CONTRACT.md)。

---

## 1. 目标与四大基线决策

1. **零内置角色内核（Zero-Character Core）**：
   - 主仓库 `nomi-ai` 与安装包不再内置官方角色 `Nomi·诺米`、`characters/nomi/`、`rive/nomi-complete/` 或 `nomi-preset.jpg`。
   - 主仓库仅保留角色引擎（`@nomi-ai/avatar-runtime`）、角色契约（`@nomi-ai/character-contract` / `internal/core/companion/charcontract`）以及极小的契约测试夹具 `characters/test-dummy`（不打入安装包）。
   - 产品品牌层（`Nomi` 应用名、`com.cookieboty.nomi`、几何 `N` + 星光 Logo 与应用/托盘图标）继续留在主仓库（见 [BRAND.md](../BRAND.md)）。
2. **独立官方角色仓库 `nomi-agents/nomi-characters`**：
   - 官方角色 `com.nomi.character.nomi` 的源码、Rive 工程源文件、语音合成脚本与三套创作者模板独立拆分至 `nomi-agents/nomi-characters` 仓库，通过 GitHub Release `catalog` 发布索引 `catalog.json` 与 `.nomiplugin` / 模板归档包。
   - 主程序插件市场默认预置官方只读联邦源：`https://github.com/nomi-agents/nomi-characters/releases/download/catalog/catalog.json`（可通过环境变量 `NOMI_CHARACTER_CATALOG_URL` 覆盖）。
3. **单插件整包自包含（Offline-Ready）**：
   - 官方角色包 `com.nomi.character.nomi.nomiplugin` 同时内嵌静态低功耗立绘（`character/static/character.svg`）、完整 Rive 动画（`character/rive/character.riv`）、中文预录语音（`character/voice/zh/`）以及配套主题背景（`backgrounds/nomi-preset.jpg` + `backgrounds/nomi-preset.json`）。
   - 安装后离线即用；默认低功耗静态模式与 Rive 动画模式共用同一插件包，切换零二次下载；彻底下线旧的独立远程 `.riv` 下载器（`characterassets`）。
4. **安全开放本地导入（`local-import`）**：
   - 在保持 `NewMarketplaceOnly` 安全基线的前提下，开放通过宿主原生文件选择框（`plugins.importLocal`）导入本地 `.nomiplugin` / `.zip` 文件。
   - 视图层不可传入任意磁盘路径；内核解包至 `userData/plugins/installed/<id>@<packageRevision>/`，同时计算并持久校验 `PackageSHA256` 与 `TreeSHA256`。
   - `TierSafe`（纯资产：角色/背景/主题）在通过角色包契约校验后自动启用；包含 `sandboxed` / `native` 权限的包默认禁用，须经用户确认授权后启用。

---

## 2. 自包含 `.nomiplugin` 角色插件规范

角色插件复用 2.6 统一插件格式（`schemaVersion: 1`），无任何执行代码或高危权限时自动归类为 `TierSafe`：

```text
com.nomi.character.nomi.nomiplugin (zip)
├── manifest.json                     # 插件清单（contributes.characters + 可选 contributes.backgrounds / themes）
├── preview.webp                      # 可选：角色卡片预览图
├── backgrounds/
│   ├── nomi-preset.json              # 可选：配套主题背景
│   └── nomi-preset.jpg
└── character/                        # contributes.characters: ["character"]
    ├── manifest.json                 # 角色契约清单（id, mode, assets.static / rive / sprite / voice）
    ├── persona.json                  # 身份、显示名、简称、代词、问候语
    ├── mapping.json                  # 语义情绪/活动/手势 → 引擎资源映射
    ├── locales/{zh,en}.json          # 角色气泡台词与唤醒词
    ├── static/character.svg          # 支持 .webp / .png / .svg；mode=rive 时也可共存作为低功耗静态图
    ├── rive/character.riv            # 完整 Rive 状态机（无需 assets.remote）
    ├── voice/zh/                     # 可选：manifest.json + 预录语音 mp3
    └── CREDITS.md
```

### 契约减负要点（`@nomi-ai/character-contract` & `internal/core/companion/charcontract`）

- **`onboarding/*.webp` 改为可选**：仅当包显式声明 `assets.onboarding` 或包含相关文件时才检查，缺失只产生警告，不再阻断加载。
- **静态立绘原生支持 `.svg` 且全模式解析**：`static`、`rive`、`sprite` 模式均解析 `assets.static`（`.webp` / `.png` / `.svg`），让 `mode: "rive"` 插件同时携带低功耗静态立绘。
- **清理官方硬编码默认值**：移除契约中的 `Nomi-full` / `NomiFull` 与 `packs.default = "nomi"`；包未指定 `artboard` / `stateMachine` 时由 Rive 运行时使用文件默认画板与状态机。

---

## 3. 多角色候选池与生命周期规则

`internal/core/companion/character.Service` 维护多角色候选池，激活优先级为：

1. `userData/character-pack`（开发者本地覆盖，UID `userData:<id>`）；
2. 已启用插件贡献的角色（UID `<pluginId>:<characterId>`），按 `settings.json` 中的 `mascot.activeCharacter` 匹配：
   - **首次安装首个角色**（当前无激活角色）时自动激活；
   - **已有激活角色**时，新装角色仅登记入池，绝不静默顶替；
   - **停用或卸载当前角色插件**时：若池中仍有其他角色，回退至池内首个角色；若池为空，进入 `source: "none"` 无角色态，并自动关闭桌面角色窗口（`showMascot: false`, `defaultView: "main"`）。
3. `resources/character-pack` 与 OEM 构建期 `CHARACTER_PACK` 内置包（默认构建为空）；
4. 无任何可用包时返回 `source: "none"`。

每次激活包变化时，内核更新 `PersonaService` 并广播 `character.packChanged`，桌面角色窗口（`packages/renderer`）与对话窗口（`packages/ai-chat`）均实时热更新，无需重启。

---

## 4. 角色市场、启动预拉取与三档角色模板

### 4.1 统一联邦市场扩展

沿用 `internal/core/app/plugins/marketplace.go` 联邦市场内核，内置只读源 `official-characters`（可启用/禁用、不可删除）与 `official-themes`（见 [theme-plugin-decoupling.md](./theme-plugin-decoupling.md)），并向 `MarketplaceCatalogEntry` 增加以下可选展示字段：

- `kind`: `'character' | 'character-template' | 'theme' | 'theme-template' | 'workbench' | 'agent'`
- `previewUrl`: 角色或模板预览图 HTTPS URL
- `characterMode`: `'rive' | 'sprite' | 'static'`
- `packageBytes`: 归档体积（字节）
- `capabilities`: 如 `['rive', 'voice', 'lipSync', 'background']`
- `license`: 开源许可标识（如 `MIT` / `CC-BY-4.0`）
- `templateFormat`: `'nomiplugin' | 'starter-zip'`

应用启动时后台异步预拉取已启用市场源并缓存至 `userData/plugins/marketplace-cache.json`（广播 `plugins.marketplaceCatalogChanged`）。首次引导（Onboarding）与「设置 → 通用 → 桌面角色」可直接展示远端角色列表并支持一键安装启用；模板条目支持「安装体验」与「下载模板包」双路径。

### 4.2 社区 PR 友好仓库规范（`nomi-agents/nomi-characters`）

与 `nomi-agents/nomi-themes` 保持同构：仓库内按一目录一插件组织（`plugins/<id>/`、`templates/<id>/`），`.gitignore` 忽略 `dist/` 与 `catalog.json` 以消除多人 PR 合并冲突；提供零依赖脚本 `scripts/{init,validate,pack,build-catalog}.mjs`、中英 `CONTRIBUTING.md`、`PULL_REQUEST_TEMPLATE.md`，以及 `ci.yml`（PR 自动校验）和 `publish-catalog.yml`（合入 `main` 后动态打包并发布至 `catalog` Release）。

### 4.3 三档创作者模板（子仓库维护）

桌面客户端不内置创作者脚手架导出；想制作或定制角色包，请直接前往 [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters) 查看 `templates/` 与脚手架脚本：

| 档位 | 模式     | 适用场景           | 交付内容                                                                       |
| :--- | :------- | :----------------- | :----------------------------------------------------------------------------- |
| 入门 | `static` | 单张立绘快速制作   | `manifest.json`、`character/manifest.json`、占位立绘、中英 `persona`/`locales` |
| 进阶 | `sprite` | 分层 2D / 动作序列 | 含 `sprite/manifest.json` 骨架示例与 `mapping.json` 语义映射模板               |
| 专业 | `rive`   | Rive 状态机动画师  | 含 Rive 输入契约说明、`static/` 静态回退槽位、语音清单模板与配套背景示例       |

---

## 5. 无角色态（Zero-Character State）体验基线

| 界面模块                   | 无角色态（默认新装）                                               | 已安装 ≥1 个角色插件                                              |
| :------------------------- | :----------------------------------------------------------------- | :---------------------------------------------------------------- |
| **主对话 Persona**         | `characterId: "none"`，`displayName: "Nomi"`，无桌面宠物人设注入   | 自动切换为当前角色 `persona.json` 身份设定                        |
| **首次引导（Onboarding）** | 隐藏「工作台 / 桌面角色」启动方式切换，默认进入工作台              | 正常展示启动方式选项                                              |
| **设置 → 通用 → 桌面角色** | 展示空状态引导卡，提供「前往角色市场」与「导入本地角色包」         | 顶部展示角色切换器（单/多角色），下方联动显示开关、大小与动画切换 |
| **系统托盘菜单**           | 隐藏「动作」子菜单与「互动设置」                                   | 恢复显示「`<角色名>` 动作」与「互动设置」                         |
| **图片主题默认背景**       | 使用 ≤15 KB 无角色几何渐变 `assets/backgrounds/default-preset.jpg` | 可叠加角色插件贡献的配套背景（`contributes.backgrounds`）         |
