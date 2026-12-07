---
'@nomi-ai/contract': minor
'@nomi-ai/ui': minor
'@nomi-ai/i18n': minor
---

feat(plugins): move third-party model providers into plugin marketplace and add sponsored slots (新增插件市场架构、迁出三方聚合预设并支持赞助扩展位)

Moves third-party multi-model platforms (`openrouter`, `siliconflow`, `opencode-go`, `amux`, `routerone`) out of built-in presets into a declarative Plugin Marketplace (`plugin-catalog/` + `examples/plugins/providers/`) with SHA256/40-char commit verification, local developer directory import, automatic legacy user migration on startup, and reviewed sponsored provider slots (`sponsored_gen.json`). Built-in presets now focus exclusively on official first-party vendors, local runtimes, and custom endpoints.

借鉴 Hermes `plugin-catalog` 设计将第三方聚合供应商迁入通用插件市场（新增扩展面板「插件市场」Tab 与添加供应商直达弹窗），支持 40 位 Commit SHA 锁定及 SHA256 校验安装、本地目录导入调试与升级老用户自动激活迁移；内置预设仅保留官方厂商、本地服务及带有效期与角标的付费赞助扩展位。
