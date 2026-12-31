# 跨机中继与远程桌面切换架构设计

状态：Phase 0–2 核心已落地（v2.6.16）；多窗口独立主机绑定、SSH Tunnel 自动选路与供应商单次推送留作后续扩展。本文档定义 Nomi Desktop 通过自托管端到端加密中继连接另一台电脑或无头 Linux 服务器（`cmd/nomi-daemon`），并在侧栏左下角用户区域（`UserMenu`）切换主机、让所有业务内容面板无缝切换为目标电脑的完整架构。

核心协议、加密原语、中继服务端与多路径回退模型直接继承并复用 [手机控制面（mobile-control-plane.md）](./mobile-control-plane.md)；本文档仅描述桌面主控端、无头守护进程、契约路由代理、帧分片、SSH/CLI/GUI 配对与前端零串台切换的增量设计。

## 1. 背景、目标与非目标

### 1.1 核心产品体验

用户期望在 Nomi Desktop 侧栏左下角用户区域（[`packages/ai-chat/src/components/UserMenu/index.tsx`](../../packages/ai-chat/src/components/UserMenu/index.tsx)，`variant="footer"`、`placement="top"`）底部直接切换当前连接的电脑：

- 默认显示并操作**本机电脑**（维持现有行为，零配置、零额外开销）；
- 点开向上弹出的控制中心，在最底部「电脑」分区选择已配对的远程电脑（另一台 Nomi Desktop 或无头 Linux 服务器上的 `nomi-daemon`）；
- 切换完成后，**所有业务内容面板**——侧栏会话、对话流、审批卡、Diff 审查、侧边终端、Agents 看板（Fleet）、蜂群（Swarm）、持续任务（Tasks）、Bots、共享黑板、知识库、长期记忆、日程、今日消耗与订阅额度——无缝切换为目标电脑的实时数据与交互。

### 1.2 设计原则与继承关系

- **完全复用现有中继底座**：100% 复用 [`apps/desktop-go/cmd/mobilecp-relay`](../../apps/desktop-go/cmd/mobilecp-relay/README.md)、[`internal/mobilecprelay`](../../apps/desktop-go/internal/mobilecprelay/mobilecprelay.go)、[`internal/core/app/mobilecp/relaycrypto`](../../apps/desktop-go/internal/core/app/mobilecp/relaycrypto/relaycrypto.go) 与 [`internal/core/app/mobilecp`](../../apps/desktop-go/internal/core/app/mobilecp/protocol.go) 的配对、设备凭据、TLS 公钥固定（SPKI Pin）与多路径回退模型。中继服务端**零改动**。
- **单真相源**：每台电脑 / 服务器只管理自己的会话、文件、CLI 登录状态、供应商密钥与工具运行态。中继**不落盘、不排队、不补发、不做真相源**；目标电脑必须在线。
- **安全边界不降级**：
  - 默认关闭：未显式开启远程控制时，宿主机仅监听回环；
  - 端到端加密（E2EE）：中继只转发 `AES-256-GCM` 密文二进制帧，看不到 `relayKey`、设备令牌或任何明文；
  - 视图永不直连外网：React 视图继续只通过页面地址片段里的回环 WebSocket + 一次性 token 连本机 Go 内核（[`internal/contract/websocket.go`](../../apps/desktop-go/internal/contract/websocket.go) 永不放宽回环限制）；
  - 默认拒绝（Fail-Closed）：未显式允许远程调用的契约过程一律返回 `FORBIDDEN`。

### 1.3 非目标

- 不运营 Nomi 官方公共中继，所有中继均由用户自托管；
- 不做多主机之间的离线双向同步或合并（无脑裂）；
- 不通过中继同步或导出任何明文供应商 API Key / CLI 登录态 / 系统钥匙串内容；
- 不要求为了远程工作台而重写 50+ 个 React 内容面板去调用 `mobilecp.v1`。

## 2. 总体分层架构

最核心的架构决策是：**不把前端面板改造成两套数据源，而是在电脑 A 的 Go 内核内引入契约路由代理（`HostMux`），在电脑 B / 无头服务器的 Go 内核内挂接一个受限的虚拟 `contract.Session`（`Surface = "remote-desktop"`）**。

```mermaid
flowchart LR
  subgraph A["电脑 A（主控端 Nomi Desktop）"]
    shellA["外层壳（永不销毁）<br/>标题栏控制 / 主题 / UserMenu 底部切机 / 远端状态条"]
    wsA["HostWorkspaceRoot（key=hostMountKey）<br/>Sidebar / 对话 / 审批 / Diff / 终端 / Fleet / Swarm<br/>Tasks / Bots / 知识库 / 记忆 / 日程 / 用量 / 额度"]
    muxA["契约路由代理 HostMux<br/>按 callerID 查 activeHostId"]
    localA["本机 Router (A)<br/>local-only 与本机业务"]
    peerA["remotepeers 客户端<br/>钥匙串凭据 / 多路径回退 / 帧分片器"]
    assetA["本地资产代理<br/>/__scheme/remote-asset/peerId/..."]
    shellA --> muxA
    wsA <-->|"127.0.0.1 回环 WS (nomi.contract.v1)"| muxA
    wsA -. "chat-asset:// 按当前主机代理" .-> assetA
    assetA --> peerA
    muxA -->|"local-only 或本机模式"| localA
    muxA -->|"host-routable 且远端模式"| peerA
  end

  subgraph R["自托管中继（mobilecp-relay，零改动）"]
    mb["无状态内存邮箱<br/>/v1/mailbox/{mailboxId}<br/>仅转发 AES-256-GCM 密文"]
  end

  subgraph B["电脑 B / 无头服务器（被控端 · 真相源）"]
    cpB["控制面入口 mobilecp<br/>SPKI Pin / deviceToken / relay.auth 鉴权"]
    chunkB["帧重组与 50ms 合包节流"]
    gateB["虚拟 contract.Session<br/>Surface = 'remote-desktop'<br/>白名单守卫 + Scope 校验"]
    routerB["宿主机 Router (B)"]
    coreB["业务真相源<br/>convstore / harness / projects<br/>fleet / swarm / bots / kb / mem / sched"]
    cpB --> chunkB --> gateB --> routerB <--> coreB
  end

  peerA <-->|"WSS + relaycrypto E2EE"| mb <-->|"WSS + relaycrypto E2EE"| cpB
  peerA -. "局域网 / mDNS / Tailscale / SSH Tunnel<br/>TLS + SPKI Pin" .-> cpB
```

### 2.1 三端职责矩阵

