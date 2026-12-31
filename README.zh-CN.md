<div align="center">

![Nomi](docs/brand/nomi-wordmark.png)

# Nomi·诺米

[**withnomi.app**](https://withnomi.app/zh/) · 本地优先的 AI Agent 工作台\
**让每一种 AI 能力，都为你所用。**\
Every AI capability, working for you.

在一张看板上并行运行 Claude Code、Codex、Gemini CLI 和 Antigravity CLI。\
让 **蜂群** 在独立的 Git worktree 里写代码、互相评审，用 **手机** 查看改动，切换到 **另一台电脑或无头 Linux 服务器**，把日常任务交给 **Bot**。\
通过本地网关接入官方、第三方或本地模型。无需注册 Nomi 账号，保留 CLI 原有的全局配置。

macOS · Windows · Linux · iOS / Android 手机端\
Go + Wails · macOS Apple 芯片安装包约 30 MB · MIT · [源代码](https://github.com/nomi-agents/nomi)

[![GitHub stars](https://img.shields.io/github/stars/nomi-agents/nomi?style=flat&logo=github)](https://github.com/nomi-agents/nomi/stargazers)
[![下载次数](https://img.shields.io/endpoint?url=https%3A%2F%2Fraw.githubusercontent.com%2Fnomi-agents%2Fnomi%2Fbadges%2Fdownloads.json&style=flat)](https://github.com/nomi-agents/nomi/releases)
[![Latest release](https://img.shields.io/github/v/release/nomi-agents/nomi?style=flat)](https://github.com/nomi-agents/nomi/releases/latest)
[![Last commit](https://img.shields.io/github/last-commit/nomi-agents/nomi?style=flat)](https://github.com/nomi-agents/nomi/commits/main)
[![License: MIT](https://img.shields.io/github/license/nomi-agents/nomi?style=flat)](LICENSE)

[**下载**](https://github.com/nomi-agents/nomi/releases/latest) ·
[官网](https://withnomi.app/zh/) ·
[文档](docs/README.md) ·
[架构](docs/development/architecture.md) ·
[更新日志](CHANGELOG.md) ·
[联系我们](#联系与交流)

[English](README.md) · **简体中文**

</div>

![Agent 看板将等待审批的任务置顶，并显示各个会话的进度和资源占用](docs/screenshots/agent-board.webp)

## 第一次运行

1. [下载桌面端](https://withnomi.app/zh/download.html)，打开一个熟悉的项目。
2. 选用已登录的 Claude Code、Codex 或 Gemini CLI。也可以在 **设置 → 模型与 Agents** 添加 API 密钥或本地模型。
3. 新建对话，试着让它做一次只读检查。

> 从项目入口开始，追踪发出的第一个 API 请求，列出经过的文件和函数，标出最适合加测试的位置。先别改代码。

打开 **Agent 看板** 看进度。需要你确认的操作排在前面，点开就能回到对应对话。用 `Ctrl/⌘+N` 新建对话，`Ctrl/⌘+K` 打开命令面板。

[快速上手](docs/getting-started.md) · [看板与资源管理](docs/development/agent-board.md)

## 让多个 Agent 一起改代码

比如给登录页加验证码，让一个 Agent 改界面，另一个接接口，再请第三个检查失败重试。输入框里可以从**编排**切到**蜂群**，最多安排 6 名成员。

写代码的成员各用独立的 Git worktree。用 `@成员` 发起互审，用 `@对话` 请其他会话接手。合并前，在侧边工作区逐行检查改动。

![蜂群拓扑显示成员分工、任务交接和评审进度](docs/screenshots/swarm-topology.webp)

[编程 Agent](docs/features/coding-agents.md) · [接入其他 Agent](docs/development/coding-agents.md)

## 把日报交给 Bot

在侧栏选择 **创建 Bot → 日报助手**，把今天的进展发给它。

> 登录页已上线，短信重试还在联调，明天要补超时测试。请按进展、风险和下一步整理。

还可以用一句话生成工作流。一个 Bot 能管理多条工作流，先预览示例，再确认模型、触发方式和文件访问权限。预览不会执行任务。

![创建日报助手时选择模型、触发方式和可访问的项目](docs/screenshots/bot-zh.webp)

[查看 Bot 工作流](https://withnomi.app/zh/features.html#bot)

## 离开工位，用手机或另一台电脑接管

在桌面端的 **设置 → 实验性功能** 打开「允许手机连接」，用同一 Wi-Fi 下的 iOS 或 Android 设备扫码配对。

电脑保持开机联网，手机就能查看 Git 差异、批准一次命令，或驳回并附上修改意见。外出时可使用自己的隧道或端到端加密中继。中继服务器只需运行独立的 `mobilecp-relay`，无需安装 Nomi 桌面端。

也可以从左下角用户菜单将整个工作台切换到另一台 Nomi 电脑或 Linux 无头服务端（`nomi-daemon`）。支持固定连接串（`nomi-link://v1`）、SSH 一键连接（复用 `~/.ssh/config`）或配对码，跨网络同样复用同一套 `mobilecp-relay` 端到端加密中继。

![手机端的会话列表、命令审批与蜂群拓扑](docs/screenshots/mobile-showcase.webp)

**[跨机连接与无头服务器](docs/features/remote-computers.md)** · **[自建中继部署指南](docs/features/mobile-relay.md)** · [远程连接](docs/features/mobile-control-reachability.md) · [手机端设计](docs/design/mobile-control-plane.md) · [功能支持情况](docs/features/mobile-control-acceptance-gaps.md)

## 模型与隐私

无需注册 Nomi 账号。对话、记忆和知识库默认保存在本机。使用远程模型时，请求内容会发送给你选择的供应商。命令是否需要审批取决于权限模式，macOS 默认启用系统沙箱。

[隐私与安全](docs/features/privacy-security.md) · [本机保护](docs/features/coding-agents.md#本机保护) · [本地模型](docs/features/local-models.md)

<details>
<summary>查看支持的 CLI、模型网关与更多工具</summary>

- **CLI** 支持 Claude Code、Codex、Gemini CLI、Grok、dsh、Kimi Code、MiniMax Code、Antigravity CLI 和 Cursor Agent。也可通过 ACP 插件扩展。
- **[统一网关](docs/development/gateway.md)** 在 Messages、Responses、Chat Completions 和 Gemini 之间转换请求。[第三方供应商](docs/features/providers.md)配置仅用于 Nomi 启动的进程，保留 CLI 原有的全局配置。
- **侧边工作区** 可以并排打开 Git 差异、项目文件、分屏终端、运行轨迹和内嵌浏览器。
- **[对话](docs/features/chat.md)** 支持 [MCP 与技能](docs/features/mcp-skills.md)、[长期记忆](docs/features/memory.md)、[带引用的知识库](docs/features/knowledge-base.md)、图片与视频生成、[定时任务](docs/features/scheduling-calendar.md)和[语音](docs/features/voice.md)。[桌面角色](docs/features/mascot.md)默认不内置且默认关闭，可按需从插件市场安装。

[工作区截图](docs/screenshots/workspace.webp) · [权限设置](docs/screenshots/permission-modes.webp) · [模型路由](docs/screenshots/settings-providers.webp) · [全部截图](docs/screenshots/)

</details>

## 下载安装

在 [GitHub Releases](https://github.com/nomi-agents/nomi/releases/latest) 下载 macOS、Windows、Linux、Android 或 iOS 安装包。

<details>
<summary>选择安装包与排查安装问题</summary>

| 平台               | 安装包                                           | 说明                                                                      |
| ------------------ | ------------------------------------------------ | ------------------------------------------------------------------------- |
| macOS · Apple 芯片 | `Nomi-<版本>-arm64.dmg`                          | 拖进「应用程序」                                                          |
| macOS · Intel      | `Nomi-<版本>.dmg`                                | 同上                                                                      |
| Windows 10+（x64） | `Nomi-Setup-<版本>.exe`                          | 需要 WebView2（Windows 10/11 通常自带）                                   |
| Linux（x64）       | `Nomi-<版本>.AppImage` / `nomi_<版本>_amd64.deb` | AppImage 需 `chmod +x`                                                    |
| Android（arm64）   | `Nomi-<版本>-android-arm64.apk`                  | 手机伴侣 App（当前为测试/debug 签名，未上架应用商店）；需在局域网配对电脑 |
| iOS（无签名）      | `Nomi-<版本>-ios-unsigned.ipa`                   | 无签名 IPA，需自签后安装（电脑端须保持开机在线）                          |

已安装的桌面版本会在应用内提示更新。

> **macOS** 打开 DMG，将 Nomi 拖进「应用程序」，从那里启动。签名团队变更后，如果更新时打开了 DMG，请退出 Nomi，拖入并替换旧版一次。
>
> **Windows 弹出 SmartScreen？** 确认安装包来自本仓库 Releases 后，选「更多信息 → 仍要运行」。

</details>

## 架构

- **桌面端**采用 React 19 和 Wails v3。视图用一次性令牌连接本机 WebSocket，Go 内核通过[类型化契约](docs/development/contract.md)检查调用来源与权限，统一处理文件、命令和密钥。
- **[模型网关](docs/development/gateway.md)** 将 Anthropic Messages、OpenAI Responses、Chat Completions 和 Gemini generateContent 转为统一的请求结构，再按供应商协议发送。流式回复和工具调用会转回发起请求的 CLI 所用的格式。
- **手机端与跨机连接**：手机端用 Flutter 构建，另一台 Nomi 桌面端也可连接桌面或 Linux 无头服务端 `nomi-daemon`。局域网直连时校验配对记录的 TLS 公钥指纹。使用[自建中继](docs/features/mobile-relay.md)时，两端通过 HKDF 派生密钥，用 AES-256-GCM 加密消息，中继只转发密文；`HostMux` 按 `remotePolicy` 路由业务面板，本机设置始终留在本机。

<details>
<summary>展开桌面端、手机端与 Go 内核架构图</summary>

```mermaid
flowchart LR
  subgraph View["桌面视图（React 19）"]
    Bench["统一工作台<br/>Agent 看板 · 蜂群拓扑 · 多标签侧边区"]
    Chat["Nomi 对话<br/>网关模型 · 直选 CLI · 蜂群消息板"]
    Mascot["桌面角色（可选）"]
  end
  subgraph Mobile["手机控制面（Flutter）"]
    Phone["iOS / Android App<br/>Diff · 细粒度审批 · 蜂群 · 灵动岛"]
  end
  subgraph Core["内核（Go / nomi-daemon）"]
    Contract["类型化契约与 HostMux<br/>（surfaces / remotePolicy / dangerous）"]
    MCP["手机控制服务<br/>TLS + 公钥固定 · mDNS · E2E 中继"]
    Fleet["Agent 看板 · 内存守护"]
    Swarm["蜂群内核<br/>共享消息板 · Worktree 隔离 · @对话接力"]
    Agents["agent 驱动<br/>ACP · stream-json · app-server · exec"]
    Tools["工具：文件 · 命令 · 浏览器 · MCP · 技能<br/>命令风险审核 + 外部内容污点"]
    Mem["记忆 · 知识库 · 日程 · 生图与生视频"]
    GW["统一网关<br/>Messages ⇄ Responses ⇄ Chat ⇄ Gemini"]
  end
  CLI["Claude Code · Codex · Gemini CLI · Grok · dsh · Kimi Code · MiniMax Code · Antigravity CLI · Cursor Agent"]
  Up["OpenAI · Anthropic · DeepSeek · GLM · Kimi · Qwen<br/>· 第三方 · Ollama / 本地模型"]
  View -- "回环 WebSocket + 一次性令牌" --> Contract
  Phone -- "局域网 TLS / 自备通道 / 自托管 E2E 中继" --> MCP
  MCP --> Contract
  Contract --> Fleet & Swarm & Agents & Tools & Mem
  Swarm --> Agents
  Fleet -- "暂停 / 恢复" --> Agents
  Agents --> CLI
  CLI -- "第三方请求" --> GW
  Tools -- "委派子任务" --> Agents
  Tools & Mem --> GW
  GW --> Up
```

[架构总览](docs/development/architecture.md) · [手机控制面设计](docs/design/mobile-control-plane.md)

</details>

## 从源码构建

需要 Node.js ≥ 22.12、pnpm 9（`corepack enable`）、Go（版本见 `apps/desktop-go/go.mod`）与 cgo 工具链（Linux 还要 GTK3 与 WebKitGTK 4.1 开发包）。构建手机 App 还需要 Flutter 环境（见 `apps/mobile/README.md`）。

```bash
git clone https://github.com/nomi-agents/nomi.git && cd nomi
corepack enable && pnpm install
pnpm dev          # 界面热更新，改 Go 代码自动重编译
pnpm test         # 视图与共享包的单元测试
(cd apps/desktop-go && go test ./...)   # Go 内核测试
(cd apps/mobile && flutter test)        # 手机端 Flutter 测试
```

`pnpm run doctor` 检查开发环境。桌面应用细节见 [apps/desktop-go](apps/desktop-go/README.md)，手机端细节见 [apps/mobile](apps/mobile/README.md)，打包与发布见 [docs/RELEASE.md](docs/RELEASE.md)，开发指南见 [docs/development](docs/development/)。欢迎 PR，提交前请看 [AGENTS.md](AGENTS.md) 里的约定。

## 插件生态与第三方供应商接入

Nomi 采用零内置角色轻量内核。桌面角色、扩展主题与动态视觉套装、第三方模型供应商插件均以独立仓库维护在 [`nomi-agents`](https://github.com/nomi-agents) 组织下，可在 **设置 → 插件市场** 经 SHA-256 校验一键安装或本地导入：

- [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters) — 官方桌面角色（`Nomi·诺米`）与三档模板（`.nomiplugin`：`static` / `sprite` / `rive`）
- [`nomi-agents/nomi-themes`](https://github.com/nomi-agents/nomi-themes) — 工作台主题、动态视觉套装与三档模板（`.nomiplugin`）
- [`nomi-agents/nomi-plugins`](https://github.com/nomi-agents/nomi-plugins) — 纯声明式模型供应商插件（零可执行代码）与模板
- [`nomi-agents/nomi-workbench`](https://github.com/nomi-agents/nomi-workbench) — 工作台扩展（空间画板、产物库等）

中转站、模型平台也可以在自己的网页上放一个「添加到 Nomi」按钮，用户点一下就把你加进 Nomi：

- `nomi://provider/import`：直接导入地址和 Key，几行模板就能接，兼容 Cherry Studio 的导入格式；
- `nomi://provider/connect`：网页授权（OAuth + PKCE），Key 不出现在链接里。

两种方式**最后都停在 Nomi 的确认框上，用户确认前不会保存任何东西**。链接格式、授权流程和处理规则见 [第三方供应商链接接入](docs/integrations/provider-link.md)。

## 联系与交流

问题与建议请提 [GitHub Issues](https://github.com/nomi-agents/nomi/issues)。用微信扫码添加作者或加入用户体验群。

<table>
  <tr>
    <td align="center"><img src="docs/contact/qr-author-yxf.png" alt="作者微信 · 言萧凡" width="200"><br><sub>言萧凡</sub></td>
    <td align="center"><img src="docs/contact/qr-group.png" alt="微信群 · Nomi·诺米用户体验群" width="200"><br><sub>用户体验群</sub></td>
  </tr></table>

请在 2027 年 1 月 4 日前扫码入群。过期后可[查看官网最新群码](https://withnomi.app/zh/#contact)或添加作者。

## 致谢

- **[赞助商与个人赞助](https://withnomi.app/zh/sponsor.html)** 感谢 [Amux AI](https://amux.ai)、[RouterOne](https://routerone.ai)、[许子禾](https://github.com/zihe-xu) 和初心支持 Nomi 的开发。
- **[PR 贡献者纪念卡](https://withnomi.app/zh/contributors.html)** 感谢每一位提交 PR、参与评审和补充文档的贡献者。
- **[Linux.do](https://linux.do)** 社区的朋友们在日常使用中发现了许多问题，也带来了新的想法。

<details>
<summary>开源项目与设计参考</summary>

<a href="https://github.com/zihe-xu"><img src="https://avatars.githubusercontent.com/u/25056086?v=4&s=96" width="48" height="48" alt="zihe-xu" /></a>

Nomi 构建于 Go、Wails、Flutter、React、Vite、Vercel AI SDK、MCP、whisper.cpp / llama.cpp、Rive 等开源项目之上，设计参考致谢见 [CREDITS.md](CREDITS.md)。

本项目完全基于自有组件与设计令牌独立实现，未拷贝第三方代码或素材，视觉与交互理念参考了以下优秀项目（完整致谢见 [CREDITS.md](CREDITS.md)）：

- **[RMvdesi/obsidian-prism](https://github.com/RMvdesi/obsidian-prism)**（`GPL-3.0-only`）— 黑曜棱镜光学主题、浅水波上下文试管、阻尼弹簧与语义余晖设计理念
- **[RMvdesi/prism-periodic-console](https://github.com/RMvdesi/prism-periodic-console)**（保留所有权利；仅作设计参考，未拷贝代码或素材）— 元素周期表控制台与键帽微交互视觉语言
- **[0DNANCY/agy-claude-style](https://github.com/0DNANCY/agy-claude-style)**（`MIT`）— 基础光学配色框架与二阶阻尼弹簧动效理念
- **[ATtacK030130/antigrative-dashboard](https://github.com/ATtacK030130/antigrative-dashboard)**（`MIT`）— 缓存命中率、双窗口配额监控与上下文拆分展示理念
- **[Nwflower/dsh-claude-style](https://github.com/Nwflower/dsh-claude-style)**（插件/工作台代码为 `MIT`，另有非 MIT 组件；GitHub SPDX：`NOASSERTION`）— 工作台极简排版、输入栏框体与暖色调表面语言
- **[Microqian2th/dsh-codex-effort-slider](https://github.com/Microqian2th/dsh-codex-effort-slider)**（`MIT`）— 星空档位轨道与阻尼吸附滑杆交互
- **[LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider](https://github.com/LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider)**（`MIT`）— 光学胶囊滑杆、切工碎晶 Auto 锁与星河高光圆球视觉理念
- **[mobius/dsh-performance-slider](https://github.com/mobius/dsh-performance-slider)**（`MIT`）— 性能与推理档位胶囊槽交互隐喻

</details>

## 许可证

[MIT](LICENSE)。第三方组件见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
