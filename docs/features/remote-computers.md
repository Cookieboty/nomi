# 跨机连接与无头服务器 / Remote computers & headless servers

<p align="left"><a href="#中文">中文</a> · <a href="#english">English</a></p>

---

## 中文

你可以从 Nomi 桌面端左下角的用户菜单切换到另一台 Nomi 电脑或无头 Linux 服务器（`nomi-daemon`）。切换后，对话、Agent 看板、蜂群、Git 差异、审批、Bot、任务、知识库、长期记忆、日程与用量都面向目标主机运行。

目标电脑或 `nomi-daemon` 服务器需要保持开机并联网。Nomi 不运营公共中继；跨公网连接使用你自己的通道或自托管 `mobilecp-relay`（仅转发端到端加密密文）。

### 工作方式

- **底部电脑切换**：打开左下角用户菜单，在底部「电脑」分区选择「本机」或已添加的远程主机。头像角标会显示当前连接状态（在线 / 连接中 / 离线 / 冲突）。
- **业务面板整体切换**：本机内核通过 `HostMux` 按契约策略路由请求。对话、看板、蜂群、审批、代码变更、项目与工具操作发往目标主机。
- **顶部状态条**：处于远程模式时，工作区顶部会显示当前主机名和链路类型（局域网直连 / 自建通道 / 经中继 · 端到端加密 / SSH 隧道）。目标离线时界面保持只读，并保留「立即重试」和「切回本机」按钮；切换回本机永远在本机执行，不受远端离线影响。
- **本机边界**：窗口控制、主题、语言、快捷键、桌面角色，以及设置页中标有「本机设置」的分区始终作用于本机。切到远程主机时不会把本机 `localStorage` 旧对话迁移到远端，远端供应商 API Key 也只以脱敏形式展示，原文不离开目标主机。
- **远程项目目录**：处于远程模式时，创建或编辑项目点击浏览目录，会打开目标主机上的远程文件夹选择器，而不是本机系统对话框。

### 三种连接方式

点击左下角用户菜单 → **连接另一台电脑…**，按场景选择：

#### 1. 固定连接串（`nomi-link://v1#...`，免配对）

适合自建无头服务器或长期固定连接，支持双向生成：

- **从桌面端生成 → 接入服务端**：在弹窗切到「固定连接串 → 生成连接串」，填写 `wss://relay.example.com` 和可选的中继访问口令。生成后只展示一次，按提示在目标机器导入：
  - 在另一台桌面端切到「粘贴连接串」导入；
  - 或在无头服务器通过标准输入导入：
    ```bash
    printf '%s\n' '<nomi-link://v1#...>' | ./nomi-daemon link import --stdin
    ```
  - 或写入 `0600` 文件后通过环境变量启动：
    ```bash
    NOMI_LINK_FILE=/run/secrets/nomi_link ./nomi-daemon serve
    ```
- **从无头服务器生成 → 粘贴到桌面端**：
  ```bash
  ./nomi-daemon link create --name my-laptop --relay wss://relay.example.com
  ```
  把输出的一次性连接串粘贴到桌面端「固定连接串 → 粘贴连接串」即可连接。

安全约束：连接串包含 256 位随机根密钥，两端通过 HKDF-SHA256 派生 `relayKey` 与 `deviceToken`。**请为每台主控电脑单独生成一条连接串**；多台电脑共用同一条会抢占同一个中继邮箱并触发顶部「冲突」提示。

#### 2. SSH 一键连接

适合已经能通过 SSH 登录的 Linux 开发机或 GPU 服务器：

1. 弹窗切到「SSH 一键连接」，会自动列出 `~/.ssh/config` 里的主机别名，可直接点选或手动输入。
2. 需要时勾选「同步本机中继配置到目标服务器」。
3. 点击「通过 SSH 配对并连接」。Nomi 复用本机 `ssh`（包括 `ProxyJump`、`ssh-agent` 与私钥），通过标准输入/输出调用远端 `nomi-daemon pair --stdin`，密钥不会出现在命令行参数里。
4. 配对完成后点击「立即切换」进入目标主机。