| 端                           | 职责                                                                                                                                                         | 绝不做的事                                                           |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------- |
| **电脑 A · React 视图**      | 渲染外层壳、底部切换器与远程状态条；按 `hostMountKey` 隔离挂载 `<HostWorkspaceRoot>`；按需切换远程目录浏览器与隐藏本机 OS 动作                               | 不直连中继或远端 IP；不持有设备令牌、`relayKey` 或 SSH 密码          |
| **电脑 A · Go 内核**         | 维护 `callerID -> activeHostId`；按路由策略分流 `local-only` / `host-routable`；管理 `remotepeers` 连接、多路径选路、帧分片与本地资产代理；执行 SSH 引导配对 | 不把远端会话/项目混写进本机 `convstore` 或 `projects.Store`          |
| **中继（`mobilecp-relay`）** | 按 `mailboxId` 原样转发二进制密文帧；做速率限制、帧大小限制、空闲探活与同角色顶替                                                                            | 不存储、不排队、不解密、不感知任何业务语义                           |
| **电脑 B / `nomi-daemon`**   | 唯一真相源；终止 TLS 与 E2EE；强制执行 `remote-desktop` 白名单、`remoteScope` 与 `core/projects` 目录校验；以 50ms 窗口合并高频事件                          | 不暴露回环契约 WebSocket；不返回明文 API Key；不允许远端撤销其他设备 |

### 2.2 演进关系

- **Phase 0–2（主控工作台模式）**：电脑 A 操控电脑 B / 服务器上的完整 Nomi 工作台，所有内容面板按当前所选主机切换，两台机器的数据彼此严格隔离。
- **Phase 3（跨机委派与跨机 Swarm）**：在复用同一条 `remotepeers` 通道与 `delegate` scope 的前提下，允许电脑 A 的主对话工具链受控地向电脑 B 委派任务，或将 B 上的会话联结进跨机蜂群协作。

## 3. 传输、中继与帧分片层

### 3.1 零改动兼容现有 `mobilecp-relay` 与 `relaycrypto`

当前 [`internal/mobilecprelay/mobilecprelay.go`](../../apps/desktop-go/internal/mobilecprelay/mobilecprelay.go) 和 [`internal/core/app/mobilecp/relaycrypto/relaycrypto.go`](../../apps/desktop-go/internal/core/app/mobilecp/relaycrypto/relaycrypto.go) 的槽位角色命名为 `desktop`（握手字节 `'D'`）和 `phone`（握手字节 `'P'`）。为了与已经部署的 `mobilecp-relay` 实例 100% 兼容，**线协议层保持字节不变**，仅在设计语义上将其抽象为连接角色：

| 线协议角色 | 握手字节       | 逻辑语义                      | 桌面互连时的对应端                |
| ---------- | -------------- | ----------------------------- | --------------------------------- |
| `desktop`  | `'D'` (`0x44`) | **Host（被控端 / 真相源）**   | 电脑 B 或无头服务器 `nomi-daemon` |
| `phone`    | `'P'` (`0x50`) | **Client（主控端 / 发起方）** | 电脑 A（Nomi Desktop）            |

设备形态区分完全下沉到应用层：

- 在 `pair.complete`、`pair.offer`、`hello` 与 `devices.list` 中新增可选字段：
  - `clientKind`: `"phone" | "desktop"`（缺省按 `"phone"` 向后兼容旧版手机 App）；
  - `clientCapabilities`: 字符串数组（例如 `["contract-proxy.v1", "frame-chunk.v1", "asset-proxy.v1"]`）。
- **独立邮箱模型**：每一对 `(Host, Client)` 配对关系拥有独立的 `(deviceToken, relayKey -> mailboxId)`。若未来需要双向互连（A 控 B 且 B 控 A），各自完成一次单向配对、使用两个独立邮箱，任一端都能单独撤销对方权限，互不影响。
- **保留与手机并存能力**：同一台电脑 B 可以同时为手机（`clientKind: "phone"`，走 `mobilecp.v1`）和多台主控电脑（`clientKind: "desktop"`，走 `contract-proxy.v1`）各自维护独立邮箱，彼此不冲突。

### 3.2 多路径自动选路与回退顺序

`remotepeers` 客户端连接某台主机时，复用并扩展手机控制面的选路链路，全部传输层均要求**强制验证宿主机 TLS 公钥指纹（SPKI SHA-256 Pin）**或端到端加密（`relaycrypto`）：

1. **已保存的局域网地址**（`wss://<lanHost>:<port>` + SPKI Pin，快速探测超时 2–4 秒）；
2. **mDNS 同指纹发现**（`_nomimobilecp._tcp.local.`，应对宿主机局域网 IP 变化，严格校验 TXT 中公钥指纹与本地记录一致）；
3. **自建通道地址**（由宿主机在 `hello.advertised` 下发的 Tailscale / Headscale / WireGuard / Cloudflare Tunnel / frp 地址，TLS 直通 + SPKI Pin）；
4. **可选 SSH Tunnel 兜底（后续扩展，v1 尚未启用）**（仅当该主机配置了 SSH 别名且前三条不可达、且未配置中继或中继不可达时按需启用）：由电脑 A 拉起 `ssh -N -L 127.0.0.1:<随机端口>:127.0.0.1:<远端控制端口>`，隧道内仍走 `wss://` + SPKI Pin，既支持无中继快速试用，也杜绝明文暴露；
5. **自托管中继**（`wss://<relayUrl>/v1/mailbox/<mailboxId>`，`relaycrypto` 握手 + 首条加密帧 `relay.auth` 校验设备令牌）。

连接建立后，电脑 A 持续监听宿主机推送的三个元数据事件以动态更新路由表：

- `hello.lan`：宿主机局域网地址或端口变化；
- `hello.advertised`：宿主机对外公布的自建通道地址变化；
- `relay.updated`：宿主机变更中继 URL 或访问口令（仅下发连接参数，不含 `relayKey`）。

重连退避复用 [`relay.go`](../../apps/desktop-go/internal/core/app/mobilecp/relay.go) 的既有策略：1s 起步、翻倍、封顶 60s、±20% 抖动；连续稳定在线满 30s 后重置退避；网络恢复或用户手动点击重试时通过 `nudge` 立即唤醒重连。

### 3.3 帧分片器（Frame Chunker）与流控

现有两套协议的帧上限存在显著差异：

- 本机回环契约 [`internal/contract/websocket.go`](../../apps/desktop-go/internal/contract/websocket.go)：默认单帧上限 `64 MiB`；
- 中继服务 [`internal/mobilecprelay/mobilecprelay.go`](../../apps/desktop-go/internal/mobilecprelay/mobilecprelay.go)：默认单帧上限 `1 MiB`、每条连接每个方向限速 `200 帧/秒`（突发 `400`）、写队列深度 `64` 帧、静默超过 `3 × idle`（默认 30 分钟）断开。

