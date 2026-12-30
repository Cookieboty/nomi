# @nomi-ai/plugin-sdk

## 0.1.4

### Patch Changes

- 4b7f3d2: fix(plugins,gateway): harden plugin secret capture, balance host guard, and conversation export redaction

## 0.1.3

### Patch Changes

- a83c8a3: fix: 修复插件 SDK 构建时客户端类型声明丢失、导致空间画板无法编译的问题。

## 0.1.2

### Patch Changes

- a1c2836: 工作台插件统一从插件市场安装。重装或替换版本后，已打开的插件页面和画板会自动重新连接，保留已保存的文档和插件设置。旧版插件需要在市场重新安装，换源或增加权限后需要重新授权。

## 0.1.1

### Patch Changes

- fa75d20: fix(workbench): harden 2.6 plugin permissions, studio bridge scopes, bot governance, and workbench UI architecture
- 2794394: Wire 2.6.0 plugin contributions: apply exported workbench themes, backgrounds, and layout-only presets on enable; require a hex sha256 and block private addresses after DNS resolution for marketplace installs; expose plugin skills, MCP servers, and character packs to the services that use them; connect custom agents and prompt lifecycle hooks into the non-managed chat path.