#### 3. 配对码

适合同一局域网的两台桌面端，或已开启中继并生成配对链接的桌面端：

1. 在目标电脑打开 **设置 → 实验性功能 → 允许手机连接**。
2. 复制生成的 `nomi-pair://v1#...`（或 `nomi-phone://pair#...`）配对链接，或 8 位局域网短码。
3. 在本机弹窗切到「配对码」粘贴并连接。

### 部署 Linux 无头服务端（`nomi-daemon`）

`nomi-daemon` 是独立 Go 二进制，不依赖 Wails、GTK、WebKit 或 X11。

#### 构建

```bash
cd apps/desktop-go
go build -o nomi-daemon ./cmd/nomi-daemon
```

#### 常用子命令

| 命令                                                                          | 说明                                                                                          |
| ----------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| `nomi-daemon serve`                                                           | 启动无头服务（默认子命令）；启动时一次性读取 `NOMI_LINK_FILE` 或 `NOMI_LINK` 并立即从环境清除 |
| `nomi-daemon link create [--name <label>] [--relay wss://...] [--scopes ...]` | 生成一条新的 `nomi-link://v1#...` 固定连接串（默认 scope 为 `control`）                       |
| `nomi-daemon link import --stdin` / `--link-file <0600-path>`                 | 导入固定连接串；拒绝明文 `--link` 参数，防止 `ps` 泄露密钥                                    |
| `nomi-daemon link revoke <deviceId>`                                          | 撤销指定固定连接串设备                                                                        |
| `nomi-daemon pair --stdin`                                                    | SSH 引导配对模式，从 stdin 读 JSON 并向 stdout 输出配对结果                                   |
| `nomi-daemon relay set --stdin`                                               | 从 stdin 读 `{"enabled":true,"url":"wss://...","accessSecret":"..."}` 配置中继                |
| `nomi-daemon devices list` / `revoke <id>`                                    | 查看或撤销已接入的桌面端与手机设备                                                            |
| `nomi-daemon status`                                                          | 查看服务运行状态与设备摘要                                                                    |

#### 无头加密钥匙串（`~/.config/Nomi/keyring/`）

无桌面环境时，密钥存放在 AES-256-GCM 加密的 `keyring.enc`（权限 `0600`）中，主密钥优先读取 `systemd` 提供的 `$CREDENTIALS_DIRECTORY/nomi-master-key`，否则读取同目录 `master.key`（权限 `0600`）。Unix 下权限宽于 `0600` 或属主不匹配时拒绝启动。

`systemd` 单元示例：

```ini
[Unit]
Description=Nomi Headless Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=nomi
ExecStart=/usr/local/bin/nomi-daemon serve
LoadCredential=nomi-master-key:/etc/nomi/master.key
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

> 若使用 `NOMI_LINK_FILE` 启动，也可加 `LoadCredential=nomi_link:/etc/nomi/nomi_link` 并设置 `Environment=NOMI_LINK_FILE=%d/nomi_link`。`nomi-daemon` 在读取后会立刻清除 `NOMI_LINK*`，不会透传给 CLI 子进程或终端。

#### 复用自建中继

跨公网连接直接复用同一套 `mobilecp-relay` 服务，无需升级或修改中继程序；部署方式见 [自建手机中继](mobile-relay.md)。超过 256 KiB 的载荷（如大型 Git Diff 与图片）会在端到端加密后自动分片传输。

### 常见问题

| 现象                         | 处理方式                                                                                           |
| ---------------------------- | -------------------------------------------------------------------------------------------------- |
| 顶部显示「离线」             | 检查目标电脑是否休眠、中继是否在线；界面保持只读，可点「立即重试」或随时「切回本机」。             |
| 顶部显示「冲突」             | 两台主控电脑共用了同一条 `nomi-link://v1`；为每台主控电脑各生成一条新连接串并撤销旧设备。          |
| `keyring` 权限错误拒绝启动   | 执行 `chmod 600 ~/.config/Nomi/keyring/master.key ~/.config/Nomi/keyring/keyring.enc` 并核对属主。 |
| SSH 提示找不到 `nomi-daemon` | 确认 `nomi-daemon` 已安装到目标服务器 `PATH` 中（如 `/usr/local/bin/nomi-daemon`）。               |