为了透明承载大 Git Diff、长会话历史、知识库大结果和图片资产流，必须在 `relaycrypto` 密文层与上层 `contract` 帧之间增加一层极薄的**帧分片与多路复用层**（当 `hello.capabilities` 双方均协商 `frame-chunk.v1` 时启用）：

```text
+--------+--------+---------+----------+-------------+------------------+
| ver(1) | kind(1)| msgId(4)| idx(2)   | total(2)    | payload (<=256K) |
+--------+--------+---------+----------+-------------+------------------+
```

- `ver`：固定 `0x01`；
- `kind`：
  - `0x01`：`control`（`mobilecp.v1` 原有 JSON 控制帧，如 `relay.auth`、`hello`、心跳）；
  - `0x02`：`contract`（`nomi.contract.v1` 的 `ClientFrame` / `ServerFrame` JSON 字节）；
  - `0x03`：`asset`（远端资产网关的二进制流响应分片）；
  - `0x04`：`upload`（电脑 A 向电脑 B 拖拽上传文件/图片的二进制分片）；
- `msgId`：`uint32` 单调递增消息编号（仅单条逻辑连接内有效）；
- `idx` / `total`：分片序号（`0..total-1`）与总片数（最大 65535 片，理论单消息上限约 `16 GiB`，业务层另行按 25 MiB 附件 / 64 MiB 契约帧收紧上限）。

流控与可靠性约定：

- **分片上限**：单片原始载荷 `≤ 256 KiB`（叠加 10 字节分片头 + `relaycrypto` 25 字节头/GCM tag 后仍远小于中继 `1 MiB` 默认上限）；
- **高频合并**：宿主机 B 对 `conversations.runtimeChanged`、流式输出 chunk、运行态指标等高频事件按 **50ms 窗口**合并/批发送，避免连续小帧打爆中继 `200 帧/秒` 限速；
- **保活**：客户端每 **20s** 发送一次 WebSocket Ping（有数据时跳过），避免中间 NAT / 反向代理切断长连接；
- **慢对端与重组保护**：重组缓冲按逻辑连接设总内存上限（如 `64 MiB`）与单消息超时（`30s`），超限丢弃并向对应请求返回 `UNAVAILABLE` / 触发重连，防止恶意或残缺分片耗尽内存；
- **大帧让路**：`control` 与小 `contract` 帧（如审批响应、中止命令）优先出队，不被单个大 Diff 或文件上传的分片长时间队头阻塞（发送队列按优先级轮转）。

## 4. 契约路由代理（`HostMux`）与安全守卫

### 4.1 为什么不重写前端去调 `mobilecp.v1`

Nomi 桌面端 `packages/ai-chat` 已有超过 50 个功能面板，全部统一通过 [`services/api.ts`](../../packages/ai-chat/src/services/api.ts) 调用 `nomi.contract.v1`（见 [应用契约](../development/contract.md)）。若为远程模式重写一套调用 `mobilecp.v1` 的适配器，将导致协议转换层与 UI 组件双份维护、能力长期落后。

采用 **`HostMux`（电脑 A）+ 虚拟 `contract.Session`（电脑 B）** 的方案后：

- 所有前端面板继续调用原有的 `api.<域>.<过程>()` 与 `api.on(...)`；
- 安全边界不放宽：电脑 B 仍只暴露 `mobilecp` 控制端口，绝不把回环契约 WebSocket 绑到 `0.0.0.0`；
- 权限判定继续复用 [`internal/contract/frames.go`](../../apps/desktop-go/internal/contract/frames.go) 中的 `Router.guard` 统一机制。

### 4.2 契约过程三分法（Fail-Closed 白名单）

基于仓库现有的 **60 个契约命名空间**（来自 `packages/contract/src/app/*.ts`），为每个过程定义明确的远程路由策略。**任何未显式标注的过程，默认归为 `remote-denied`**。

| 策略                                                               | 含义与执行位置                                                                                                  | 覆盖的命名空间                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| ------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`local-only`**（18 个现有 + 新增 `remotePeers`）                 | 永远在**电脑 A 本机**执行，切到远端时也不转发；保证窗口控制、主题语言、更新、监听开关与切回本机不受远端离线影响 | `appIcon`, `avatar`, `character`, `chatBg`, `chatWindow`, `island`, `locale`, `mascot`, `mobileCp`（监听与中继管理）, `nav`, `onboarding`, `persona`, `remotePeers`（新增）, `startup`, `theme`, `tts`, `updates`, `voice`, `window`                                                                                                                                                                                                                                                                                                                                                                                                  |
| **`host-routable`**（38 个）                                       | 随当前窗口的 `activeHostId` 动态路由到电脑 A 或电脑 B；远端执行时需通过宿主机白名单与对应 `remoteScope` 校验    | `agents`, `ai`, `blackboards`, `bots`, `chatAssets`（经本机资产代理）, `cli`, `cliAccount`（脱敏，不含令牌明文）, `cliUpdate`, `computer`, `connections`, `connectors`, `conversations`, `customAgents`, `delegate`, `ext`, `extAgents`, `fleet`, `gateway`（脱敏状态与模型分配；敏感管理子过程覆写为 `remote-denied`）, `harness`, `history`, `hooks`, `hub`, `kb`, `local`, `mem`, `plugins`（工作台与模型插件）, `project`, `providerLink`, `providers`（**只写密钥 / 读脱敏元信息，永不回显明文**）, `quality`, `sched`, `sideTerminal`（需独立 `terminal` scope）, `studio`, `swarm`, `tasks`, `usage`, `workbench`, `workspace` |
| **`remote-denied`**（4 个命名空间 + 细粒度过程覆写，且为默认档位） | 仅允许本机回环调用；任何远端 `remote-desktop` 会话调用一律返回 `FORBIDDEN`                                      | `browserWindow`, `desktop`, `diagnostics`（默认关）, `screen`；以及 `harness.pickDir` / `harness.pickDirs` / `harness.openTerminal` / `harness.workspaceReveal`、`gateway.resetToken` / `gateway.confirmPrivateHost` / `gateway.terminal*` / `gateway.privacy*Allow`、`chatAssets.reveal`、`kb.open`、`mem.export`、`plugins.importLocal` 等原生弹窗或本机高危子过程                                                                                                                                                                                                                                                                  |

> **细粒度例外规则**：个别 `host-routable` 命名空间内的敏感子过程（如导出未脱敏供应商配置、调用宿主原生文件对话框 `*.pickNative*`、执行「在 Finder / 资源管理器中打开」）必须显式覆写为 `remote-denied` 或 `local-only`，不允许按命名空间粗暴全放行。

#### 契约元数据标注与生成守卫

