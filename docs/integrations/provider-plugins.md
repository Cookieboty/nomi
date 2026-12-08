# 第三方供应商插件与赞助扩展位指南

从 `2.6` 起，Nomi 借鉴 **Hermes Agent** 的 `plugin-catalog/` 设计，将非第一方的模型聚合与中转平台从应用内置预设迁出至通用的 **插件市场（Plugin Marketplace）**。Nomi 主仓库仅保留：

1. **官方厂商预设**（模型厂商第一方 API / 编程套餐，以及本机运行的 Ollama / LM Studio 等本地服务）；
2. **付费赞助扩展位**（由 Nomi 团队审核、随版本维护并带有有效期与明确「赞助」标识）；
3. **社区插件目录索引 `plugin-catalog/`**（锁定独立 GitHub 仓库与精确 40 位 Commit SHA）。

## 插件包结构

每个供应商插件都是**纯声明式（零可执行代码）**目录，包含一个清单文件 `nomi-plugin.json` 和可选的纯矢量图标 `icon.svg`：

```text
my-provider-plugin/
├── nomi-plugin.json
└── icon.svg          # 可选，<= 256 KiB，禁止脚本、外链或事件属性
```

示例 `nomi-plugin.json`：

```json
{
  "manifestVersion": 1,
  "id": "my-relay",
  "kind": "model-provider",
  "version": "1.0.0",
  "name": "My Relay",
  "description": "Multi-model relay gateway.",
  "author": "Your Name",
  "license": "MIT",
  "homepage": "https://example.com",
  "locales": {
    "zh": {
      "name": "我的中转平台",
      "description": "一站式多模型聚合接口。",
      "hint": "example.com · 用「获取模型」选择"
    }
  },
  "icon": {
    "file": "icon.svg",
    "mono": true
  },
  "provider": {
    "protocol": "openai-chat",
    "urls": {
      "chat": "https://api.example.com/v1",
      "messages": "https://api.example.com/anthropic"
    },
    "requiresApiKey": true,
    "modelsEndpoint": true,
    "apiKeyUrl": "https://example.com/keys",
    "docsUrl": "https://docs.example.com",
    "keywords": ["relay", "multi-model"],
    "defaultModel": "gpt-4o",
    "models": ["gpt-4o"],
    "hosts": ["api.example.com"],
    "balance": {
      "url": "https://api.example.com/v1/credits",
      "mode": "field",
      "valuePath": "data.available_balance",
      "currency": "USD"
    }
  }
}
```

可选 `provider.balance` 支持 `mode` 为 `"field"`（读取 `valuePath`）、`"subtract"`（`totalPath - usedPath`）或 `"deepseek"`（读取 `balance_infos`），并支持 `method`（`GET`/`POST`）、`auth`（`bearer`/`x-api-key`/`header` + `authHeader`）、`currency`/`currencyPath`、`scale`。`balance.url` 必须为公网 `https://`，且不得指向官方厂商域名。

### 字段与安全约束

- **`id`**：匹配 `^[a-z0-9][a-z0-9-]{1,47}$`，不得占用已有的官方内置预设 ID（如 `openai`、`anthropic`、`gemini`、`deepseek`、`kimi`、`zhipu`、`qwen`、`doubao`、`minimax`、`xai`、`ollama`、`lmstudio` 等）。
- **`license`**：仅允许开源许可证（如 `MIT`、`Apache-2.0`、`BSD-3-Clause`、`ISC`）。
- **URL 与 `hosts`**：所有外网请求地址必须使用公网 `https://`（禁止私有 IP / 回环地址），`hosts` 不得劫持已由官方厂商占据的域名；`sessionHeader`（如有）必须以 `X-` 开头。
- **`icon.svg`**：仅允许静态矢量 SVG，严格禁止 `<script>`、`<foreignObject>`、`<iframe>`、`on*` 事件属性及 `http(s):` / `data:` 外链。

参考模板可在仓库 `examples/plugins/providers/` 目录查看。

## 本地开发与自测

1. 在本地目录准备好 `nomi-plugin.json`（及可选 `icon.svg`）；
2. 运行校验器检查格式与安全性：
   ```bash
   node scripts/plugins/check.mjs --dir /path/to/my-provider-plugin
   ```
3. 打开应用：**设置 → 扩展 → 插件市场**（或 **添加第三方供应商 → 从插件市场添加…**），点击「加载本地插件」选中该目录，即可实时生成预设并写入网关协议路由，无需重新编译客户端。

## 提交插件 PR 到市场

作者在**自己的独立 GitHub 仓库**维护插件源码，每次发版或更新后，向 Nomi 主仓库 `plugin-catalog/<id>.json` 提交 PR：

```json
{
  "schemaVersion": 1,
  "id": "my-relay",
  "kind": "model-provider",
  "tier": "community",
  "repo": "your-org/your-nomi-provider-plugin",
  "commit": "0123456789abcdef0123456789abcdef01234567",
  "path": ".",
  "version": "1.0.0",
  "name": "My Relay",
  "description": "Multi-model relay gateway.",
  "author": "Your Name",
  "license": "MIT",
  "homepage": "https://example.com",
  "sha256": {
    "nomi-plugin.json": "<64-char sha256>",
    "icon.svg": "<64-char sha256>"
  }
}
```

- **必须锁定 40 位十六进制 Commit SHA**（禁止使用浮动分支名如 `main`），并提供每个文件的精确 `sha256`。
- 可运行 `node scripts/plugins/check.mjs --dir /path/to/my-provider-plugin --repo your-org/your-plugin --commit <40-sha>` 一键校验并输出对应校验和。
- 提交 PR 后，GitHub CI 会运行 `pnpm plugins:check` 自动拦截合规与安全问题；合入 `main` 后由 `plugins-publish` 工作流打包发布到 `plugins` 市场目录，客户端通过「刷新目录」即可获取并按 Commit SHA 与校验和验证安装。

## 付费赞助扩展位

需要作为**推荐赞助伙伴**直接展示在客户端内置扩展位中的云服务 / 中转平台，请联系官方团队洽谈审核。赞助扩展位受版本审核与 `sponsorExpiresAt` 有效期约束，并在选择界面明确带有「赞助」角标；空置时不会在界面占位显示。
