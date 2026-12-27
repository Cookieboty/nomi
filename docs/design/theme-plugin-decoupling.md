# 主题彻底插件化与主题/模板市场设计（Minimal Base Theme Core）

本文档定义 Nomi 桌面应用从「编译期内置 7 套主题色板」演进为 **「极简跟随系统双主题内核（`alabaster` + `obsidian`）+ `.nomiplugin` 自包含主题插件 + 启动预拉取主题/角色/模板市场」** 的完整架构与实施基线。

> 统一插件内核（分级信任、权限确认、Safe Mode、`TreeSHA256`）见 [plugin-system-2.6.md](./plugin-system-2.6.md)；对应桌面角色解耦架构见 [character-plugin-decoupling.md](./character-plugin-decoupling.md)；可覆盖令牌白名单见 `packages/ui/src/themeTokens.ts` 与 `apps/desktop-go/internal/core/app/theme/tokens.go`。

---

## 1. 目标与四大基线决策

1. **极简跟随系统双主题内核（Minimal Built-in Theme Core）**：
   - 与可完全为 `0` 的桌面角色不同，工作台 UI 必须始终具备合法的 `:root` 设计令牌基座，以保证首屏正常渲染与 `Safe Mode` 熔断兜底。
   - 主仓库 `nomi-ai`（`packages/ui/src/tokens.css`、`packages/ui/src/theme.ts`、`apps/desktop-go/internal/core/app/theme/theme.go`）可选内置主题收敛为仅保留**现有跟随系统的 2 套主题 + 图片主题**：
     - **`alabaster`（暖雪花白，浅色跟随系统默认）**
     - **`obsidian`（黑曜深黑，深色跟随系统默认）**
     - **`system`（跟随系统：`alabaster` ⇄ `obsidian`）**
     - **`image`（图片主题毛玻璃层，默认底图为无角色渐变图 `assets/backgrounds/default-preset.jpg`）**
     - （内部仍保留 `:root` / `[data-theme='light']` / `[data-theme='dark']` CSS 基座选择器供自定义主题 `CustomThemeDef` 推导使用，不作为可选卡片露出。）
   - 其余 3 套原内置主题（`charcoal` 温润炭黑、`crystal` 日光晶白、`sunset` 日落橙）全部从主仓库剥离，迁移为 **`nomi-agents/nomi-themes`** 中的独立 `.nomiplugin` 主题插件，精简 `tokens.css` / `accentTones.css` 内置体积与维护耦合。
   - **平滑升级与极性保底兼容**：老配置若保存了已迁出的历史主题 ID：
     - 浅色极性（`crystal` / `sunset` / `mist` / `paper` / `cream` / `light`）→ 未安装对应插件时无损回退至 `alabaster`；
     - 深色极性（`charcoal` / `ink` / `graphite` / `dark`）→ 未安装对应插件时无损回退至 `obsidian`；
     - 绝不出现报错或明暗反转；用户安装并启用对应官方主题插件后即可恢复原配色。

2. **独立官方主题仓库 `nomi-agents/nomi-themes`**：
   - 参考桌面角色 `nomi-agents/nomi-characters` 方案，与主仓同级独立建仓（本地对应 `d:\self_git\nomi-themes`，远端 `https://github.com/nomi-agents/nomi-themes`），存放官方主题插件、全景工作台套装、三档主题创作者模板及零依赖校验/打包/脚手架工具链。
   - Git 仓库不追踪 `dist/` 与 `catalog.json`；合入 `main` 后由 GitHub Actions `publish-catalog.yml` 自动打包并发布至 GitHub Release `catalog`（产物包含 `catalog.json`、各 `.nomiplugin` 归档包、预览图与创作者模板归档）。
   - 主程序联邦插件市场默认预置只读官方源 `official-themes`：`https://github.com/nomi-agents/nomi-themes/releases/download/catalog/catalog.json`（支持环境变量 `NOMI_THEME_CATALOG_URL` 覆盖，离线单测通过 `SetBuiltinMarketplaceSources` 按 opt-in 注入）。

3. **单插件整包自包含与双格式向后兼容**：
   - `.nomiplugin` 成为主题与工作台视觉套装的标准分发格式：一个包可自包含色板令牌（`themes/*.json`，支持 `light` / `dark` 双变体 `variants` 与包内壁纸 `plugin://<pluginId>/...`）、布局预设（`layouts/*.json`）、多层动态背景（`backgrounds/*.json` + 媒体/Shader）及沙箱 CSS 片段（`styles/*.css`）。
   - 保留现有单文件轻量分享格式 `.nomitheme.json` / `.nomitheme`（Format 1 & 2）100% 向后兼容，供用户在「新建/编辑我的主题」抽屉中快速微调、导入与导出。