1. 在 `packages/contract` 的过程定义 schema 上新增两个可选字段：
   - `remotePolicy?: 'local-only' | 'host-routable' | 'remote-denied'`（缺省等价于 `'remote-denied'`）；
   - `remoteScope?: 'control' | 'workspace.read' | 'terminal' | 'providers.write' | 'delegate'`（仅 `host-routable` 有效，默认 `'control'`）。
2. 在事件定义上同步标注 `remoteEvents` 白名单（哪些事件从远端推送到电脑 A，例如会话流、审批、Fleet、Swarm、Tasks、Bots、用量变化；本机 UI/窗口/更新类事件绝不跨机转发）。
3. 更新 `scripts/go-contract/gen.mjs`，把每个过程的 `RemotePolicy` 与 `RemoteScope` 生成到 `internal/contract/gen/procedures_gen.go`，避免手写两份白名单造成漂移。
4. 在 `internal/archguard` 新增静态测试：
   - 校验所有被 `host-routable` 标记为 `dangerous: true` 的过程必须声明明确的 `remoteScope`；
   - 校验 `gateway.*`、`mobileCp.*` 及密钥导出类过程绝不得被标记为 `host-routable`。

### 4.3 新增本地契约：`packages/contract/src/app/remote.ts`

`remotePeers.*` 全部标注为 `local-only`（永远在电脑 A 本机执行），`surfaces: ['chat', 'settings']`。核心过程与事件草案如下：

| 过程 / 事件                     | 类型     | 作用                                                                                                                     |
| ------------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------ |
| `remotePeers.state`             | query    | 返回已配对主机列表（脱敏元数据，不含令牌/密钥）、各主机实时连接状态、当前窗口 `activeHostId`                             |
| `remotePeers.setActiveHost`     | mutation | 切换当前窗口（按 `callerID`）的目标主机（`"local"` 或 `peerId`），清理旧订阅并返回切换结果与新 `epoch`                   |
| `remotePeers.listSshHosts`      | query    | 解析本机 `~/.ssh/config` 主机别名（仅读别名/HostName/User/Port，不读私钥内容）                                           |
| `remotePeers.createStaticLink`  | mutation | 本地生成固定密钥连接串（`nomi-link://v1#…`，带当前中继配置），预注册待上线节点并仅此次返回整串                           |
| `remotePeers.importStaticLink`  | mutation | 粘贴对端生成的固定密钥连接串（`nomi-link://v1#…`），确定性派生凭据写入钥匙串并立即建立中继连接                           |
| `remotePeers.pairViaSsh`        | stream   | 发起 SSH 一键引导配对，流式推送阶段进度（连接、检测/安装守护进程、交换凭据、同步中继、首次连通）                         |
| `remotePeers.pairViaPayload`    | mutation | 粘贴一次性配对串（`nomi-pair://v1#…` 或 `nomi-phone://pair#…`）完成跨网/局域网配对（等待宿主机 SAS 确认）                |
| `remotePeers.pairViaShortCode`  | mutation | 局域网 8 位短码 + mDNS 配对（等待宿主机确认）                                                                            |
| `remotePeers.cancelPairing`     | mutation | 取消进行中的配对流程                                                                                                     |
| `remotePeers.renamePeer`        | mutation | 修改主机在本机的备注显示名                                                                                               |
| `remotePeers.removePeer`        | mutation | 删除本机配对记录与钥匙串凭据（可选同时通知远端撤销自己）                                                                 |
| `remotePeers.reconnect`         | mutation | 强制唤醒某台主机的重连退避并立即重试                                                                                     |
| `remotePeers.pushProvider`      | mutation | _（后续扩展，v1 尚未实装）_ 显式按需将本机某一条供应商配置单次推送到指定远端主机（只写远端安全存储，不在结果中回显明文） |
| `remotePeers.changed`           | event    | 已配对主机列表或任意主机在线/路径/错误状态变化时推送                                                                     |
| `remotePeers.activeHostChanged` | event    | 当前窗口绑定的 `activeHostId` 发生变化（例如远端被撤销后强制退回 `"local"`）                                             |

### 4.4 `HostMux` 生命周期与版本协商

- **当前实现与演进（窗口级隔离）**：v1 首版配合单工作台窗口在 `remotepeers.Service` 中维护进程级单 `activeID` 与递增 `mountEpoch`（`contract.Router` 的 `EmitTo` / `tryForwardRemote` 仅作用于非远端 `chat`/`settings` 窗口）。设计目标为按 `callerID` 维护 `map[callerID]*windowHostState`（记录 `activeHostId`、`mountEpoch` 与该窗口向远端发起的订阅集合 `subs`），以便未来支持多窗口同时查看不同电脑时底层天然隔离。
- **切换时的订阅切换**：调用 `remotePeers.setActiveHost({ peerId })` 时：
  1. 原子更新该窗口的 `activeHostId` 与递增 `mountEpoch`；
  2. 对旧主机发送对应窗口的 `unsub` 清理订阅，避免持续浪费中继流量；
  3. 对新主机建立或复用 E2EE 长连接，并将来自该窗口的新请求和订阅路由到新主机；
  4. 丢弃所有携带旧 `mountEpoch` 的迟到响应或事件帧，杜绝串台。
- **断线保护与只读兜底**：当目标主机离线或正在重连时，切到该主机仍能保留视图现场并触发 `remotePeers.changed` 显示离线状态条与重连倒计时；`local-only` 过程（含 `remotePeers.setActiveHost({ peerId: "local" })`）始终可用，用户随时能秒切回本机。
- **远端资产网关代理**：电脑 A 本地资产网关新增 `/__scheme/remote-asset/<peerId>/<assetPath>`，当前窗口切到远程主机时，`resolveHostAssetUrl` 产出的资产地址自动带上当前 `peerId`（或由资产网关按活跃主机路由）。代理通过分片协议向电脑 B 拉取对应资产字节，做带容量上限的 LRU 缓存（如 `128 MiB`，仅缓存会话素材与缩略图，不持久化凭据）。
- **契约版本握手**：电脑 A 的 `remotepeers` 连接上电脑 B 并完成 `relay.auth` 认证后，首先执行一次 `meta.version` 握手：
  - `major` 不一致：阻止切入并提示升级其中一端；
  - `minor` 不一致：允许正常使用，仅对宿主机尚未实现的新过程自然返回 `UNAVAILABLE` 并由 UI 降级提示。

## 5. 跨机配对与无头服务器架构（`cmd/nomi-daemon`）

### 5.1 无头守护进程（`cmd/nomi-daemon`）

