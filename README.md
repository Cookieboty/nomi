<p align="center"><img src="docs/brand/nomi-wordmark.svg" alt="Nomi·诺米" width="320"></p>

<h1 align="center">Nomi·诺米</h1>

<p align="center">
  <a href="https://withnomi.app"><b>withnomi.app</b></a> · local-first agent workbench<br>
  <b>让每一种 AI 能力，都为你所用。</b><br>
  Every AI capability, working for you.
</p>

<p align="center">
  Nomi·诺米, also called withnomi, is a local-first Nomi agent workbench. The official site is <a href="https://withnomi.app">https://withnomi.app</a> — not an AI companion, and not nomi.ai, withnomi.com, withnomi.io, or app.withnomi.ai. Source: <a href="https://github.com/Cookieboty/nomi">github.com/Cookieboty/nomi</a>.<br>
  Run Claude Code, Codex, Gemini CLI, and Antigravity CLI in parallel on one Agent Board, switch a thread into a <b>decentralized agent swarm</b> with isolated Git worktrees and peer reviews, or steer it from the <b>native iOS / Android app</b>.<br>
  Connect models once — official, third-party, or local — via a local 4-protocol gateway. No Nomi cloud account, no edits to your CLIs' global configs. The desktop character is optional.
</p>

<p align="center">macOS · Windows · Linux · iOS / Android Companion　|　Go + Wails core, ~25 MB desktop installer　|　MIT</p>

<p align="center">
  <a href="https://github.com/Cookieboty/nomi/stargazers"><img src="https://img.shields.io/github/stars/Cookieboty/nomi?style=flat&logo=github" alt="GitHub stars"></a>
  <a href="https://github.com/Cookieboty/nomi/releases"><img src="https://img.shields.io/endpoint?url=https%3A%2F%2Fraw.githubusercontent.com%2FCookieboty%2Fnomi%2Fbadges%2Fdownloads.json&style=flat" alt="Downloads"></a>
  <a href="https://github.com/Cookieboty/nomi/releases/latest"><img src="https://img.shields.io/github/v/release/Cookieboty/nomi?style=flat" alt="Latest release"></a>
  <a href="https://github.com/Cookieboty/nomi/commits/main"><img src="https://img.shields.io/github/last-commit/Cookieboty/nomi?style=flat" alt="Last commit"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/Cookieboty/nomi?style=flat" alt="License: MIT"></a>
</p>

<p align="center">
  <a href="https://github.com/Cookieboty/nomi/releases/latest">Download</a> ·
  <a href="https://withnomi.app">Website</a> ·
  <a href="docs/README.md">Docs</a> ·
  <a href="docs/development/architecture.md">Architecture</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

<p align="center"><b>English</b> · <a href="README.zh-CN.md">简体中文</a></p>

<p align="center">
  <img src="docs/screenshots/agent-board.webp" alt="Agent board: who is working, how far along, and what they use" width="49%">
  <img src="docs/screenshots/swarm-topology.webp" alt="Swarm topology: multi-Nomi clusters, peer handoffs, and trace hops" width="49%">
</p>

## What the workbench holds

| Capability | In Nomi                                                                                                                                                                                                                                    |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Agents** | Eight built-in CLIs — Claude Code, Codex, Gemini CLI, Grok, dsh, Kimi Code, MiniMax Code, and Antigravity CLI (with in-app Google sign-in) — in parallel; pick a local CLI right inside main chat or resume CLI history on the board       |
| **Swarm**  | Switch any thread between **Orchestra** and **Swarm**: up to 6 named agents work in isolated Git worktrees, peer-review on a shared board via `@member`, consult or hand off across conversations via `@chat`, and merge back in one click |
| **Mobile** | Native Flutter iOS / Android companion app as a second screen for your computer: LAN-first TLS + SPKI-pinned direct connect, self-hosted E2E relay fallback, line-by-line Git diffs, granular approvals, swarm control, and Dynamic Island |
| **Models** | Official APIs, third-party relays, or local models (llama.cpp / Ollama): connect once, and all built-in agents and Nomi share the local 4-protocol gateway without editing any CLI's global config                                         |
| **Tools**  | Multi-tab side workspace (Diff & Git, project files, split-pane terminal, run traces, embedded browser), MCP servers, `SKILL.md` skills, command risk review with external-content taint guard, and an audit log                           |
| **Nomi**   | An agent itself: long-term memory, cited folder knowledge base, image generation and asset library, scheduled and continuous tasks, voice and reminders, and an optional desktop character (off by default)                                |