4. **启动预拉取市场 + 就地一键安装 + 分级信任**：
   - 应用启动时异步预拉取已启用市场源（`official-characters` + `official-themes` + 用户订阅源）并缓存至内存与 `userData/plugins/marketplace-cache.json`，广播 `plugins.marketplaceCatalogChanged`。
   - 复用 `plugins.importLocal` 安全导入入口（宿主原生 `PickFile` + `PackageSHA256` / `TreeSHA256` 完整性校验）。
   - 仅包含 `themes`、`layouts` 与静态图片/视频/内置 Shader `backgrounds` 的主题包归类为 **`TierSafe`**（零代码执行，令牌经 `THEMEABLE_TOKENS` 60 项白名单与 `SafeColor` 校验），导入或市场安装后自动启用。
   - 包含 `styles/*.css`（需 `ui:css`）或自定义 HTML/GLSL 动态背景（需 `background:sandbox-html`）的进阶主题包归类为 **`TierSandboxed`**，安装后默认禁用，须经用户 `confirmDialog` 逐项确认授权后启用，且受 `Safe Mode` 一键熔断保护。

---

## 2. 自包含 `.nomiplugin` 主题插件规范与契约补齐

主题插件复用 2.6 统一插件格式（`schemaVersion: 1`）：

```text
com.nomi.theme.aurora-glass.nomiplugin (zip)
├── manifest.json                     # 插件清单（含 license + contributes.themes + 可选 layouts / backgrounds / styles）
├── preview.webp                      # 可选：主题市场与设置卡片预览图（也支持 preview.png / preview.svg）
├── themes/
│   └── theme.json                    # Format 1/2 主题定义（支持 variants 双模与相对路径 background.image）
├── backgrounds/
│   ├── scene.json                    # 可选：多层动态背景定义（内置 Shader / 图片 / 视频 / HTML 场景）
│   └── wallpaper.jpg                 # 可选：主题配套壁纸或背景媒体
├── layouts/
│   └── preset.json                   # 可选：工作台布局预设（消息样式、密度、毛玻璃与圆角比例）
└── styles/
    └── custom.css                    # 可选：自定义 CSS 片段（需声明 permissions: ["ui:css"]，属 TierSandboxed）
```

### 三项关键内核/前端能力补齐

1. **插件内嵌主题壁纸协议打通**：
   - `ActiveThemeAssets` / `plugin_themes.go` 校验 `themes/*.json` 内相对路径的 `background.image`（防路径穿越且确认文件存在于插件目录内），将其重写为 `plugin://<pluginId>/<cleanRelPath>`；
   - `packages/ui/src/customTheme.ts` 的 `parseThemeBackground` 同步放行安全的 `plugin://` 图片 URL（`.png` / `.jpg` / `.jpeg` / `.webp` / `.svg`），并由 `assetproto` 既有 `X-Content-Type-Options: nosniff` 与 SVG CSP 策略保护。

2. **插件主题与用户自建主题隔离存储**：
   - `CustomThemeDef` / `theme.Custom` 增加可选只读元数据：`pluginId?: string`、`entry?: string`、`previewUrl?: string`；
   - 插件贡献的主题仅驻留 `theme.Service` 内存映射，不再落盘至 `userData/themes/`（启动时自动清理历史残留 `p<30hex>.json`）；
   - 视图层对携带 `pluginId` 的主题展示只读标识，并提供 **「复制为我的主题（Fork）」** 动作，复制后生成独立用户自建 ID 落盘 `userData/themes/`，方便自由二次编辑。

3. **多插件背景与当前主题协同合成**：
   - 所有已启用插件贡献的 `scoped` 背景（例如角色插件的 `scope: "character"` 背景）按插件命名空间（`plugin.<pluginId>.<id>`）合并共存；
   - 全局 `layers` 背景优先绑定当前激活主题所属的 `pluginId`，避免角色插件与主题插件同时启用时相互顶替。

---

## 3. 主题候选池与激活生命周期规则

`internal/core/app/theme.Service` 统一管理四类主题偏好：

1. **核心内置**：`alabaster`、`obsidian`、`system`、`image`（内部基座 `light`、`dark` 仅供派生）；
2. **用户自建 / `.nomitheme` 导入**：`custom:<id>`（持久化于 `userData/themes/<id>.json`）；
3. **插件贡献**：`custom:p<hash>`（携带只读 `pluginId`、`entry`、`previewUrl`，仅驻留内存）；
4. **历史已迁出 ID 迁移映射**：未安装对应插件时按极性自动解析回 `alabaster` / `obsidian`。