Nomi 桌面入口 [`apps/desktop-go/main.go`](../../apps/desktop-go/main.go) 已将装配逻辑解耦至 `internal/bootstrap`，而 [`internal/shell/shell.go`](../../apps/desktop-go/internal/shell/shell.go) 中的核心接口 `shell.Shell` 仅包含 6 个方法（`Show` / `Destroy` / `Visible` / `TrayAvailable` / `Run` / `Quit`）。因此可以以极小代价构建面向无头 Linux 服务器的独立静态二进制：

- **`internal/shell/headlessshell`**：空实现 `shell.Shell`（不依赖 Wails / GTK / WebKit），`Run()` 阻塞等待 `SIGINT`/`SIGTERM` 并执行优雅停机，`TrayAvailable()` 返回 `false`；
- **`apps/desktop-go/cmd/nomi-daemon`**：注入 `headlessshell` 调用 `bootstrap.Run`，作为单文件静态二进制发布，提供两类运行形态：
  - `nomi-daemon serve`：常驻守护进程（配合 `systemd` user/system service），监听控制面端口、维护中继出站连接、提供本地管理 Unix Socket；支持通过 `NOMI_LINK_FILE`（要求 `0600`）或一次性环境变量 `NOMI_LINK`（读入后立即清洗）在启动时自动导入固定连接串；
  - 控制子命令（通过本地权限 `0600` 的 Unix Domain Socket，例如 `~/.config/Nomi/daemon.sock` 与运行中的守护进程通信，实现**免重启热加载**；在 Windows 或 Unix Socket 路径超过 100 字节时自动回退到 `127.0.0.1:0` + `0600 daemon.ctl.json` 常量时间 token 校验）：
    - `nomi-daemon link create --name <label>`（生成永久固定连接串 `nomi-link://v1#…` 并预注册授权记录）；
    - `nomi-daemon link import --stdin` / `nomi-daemon link import --link-file <path>`（导入固定连接串并热加载中继连接，严禁命令行明文参数）；
    - `nomi-daemon link revoke <id>`（吊销单条固定连接串并断开对应连接）；
    - `nomi-daemon pair --stdin`（给 SSH 引导配对使用）；
    - `nomi-daemon pair`（给无 GUI 终端交互式配对使用）；
    - `nomi-daemon status` / `devices list` / `devices revoke <id>` / `relay set --stdin`。

### 5.2 四种配对与接入方式

为同时覆盖追求极简免配对的云端/容器场景、无头 Linux 服务器、受限堡垒机终端和另一台带界面的桌面电脑，在**同一套底层 `Device` 存储与 `HostMux` 模型**下提供四种接入入口：

#### 方式一：固定密钥连接串（`nomi-link://v1` 免配对直连中继，最简推荐）

不依赖 SSH、没有 5 分钟倒计时、也无需两边同时守在终端前点确认——思路类似 Tailscale Auth Key / Cloudflare Tunnel Token，**无需修改中继服务端（`mobilecp-relay`）一行代码**。

- **确定性密钥派生**：随机生成一把 32 字节（256-bit）根密钥 `linkKey`，两端使用 `HKDF-SHA256` 按固定域分离字符串各自派生出与现有控制面完全同构的凭据：

```text
linkKey (32B 真随机)
 ├─ HKDF("nomi-link/v1/relay-key")    ──▶ relayKey (32B)
 │    └─ relaycrypto.Derive(relayKey) ──▶ mailboxId (22字符) + relayAuth (43字符)
 └─ HKDF("nomi-link/v1/device-token") ──▶ deviceToken ("nomi-dev-" + 64位hex)
```

- **紧凑载荷格式**（约 180 字符，`#` fragment 不发给任何服务器）：

```text
nomi-link://v1#<base64url({
  "v": 1,
  "k": "<43字符 base64url linkKey>",
  "r": "wss://relay.example.com",
  "a": "<可选：中继访问口令>",
  "n": "gpu-server",
  "s": ["control", "terminal"]
})>
```

- **安全等价性**：中继依然只看到单向派生的 `mailboxId` 与 `relayAuth`，推不出 `linkKey`、`relayKey` 或 `deviceToken`，也解不开 `AES-256-GCM` 密文；每次重连仍走 32 字节随机盐 `'D'`/`'P'` 握手生成新会话密钥，防重放与防篡改完全保留。对宿主机而言，导入固定串等价于预先往 `devices.json` 与安全存储写入一条永久授权记录。
- **正反双向工作流**：
  - **用法 A（桌面先生成 → 服务器注入启动，适合 Docker / 临时云 GPU）**：电脑 A 在「连接另一台电脑 → 生成固定连接串」中生成并自动带上本机中继地址/口令（同时预注册待上线节点）；服务器以 `NOMI_LINK_FILE=/run/secrets/nomi_link ./nomi-daemon serve`（推荐）或管道 `printf '%s\n' 'nomi-link://v1#...' | ./nomi-daemon link import --stdin` 接入，上线即变绿可切。
  - **用法 B（服务器先生成 → 桌面粘贴即连，适合已部署服务器）**：服务器执行 `nomi-daemon link create --name "home-server"` 打印永久 `nomi-link://v1#…`，桌面粘贴进「连接另一台电脑」立即连通。
- **自动升级局域网直连**：即使用法 A 导致连接串初始不含宿主机 TLS 指纹，首次经中继 E2EE 建连后，桌面端会在加密的 `hello` 响应中安全获取并固化 `tls.spkiSha256` 与 `lanAddresses`；之后若双方处于同一局域网，自动优先升级为局域网直连，出外网无缝落回中继。
- **四条必须遵守的防坑规则**：
  1. **一链一机（防 `CloseReplaced 4000` 互踢）**：现有中继每个 `mailboxId` 仅允许一条 Client 槽位，新连接会顶掉旧连接。多台主控电脑连同一台服务器时，必须生成并导入**多条**独立固定连接串（各自独立邮箱、独立吊销）；客户端检测到高频被 `4000` 顶替时应停止激进重连并明确提示疑似共用了同一连接串。
  2. **严防泄露给 `ps aux` 或 AI Agent 子进程**：不提供 `--link nomi-link://...` 明文命令行参数，仅支持 `--stdin`、`--link-file`（强校验 `0600`）与 `NOMI_LINK` 环境变量；若使用 `NOMI_LINK` 启动，`nomi-daemon` 在入口读入内存/落盘后必须**立刻执行 `os.Unsetenv("NOMI_LINK")`**，并在 `clisdk` / 工具启动 CLI Agent 及终端子进程时剥离全部 `NOMI_LINK*` 变量，防止大模型运行 `env` 时读取根密钥。
  3. **明文只展示一次**：落盘后 UI 与 `State()` 仅显示备注名与 `mailboxId` 前 6 位指纹，不再回显整串。
  4. **独立吊销与轮换**：怀疑泄露时，任一端执行吊销（`nomi-daemon link revoke <id>` 或界面「吊销 / 重新生成」），宿主机删除该 `deviceId` 后旧串立即永久作废。

