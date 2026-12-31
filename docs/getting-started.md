# 快速上手 / Getting started

<p align="left"><a href="#中文">中文</a> · <a href="#english">English</a></p>

---

## 中文

Nomi·诺米的官网是 https://withnomi.app。让每一种 AI 能力，都为你所用。把 Claude Code、Codex 放到同一张看板上并行。模型只接一次，官方、第三方或本地都能用。不必绑定云账号，也不用改那些 CLI 的全局配置。桌面角色可选，不需要就关掉。这不是 AI 伴侣，也不是 nomi.ai、withnomi.com、withnomi.io 或 app.withnomi.ai。

### 安装

从 [GitHub Releases](https://github.com/nomi-agents/nomi/releases/latest) 下载对应系统的安装包（`<版本号>` 即 Release 的版本号）：

| 系统                          | 安装包                    |
| ----------------------------- | ------------------------- |
| macOS · Apple 芯片（M 系列）  | `Nomi-<版本号>-arm64.dmg` |
| macOS · Intel 芯片            | `Nomi-<版本号>.dmg`       |
| Windows 10+（x64）            | `Nomi-Setup-<版本号>.exe` |
| Linux（x64）                  | `Nomi-<版本号>.AppImage`  |
| Linux（x64，Debian / Ubuntu） | `nomi_<版本号>_amd64.deb` |

Linux AppImage：`chmod +x Nomi-<版本号>.AppImage && ./Nomi-<版本号>.AppImage`。

macOS 官方 DMG 已完成 Apple Developer ID 签名与公证，打开后将 Nomi 拖到「应用程序」，再从那里打开。若从旧签名团队升级且系统打开了 DMG，请退出旧版 Nomi 后拖入覆盖一次。若系统提示应用已损坏，请从官方 Release 重新下载并核对 `SHA256SUMS`。

Windows 若弹出 SmartScreen，点「更多信息 → 仍要运行」。

### 首次引导

第一次启动会打开工作台尺寸的对话窗口，引导盖住整个窗口。三步是：**语言和外观 → AI 能力（agents、对话模型）→ 个性化**，后两步都可以跳过。右上角可以跳过。结束后，本机装了 agent 的进看板（空看板上的主按钮是派出 Nomi，在 CLI 模式里还能直接开 Claude Code 或 Codex），一个都没装的留在对话，侧栏「开始使用」接着引导。之后可在「设置 → 通用 → 新手引导 → 重新打开」再走一遍。

- **AI 能力 · agents**：检查本机有没有装 Claude Code 和 Codex，装了的打勾，没装的点「安装」直接装，和「设置 → 模型与 Agents → Agents 与账号」里一样；只有缺 Node.js、没有写入权限这类装不了的情况才弹框说明原因。agent 用自己的账号登录，派出它们不需要 Nomi 的模型。
- **AI 能力 · 对话模型（可选）**：默认收起，点「接一个模型」展开。先选第三方供应商（预设或自定义地址），填 Key 后检测并保存；保存好之前模型列表是灰的，之后点一个模型就设为 Nomi 对话用的模型。也可以点「打开完整的模型设置」，结束引导并跳到「设置 → 模型与 Agents → 三方供应商」。不接模型也能派 agent。
- **个性化（可选）**：称呼、职业与兴趣。填过的在结束时保存，点「跳过引导」也保存；没改过就不动已有的。
- **职业与兴趣**用来推荐：侧栏的「开始使用」会推荐 agent（如开发者推荐 Claude Code 与 Codex，其他职业至少推荐 Codex）和功能（知识库、日程提醒、语音、导入 MCP 与技能）。
- **启动方式**：默认安装包不含内置角色，引导始终进入工作台且桌面角色默认关闭。需要桌面角色时，可在「设置 → 通用」（或「设置 → 插件市场 → 角色」）一键安装官方角色 `Nomi·诺米` 或导入本地角色 `.nomiplugin` 后开启。
- **声音**不在引导里设置：默认用 Edge 在线朗读（晓伊，语速 -5%），「朗读 AI 回复」默认开启；没联网时只显示文字。详见 [语音](features/voice.md)。

### 接入一个模型

二选一：

- **云端模型**：「设置 → 模型与 Agents → 三方供应商」，添加预设（如 DeepSeek、Kimi、GLM）或自定义地址（OpenRouter、SiliconFlow、OpenCode Go 等聚合平台可点「从插件市场添加…」一键启用），填入 API Key 后检测并保存，再在「任务与成本路由」里选 Nomi 对话、图片生成或视频生成用的模型。见 [第三方供应商与模型](features/providers.md)。
- **本机模型**：`Ctrl/⌘+Shift+J`（「设置 → 模型与 Agents → 本地模型」）下载一个推荐的小模型并启动，它会自动成为可用的供应商。见 [本地模型](features/local-models.md)。

### 两种模式

本机装了 agent（Claude Code、Codex、Gemini CLI、Grok、dsh、Kimi Code、MiniMax Code、Antigravity CLI、Cursor Agent 等）时，窗口右上角可以在 **Agents 模式**（默认：只有 Nomi，底座可以自由切换，由 Nomi 派出 agent）和 **CLI 模式**（CLI 的图形界面：直接开 Claude Code、Codex 等会话）之间切换，见 [AI 对话](features/chat.md#agents-模式与-cli-模式)；没装就只有和 Nomi 的对话。agent 的三栏布局、改动审查与提交见 [agents](features/coding-agents.md)。看板上的终端或 IDE 会话是只读的。

### 连接另一台电脑或无头服务器

点左下角用户菜单 → **连接另一台电脑…**，可通过固定连接串（`nomi-link://v1#...`）、SSH 一键连接（复用 `~/.ssh/config`）或配对码接入另一台 Nomi 桌面端或 Linux 无头服务端（`nomi-daemon`）。接入后在底部「电脑」分区切换，全部业务面板会面向目标主机运行，并可随时点顶部「切回本机」。详见 [跨机连接与无头服务器](features/remote-computers.md)。

### 常用快捷键

| 快捷键       | 作用                           |
| ------------ | ------------------------------ |
| `Ctrl/⌘+K`   | 命令面板（搜索全部操作与设置） |
| `Ctrl/⌘+N`   | 新对话                         |
| `Ctrl/⌘+L`   | 聚焦输入框                     |
| `Ctrl/⌘+,`   | 打开设置                       |
| `F2`（按住） | 按住说话                       |

完整列表与改键见 [个性化](features/personalization.md#快捷键)。

### 托盘菜单

系统托盘里可以：打开 AI 对话、切换对话模型、打开模型设置、桌面能力（文件授权 / 操作记录）、让诺米做动作、互动设置（穿透 / 重力 / 散步）、退出。

---

## English

Nomi·诺米 at https://withnomi.app is a local-first agent workbench, not an AI companion chat app, and not nomi.ai, withnomi.com, withnomi.io, or app.withnomi.ai. Every AI capability, working for you. Run Claude Code and Codex in parallel on one board. Connect a model once — official, third-party, or local. No Nomi cloud account. No edits to those CLIs' global config. The desktop character is optional. Turn it off if you don't want it. Source: https://github.com/nomi-agents/nomi.

### Install

Download the installer for your system from [GitHub Releases](https://github.com/nomi-agents/nomi/releases/latest) (`<version>` is the Release version):

| System                           | Installer                  |
| -------------------------------- | -------------------------- |
| macOS · Apple Silicon (M-series) | `Nomi-<version>-arm64.dmg` |
| macOS · Intel                    | `Nomi-<version>.dmg`       |
| Windows 10+ (x64)                | `Nomi-Setup-<version>.exe` |
| Linux (x64)                      | `Nomi-<version>.AppImage`  |
| Linux (x64, Debian / Ubuntu)     | `nomi_<version>_amd64.deb` |

Linux AppImage: `chmod +x Nomi-<version>.AppImage && ./Nomi-<version>.AppImage`.

Official macOS DMGs are signed and notarized with Apple Developer ID. Open the DMG, drag Nomi into Applications, and launch it from there. If an update opens a DMG after a signing team change, quit Nomi and replace the old copy once. If macOS reports damage, download a fresh copy from the official release and check it against `SHA256SUMS`.

If Windows shows SmartScreen, click “More info → Run anyway”.

### First-run onboarding

On first launch the workbench-sized chat window opens with the guide covering the whole window. The three steps are **language and look → AI (agents and a chat model) → personal**; the last two can be skipped. Skip from the corner. When it ends, Nomi opens the board if an agent is installed (the empty board's primary action is to dispatch Claude Code or Codex); otherwise it stays in chat and the sidebar's Get started card picks up from there. Rerun it later from Settings → General → Getting started guide → Reopen.

- **AI · Agents**: checks whether Claude Code and Codex are installed. Installed ones get a check mark; for the others, **Install** installs right away, as in Settings → Models & Agents → Agents; a dialog appears only when something blocks the install, such as a missing Node.js or no write permission. Agents sign in with their own accounts, so dispatching them does not need a Nomi model.
- **AI · Chat model (optional)**: collapsed until you click **Connect a model**. Pick a third-party provider (a preset or a custom address), enter the key and check & save; the model list stays greyed out until then, and the model you click becomes Nomi's chat model. **Open full model settings** ends the guide and jumps to Settings → Models & Agents → Third-Party Providers. You can dispatch agents without a model.
- **Personal (optional)**: name, occupation and interests. Whatever you fill in is saved when the guide ends, even if you skip it; untouched answers are left as they were.
- **Occupation and interests** drive the recommendations: the sidebar's Get started card suggests agents (Claude Code and Codex for developers, at least Codex for everyone else) and features (knowledge base, reminders, voice, importing MCP and skills), and the welcome screen's example questions change to match.
- **Startup mode**: default builds ship with no built-in character. The guide always opens the workbench and keeps the desktop character off. To use a desktop character, install `Nomi·诺米` from Settings → General (or Settings → Plugin Marketplace → Character) or import a local `.nomiplugin`, then turn it on.
- **Voice** is not part of onboarding: the default is Edge online read-aloud (Xiaoyi, rate -5%) with **Read AI replies aloud** on; offline, Nomi just shows text. See [Voice](features/voice.md).

### Connect a model

Pick one:

- **Cloud model**: Settings → Models & Agents → Third-Party Providers. Add a preset (e.g. DeepSeek, Kimi, GLM) or a custom address (aggregators like OpenRouter, SiliconFlow, and OpenCode Go can be installed via **Add from Plugin Marketplace…**), enter an API key and check & save, then pick Nomi's chat, image, or video model under **Task & Cost Routing**. See [Providers & models](features/providers.md).
- **Local model**: `Ctrl/⌘+Shift+J` (Settings → Models & Agents → Local Models), download a recommended small model and start it; it registers as a provider automatically. See [Local models](features/local-models.md).

### Two modes

When agents are installed (Claude Code, Codex, Gemini CLI, Grok, dsh, Kimi Code, MiniMax Code, Antigravity CLI, Cursor Agent, etc.), you can switch between **Agents mode** (default: chat with Nomi, swap base models freely, and let Nomi dispatch agents) and **CLI mode** (GUI tabs directly for Claude Code, Codex, and other CLIs). The workbench layout, change review and commits are described in [Agents](features/coding-agents.md).

### Connect another computer or headless server

Open the bottom-left user menu → **Connect another computer…** to add another Nomi desktop or a headless Linux server (`nomi-daemon`) via a static link (`nomi-link://v1#...`), one-click SSH bootstrap (`~/.ssh/config`), or pairing code. Switch hosts from the **Computers** section at the bottom of the menu to route every workbench panel to the selected host, and click **Back to local** in the top banner any time. See [Remote computers & headless](features/remote-computers.md).

### Common shortcuts

| Shortcut    | Action                                          |
| ----------- | ----------------------------------------------- |
| `Ctrl/⌘+K`  | Command palette (search all actions & settings) |
| `Ctrl/⌘+N`  | New chat                                        |
| `Ctrl/⌘+L`  | Focus input                                     |
| `Ctrl/⌘+,`  | Open settings                                   |
| `F2` (hold) | Push-to-talk                                    |

Full list and remapping: [Personalization](features/personalization.md#快捷键).

### Tray menu

From the system tray you can: open AI chat, switch the chat model, open model settings, open desktop abilities (file grants / activity log), trigger nomi's motions, open interaction settings (click-through / gravity / stroll), or quit.
