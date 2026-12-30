# Character pack（插件化角色包）

自 Zero-Character Core 演进起，主仓库与默认安装包**不再内置**任何桌面角色（默认无角色态）。
官方角色 `Nomi·诺米` 作为独立仓库 [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters) 中的自包含 `.nomiplugin` 插件发布，用户按需从角色市场安装或从本地导入 `.nomiplugin`。

> **架构设计 → [character-plugin-decoupling.md](../design/character-plugin-decoupling.md)**
> **制作与替换指南 → [REPLACING.md](./REPLACING.md)**

## 快速开始

```bash
# 校验契约夹具包 characters/test-dummy（默认）
pnpm character:check

# 校验任意本地角色包目录
pnpm character:check -- ../my-character.pack

# 从模板新建一个 static 角色包目录
pnpm character:init -- ../my-character.pack my-character

# 零角色构建（默认：不内嵌任何角色与静态立绘）
pnpm build

# 可选 OEM 单角色定制构建（构建期直接打包指定角色包）
CHARACTER_PACK=../my-character.pack pnpm build
```

## 设计要点

1. **零内置角色默认构建**：未设置 `CHARACTER_PACK` 时，Vite 插件输出空角色数据（`virtual:character-pack` / `virtual:character-static-art` 均为 `null`），安装包不包含任何角色立绘、语音或 Rive 文件。
2. **`.nomiplugin` 自包含插件**：角色插件把 `static/`（支持 `.webp` / `.png` / `.svg`）、`rive/character.riv`、`voice/` 与配套 `backgrounds/` 全部打包在同一个 `.nomiplugin` 中，安装后离线即用。
3. **创作者模板归口子仓库与本地导入**：`static` / `sprite` / `rive` 创作者模板与脚手架统一维护于 [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters)；桌面端仅提供原生文件选择框安全导入（`plugins.importLocal`）。
4. **多角色候选池与热切换**：`character.Service` 汇总已启用插件贡献的角色（`userData/character-pack` 覆盖优先）；支持 `character.list` / `character.select` 与 `character.packChanged` 零重启热切换。
5. **契约减负**：`onboarding/*.webp` 已改为可选；`mode: "rive"` 允许同时提供 `assets.static` 作为默认低功耗静态立绘；无硬编码 `Nomi-full` / `NomiFull` 默认值。
6. **主仓夹具**：主仓仅保留极小的 CC0 替身包 [`characters/test-dummy`](../../characters/test-dummy) 用于契约测试与 `pnpm build:stand-in` 泄漏检查。

## 文档

- **[REPLACING.md](./REPLACING.md) — 制作 / 导入 / OEM 定制角色包指南**
- [CONTRACT.md](./CONTRACT.md) — 契约说明
- [contract.json](../../packages/character-contract/contract.json) / [voice-ids.json](../../packages/character-contract/voice-ids.json) — 机器可读契约（`@nomi-ai/character-contract`）
- [designer-checklist.md](./designer-checklist.md) — 设计师检查表
- 夹具与示例：`characters/test-dummy`（替身测试包）、`examples/static-demo.pack`（静图示范）