#### 方式二：SSH 一键引导配对（无头服务器免拷贝主力）

能通过用户本机 SSH 私钥 / `ssh-agent` / 硬件密钥 / `ProxyJump` 登录服务器，本身就是极强的双向认证与端到端加密信任根。因此将 **「SSH 引导配对（Bootstrap）」** 与 **「日常中继通信（Data Plane）」** 解耦：

```mermaid
sequenceDiagram
  participant A as 电脑 A (Nomi Desktop)
  participant SSH as 本机 ssh 进程 (复用 ssh-agent / ProxyJump)
  participant CLI as 服务器 B (nomi-daemon pair --stdin)
  participant D as 服务器 B 守护进程 (daemon.sock 0600)
  participant R as 自托管中继 (mobilecp-relay)

  A->>SSH: 执行 ssh host "nomi-daemon pair --stdin"
  Note over A,SSH: 入参(客户端名、授权 scope、可选中继URL/口令)<br/>仅走 stdin JSON，绝不出现在命令行或环境变量
  SSH->>CLI: 加密管道转发 stdin JSON
  CLI->>D: 经本机 0600 Unix Socket 请求创建桌面配对
  D->>D: 校验非自连指纹、写入新 deviceToken 与 relayKey<br/>热加载中继连接（无需重启守护进程）
  D-->>CLI: 返回配对凭据 JSON
  CLI-->>SSH: stdout 返回 {deviceId, deviceToken, relayKey, tlsPin, relay, scopes}
  SSH-->>A: 凭据写入电脑 A OS 钥匙串，ssh 进程立即退出
  par 日常通信（完全脱离 SSH）
    A->>R: WSS + relaycrypto E2EE 握手 (mailboxId)
    D->>R: WSS + relaycrypto E2EE 握手 (mailboxId)
  end
  A->>D: 切换工作台（所有内容面板变为服务器 B）
```

关键工程细节：

- **绝不保存 SSH 密码或私钥**：直接调用系统 `ssh` 可执行文件，天然复用 `~/.ssh/config`、`ssh-agent`、`ProxyJump` 与 FIDO2 硬件密钥；遇密码、密钥口令或 2FA OTP 时通过临时 `SSH_ASKPASS` 回调弹出本机原生输入框，用完即弃不落盘；
- **零命令行泄密**：中继访问口令、`relayKey`、令牌均只经加密 `stdin`/`stdout` JSON 交换，严禁通过 `--access-secret xxx` 等命令行参数传递，防止同机用户经 `ps aux` 或 `/proc/<pid>/cmdline` 窥探；
- **免手动配中继**：配对表单默认勾选「同步本机中继配置到该服务器」，配对完成瞬间服务器 B 即自动连上同一中继；
- **自动引导安装**：检测到远端返回 `command not found` 时，弹窗提供可选「一键通过 SSH 上传对应架构的 `nomi-daemon` 并注册 systemd 用户服务」。

#### 方式三：无头终端 CLI 配对（仅 WebShell / 堡垒机可达时）

1. 用户在服务器终端执行 `nomi-daemon pair`；
2. 终端输出一条 **5 分钟有效、一次性** 的配对串（如 `nomi-pair://v1#<base64url(JSON)>`，结构兼容现有 `PairPayload`，附带一次性中继配对信息），并进入阻塞等待态；
3. 电脑 A 在「连接另一台电脑」粘贴该串并建立加密临时通道；
4. 服务器终端打印对方电脑名、申请的 `scopes` 与 **6 位 SAS 核对码**（如 `482-915`），等待用户输入 `[y/N]` 确认（另支持 `--yes-once` 供受控自动化脚本单次免交互使用，禁止持久化为全局免确认开关）；
5. 确认后签发永久 `deviceToken` 与 `relayKey`，立即作废临时配对通道。

#### 方式四：双桌面 GUI 配对（对面是有界面的 Mac / Windows / Linux 桌面）

- **跨网 / 经中继**：电脑 B 在设置页生成一次性配对串，电脑 A 粘贴并经中继临时邮箱建连后，**电脑 B 必须弹窗显示对方电脑名、申请权限范围与 6 位 SAS 核对码**，用户点「确认授权」才签发永久凭据（防止配对串在聊天软件中被截获冒用）；
- **同局域网快捷**：复用现有 8 位短码 + mDNS 发现 + 宿主机确认流程（`pair.offer` → `confirmPair`）。

### 5.3 无头 Linux 安全存储（`HeadlessSecretStore`）

现有 [`internal/core/app/mobilecp/devices.go`](../../apps/desktop-go/internal/core/app/mobilecp/devices.go) 依赖 `go-keyring`（桌面钥匙串），写不进去就 fail-closed 拒绝签发凭据。无头 Linux 服务器通常没有 D-Bus 与 `gnome-keyring`，因此为 `nomi-daemon` 抽象 `SecretStore` 接口并实现 `HeadlessSecretStore`：

1. **首选（systemd 环境）**：支持通过 `systemd-creds` / `LoadCredentialEncrypted` 读取加密主密钥（结合宿主机 TPM 或机器绑定凭据）；
2. **通用回退**：保存在 `0700` 受限目录内的加密文件（`0600` 权限，如 `userData/secrets.enc`），启动与每次读写前强制执行 `lstat` 属主与权限检查——若不为当前用户拥有或存在 group/other 读写位（`mode & 0077 != 0`），**fail-closed 拒绝启动/读写并给出修复命令提示**；
3. **凭据隔离**：主控端电脑 A 仍统一使用 OS 钥匙串，分别以 `remote-peer-token:<peerId>`、`remote-peer-relay:<peerId>`、`remote-peer-relay-access:<peerId>` 存储（开发构建沿用 `Nomi Dev` 服务名隔离）。

### 5.4 新服务器首次配置供应商 API Key

服务器刚部署好 `nomi-daemon` 时可能没有任何模型 API Key，提供两条路径且**绝不自动全量同步本机钥匙串**：

1. **切过去直接配**：切换到服务器 B 后，在「设置 → 模型与 Agents」直接新增或更新供应商（经 E2EE 写入 B 的 `HeadlessSecretStore`，接口仅回显脱敏状态，永不回显明文）；
2. **单条显式推送**：在「远程电脑管理」中提供显式的「推送某个供应商配置到此服务器」操作（调用 `remotePeers.pushProvider`，用户勾选单个供应商确认后仅执行一次）。

### 5.5 防自连与防环路

