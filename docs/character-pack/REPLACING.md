# 如何制作、导入与分发角色插件（`.nomiplugin`）

面向角色创作者、用户与 fork 作者：无需克隆主仓库即可导出模板、制作 `.nomiplugin` 自包含角色插件并在应用内一键导入、热重载与切换；OEM / 白标 fork 也可在构建期传入 `CHARACTER_PACK=<dir>`。

完整契约见 [CONTRACT.md](./CONTRACT.md) / [contract.json](../../packages/character-contract/contract.json)；设计师条目见 [designer-checklist.md](./designer-checklist.md)。

---

## 推荐方式：`.nomiplugin` 角色插件

### 1. 获取模板（无需克隆主仓库）

从独立官方角色仓库 [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters) 的 `templates/` 获取任意档位模板（或运行 `npm run init -- my-character`）：

- **`static`（入门）**：单张透明底 `.webp` / `.png` / `.svg` 立绘即可运行。
- **`sprite`（进阶）**：包含 `sprite/manifest.json` 分层骨架示例与 `mapping.json` 映射。
- **`rive`（专业）**：包含 Rive 动画契约说明、低功耗 `static/` 回退槽位、语音清单模板与配套背景示例。

或者在主仓库内使用脚手架命令：

```bash
pnpm character:init -- ../my-character.pack my-character
pnpm character:check -- ../my-character.pack
```

### 2. 标准自包含目录结构

```text
my-character.nomiplugin (zip)
  manifest.json                  # 插件清单：schemaVersion=1, id, name, version, contributes.characters: ["character"]
  preview.webp                   # 可选：市场与角色切换器缩略图
  backgrounds/                   # 可选：配套主题背景（contributes.backgrounds）
  character/
    manifest.json                # schema=1, id, contractVersion=1, assets.mode (static/sprite/rive)
    static/character.svg         # .webp / .png / .svg（mode=rive 时也可共存作为低功耗默认立绘）
    rive/character.riv           # mode=rive 时必需（直接打进插件包，离线即用）
    voice/zh/                    # 可选：manifest.json + *.mp3
    persona.json                 # 推荐：角色身份与问候语
    locales/{zh,en}.json         # 推荐：角色台词与唤醒词
    mapping.json                 # 可选：语义情绪/活动/手势映射
```

最小 `manifest.json`（插件顶层）：

```json
{
  "schemaVersion": 1,
  "id": "com.example.character.pip",
  "version": "1.0.0",
  "name": { "zh": "小纸", "en": "Pip" },
  "author": "You",
  "contributes": {
    "characters": ["character"]
  }
}
```

### 3. 本地导入与校验

1. 将目录内容打包为 `.zip`（确保 `manifest.json` 位于归档根目录），可重命名为 `.nomiplugin`。
2. 在 Nomi 应用 **设置 → 通用**（桌面角色区「导入本地角色包」）或 **设置 → 插件市场** 点击 **「导入本地插件」** 选择 `.nomiplugin` 文件。
3. 纯资产角色包（`TierSafe`）校验通过后自动启用；若当前未激活其他角色则立即激活，若已有激活角色则进入候选池供用户在 **设置 → 通用** 的桌面角色组下拉切换。

### 4. 发布到官方或第三方市场源

- 官方角色仓库：`nomi-agents/nomi-characters`（Release `catalog`）。
- 第三方源可提供符合 `MarketplaceCatalogEntry` 格式的 HTTPS `catalog.json`（含 `sha256`、`kind: "character"` / `"character-template"`、`previewUrl`、`characterMode`、`packageBytes`），用户在插件市场中添加源 URL 即可联邦发现与一键安装。

---

## 高级方式：开发者目录覆盖 & OEM 构建期内置

- **运行时本地目录覆盖**：将完整角色包目录放到 `{userData}/character-pack/` 或 `{resources}/character-pack/`（优先级高于插件池）。
- **OEM 构建期内置**：`CHARACTER_PACK=../my-character.pack pnpm build`；默认不设 `CHARACTER_PACK` 时执行零内置角色构建。

## 命令速查

| 命令                                | 作用                                                       |
| ----------------------------------- | ---------------------------------------------------------- |
| `pnpm character:check [-- <pack>]`  | `validatePackDir` 校验；默认 `characters/test-dummy`       |
| `pnpm character:init -- <dir> [id]` | 以 `characters/test-dummy` 为模板新建包                    |
| `pnpm character:apply`              | 预检将要构建的包（未设 `CHARACTER_PACK` 时报告零角色构建） |
| `CHARACTER_PACK=<dir> pnpm build`   | 用指定包构建（OEM 定制）                                   |
| `pnpm build:stand-in`               | 用替身包 `characters/test-dummy` 构建（验证无写死角色名）  |
| `pnpm check:character-leak`         | 官方角色名只在产品品牌模块之外禁止泄漏                     |
| `pnpm check:i18n`                   | 含 `characters/*/locales` 的 zh / en 一致性检查            |