### 生命周期约束

- **不静默劫持原则**：从市场安装主题插件或应用启动同步插件时，**绝不静默覆盖**用户已选定的主题；用户在首次引导、主题设置页或市场卡片点击「安装并应用」时由前端显式切换。
- **显式本地单包导入例外**：用户在「设置 → 外观 → 主题 → 导入」主动导入单个 `.nomitheme` / `.nomitheme.json` 或单主题 `.nomiplugin` 时，校验通过后直接切换预览并应用。
- **停用与卸载回退**：当正在使用的主题所属插件被停用或卸载时，按该主题 `base`（若为自适应主题则按当前系统明暗）平滑回退至 `alabaster` / `obsidian`（若此前开启跟随系统则回退 `system`），并向所有窗口广播 `theme.changed`。

---

## 4. 主题市场、启动预拉取与三档主题模板

### 4.1 联邦市场分类与元数据扩展

沿用 `internal/core/app/plugins/marketplace.go` 统一联邦市场内核，预置两套官方只读源：`official-characters`（`nomi-agents/nomi-characters`）与 `official-themes`（`nomi-agents/nomi-themes`），均支持启用/禁用、不可删除。向 `PluginMarketplaceCatalogEntry` 扩展：

- `kind`：`'character' | 'character-template' | 'theme' | 'theme-template' | 'workbench' | 'agent'`；
- `themeBase?: 'light' | 'dark' | 'adaptive'`（标明主题明暗极性）；
- `swatch?: [string, string, string, string]`（预览色板 `[bg, surface, text, accent]`，未下载包即可在引导页、设置页与市场渲染真实色卡）。

统一市场视图分类筛选：**`全部` / `桌面角色` / `角色模板` / `主题外观` / `主题模板` / `工作台扩展`**。

### 4.2 官方首批迁移与示范主题清单（`nomi-agents/nomi-themes`）

- **3 款原内置精选色板主题**（精确迁移原 `tokens.css` 60 项令牌）：
  - `com.nomi.theme.charcoal`（温润炭黑，深色）
  - `com.nomi.theme.crystal`（日光晶白，浅色）
  - `com.nomi.theme.sunset`（日落橙，浅色）
- **1 款综合示范工作台套装**：
  - `com.nomi.theme.aurora-glass`（自适应双模色板 + 内置极光 Shader 动态背景 + 悬浮毛玻璃布局预设）

### 4.3 三档主题创作者模板与双路径获取

市场提供 3 套可直接安装的 `.nomiplugin` 模板（`template.theme.palette`、`template.theme.workbench-suite`、`template.theme.sandboxed-pro`），同时支持「**下载模板包**」保存到本地修改后 PR 回社区；离线时可退回应用内置过程 `theme.exportTemplate`：

| 档位 | 模式 ID           | 信任等级        | 适用场景                               | 交付内容                                                                                                                                    |
| :--- | :---------------- | :-------------- | :------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------ |
| 入门 | `palette`         | `TierSafe`      | 纯色板 / 双模自适应 / 壁纸主题         | `manifest.json`、`themes/theme.json`（含 `light`+`dark` 双套种子色与 60 项可覆盖令牌示例）、`preview.svg`                                   |
| 进阶 | `workbench-suite` | `TierSafe`      | 配色 + 布局预设 + 内置 Shader 背景套装 | 在 `palette` 基础上增加 `layouts/preset.json` 与 `backgrounds/scene.json`（内置 `aurora` Shader 示例）                                      |
| 专业 | `sandboxed-pro`   | `TierSandboxed` | 自定义 CSS 片段 + HTML 动态场景        | 增加 `styles/custom.css`（`[data-nomi-part]` 语义锚点规范）、`backgrounds/scene.html`、`permissions: ["ui:css", "background:sandbox-html"]` |

### 4.4 启动自动拉取目录与就地一键安装（Startup Catalog Prefetch & Inline Install）

- **后端缓存与异步预拉取**：
  - `plugins.Service` 维护内存与磁盘缓存 `userData/plugins/marketplace-cache.json`（TTL 30 分钟）；
  - 应用启动后通过 `PrefetchMarketplaceCatalogAsync` 在后台拉取全部已启用市场源，成功后写入缓存并通过 `plugins.marketplaceCatalogChanged` 推给视图层；离线或网络失败时保留过期缓存并附带源错误状态。
  - 新增 `plugins.refreshMarketplaceCatalog` 强制联网刷新，以及 `plugins.downloadMarketplaceArchive`（沿用 SSRF 与 SHA-256 校验，通过原生保存对话框将模板归档保存到本地）。