- 配对与每次建连前，电脑 A 比对对端 `tls.spkiSha256` 与本机控制服务的公钥指纹，相同直接拒绝，避免自己连自己形成请求死循环；
- Phase 3 引入跨机任务委派与跨机 Swarm 后，跨机消息必须携带 `originInstanceId` 与 `hopCount`（默认上限 3），检测到环路或超跳数直接拒绝。

## 6. 桌面端前端 UI 与零串台切换设计（`packages/ai-chat`）

### 6.1 `UserMenu` 底部电脑切换器

现有 [`packages/ai-chat/src/components/UserMenu/index.tsx`](../../packages/ai-chat/src/components/UserMenu/index.tsx) 在侧栏左下角（`variant="footer"`）展示圆形首字母头像与本机电脑名，点击/悬停向上弹出 376px 的个人控制中心（从上到下依次为：`今日消耗` → `工作台磁贴导航` → `CLI 模式开关` → `订阅与额度`）。

我们在**浮层最底部**新增「电脑」分区（紧邻左下角触发按钮，打开即达）：

```text
┌────────────────────────────────────┐
│ 今日消耗（当前所选电脑）           │
│ 工作台磁贴导航（任务/Agents/Bots…）│
│ CLI 模式开关                       │
│ 订阅与额度（当前所选电脑）         │
├────────────────────────────────────┤
│ 电脑                               │
│  ● MacBook-Pro（本机）          ✓  │
│  ● dev-gpu-server       经中继     │
│  ○ office-mac           离线       │
│  + 连接另一台电脑…                 │
└────────────────────────────────────┘
 [ D ] dev-gpu-server      [⇄]  [⚙]   ← 侧栏底栏（Sidebar footer）
```

交互与视觉规范（遵循仓库 [前端工程规范](../development/frontend-standards.md)）：

- 仅使用 CSS Modules + `var(--cd-*)` 设计令牌；图标按钮不加原生 `title`（仅使用 `aria-label` 与 `Tooltip` / `FloatingTip`）；确认与输入统一走 `confirmDialog` / `promptDialog`；
- 切到远程电脑后，底栏圆形头像首字母与文字变为目标电脑名，并附带克制状态圆点（在线绿点 / 重连中琥珀点 / 离线灰点）；
- 即使当前选中的远程电脑断线，浮层内「电脑」切换列表、`+ 连接另一台电脑…` 和「切回本机」永远走本机内核，绝不会随远端卡死。

### 6.2 远端上下文状态条与离线体验

- 当 `activeHostId !== "local"` 时，主内容区顶部（标题栏下方）常驻一条紧凑状态条，清晰标注：
  - 目标电脑名称与连接方式（如 `正在操作：dev-gpu-server · 经中继（端到端加密）` / `直连局域网` / `SSH 隧道`）；
  - 右侧固定提供一键 **「切回本机」** 按钮；
- 当目标电脑休眠、断网或中继暂不可达时：
  - 状态条切换为提示状态（例如 `dev-gpu-server 离线 · 12s 后重试` + 手动「立即重试」按钮），并明确提示目标电脑需保持开机唤醒；
  - 内容区保留已加载画面并处于只读/禁用发送态，不白屏、不丢失用户正在看的上下文。

### 6.3 `<HostWorkspaceRoot key={hostMountKey}>` 与零串台缓存隔离

在 [`packages/ai-chat/src/App.tsx`](../../packages/ai-chat/src/App.tsx) 中将根组件拆分为两层：

- **外层壳（永不销毁）**：窗口标题栏控制按钮、外观主题/CSS 变量、`UserMenu` 切换器、远程上下文状态条、连接管理弹窗、Toast；
- **内层内容树（`<HostWorkspaceRoot key={hostMountKey}>`）**：`Sidebar`、对话主区以及 [`lazyPanels.tsx`](../../packages/ai-chat/src/components/lazyPanels.tsx) 里的全部业务面板。

切换主机的严格四步时序：

1. 调用 `api.remotePeers.setActiveHost({ peerId })`，等待电脑 A Go 内核完成路由切换、旧订阅清理并返回新 `mountEpoch`；
2. 调用统一的 `resetHostScopedCaches()`，清空前端所有模块级内存缓存（包括 `conversationStore` 消息缓存、`resetUserMenuAutoRefreshMemo()`、`workspaceFileIndex`、项目/标签缓存等）；
3. 更新 `hostMountKey = "${peerId}:${mountEpoch}"`，由 React 干净卸载旧主机树并重新挂载新主机树，各面板自动拉取目标电脑实时数据；
4. `localStorage` 中与内容强绑定的 UI 记忆（如上次选中的 `conversationId`、`projectId`、分栏状态）统一按 `host:${peerId}:` 命名空间隔离保存；切回本机时立刻恢复切走前的工作现场。

### 6.4 本机 vs 远端特殊交互边界

| 交互场景                                       | 远端模式下的行为                                                                                                                                                                                                                    |
| ---------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **添加 / 选择项目文件夹**                      | **禁止**弹电脑 A 的原生文件选择框；改为打开远程目录浏览弹窗，复用目标主机的 `workspace.dirs` / `workspace.pickDir`（服务端经 `CheckProtectedDir` 校验）。                                                                           |
| **拖入 / 粘贴本机文件与图片**                  | **禁止**将电脑 A 的绝对路径直接发给电脑 B；由电脑 A Go 内核拦截后，经分片协议 `upload` 通道上传至电脑 B 的临时附件区，再引用远端附件 id 发送。                                                                                      |
| **在 Finder / 资源管理器打开、本地编辑器打开** | 远端模式下隐藏或置灰并说明仅本机可用。                                                                                                                                                                                              |
| **设置页（`SettingsView`）**                   | 业务配置分区（模型与 Agents、插件市场、用量与预算、知识库/记忆/日程）作用于当前选中的电脑；本机配置分区（外观/主题/语言、快捷键、应用图标、桌面角色、自动更新、远程电脑管理）始终作用于电脑 A，并在对应分区顶栏挂「本机设置」徽章。 |
| **侧边终端（`sideTerminal`）**                 | 仅当该配对关系被明确授予 `terminal` scope 时可用；未授权时显示清晰说明与重配指引。                                                                                                                                                  |

## 7. 威胁模型与安全边界审计