---

## English

You can switch Nomi Desktop to another Nomi computer or a headless Linux server (`nomi-daemon`) from the bottom-left user menu. Conversations, the Agent Board, Swarm, Git diffs, approvals, Bots, tasks, the knowledge base, long-term memory, schedules, and usage all operate against the selected host.

The target computer or `nomi-daemon` server must stay powered on and online. Nomi operates no public relay; off-LAN connections use your own tunnel or a self-hosted `mobilecp-relay` binary that forwards only end-to-end encrypted ciphertext.

### How it works

- **Bottom computer switcher**: Open the bottom-left user menu and choose **Local** or a paired remote computer under **Computers**. The avatar dot reflects live status (online / connecting / offline / conflict).
- **Full workbench routing**: The local core routes contract procedures through `HostMux` based on each procedure's remote policy. Chats, the board, swarms, approvals, diffs, projects, and tools execute on the target host.
- **Top status banner**: While viewing a remote host, a banner shows the host name and transport (Direct LAN / Tunnel / Via relay · E2EE / SSH tunnel). If the target goes offline, the view stays read-only with **Retry now** and **Back to local** buttons. Switching back to Local always runs locally.
- **Local boundary**: Window controls, themes, language, shortcuts, the desktop character, and settings sections marked **Local setting** always stay on your local computer. Switching to a remote host never migrates local `localStorage` chat history onto the remote machine, and raw provider API keys remain masked on the remote host.
- **Remote project folders**: When adding folders to a project on a remote host, Nomi opens the remote directory browser on the target host instead of your local file picker.

### Three ways to connect

Open the bottom-left user menu → **Connect another computer…**:

#### 1. Static connection link (`nomi-link://v1#...`, pairing-free)

Best for headless servers and long-lived connections. Links can be generated from either side:

- **Generate on desktop → import on server**: Open **Static link → Create link**, enter `wss://relay.example.com` and an optional relay access secret. The link is shown once:
  - Paste it into another desktop under **Static link → Paste link**;
  - Or import it over stdin on a headless server:
    ```bash
    printf '%s\n' '<nomi-link://v1#...>' | ./nomi-daemon link import --stdin
    ```
  - Or pass a `0600` file on startup:
    ```bash
    NOMI_LINK_FILE=/run/secrets/nomi_link ./nomi-daemon serve
    ```
- **Generate on server → paste on desktop**:
  ```bash
  ./nomi-daemon link create --name my-laptop --relay wss://relay.example.com
  ```
  Paste the printed one-time link into **Static link → Paste link** on desktop.

Security note: each link carries a 256-bit random root key that derives `relayKey` and `deviceToken` via HKDF-SHA256. **Create one dedicated link per controller computer.** Reusing the same link on two controllers causes mailbox contention and triggers a **Conflict** banner.

#### 2. One-click SSH bootstrap

Best for Linux dev boxes or GPU servers you can already reach over SSH:

1. Switch to **SSH bootstrap**. Hosts from `~/.ssh/config` appear for quick selection, or enter a host manually.
2. Optionally check **Sync local relay settings to the target server**.
3. Click **Pair via SSH & connect**. Nomi reuses your system `ssh` (including `ProxyJump`, `ssh-agent`, and keys) and runs `nomi-daemon pair --stdin` over stdin/stdout so no secrets appear in process arguments.
4. Click **Switch now** when pairing completes.