- **四处就地消费入口**：
  1. **首次引导（Onboarding）**：第 1 步直接展示内置主题 + 远端可安装主题色卡（点选即下载安装并切换）；第 3 步无角色时直接展示远端官方角色卡片，支持一键安装并启用。
  2. **设置 → 通用 → 外观 → 主题**：核心/自建/已装插件主题下方直接列出启动拉取到的「可安装主题」，一键安装并应用。
  3. **设置 → 通用 → 桌面角色**：零角色空态与角色切换区直接列出启动拉取到的「可安装角色」，一键安装并启用。
  4. **工作台 → 插件市场**：打开即直接展示已预拉取的目录（顶部操作改为「刷新目录」），模板条目同时提供「安装体验」与「下载模板包」。

---

## 5. 外观设置与交互体验基线（`Settings → 通用 → 外观 → 主题`）

| 界面区域            | 极简默认态（未装主题插件）                                                               | 已安装 ≥1 个主题插件                                                                           |
| :------------------ | :--------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------- |
| **主题色卡网格**    | 展示 `alabaster`、`obsidian`、`image` 核心基座色卡 + 用户自建主题                        | 插件主题与核心/自建主题同网展示，插件主题附只读插件徽章                                        |
| **可安装主题区**    | 直接展示启动预拉取的 `kind === 'theme'` 市场条目（带真实 `swatch` 缩略图与一键安装）     | 自动过滤已安装条目，仅展示剩余可安装主题                                                       |
| **顶部操作栏**      | 「跟随系统」开关、「新建主题」、「导入主题包 / 插件」、「主题市场」                      | 同左                                                                                           |
| **选中主题操作行**  | 选中自建主题展示「编辑 / 导出 / 删除」；选中 `image` 展示选图与毛玻璃设置                | 选中插件主题时展示「**复制为我的主题（Fork）**」与「**前往插件管理**」（不展示误导性删除按钮） |
| **工作台 → 插件页** | 自动展示市场目录（含 `official-characters`、`official-themes`）与角色/主题离线模板导出卡 | 同步显示已安装插件状态、权限等级与热重载/卸载入口                                              |

---

## 6. 社区 PR 友好仓库规范（`nomi-themes` & `nomi-characters` 同构）

两个官方生态仓库采用完全一致的「**零冲突、零依赖、CI 自动校验与发布**」结构，降低社区创作者提 PR 的门槛：

1. **一目录一插件，Git 不追踪构建产物**：
   - 目录结构：`plugins/<plugin-id>/`、`templates/<template-id>/`；
   - `.gitignore` 忽略 `dist/`、`node_modules/` 与根目录临时 `*.nomiplugin`；多位贡献者同时提交 PR 时只修改各自目录，**零 `dist/` 二进制与 `catalog.json` 合并冲突**。
2. **零外部依赖 Node 工具链（Node ≥ 22，无需 `pnpm install`）**：
   - `npm run init`（`scripts/init.mjs`）：交互/参数化一键生成合法新插件目录骨架（含 `manifest.json`、许可与预览图占位）；
   - `npm run validate`（`scripts/validate.mjs`）：静态校验 `manifest.json` schema、ID/版本/OSI 许可、权限与信任等级一致性；主题仓校验 60 项令牌白名单 + `SafeColor` + WCAG 对比度，角色仓校验角色契约目录、立绘/语音清单完整性；
   - `npm run pack`（`scripts/pack.mjs`）：将指定插件本地打包为 `.nomiplugin`，直接拖入/导入 Nomi 客户端实测；
   - `npm run build:catalog`（`scripts/build-catalog.mjs`）：扫描 `plugins/` 与 `templates/` 全量生成 `dist/*.nomiplugin`、预览图与 `dist/catalog.json`（含 `sha256`、`packageBytes`、`swatch`/`themeBase` 或 `characterMode`）。
3. **GitHub Actions 自动化与贡献文档**：
   - `.github/workflows/ci.yml`：每次 `pull_request` / `push` 自动执行 `validate.mjs` 与打包冒烟测试，并向 `$GITHUB_STEP_SUMMARY` 输出插件汇总表；
   - `.github/workflows/publish-catalog.yml`：合入 `main` 后自动执行 `validate.mjs` → `build-catalog.mjs` → `gh release upload catalog dist/* --clobber`；
   - 配套中英双语 `CONTRIBUTING.md`（从脚手架、本地导入调试到 PR 审核流程）与 `.github/PULL_REQUEST_TEMPLATE.md` 检查清单。