| 威胁 / 风险                                | 缓解措施                                                                                                                                                                            |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **恶意中继窃听或篡改数据**                 | 全程 `relaycrypto`（HKDF-SHA256 + 每次连接随机盐 + `AES-256-GCM` + AAD 绑定 `mailboxId` 与方向）；重放帧因单调递增 counter 被拒绝；中继只看到元数据（邮箱前缀、帧长、时间戳、IP）。 |
| **配对串在聊天软件中被截获**               | 一次性密钥 5 分钟有效、用完即作废、猜错作废；CLI 与双桌面 GUI 配对强制核对 6 位 SAS 确认码后才签发永久凭据。                                                                        |
| **`ps aux` / `/proc` 泄露中继口令或令牌**  | `nomi-daemon pair --stdin`、`link import --stdin` 与 `relay set --stdin` 一律通过加密标准输入/输出传 JSON（或 `0600` `--link-file`），严禁把秘密放进命令行参数。                    |
| **AI Agent 子进程读取 `NOMI_LINK` 根密钥** | `nomi-daemon` 读取 `NOMI_LINK` 后立即调用 `os.Unsetenv("NOMI_LINK")`，并在 `clisdk` / 终端工具拉起子进程前统一剥离所有 `NOMI_LINK*` 环境变量。                                      |
| **固定连接串长期泄露或被多机共用互踢**     | 固定串按口令处理且仅生成时展示一次，支持单条独立吊销/轮换；遵循「一链一机」，检测到高频 `CloseReplaced (4000)` 停止激进重连并提示用户拆分连接串。                                   |
| **无头 Linux 秘钥文件权限过宽**            | `HeadlessSecretStore` 优先使用 `systemd` 凭据机制；文件回退强校验 `0700` 目录与 `0600` 文件属主和权限，过宽即 fail-closed 拒绝启动。                                                |
| **跨机目录穿越 / 越权读写**                | 远端所有项目创建、目录浏览、文件读取与任务启动仅接受宿主机 `core/projects` 已授权的 `projectId` 或经 `CheckProtectedDir` 校验的路径；不允许主控端传任意系统路径绕过守卫。           |
| **远端提权与横向撤销**                     | 默认拒绝未标注的契约过程；`gateway.*`、`mobileCp.*`、`browserWindow.*`、`desktop.*`、`screen.*` 永不远程开放；远端连接只能撤销自己，无法查看/撤销宿主机上的其他已配对设备。         |
| **休眠 / 断网导致脑裂与误操作**            | 无离线双向合并，重连以宿主机最新状态为准；断线期间主内容区进入只读并显著展示离线横幅，防止误发命令。                                                                                |
| **日志 / 诊断包泄露凭据**                  | `remotepeers` 与 `mobilecp` 日志只允许打印 `peerId` / 邮箱前 6 位与固定错误类别；配对链接、`deviceToken`、`relayKey`、访问口令与 SSH 密码永不进日志、诊断包或 `State()`。           |

## 8. 分阶段实施路线与验证策略

### 8.1 实施里程碑

| 阶段                            | 交付内容                                                                                                                                                                                                                                                                     | 核心代码位置                                                                                                                                         |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Phase 0：无头守护进程**       | 实现 `headlessshell`、`HeadlessSecretStore`、`cmd/nomi-daemon` 静态二进制、`daemon.sock`（`0600`）热加载管理接口与 `systemd` 部署模板                                                                                                                                        | `apps/desktop-go/internal/shell/headlessshell`、`apps/desktop-go/cmd/nomi-daemon`                                                                    |
| **Phase 1：契约路由与分片底座** | 为 `packages/contract` 60 个命名空间标注 `remotePolicy` / `remoteScope` 并接入 `gen.mjs` 与 `archguard`；落地 `frame-chunk.v1` 分片器、50ms 合包与 B 端 `Surface = "remote-desktop"` 虚拟会话；落地 `remotepeers` 客户端与 `HostMux`                                         | `packages/contract/src/app/`、`scripts/go-contract/gen.mjs`、`apps/desktop-go/internal/archguard/`、`apps/desktop-go/internal/core/app/remotepeers/` |
| **Phase 2：配对与桌面切换 UI**  | 落地固定密钥连接串（`nomi-link://v1`）、SSH 一键配对、CLI 配对与 GUI SAS 确认配对；落地 `remotePeers.*` 契约与连接管理弹窗；落地 `UserMenu` 底部切换器、远程状态条、`<HostWorkspaceRoot>` 零串台切换与 `resetHostScopedCaches()`；适配远程目录选择器与设置页「本机设置」徽章 | `packages/contract/src/app/remote.ts`、`packages/ai-chat/src/components/UserMenu/`、`packages/ai-chat/src/App.tsx`                                   |
| **Phase 3：增强与跨机协同**     | 落地拖入文件/图片自动分片上传至远端、`sideTerminal` 独立 `terminal` scope、按需单条供应商推送（`pushProvider`），以及基于 `originInstanceId` + `hopCount` 的跨机委派与跨机 Swarm                                                                                             | `apps/desktop-go/internal/core/app/remotepeers/`、`packages/ai-chat/src/services/`                                                                   |

### 8.2 验证策略

- **契约与静态守卫**：
  - `node scripts/go-contract/gen.mjs --check` 确认 TS/Go 契约路由元数据零漂移；
  - `internal/archguard` 单测守卫：验证 `gateway.*` / `mobileCp.*` 等高危命名空间未被误标为 `host-routable`，且 `dangerous: true` 的远程过程均声明了 `remoteScope`。
- **加密与分片端到端测试**：
  - Go 单测覆盖 `frame-chunk.v1` 拆包/重组、乱序/超限/超时丢弃、控制帧优先调度、50ms 合包及 `relaycrypto` 向量互通；
  - 集成测试拉起真实 `mobilecp-relay` + 无头 `mobilecp` 服务 + `remotepeers` 客户端，验证经中继传输 `> 2 MiB` 大结果不触发 `1009`、高频流式输出不触发 `4001`、断线重连后 `mountEpoch` 隔离无旧帧串台。
- **无头安全存储与配对 / 固定连接串测试**：
  - 单测验证 `HeadlessSecretStore` 对 `0644` 等过宽权限文件严格 fail-closed；
  - 单测覆盖 `nomi-link://v1` 的 `HKDF-SHA256` 派生向量、`createStaticLink` / `importStaticLink` 编解码、首连 `hello` 自动固化 `tls.spkiSha256` 与 `lanAddresses`；
  - 验证 `NOMI_LINK` 启动后立即 `os.Unsetenv`、CLI Agent 与终端子进程环境已剥离 `NOMI_LINK*`，且 `pair --stdin` / `link import --stdin` 过程无秘密出现在命令参数与日志输出中；
  - 验证高频 `CloseReplaced (4000)` 触发「一链一机」冲突告警并停止激进重连；
  - 验证 `tls.spkiSha256` 相同时拒绝自连。
- **前端切机与缓存隔离测试（Vitest）**：
  - 覆盖 `UserMenu` 底部切换列表渲染、离线态仍可切回本机、`HostWorkspaceRoot` 重挂载后无旧会话残留、`localStorage` 按 `host:<peerId>:` 命名空间隔离。