#### 3. Pairing code

Best for two desktops on the same LAN, or a desktop with relay enabled:

1. On the target desktop, enable **Settings → Experimental features → Allow phone connections**.
2. Copy the generated `nomi-pair://v1#...` (or `nomi-phone://pair#...`) link or 8-character LAN short code.
3. Paste it into the **Pairing code** tab and connect.

### Deploying the headless Linux server (`nomi-daemon`)

`nomi-daemon` is a standalone Go binary with no Wails, GTK, WebKit, or X11 dependency.

#### Build

```bash
cd apps/desktop-go
go build -o nomi-daemon ./cmd/nomi-daemon
```

#### Subcommands

| Command                                                                       | Description                                                                                            |
| ----------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `nomi-daemon serve`                                                           | Start the headless server (default); reads `NOMI_LINK_FILE` or `NOMI_LINK` once and scrubs it from env |
| `nomi-daemon link create [--name <label>] [--relay wss://...] [--scopes ...]` | Create a new `nomi-link://v1#...` static link (default scope: `control`)                               |
| `nomi-daemon link import --stdin` / `--link-file <0600-path>`                 | Import a static link; plaintext `--link` argv is rejected to avoid exposing keys in process listings   |
| `nomi-daemon link revoke <deviceId>`                                          | Revoke a static-link device                                                                            |
| `nomi-daemon pair --stdin`                                                    | SSH bootstrap mode: reads JSON from stdin and writes the pairing response to stdout                    |
| `nomi-daemon relay set --stdin`                                               | Configure relay from stdin JSON: `{"enabled":true,"url":"wss://...","accessSecret":"..."}`             |
| `nomi-daemon devices list` / `revoke <id>`                                    | List or revoke paired desktop and mobile devices                                                       |
| `nomi-daemon status`                                                          | Print daemon status and device summary                                                                 |

#### Headless encrypted keyring (`~/.config/Nomi/keyring/`)

Without an OS desktop keyring, secrets are stored in AES-256-GCM `keyring.enc` (`0600`), unlocked by systemd's `$CREDENTIALS_DIRECTORY/nomi-master-key` or `master.key` (`0600`). On Unix, `nomi-daemon` refuses to start if file permissions are wider than `0600` or the owner mismatches.

Example `systemd` unit:

```ini
[Unit]
Description=Nomi Headless Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=nomi
ExecStart=/usr/local/bin/nomi-daemon serve
LoadCredential=nomi-master-key:/etc/nomi/master.key
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

> To bootstrap with a static link, add `LoadCredential=nomi_link:/etc/nomi/nomi_link` and `Environment=NOMI_LINK_FILE=%d/nomi_link`. `nomi-daemon` removes `NOMI_LINK*` immediately after reading so child CLI processes and terminals never inherit it.

#### Reuse the self-hosted relay

Cross-network desktop and `nomi-daemon` connections reuse the exact same `mobilecp-relay` binary with zero changes. See [Host your own relay](mobile-relay.en.md). Payloads larger than 256 KiB (such as large Git diffs and images) are chunked automatically inside the end-to-end encrypted tunnel.

### Troubleshooting

| Symptom                         | Fix                                                                                                     |
| ------------------------------- | ------------------------------------------------------------------------------------------------------- |
| Banner shows **Offline**        | Confirm the target host is awake and the relay is reachable; use **Retry now** or **Back to local**.    |
| Banner shows **Conflict**       | Two controllers share one `nomi-link://v1` link; create a separate link for each controller and revoke. |
| Keyring permission startup fail | Run `chmod 600 ~/.config/Nomi/keyring/master.key ~/.config/Nomi/keyring/keyring.enc` and check owner.   |
| SSH cannot find `nomi-daemon`   | Place `nomi-daemon` in the remote `PATH` (for example `/usr/local/bin/nomi-daemon`).                    |