Everything stays on your machine in one **unified workbench** — and extends naturally to your phone when you step away from your desk.

## Nomi vs. traditional bots & scattered terminals

| Area                      | Traditional Bots (IM / ChatOps / Cloud Bots)                                     | Scattered Terminal CLIs                                               | Nomi (Workbench + Swarm + Mobile)                                                                               |
| ------------------------- | -------------------------------------------------------------------------------- | --------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| **Collaboration model**   | Single linear bot; you copy-paste context between threads and tools              | Independent terminal tabs; manual context syncing across windows      | **Orchestra ⇄ Swarm**: isolated Git worktree coding, `@member` peer review on a shared board, `@chat` handoffs  |
| **Multi-CLI & models**    | Usually tied to one backend or vendor-hosted config                              | Global `~/.claude` / `~/.codex` dotfiles collide across providers     | 8 built-in CLIs share one local 4-protocol gateway (`Messages ⇄ Responses ⇄ Chat ⇄ Gemini`); zero dotfile edits |
| **Mobile & remote reach** | Trapped in IM message streams (Slack / Telegram / Lark) with no diff or board UI | Lost as soon as you leave your desk                                   | **Native Flutter App**: live Git diffs, granular tool/plan approvals, swarm controls, voice input, Live Updates |
| **Code review & tools**   | Code snippets pasted as plain text; hard to verify full workspace changes        | Scrolling through raw terminal logs and manual `git diff`             | On-demand multi-tab side workspace: Diff & Git, project tree, split terminal, trace graph, embedded browser     |
| **Privacy & security**    | Prompts, diffs, and tokens pass through third-party IM or cloud bot servers      | Full host-user access exposes `~/.ssh`, cloud credentials, and `.env` | **0 cloud account**: macOS system sandbox, taint guard on web/MCP reads, OS keychain, SPKI-pinned phone pairing |
| **Concurrency control**   | Long runs act like a black box; hard to inspect CPU/RAM or interrupt cleanly     | Hard to spot which tab is stuck or waiting for confirmation           | Agent Board pins waiting approvals first, tracks CPU/RAM, and auto-pauses/resumes under low-memory pressure     |
| **Footprint & setup**     | Requires registering IM bot apps, webhooks, or renting cloud relay servers       | Multiple Electron editors consuming gigabytes of RAM                  | **~25 MB** Go + Wails desktop installer; scan QR in LAN to pair your phone; MIT open source                     |

## Why Nomi

### 1. Decentralized agent swarm (`Orchestra ⇄ Swarm`)

Switch any conversation between **Orchestra** (single coordinator dispatching subtasks) and **Swarm** (peer-to-peer multi-agent collaboration) right from the composer or let Nomi propose a swarm card when a task splits cleanly across roles.

- **Isolated worktrees + shared board**: Code-writing members (`@coder`, `@ui-dev`) run in separate Git worktrees to avoid file conflicts while read-only reviewers (`@reviewer`) inspect changes in place. Members coordinate directly on the **Swarm Board** via `@member` (`brief`, `handoff`, `review`, `question`, `decision`) with automatic review-round limits.
- **Cross-conversation `@chat` collaboration**: Mark specialized conversations (e.g., QA regression or security audit) as **Joinable** with a role prompt. Any swarm can `@chat` for read-only **consults** or **handoffs** (up to a 3-hop guard), waking idle sessions automatically and batching busy ones.
- **Visual topology, traces & one-click merge**: Inspect multi-Nomi collaboration graphs and hop timelines from **Agent Board → Swarm topology** or the conversation's **Swarm Board Drawer**, check overlapping-file warnings across active swarms, and merge worktree edits back into your workspace in one click.

