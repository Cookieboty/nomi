<div align="center">

![Nomi](docs/brand/nomi-wordmark.png)

# Nomi·诺米

[**withnomi.app**](https://withnomi.app) · Local-first AI agent workbench\
**让每一种 AI 能力，都为你所用。**\
Every AI capability, working for you.

Run Claude Code, Codex, Gemini CLI, and Antigravity CLI in parallel on one board.\
Let agents in a **swarm** work in isolated Git worktrees and review each other's changes. Review diffs on your **phone**, switch to **another computer or headless Linux server**, and automate recurring tasks with **Bots**.\
Connect official, third-party, or local models through one gateway. No Nomi account or global CLI configuration changes required.

macOS · Windows · Linux · iOS / Android companion\
Go + Wails · ~30 MB macOS installer for Apple silicon · MIT · [Source](https://github.com/nomi-agents/nomi)

[![GitHub stars](https://img.shields.io/github/stars/nomi-agents/nomi?style=flat&logo=github)](https://github.com/nomi-agents/nomi/stargazers)
[![Downloads](https://img.shields.io/endpoint?url=https%3A%2F%2Fraw.githubusercontent.com%2Fnomi-agents%2Fnomi%2Fbadges%2Fdownloads.json&style=flat)](https://github.com/nomi-agents/nomi/releases)
[![Latest release](https://img.shields.io/github/v/release/nomi-agents/nomi?style=flat)](https://github.com/nomi-agents/nomi/releases/latest)
[![Last commit](https://img.shields.io/github/last-commit/nomi-agents/nomi?style=flat)](https://github.com/nomi-agents/nomi/commits/main)
[![License: MIT](https://img.shields.io/github/license/nomi-agents/nomi?style=flat)](LICENSE)

[**Download**](https://github.com/nomi-agents/nomi/releases/latest) ·
[Website](https://withnomi.app) ·
[Docs](docs/README.md) ·
[Architecture](docs/development/architecture.md) ·
[Changelog](CHANGELOG.md) ·
[Contact](#contact)

**English** · [简体中文](README.zh-CN.md)

</div>

![Agent Board with pending approvals first, live progress and resource usage](docs/screenshots/en-board.webp)

## Run your first task

1. [Download Nomi](https://withnomi.app/download.html) and open a project you know well.
2. Select a CLI you already use, such as Claude Code, Codex, or Gemini CLI. You can also add an API key or a local model under **Settings → Models & Agents**.
3. Start a chat and try a read-only task.

> Trace the first API request from the app entry point. List the files and functions involved, then suggest where to add a test. Leave the code unchanged.

Open the **Agent Board** to follow the run. Requests waiting for approval appear first. Select a card to return to its conversation. Use `Ctrl/⌘+N` for a new chat and `Ctrl/⌘+K` for the command palette.

[Getting started](docs/getting-started.md) · [Agent Board and resource management](docs/development/agent-board.md)

## Split a change across agents

Adding a verification code to a login page? Give one agent the UI, another the API, and a third the retry logic to review. Switch from **Orchestra** to **Swarm** in the composer to work with up to six members.

Each coding agent gets its own Git worktree. Request a review with `@member` or hand work to another conversation with `@chat`. Inspect the combined diff in the side workspace before merging.

![Swarm topology showing agents, handoffs and review activity](docs/screenshots/en-swarm.webp)

[Coding agents](docs/features/coding-agents.md) · [Agent integration](docs/development/coding-agents.md)

## Turn notes into a daily digest

Choose **Create Bot → Daily digest** in the sidebar and send a few rough notes.

> Login page shipped. SMS retries still need integration testing. Add timeout tests tomorrow. Group this into progress, risks, and next steps.

Describe a recurring task to generate a workflow. Each Bot can run several workflows. Preview a sample without starting a run, then check the model, triggers, and folder permissions before enabling it.

![Daily digest Bot with model, trigger and workspace settings](docs/screenshots/bot-en.webp)

[Explore Bot workflows](https://withnomi.app/features.html#bot)

## Control from your phone or another computer

On desktop, enable **Allow phone connections** in **Settings → Experimental features**. Scan the pairing code with the iOS or Android app on the same Wi-Fi network.

Keep your computer awake and connected. From your phone, inspect Git diffs, approve a command once, or reject it with feedback. Away from home, use a tunnel or an end-to-end encrypted relay. The server runs the standalone `mobilecp-relay` binary without the Nomi desktop app.

You can also switch the entire desktop workbench to another Nomi computer or a headless Linux server (`nomi-daemon`) from the bottom-left user menu. Connect via a static pre-shared key link (`nomi-link://v1`), one-click SSH bootstrap (`~/.ssh/config`), or pairing code over LAN, your own tunnel, or the same `mobilecp-relay` service.

![Mobile sessions, command approval and swarm topology](docs/screenshots/mobile-showcase.webp)

**[Remote computers & headless](docs/features/remote-computers.md)** · **[Host your own relay](docs/features/mobile-relay.en.md)** · [Remote access](docs/features/mobile-control-reachability.md) · [Mobile architecture](docs/design/mobile-control-plane.md) · [Feature status](docs/features/mobile-control-acceptance-gaps.md)

## Models and privacy

No Nomi account is required. Chats, memory, and knowledge bases stay on your machine by default. When you use a remote model, requests go to the provider you select. Your permission mode determines which commands require approval. The macOS sandbox is on by default.

[Privacy and security](docs/features/privacy-security.md) · [Agent protections](docs/features/coding-agents.md#本机保护) · [Local models](docs/features/local-models.md)

<details>
<summary>Supported CLIs, model routing, and tools</summary>

- **CLI integrations** include Claude Code, Codex, Gemini CLI, Grok, dsh, Kimi Code, MiniMax Code, Antigravity CLI, and Cursor Agent. Add custom agents through ACP plugins.
- **[The local gateway](docs/development/gateway.md)** translates between Messages, Responses, Chat Completions, and Gemini. [Third-party routing](docs/features/providers.md) applies only to processes Nomi starts and leaves your global CLI settings intact.
- **The side workspace** puts Git diffs, project files, split terminals, run traces, and a browser beside your chat.
- **[Chat](docs/features/chat.md)** supports [MCP and skills](docs/features/mcp-skills.md), [memory](docs/features/memory.md), [answers with citations](docs/features/knowledge-base.md), image and video generation, [scheduled tasks](docs/features/scheduling-calendar.md), and [voice](docs/features/voice.md). The optional [desktop character](docs/features/mascot.md) is off by default and installed on demand from the Plugin Marketplace.

[Workspace](docs/screenshots/workspace.webp) · [Permissions](docs/screenshots/permission-modes.webp) · [Model routing](docs/screenshots/en-models.webp) · [All screenshots](docs/screenshots/)

</details>

## Download

Get the latest builds for macOS, Windows, Linux, Android, and iOS from [GitHub Releases](https://github.com/nomi-agents/nomi/releases/latest).

<details>
<summary>Package names, signing requirements, and installation help</summary>

| Platform              | Package                                                | Notes                                                                                                   |
| --------------------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| macOS · Apple silicon | `Nomi-<version>-arm64.dmg`                             | Drag into Applications                                                                                  |
| macOS · Intel         | `Nomi-<version>.dmg`                                   | Same                                                                                                    |
| Windows 10+ (x64)     | `Nomi-Setup-<version>.exe`                             | Needs WebView2 (usually preinstalled on Windows 10/11)                                                  |
| Linux (x64)           | `Nomi-<version>.AppImage` / `nomi_<version>_amd64.deb` | `chmod +x` the AppImage                                                                                 |
| Android (arm64)       | `Nomi-<version>-android-arm64.apk`                     | Companion app (debug-signed preview build, not on app stores); pairs with your running desktop over LAN |
| iOS (unsigned)        | `Nomi-<version>-ios-unsigned.ipa`                      | Unsigned companion IPA; requires self-signing before installing (desktop must stay on and online)       |

Installed desktop copies offer updates in-app.

> **macOS** — Open the DMG, drag Nomi to Applications, then launch it from there. If an update opens a DMG after a signing team change, quit Nomi and replace the old copy once.
>
> **Windows SmartScreen?** Once you've confirmed the installer came from this repo's Releases, choose "More info → Run anyway".

</details>

## Architecture

- **Desktop** uses React 19 and Wails v3. The UI connects to a loopback WebSocket with a one-time token. The Go core checks the caller and permissions through a [typed contract](docs/development/contract.md) and handles files, commands, and credentials.
- **[The model gateway](docs/development/gateway.md)** converts Anthropic Messages, OpenAI Responses, Chat Completions, and Gemini generateContent into a shared request format, then translates it for the provider. It converts streaming responses and tool calls back into the format the CLI expects.
- **Mobile & remote computers** use Flutter (iOS / Android) or another Nomi desktop connecting to a desktop or headless Linux `nomi-daemon`. On direct connections, the client checks the TLS public key fingerprint recorded at pairing. With a [self-hosted relay](docs/features/mobile-relay.en.md), both ends derive keys with HKDF and encrypt messages with AES-256-GCM before forwarding them through the relay; `HostMux` routes workbench procedures per `remotePolicy` while keeping local settings local.

<details>
<summary>View the desktop, mobile, and Go architecture diagram</summary>

```mermaid
flowchart LR
  subgraph View["Desktop View (React 19)"]
    Bench["Unified workbench<br/>Agent board · swarm topology · side workspace"]
    Chat["Nomi chat<br/>gateway models, local CLI, or Swarm board"]
    Mascot["Desktop character (optional)"]
  end
  subgraph Mobile["Mobile Companion (Flutter)"]
    Phone["iOS / Android App<br/>Diff · approvals · swarm · Dynamic Island"]
  end
  subgraph Core["Core (Go / nomi-daemon)"]
    Contract["Typed contract & HostMux<br/>(surfaces / remotePolicy / dangerous)"]
    MCP["Mobile Control Plane<br/>TLS + SPKI pin · mDNS · E2E relay"]
    Fleet["Agent board · memory guard"]
    Swarm["Swarm kernel<br/>shared board · git worktree · @chat handoff"]
    Agents["Agent drivers<br/>ACP · stream-json · app-server · exec"]
    Tools["Tools: files · commands · browser · MCP · skills<br/>command risk review + external-content taint"]
    Mem["Memory · knowledge base · schedule · images & video"]
    GW["Unified gateway<br/>Messages ⇄ Responses ⇄ Chat ⇄ Gemini"]
  end
  CLI["Claude Code · Codex · Gemini CLI · Grok · dsh · Kimi Code · MiniMax Code · Antigravity CLI · Cursor Agent"]
  Up["OpenAI · Anthropic · DeepSeek · GLM · Kimi · Qwen<br/>· third-party · Ollama / local models"]
  View -- "loopback WebSocket + one-time token" --> Contract
  Phone -- "LAN TLS / tunnel / self-hosted E2E relay" --> MCP
  MCP --> Contract
  Contract --> Fleet & Swarm & Agents & Tools & Mem
  Swarm --> Agents
  Fleet -- "pause / resume" --> Agents
  Agents --> CLI
  CLI -- "third-party requests" --> GW
  Tools -- "delegates subtasks" --> Agents
  Tools & Mem --> GW
  GW --> Up
```

[Architecture overview](docs/development/architecture.md) · [Mobile control plane](docs/design/mobile-control-plane.md)

</details>

## Build from source

Needs Node.js ≥ 22.12, pnpm 9 (`corepack enable`), Go (see `apps/desktop-go/go.mod`) and a cgo toolchain (plus GTK3 and WebKitGTK 4.1 dev packages on Linux). Building the companion app additionally requires Flutter (`apps/mobile/README.md`).

```bash
git clone https://github.com/nomi-agents/nomi.git && cd nomi
corepack enable && pnpm install
pnpm dev          # hot-reloads the UI, rebuilds on Go changes
pnpm test         # unit tests for the views and shared packages
(cd apps/desktop-go && go test ./...)   # Go core tests
(cd apps/mobile && flutter test)        # Mobile companion tests
```

`pnpm run doctor` checks your setup. Go details are in [apps/desktop-go](apps/desktop-go/README.md), mobile details in [apps/mobile](apps/mobile/README.md), packaging and releases in [docs/RELEASE.md](docs/RELEASE.md), and the developer guide in [docs/development](docs/development/). PRs welcome; see the conventions in [AGENTS.md](AGENTS.md) first.

## Plugin ecosystem & provider integration

Nomi uses a lean, zero-character core. Desktop characters, extra themes/visual suites, workbench extensions, and third-party model providers are distributed as standalone verified plugins under the [`nomi-agents`](https://github.com/nomi-agents) organization — install or import them in **Settings → Plugin Marketplace**:

- [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters) — official desktop character (`Nomi·诺米`) and starter templates (`.nomiplugin`, `static` / `sprite` / `rive`)
- [`nomi-agents/nomi-themes`](https://github.com/nomi-agents/nomi-themes) — workbench themes, dynamic visual suites, and starter templates (`.nomiplugin`)
- [`nomi-agents/nomi-plugins`](https://github.com/nomi-agents/nomi-plugins) — declarative model-provider plugins (zero executable code) and starter template
- [`nomi-agents/nomi-workbench`](https://github.com/nomi-agents/nomi-workbench) — workbench extensions (Spatial Canvas, Artifact Library, and more)

Relays and model platforms can also put an "Add to Nomi" button on their own site so users add them in one click:

- `nomi://provider/import`: import the endpoint and key directly, with a few lines of template; Cherry Studio's import format also works.
- `nomi://provider/connect`: web authorization (OAuth + PKCE), so the key never appears in a link.

**Both end in a confirmation dialog in Nomi, and nothing is saved until the user confirms.** Link format, authorization flow, and handling rules: [Third-party provider links](docs/integrations/provider-link.md).

## Contact

Questions and ideas go to [GitHub Issues](https://github.com/nomi-agents/nomi/issues). Scan a code in WeChat to reach the author or join the user group.

<table>
  <tr>
    <td align="center"><img src="docs/contact/qr-author-yxf.png" alt="Author WeChat · 言萧凡" width="200"><br><sub>言萧凡</sub></td>
    <td align="center"><img src="docs/contact/qr-group.png" alt="WeChat group · Nomi·诺米 user experience group" width="200"><br><sub>用户体验群</sub></td>
  </tr></table>

The group code expires before 4 Jan 2027. [Check the website for a fresh code](https://withnomi.app/#contact) or contact the author.

## Acknowledgements

- **[Sponsors](https://withnomi.app/sponsor.html)** · Thanks to [Amux AI](https://amux.ai), [RouterOne](https://routerone.ai), [许子禾](https://github.com/zihe-xu), and 初心 for funding development.
- **[PR contributor cards](https://withnomi.app/contributors.html)** · Celebrating the people who submit patches, review changes, and improve the docs.
- **[Linux.do](https://linux.do)** · Thanks to community members for testing Nomi and sharing feedback.

<details>
<summary>Open-source credits and design inspirations</summary>

<a href="https://github.com/zihe-xu"><img src="https://avatars.githubusercontent.com/u/25056086?v=4&s=96" width="48" height="48" alt="zihe-xu" /></a>

Nomi is built on Go, Wails, Flutter, React, Vite, Vercel AI SDK, MCP, whisper.cpp / llama.cpp, Rive, and other open-source projects; design credits are in [CREDITS.md](CREDITS.md).

Independently implemented with original components and design tokens, with no third-party code or assets copied. Visual and interaction concepts were inspired by the following projects (see [CREDITS.md](CREDITS.md) for full details):

- **[RMvdesi/obsidian-prism](https://github.com/RMvdesi/obsidian-prism)** (`GPL-3.0-only`) — Smoked Obsidian palettes, shallow-water context vial, damped springs, and semantic aura concepts
- **[RMvdesi/prism-periodic-console](https://github.com/RMvdesi/prism-periodic-console)** (All Rights Reserved; design inspiration only, no code or assets copied) — Periodic console & tactile keycap visual language
- **[0DNANCY/agy-claude-style](https://github.com/0DNANCY/agy-claude-style)** (`MIT`) — Foundational optical palette structure & damped-spring motion concepts
- **[ATtacK030130/antigrative-dashboard](https://github.com/ATtacK030130/antigrative-dashboard)** (`MIT`) — Cache hit rate, dual-window quota telemetry & context breakdown concepts
- **[Nwflower/dsh-claude-style](https://github.com/Nwflower/dsh-claude-style)** (`MIT` for plugin/workbench code, with additional non-MIT components; GitHub SPDX: `NOASSERTION`) — Studio editorial typography, clean composer framing, and warm surface aesthetics
- **[Microqian2th/dsh-codex-effort-slider](https://github.com/Microqian2th/dsh-codex-effort-slider)** (`MIT`) — Starfield track & hysteresis detent slider ergonomics
- **[LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider](https://github.com/LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider)** (`MIT`) — Optical capsule slider geometry, crystal auto-lock bar & luminous orb visual concept
- **[mobius/dsh-performance-slider](https://github.com/mobius/dsh-performance-slider)** (`MIT`) — Performance & reasoning tier capsule bezel interaction metaphors

</details>

## License

[MIT](LICENSE). Third-party components are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