<p align="center">
  <img src="docs/screenshots/swarm-topology.webp" alt="Agent Board Swarm Topology and trace hops" width="49%">
  <img src="docs/screenshots/swarm-board.webp" alt="Conversation Swarm Board Drawer with worktree isolation and peer reviews" width="49%">
</p>

→ [Swarm & coding agents](docs/features/coding-agents.md) · [Agent board](docs/development/agent-board.md)

### 2. Native mobile companion (your computer's second screen)

The Flutter iOS / Android app (`apps/mobile`) acts as a second screen and remote control for your desktop workbench. **Sessions, files, tools, and CLI logins stay on your computer** (which must remain powered on and online).

- **LAN-first, zero cloud relay required**: Scan a QR code or confirm a short pairing code over your local network. Connections use computer-signed TLS with **SPKI public-key pinning**, one-time pairing tokens stored in iOS Keychain / Android Keystore, and automatic **mDNS** discovery when your computer's LAN IP changes.
- **Outside the LAN on your own terms**: Nomi automatically falls back across your saved address → mDNS → your own tunnel (**Tailscale**, **Headscale**, **WireGuard**, **Cloudflare Tunnel**, or **frp**) → an optional **self-hosted E2E-encrypted relay** (HKDF + AES-256-GCM; off by default, Nomi operates no public relay).
- **Desktop parity in your pocket**: Browse sessions with 4-state filters (`All` / `Running` / `Needs approval` / `Done`), inspect branch **Git diffs** line by line, grant granular approvals (`Allow once`, `Allow for session`, plan acceptance, or `Reject with feedback`), steer swarms and view topology hops, send images, dictate via native speech or desktop `voice.transcribe`, and approve pending actions directly from **iOS Dynamic Island / Live Activities** or **Android API 36 Live Updates**.
- **Silent optional notifications**: Connect your own **ntfy** server for fixed, content-free alerts (`"An action awaits approval"` / `"A turn completed"`) without exposing titles, prompts, or hostnames. (APNs / FCM is not implemented.)

<p align="center">
  <img src="docs/screenshots/mobile-showcase.webp" alt="Nomi native mobile app: sessions list with Dynamic Island, diff review and approval, and swarm topology" width="92%">
</p>

→ [Mobile control plane design](docs/design/mobile-control-plane.md) · [Remote reachability](docs/features/mobile-control-reachability.md) · [Acceptance status](docs/features/mobile-control-acceptance-gaps.md)

### 3. One board & tabbed side workspace

Nomi uses a **single unified sidebar** (conversations, tasks, Agent Board, and assets) and reveals agent entry points automatically whenever local CLIs are detected — no manual mode switch needed.

- **Agent Board**: Gathers Nomi chats and background runs, dispatched agents, local agent sessions, and sessions you started yourself in a terminal or IDE (read-only). Each card shows status, project directory, memory, and CPU, with anything waiting on approval sorted first.
- **Memory guard**: When memory runs low it pauses agents Nomi dispatched and resumes them where they stopped once pressure clears; pause or resume manually any time, with a live load indicator in the title bar.
- **Tabbed side workspace**: Opens beside any conversation on demand for **Changes & Git** (review diff, commit, undo), **Project files** (drag into the composer for `@path`), **Split-pane terminal**, **Run traces** (graph, timeline, thinking, model audit), **Embedded browser**, and **Side chat**.
- **Eight built-in CLIs + plugin ACP**: Claude Code, Codex, Gemini CLI, Grok, dsh, Kimi Code, MiniMax Code, and Antigravity CLI (with in-app Google sign-in), connected through four session drivers (`ACP`, `stream-json`, `Codex app-server`, `exec`). Additional custom ACP agents can join through the plugin layer (external ACP agents do not route through the gateway or official accounts).

→ [Agents](docs/features/coding-agents.md) · [Agent integration](docs/development/coding-agents.md)

### 4. Connect a model once

Configure a provider once under **Settings → Models & Agents** (pick a preset or enter a Base URL and paste a key) for official APIs, third-party relays, or local models — or select an already-installed official CLI directly per conversation inside main chat without adding a provider first (switching CLIs mid-thread and switching back restores the prior CLI session with incremental updates).

- The local unified gateway detects and translates between **Anthropic Messages / OpenAI Responses / OpenAI Chat Completions / Gemini generateContent**. Streaming, tool calls, reasoning, images, and context compaction work end-to-end, so a third-party model runs cleanly inside Claude Code or Codex.
- Dropped connections retry on the same key automatically; **cross-provider circuit-breaker fallback is off by default** and can be enabled per provider card to fail over only to another provider serving the **same model**.
- Third-party routing applies strictly to processes Nomi launches. It never edits any CLI's global config or touches official sign-ins, and Nomi requires no cloud account.

→ [Unified gateway design](docs/development/gateway.md) · [Third-party providers](docs/features/providers.md)

### 5. Local-first, explicit security boundaries

Chats, memory, and the knowledge base stay on your machine by default. Use each CLI's official sign-in, your own API keys, or local models only.

- On macOS, agents run in a **system sandbox** (on by default): it blocks reads of SSH and Git credentials, cloud credentials, browser data, and `.env` files, and limits writes to the project directory; when blocked, allow for the current session or "always" (this project only) directly in chat. Working directories must be registered project folders, and agents do not inherit tokens or keys from your shell environment.
- Before a command runs, a helper model classifies its risk: low risk executes, high risk prompts you, and **once a turn reads external content (web pages, MCP outputs, skill files), medium-risk commands prompt you too**, blocking prompt-injection command execution.
- Secrets are redacted before reaching third-party models, and API keys are stored in the OS keychain.

→ [Privacy and security](docs/features/privacy-security.md) · [Local protection for agents](docs/features/coding-agents.md#本机保护)

### 6. Nomi is an agent too

Nomi reads and writes files, runs commands, operates an embedded browser, invokes MCP servers and skills, stores long-term memory, answers questions over your folders with clickable citations, generates and edits images, and manages reminders.

- For implementation work, it delegates subtasks to agents or spins up a swarm beside the main conversation, where you can interject, stop, or continue another turn while results return to the main thread.
- Tools load on demand: casual chat sends roughly 2K tokens of tool definitions, expanding only when the conversation needs them.

→ [Chat](docs/features/chat.md) · [Memory](docs/features/memory.md) · [Knowledge base](docs/features/knowledge-base.md)

### 7. Optional desktop character · lightweight Go core (~25 MB)

The desktop character is not required to use Nomi and is **off by default**. Keep it running in a small transparent window with expressions, gestures, and lip sync — or close it while the rest of the workbench stays unchanged.

Built on a Go core + [Wails v3](https://v3.wails.io) with no bundled Chromium: on macOS (Apple silicon), the DMG installer is about 24.5 MB and about 49 MiB installed.

→ [Desktop character](docs/features/mascot.md) · [Voice](docs/features/voice.md)

## Architecture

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
  subgraph Core["Core (Go)"]
    Contract["Typed contract<br/>(surfaces / dangerous checks)"]
    MCP["Mobile Control Plane<br/>TLS + SPKI pin · mDNS · E2E relay"]
    Fleet["Agent board · memory guard"]
    Swarm["Swarm kernel<br/>shared board · git worktree · @chat handoff"]
    Agents["Agent drivers<br/>ACP · stream-json · app-server · exec"]
    Tools["Tools: files · commands · browser · MCP · skills<br/>command risk review + external-content taint"]
    Mem["Memory · knowledge base · schedule · images"]
    GW["Unified gateway<br/>Messages ⇄ Responses ⇄ Chat ⇄ Gemini"]
  end
  CLI["Claude Code · Codex · Gemini CLI · Grok · dsh · Kimi Code · MiniMax Code · Antigravity CLI"]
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

The desktop view talks to the Go core exclusively through one typed contract instead of ad-hoc IPC channels, and the mobile companion connects through the hardened `mobilecp.v1` control plane with SPKI pinning. See [Architecture](docs/development/architecture.md), [the app contract](docs/development/contract.md), and [Mobile control plane](docs/design/mobile-control-plane.md).

## Features at a glance

**Unified workbench & Swarm**

- **Agent board & Swarm topology**: See who is working, how far along they are, and CPU/RAM per session; switch between card view and multi-Nomi swarm topology with hop traces; automatic low-memory pause/resume
- **Swarm collaboration**: Up to 6 named agents per swarm with Git `worktree` isolation, shared message board with `@member` peer reviews, cross-conversation `@chat` consults/handoffs, file-overlap alerts, and one-click merge
- **Agents**: Eight built-in CLIs (including Antigravity CLI with in-app Google sign-in), parallel sessions, tabbed side workspace (Diff & Git, project files, split terminal, run traces, embedded browser, side chat), permission modes, and macOS system sandbox
- **Tasks**: Continuous and scheduled tasks, executed by Nomi or an agent

**Mobile companion**

- **LAN-first control plane**: QR / short-code pairing, SPKI certificate pinning, mDNS rediscovery, custom tunnel advertised address, optional self-hosted E2E relay (HKDF + AES-256-GCM), and silent ntfy push alerts
- **Full review & steering**: Live Git diff sheets, granular tool/plan approvals, swarm board participation, image upload, voice transcription, iOS Dynamic Island & Android API 36 Live Updates

**Models & tools**

- **Models & Agents**: Five-tab settings (`Task & Cost Routing`, `Agents`, `Third-Party Providers`, `Local Models`, `Monitor & sessions`); presets for OpenAI, Anthropic, DeepSeek, Kimi, Zhipu, Qwen, Doubao, Ollama, and more; multi-key rotation, opt-in cross-provider fallback (off by default), and per-request usage/cost accounting
- **Local models**: One-click open-source models (llama.cpp) or Ollama management; run purely local or restrict file-reading chats to local models
- **MCP and skills**: Manage MCP servers and `SKILL.md` skills visually or import from other tools, with audit logging on tool calls
- **Third-party provider links**: Relays and model platforms can offer an "Add to Nomi" link; see [Third-party provider integration](#third-party-provider-integration) below

**Nomi**

- **Chat & Knowledge**: Read/write files, run commands, drive the embedded browser, pick an installed official CLI per thread, query local folders with clickable citations, and export long-term memory
- **Images, voice & optional character**: Generate and edit images in the asset library; local whisper.cpp or cloud speech input, read-aloud replies, reminders, quiet hours, and optional 2D/Rive desktop character

<table>
  <tr>
    <td align="center" width="33%"><img src="docs/screenshots/workspace.webp" alt="Unified workspace with Diff, files, terminal, traces, and browser"><br><sub>Side workspace & Diff</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/permission-modes.webp" alt="Agents and permission modes"><br><sub>Agents & permissions</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/settings-providers.webp" alt="Settings: Models & Agents"><br><sub>Models & Agents</sub></td>
  </tr>
  <tr>
    <td align="center" width="33%"><img src="docs/screenshots/mobile-sessions.webp" alt="Mobile sessions list with Dynamic Island"><br><sub>Mobile · Sessions & Live Island</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/mobile-chat.webp" alt="Mobile chat with code highlight and granular approval"><br><sub>Mobile · Diff & Approval</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/mobile-swarm.webp" alt="Mobile Agent Board and Swarm topology"><br><sub>Mobile · Swarm Topology</sub></td>
  </tr>
</table>

More screenshots in [docs/screenshots](docs/screenshots/).

## Download

From [GitHub Releases](https://github.com/Cookieboty/nomi/releases/latest):

| Platform              | Package                                                | Notes                                                                                                   |
| --------------------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| macOS · Apple silicon | `Nomi-<version>-arm64.dmg`                             | Drag into Applications                                                                                  |
| macOS · Intel         | `Nomi-<version>.dmg`                                   | Same                                                                                                    |
| Windows 10+ (x64)     | `Nomi-Setup-<version>.exe`                             | Needs WebView2 (usually preinstalled on Windows 10/11)                                                  |
| Linux (x64)           | `Nomi-<version>.AppImage` / `nomi_<version>_amd64.deb` | `chmod +x` the AppImage                                                                                 |
| Android (arm64)       | `Nomi-<version>-android-arm64.apk`                     | Companion app (debug-signed preview build, not on app stores); pairs with your running desktop over LAN |
| iOS (unsigned)        | `Nomi-<version>-ios-unsigned.ipa`                      | Unsigned companion IPA; requires self-signing before installing (desktop must stay on and online)       |

Installed desktop copies offer updates in-app.

> **macOS says the app is damaged?** The app is signed but not notarized yet. After moving it to Applications, run:
>
> ```bash
> sudo xattr -dr com.apple.quarantine /Applications/Nomi.app
> ```
>
> **Windows SmartScreen?** Once you've confirmed the installer came from this repo's Releases, choose "More info → Run anyway".

## Get started in 3 minutes

1. Open Nomi on desktop and finish onboarding (language and appearance, AI setup, personalization). The desktop character is off by default.
2. Pick an installed local CLI (Claude Code, Codex, Gemini CLI, or Antigravity CLI) right in main chat and choose a project folder — or toggle **Orchestra → Swarm** in the composer to split work across isolated Git worktrees with peer reviews.
3. Open **Settings → Models & Agents** to configure task & cost routing, manage CLI installations and official accounts, add a third-party provider key, or download a local model (llama.cpp / Ollama).
4. Optional mobile pairing: enable **Allow phone connections** under **Settings → Privacy & Permissions → Phone** and scan the QR code with the Nomi mobile app on the same Wi-Fi.
5. Hand work to Nomi: `Ctrl/⌘+N` for a new chat, `Ctrl/⌘+K` for the command palette, and expand the tabbed side workspace whenever you want Diff & Git, project files, a split terminal, run traces, or the embedded browser.

More detail in [Getting started](docs/getting-started.md).

## Build from source

Needs Node.js ≥ 22.12, pnpm 9 (`corepack enable`), Go (see `apps/desktop-go/go.mod`) and a cgo toolchain (plus GTK3 and WebKitGTK 4.1 dev packages on Linux). Building the companion app additionally requires Flutter (`apps/mobile/README.md`).

```bash
git clone https://github.com/Cookieboty/nomi.git && cd nomi
corepack enable && pnpm install
pnpm dev          # hot-reloads the UI, rebuilds on Go changes
pnpm test         # unit tests for the views and shared packages
(cd apps/desktop-go && go test ./...)   # Go core tests
(cd apps/mobile && flutter test)        # Mobile companion tests
```

`pnpm run doctor` checks your setup. Go details are in [apps/desktop-go](apps/desktop-go/README.md), mobile details in [apps/mobile](apps/mobile/README.md), packaging and releases in [docs/RELEASE.md](docs/RELEASE.md), and the developer guide in [docs/development](docs/development/). PRs welcome; see the conventions in [AGENTS.md](AGENTS.md) first.

## Third-party provider integration

Relays and model platforms can put an "Add to Nomi" button on their own site so users add them in one click:

- `nomi://provider/import`: import the endpoint and key directly, with a few lines of template; Cherry Studio's import format also works.
- `nomi://provider/connect`: web authorization (OAuth + PKCE), so the key never appears in a link.

**Both end in a confirmation dialog in Nomi, and nothing is saved until the user confirms.** Link format, authorization flow, and handling rules: [Third-party provider links](docs/integrations/provider-link.md).

## Contact

Questions and ideas go to [GitHub Issues](https://github.com/Cookieboty/nomi/issues). To reach the authors on WeChat, or to join the Nomi·诺米 user experience group:

<table>
  <tr>
    <td align="center"><img src="docs/contact/qr-author-yxf.png" alt="Author WeChat · 言萧凡" width="160"><br><sub>言萧凡</sub></td>
    <td align="center"><img src="docs/contact/qr-author.png" alt="Author WeChat · Tomo" width="160"><br><sub>Tomo</sub></td>
    <td align="center"><img src="docs/contact/qr-group.png" alt="WeChat group · Nomi·诺米 user experience group" width="160"><br><sub>用户体验群</sub></td>
  </tr>
</table>

The group QR is valid for 7 days (before 13 Dec 2026); if it has expired, add the author instead.

## Acknowledgements

- **Sponsors**: [Amux AI](https://amux.ai) and [@zihe-xu](https://github.com/zihe-xu) sponsor Nomi's development.
- **Community**: [Linux.do](https://linux.do), whose members have shared a great deal of feedback and ideas.

<a href="https://github.com/zihe-xu"><img src="https://avatars.githubusercontent.com/u/25056086?v=4&s=96" width="48" height="48" alt="zihe-xu" /></a>

Nomi is built on Go, Wails, Flutter, React, Vite, Vercel AI SDK, MCP, whisper.cpp / llama.cpp, Rive, and other open-source projects; design credits are in [CREDITS.md](CREDITS.md).

### Open-source credits & design inspirations

Independently implemented with original components and design tokens, with no third-party code or assets copied. Visual and interaction concepts were inspired by the following projects (see [CREDITS.md](CREDITS.md) for full details):

- **[RMvdesi/obsidian-prism](https://github.com/RMvdesi/obsidian-prism)** (`GPL-3.0-only`) — Smoked Obsidian palettes, shallow-water context vial, damped springs, and semantic aura concepts
- **[RMvdesi/prism-periodic-console](https://github.com/RMvdesi/prism-periodic-console)** (All Rights Reserved; design inspiration only, no code or assets copied) — Periodic console & tactile keycap visual language
- **[0DNANCY/agy-claude-style](https://github.com/0DNANCY/agy-claude-style)** (`MIT`) — Foundational optical palette structure & damped-spring motion concepts
- **[ATtacK030130/antigrative-dashboard](https://github.com/ATtacK030130/antigrative-dashboard)** (`MIT`) — Cache hit rate, dual-window quota telemetry & context breakdown concepts
- **[Nwflower/dsh-claude-style](https://github.com/Nwflower/dsh-claude-style)** (`MIT` for plugin/workbench code, with additional non-MIT components; GitHub SPDX: `NOASSERTION`) — Studio editorial typography, clean composer framing, and warm surface aesthetics
- **[Microqian2th/dsh-codex-effort-slider](https://github.com/Microqian2th/dsh-codex-effort-slider)** (`MIT`) — Starfield track & hysteresis detent slider ergonomics
- **[LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider](https://github.com/LLYSH-HANNARI/antigravity-Codex-Claude-effort-slider)** (`MIT`) — Optical capsule slider geometry, crystal auto-lock bar & luminous orb visual concept
- **[mobius/dsh-performance-slider](https://github.com/mobius/dsh-performance-slider)** (`MIT`) — Performance & reasoning tier capsule bezel interaction metaphors

## License

[MIT](LICENSE). Third-party components are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
