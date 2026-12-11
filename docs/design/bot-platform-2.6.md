# Nomi Bot 平台第一期架构与实施方案（v1 Spec）

> 第 1 至 7 节记录第一期设计与验收目标。部署和故障排查以第 8 节的实现基线为准。
>
> **设计定位**：在 `release/2.6.0` 插件化工作台底座之上，构建通用桌面 AI 工作台的 **有状态持久执行体（Stateful Durable Actor）+ 可视化 DAG 编排 + 多 Bot 共享黑板（Blackboard）+ 多协议连接器（Webhook / GitHub / Email）** 体系。
>
> **工程纪律**：严格遵守 `AGENTS.md` 与 `apps/desktop-go/internal/archguard/archguard_test.go` 分层约束——不新增 `internal/core` 顶层目录、非测试 Go 单文件严格 `< 1000` 行、全强类型契约、全部凭据与副作用收口 Go 内核、仅引入 MIT/开源合规依赖、向后兼容现有 `tasks` / `connections` 契约。

---

## 1. 系统总览与分层架构

```mermaid
flowchart TB
    subgraph UI["前端视图层 (packages/ai-chat, 懒加载)"]
        Console["Bot 控制台\nLedger / Runs / DLQ / HITL Inbox"]
        DagUI["可视化 DAG 拖拽编辑器\n@xyflow/react + X-Ray 运行态覆盖"]
        BBUI["Blackboard 监视器\n键值树 / 版本 Diff / 租约 / 拓扑"]
        ConnUI["连接器管理面板\nWebhook / GitHub / Email / MCP"]
        PluginUI["插件自定义槽位\nworkbench.page / widget / statusbar"]
    end

    subgraph Contract["强类型契约层 (@nomi-ai/contract/app -> knowledge 域)"]
        RPC["bots.* / blackboards.* / connectors.*"]
        Events["bots.changed / bots.runUpdated / bots.inboxChanged\nblackboards.changed / connectors.changed"]
    end

    subgraph Core["Go 内核层 (internal/core/intelligence)"]
        subgraph Macro["Macro 多 Bot 协作层"]
            EventBus["Typed Event Bus\ncausationId + hopLimit + 防环"]
            Blackboard["Shared Blackboard\nCAS 乐观锁 + 原子 Lease + Watch"]
        end
        subgraph Meso["Meso 调度与治理层"]
            Scheduler["Actor Scheduler\nserial / concurrent(N) / batch / reactive"]
            DLQ["Dead Letter Queue\n毒丸隔离 + 完整快照 + 重放"]
            Governance["内核治理护栏\nSafeOutputs / 污点传播 / 预算熔断 / HITL"]
        end
        subgraph Micro["Micro 持久执行层"]
            DAGEngine["Step-Checkpointed DAG Engine\n逐段落盘 / 扇出聚合 / 评估循环 / 休眠唤醒"]
            NLCompile["NL-to-DAG 编译器\n自然语言 -> 合法 PlaybookDAG"]
        end
        subgraph Connectors["多协议连接器层"]
            GH["GitHub\n轮询 + Webhook + API"]
            WH["Webhook\n127.0.0.1 入站 + Netguard 出站"]
            Mail["Email\nIMAP IDLE/轮询 + SMTP TLS"]
            Local["本地桥接\nschedule / filewatch / hooks / mcp"]
        end
        Store[("SQLite WAL\nuserData/bots.db")]
        Secrets[("SecretBox\n系统密钥链加密")]
    end

    UI <--> Contract
    Contract <--> Core
    Connectors --> Scheduler
    Macro <--> Scheduler
    Scheduler --> DAGEngine
    DAGEngine <--> Governance
    DAGEngine <--> Blackboard
    DAGEngine --> Store
    Blackboard --> Store
    Connectors --> Secrets
```

### 1.1 `archguard` 边界与代码落点映射

| 层级                     | 精确路径                                                                                                                | 职责与边界                                                                                                                      |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Go Bot 引擎与 Blackboard | `apps/desktop-go/internal/core/intelligence/bots/`                                                                      | 位于 `intelligence` 限界上下文内部，归入 `intelligence` 并遵循 `archguard` 的文件大小约束                                       |
| Go 连接器扩展            | `apps/desktop-go/internal/core/intelligence/connections/` 与 `bots/connectors/`                                         | 扩展 `ConnectionService` 支持 `github` / `webhook` / `email` / `mcp`，凭据全部走 `SecretBox`，写操作走 `ExternalJournal`        |
| Go 契约处理器            | `apps/desktop-go/internal/core/knowledgehandlers/bots_handlers.go`                                                      | 在 `knowledge` 域注册强类型过程，复用 `WireDeps`（`Secrets` / `Desktop` / `Router` / `Complete` / `Conns` / `Tasks` / `Sched`） |
| 插件清单扩展             | `apps/desktop-go/internal/core/app/plugins/manifest.go` 与 `apps/desktop-go/internal/core/shellhandlers/plugin_sync.go` | `Contributes` 增加 `Bots []string` 与 `Connectors []string`，启停插件时热同步至 `bots.Service`                                  |
| TypeScript 契约          | `packages/contract/src/app/knowledge/botSchemas.ts` 与 `packages/contract/src/app/knowledge.ts`                         | 声明过程、事件与错误码，经 `node scripts/go-contract/gen.mjs` 生成 Go 强类型代码                                                |
| 前端工作台与 DAG 编辑器  | `packages/ai-chat/src/components/Bots/`                                                                                 | 懒加载模块，CSS Modules + `var(--cd-*)`，使用 `ConfirmDialog` 与 `@nomi-ai/i18n`（中英文同步到 Go 内核 `locales`）              |

---

## 2. 核心数据模型与持久化（SQLite WAL）

全部状态持久化于 `userData/bots.db`（复用 `modernc.org/sqlite`，启用 `PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; _txlock=immediate`）。

### 2.1 `bots` 声明表（与 `BOT.yaml` 无损互转）

- `id`, `name`, `description`, `icon`, `enabled`, `source`（`user | plugin:<pluginId> | template:<id>`）, `version`
- `triggersJson`：多触发源绑定列表（`manual` / `schedule` / `filewatch` / `webhook` / `github` / `email` / `blackboard_watch` / `bot_event`）
- `schedulePolicyJson`：
  - `mode`：`serial` | `concurrent` | `batch` | `reactive`
  - `maxConcurrency`：`concurrent` 模式并发上限（默认 3，最大 16）
  - `dedupeKeyExpr`：可选去重键表达式
  - `batchWindowMs` / `batchMaxItems`：`batch` 时间窗与批量阈值
  - `debounceMs`：`reactive` 防抖窗口
  - `circuitBreaker`：`{ consecutiveFailures, cooldownMs, pauseOnTrip }`
- `playbookJson`：规范化 `PlaybookDAG` IR
- `ledgerSchemaJson`：可选实体账本列定义
- `capabilitiesJson`：显式 `connections.Grant`（禁止 `*` 通配）、`projectId`、`allowedPaths`、`allowedTools`、`safeOutputs[]`（`auto | require_approval | deny`）
- `budgetJson`：`maxStepsPerRun`（默认 30）、`maxLoopIterations`（默认 5）、`maxHops`（默认 5）、`maxTokensPerRun`、`dailyTokenLimit`、`dailyCostUsdLimit`、`stepTimeoutMs`

### 2.2 `bot_runs` 与 `bot_step_checkpoints`

- `bot_runs`：`id`, `bot_id`, `status`（`queued | running | waiting_approval | completed | failed | cancelled | dead_lettered`）, `trigger_kind`, `trigger_payload_json`, `causation_id`, `correlation_id`, `hop_count`, `tainted_from_external`, `usage_json`, `started_at`, `finished_at`, `error`。
- `bot_step_checkpoints`：`(run_id, node_id, attempt)` 记录 `status`, `input_json`, `output_json`, `selected_ports_json`, `started_at`, `finished_at`, `duration_ms`, `tokens_used`, `error`。
- **崩溃与重启恢复**覆盖 `queued` 和 `running`。启动时发现仍持有旧租约的 Run 会进入待接管列表，调度器每 5 秒复查一次。取得租约后复用已提交的步骤检查点。`waiting_approval` 由审批路径恢复。

### 2.3 `bot_ledger`（Bot 专属实体账本）

- 复合主键 `(bot_id, entity_key)`，包含 `status`, `title`, `data_json`, `tags_json`, `last_run_id`, `version`（单调自增）, `created_at`, `updated_at`。
- 实体账本是 Bot 跨运行周期的单一事实源（SSOT），对话记录仅作审计流水。

### 2.4 `bot_hitl_inbox`（统一人工审批收件箱）

- `id`, `bot_id`, `run_id`, `node_id`, `status`（`pending | approved | rejected | edited | expired`）
- `provenance_json`：来源事件、因果链（`causationId` / 上游 Bot / 黑板条目标识）、执行摘要
- `impact_diff_json`：结构化副作用预览（收件人/正文、PR/评论 Diff、Webhook URL/Payload、文件变更）
- `resolution_json`：仅允许受控动作 `approve` | `reject_with_feedback` | `edit_payload` | `abort`。

### 2.5 `bot_dlq`（死信队列）

- `id`, `bot_id`, `run_id`, `failed_node_id`, `error_code`, `error_message`, `trigger_payload_json`, `checkpoint_snapshot_json`, `ledger_snapshot_json`, `retry_count`, `status`（`open | replayed | dismissed`）, `created_at`。
- 毒丸任务隔离进 DLQ 后不阻塞同 Bot 其余健康队列（除非触发 `serial` 熔断策略），支持查看全量现场并一键修改参数重放。

### 2.6 Blackboard 表组

- `blackboards` / `blackboard_entries` / `blackboard_revisions` / `blackboard_leases`（详见第 4 节）。

---

## 3. 第一期多协议连接器（Webhook / GitHub / Email）

所有凭据通过 `foundation/security.SecretBox` 加密保管；所有对外写动作强制经过 `connections.ExternalJournal` 写 `intent -> 执行 -> done/failed` 并带幂等键。

### 3.1 Webhook 连接器（入站 + 出站）

- **入站（Inbound）**：
  - 本地独立 HTTP 服务仅监听回环地址 `127.0.0.1:<port>/hooks/<routeId>`（不直接监听 `0.0.0.0`），不内嵌第三方穿透守护进程；UI 提供外部 Tunnel（Cloudflare Tunnel / Tailscale Funnel / 反代）公开基址配置，自动生成完整外部回调 URL。
  - **强制鉴权**：支持 `HMAC-SHA256`（兼容 GitHub `X-Hub-Signature-256`、Linear、Stripe、通用 `X-Signature-256`）或 `Bearer Token`（支持一键密钥轮换）。
  - **防重放与抗洪**：时间戳容差校验（默认 ±5 分钟）+ SQLite Nonce/Delivery 去重表 + 1MB Body 上限 + 每路由令牌桶限流。
- **出站（Outbound）**：
  - 强过 `internal/gateway/net/guard.go` 防 SSRF（阻断内网/元数据 IP，除非显式放行）。
  - 自动携带 `X-Nomi-Idempotency-Key` 幂等头；`webhook.send` 默认 `require_approval`。

### 3.2 GitHub 连接器

- **认证**：复用现有 `connections.Service` 的 `gh` CLI 登录或 `SecretBox` 加密 PAT / Fine-Grained Token。
- **双模触发**：
  1. 轮询模式：扩展支持 `issues`, `pulls`, `workflow_runs`, `releases`, `commits`（含 Baseline Priming 防历史风暴）。
  2. Webhook 模式：接入 Webhook 入站并验证 `X-Hub-Signature-256` + `X-GitHub-Delivery` 去重。
- **动作铁律**：`github.read` 为 L1 `auto`；`github.comment` / `github.label` / `github.issue.create` / `github.pr.create` 为 L4（默认 `require_approval`，写入 `<!-- nomi-task:<key> -->` 幂等标记）；`connections.NeverCapabilities`（`github.merge`, `github.release`, `github.delete`）永不自动放行。

### 3.3 Email 连接器（IMAP + SMTP）

- **依赖合规**：采用纯 Go MIT 许可库 `github.com/emersion/go-imap/v2` + Go 标准库 `net/smtp` / `net/mail` / `crypto/tls`。
- **认证与预设**：支持 App Password 与 XOAUTH2（复用 `extensions/oauth`），内置 Gmail / Outlook / QQ / 163 / Fastmail / Custom 预设；强制 TLS（IMAPS 993 / SMTPS 465 / STARTTLS 587），拒绝明文。
- **触发**：优先使用 **IMAP IDLE** 长连接，异常时降级为 UID 游标轮询；SQLite 持久化 `(folder, UIDVALIDITY, LastUID)` 并做首次 Priming 基线。
- **动作**：`email.read`（L1 `auto`）、`email.draft.create`（IMAP APPEND 草稿箱，`auto`）、`email.move_label`（L2/L3）、`email.send` / `email.reply`（L4，默认强进 HITL Inbox，展示完整收件人/主题/正文 Diff + 可选收件人域名白名单 + `Message-ID` 幂等追踪）。

### 3.4 外部内容污点传播（Taint Tracking）

只要 Run 由 Webhook / GitHub / Email 外部内容触发，或任意步骤消费了外部内容，`taintedFromExternal = true` 将持续沿 DAG 步骤、跨 Bot 事件与 Blackboard 条目传播；污点上下文下的写操作不能绕过 `require_approval`。

---

## 4. 多 Bot 共享 Blackboard 与协作拓扑

### 4.1 核心模型

- **`blackboards`**：`id`, `name`, `description`, `scope`（`global | project:<id> | team:<id>`）, `schema_json`, `acl_json`（`readers[]` / `writers[]`）。
- **`blackboard_entries`**：复合主键 `(board_id, key)`（如 `triage/issue-128`、`intel/2026-12/paper-01`），`kind`（`state | finding | artifact | proposal`），`value_json`, `version`（单调 CAS 版本），`author_bot_id`, `author_run_id`, `causation_id`, `hop_count`, `tainted`, `tags_json`, `expires_at`, `updated_at`。
- **`blackboard_revisions`**：不可变修订日志，记录 `prev_version -> new_version`、`value_json`、`author_type`（`bot | user`）、`author_id`、`run_id`、`reason`、`created_at`。
- **`blackboard_leases`**：原子认领锁 `Claim(boardId, key, botId, runId, ttlMs)` / `Renew` / `Release`，SQLite 事务保证多 Bot 并发抢占唯一成功。

### 4.2 响应式订阅与防风暴三道护栏

1. **订阅**：`blackboard_watch` 绑定 `boardId` + 键前缀/Glob + 事件类型（`created / updated / deleted / expired`）+ 过滤表达式。
2. **CAS 乐观锁**：写操作支持 `expectedVersion`，冲突时按节点配置执行 `retry_merge` / `overwrite` / `fail`。
3. **三道防死循环护栏**：
   - **自回声抑制**：Bot 自身写入默认不反向唤醒自己；
   - **跳数上限（`hopLimit`）**：继承 `causationId` 并令 `hopCount = run.hopCount + 1`，超过 `maxHops`（默认 5）由内核阻断并记审计日志；
   - **环路检测**：同一 `causationId` 调用链内再次命中 `(botId, boardId, key)` 直接拦截。
4. **Human-in-the-Blackboard**：用户可在监视器中直接查看 Diff、释放租约或手工修改条目（`authorType = "user"`, `hopCount = 0`）。

---

## 5. 可视化 DAG 节点拖拽编辑器与 Playbook IR

### 5.1 单一事实源 `PlaybookDAG` IR

画布状态、检查器表单、NL-to-DAG 编译产物、插件 `BOT.yaml` 共用同一套 `PlaybookDAG` 结构（`schemaVersion`, `nodes[]`, `edges[]`, `viewport`），支持画布与 YAML 100% 无损双向同步。

### 5.2 标准节点库（4 大类、12 个正交节点）

| 分类         | 节点类型           | 核心能力                                                                                     | 端口约束                       |
| ------------ | ------------------ | -------------------------------------------------------------------------------------------- | ------------------------------ |
| **触发入口** | `trigger`          | 绑定 Webhook / GitHub / Email / Schedule / FileWatch / Blackboard Watch / Bot Event / Manual | 0 入 / 1 出                    |
| **流控编排** | `router`           | 确定性表达式或轻量 LLM 意图路由                                                              | 1 入 / 多命名出口 + `default`  |
|              | `parallel_map`     | 对数组扇出并行子分支并聚合（Map-Reduce），可控 `maxConcurrency`                              | 1 入 / `item` + `joined`       |
|              | `evaluator_loop`   | 受控“生成-评估”闭环容器，强制 `maxIterations`（1..10），保持外层严格 DAG 无环                | 1 入 / `passed` + `exhausted`  |
|              | `hitl_gate`        | 持久人工审批闸门，挂起 Run 并推送结构化 Impact Diff 到 HITL Inbox                            | 1 入 / `approved` + `rejected` |
| **智能执行** | `llm`              | 单步结构化模型调用，支持 JSON Schema 强约束输出与模型覆盖                                    | 1 入 / 1 出                    |
|              | `agent`            | 委派执行体：调用对话工具集 / CustomAgent / 外部 CLI（可选 Worktree 隔离）                    | 1 入 / 1 出                    |
|              | `connector_action` | 执行 GitHub / Email / Outbound Webhook / MCP 动作，受 `SafeOutputs` 约束                     | 1 入 / 1 出                    |
|              | `transform`        | 确定性 JSON 映射 / 模板渲染 / 调用 2.6.0 WASM Hook（零 Token 成本）                          | 1 入 / 1 出                    |
| **状态协同** | `ledger_op`        | 操作本 Bot 实体账本（`get / query / upsert / delete`）                                       | 1 入 / 1 出                    |
|              | `blackboard_op`    | 操作共享 Blackboard（`read / write / claim / release / query`）                              | 1 入 / 1 出                    |
|              | `emit_event`       | 向 Typed Event Bus 发事件或触发下游 Bot（继承 `causationId` 与 `hopCount + 1`）              | 1 入 / 1 出                    |

### 5.3 前端编辑器（`@xyflow/react` + `@dagrejs/dagre`）

- 引入 MIT 开源库 `@xyflow/react`（原生支持 React 19）与 `@dagrejs/dagre`；
- 功能：左侧 4 类节点面板拖拽/点击插入、顶栏 NL-to-DAG 自然语言生成/改图 + Dagre 自动排版 + 实时静态校验红点 + `画布 <-> YAML` 切换 + 试跑；右侧 Inspector + 上游变量补全（`{{steps.n_trigger.payload.xxx}}`）；**X-Ray 运行态覆盖**支持在同款画布实时标注节点状态并点击已完成节点执行“从此节点重放”。
- 前端规范：CSS Modules + `var(--cd-*)` 令牌；图标按钮只用 `aria-label` + `FloatingTip`（禁止原生 `title`）；确认弹窗用 `confirmDialog`；中英文 i18n 同步。

---

## 6. 契约 API、插件接入与跨领域模板

### 6.1 契约过程（归属 `knowledge` 域）

- **Bot & 运行**：`bots.list`, `bots.get`, `bots.create`, `bots.update`, `bots.delete`, `bots.setEnabled`, `bots.validateDag`, `bots.generateFromPrompt`, `bots.triggerManual`, `bots.listRuns`, `bots.getRunDetail`, `bots.cancelRun`, `bots.replayFromStep`, `bots.listTemplates`, `bots.instantiateTemplate`
- **账本 / 审批 / 死信**：`bots.listLedger`, `bots.upsertLedger`, `bots.deleteLedger`, `bots.listInbox`, `bots.resolveInbox`, `bots.listDlq`, `bots.replayDlq`, `bots.dismissDlq`
- **共享黑板**：`blackboards.list`, `blackboards.get`, `blackboards.create`, `blackboards.update`, `blackboards.delete`, `blackboards.listEntries`, `blackboards.putEntry`, `blackboards.deleteEntry`, `blackboards.releaseLease`, `blackboards.listRevisions`
- **连接器**：`connectors.list`, `connectors.create`, `connectors.update`, `connectors.delete`, `connectors.test`, `connectors.webhookStatus`, `connectors.rotateWebhookSecret`
- **推送事件**：`bots.changed`, `bots.runUpdated`, `bots.inboxChanged`, `bots.dlqChanged`, `blackboards.changed`, `connectors.changed`

### 6.2 2.6.0 插件清单扩展与内置模板

- `apps/desktop-go/internal/core/app/plugins/manifest.go` 的 `Contributes` 增加 `Bots []string` 与 `Connectors []string`，由 `bootstrap/plugin_consumers.go` 注册的 Bot 和 Connector 消费者分别同步。
- 内置 3 套跨领域开箱模板：
  1. **GitHub 仓库协作 Bot**（GitHub Trigger + Router + Agent Worktree + HITL + PR Draft + Ledger）
  2. **邮件 & Webhook 智能收件箱分诊 Bot**（IMAP IDLE / Webhook + Router + LLM 摘要 + 草稿 / HITL 外发 + Ledger）
  3. **多 Bot 情报采集与日报协作组（Blackboard 示范）**：`Collector Bot` 写 `intel-board` -> `Analyst Bot` 通过 `Claim` 租约认领并写 `finding` -> `Digest Bot` 按 `batch` 时间窗聚合成日报。

---

## 7. 六阶段工程里程碑（在 `release/2.6.0` 逐阶段提交验收）

| 里程碑                                                      | 交付内容                                                                                                                                           | 验收门禁                                                                                                                                                                                     |
| ----------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **M0：架构规范落库**                                        | `docs/design/bot-platform-2.6.md`                                                                                                                  | `pnpm format:check`、`pnpm check:character-leak`                                                                                                                                             |
| **M1：Durable Core & DAG Engine**                           | `intelligence/bots/` 骨架、SQLite WAL `store.go`、DAG 静态校验、Checkpoint 执行引擎、12 节点执行模型、4 模式 Actor 调度器 + 熔断 + DLQ             | `go vet` + `go test -race` 覆盖断点续跑、扇出聚合、评估循环上限、串行熔断、HITL 休眠唤醒、DLQ 快照与重放、`archguard` 全绿                                                                   |
| **M2：Shared Blackboard & Event Bus**                       | `blackboard.go`（ACL / CAS / 原子 Lease / 修订历史 / Watch）、`eventbus.go`（`causationId` / `hopLimit` / 防环）、污点传播集成                     | `-race` 并发测试：双 Bot 抢占 Lease 仅 1 成功、A->B->A 环路阻断、自回声抑制                                                                                                                  |
| **M3：多协议连接器**                                        | 扩展 `connections` + `SecretBox`；Webhook（`127.0.0.1` + 验签防重放 + `net/guard.go` SSRF）、GitHub 轮询+Webhook、Email（`go-imap/v2` + SMTP TLS） | Mock HTTP / Mock IMAP+SMTP 测试：错签拒收、重放拦截、SSRF 阻断、基线 Priming 防旧邮件风暴、`ExternalJournal` 幂等与 `NeverCapabilities` 拦截                                                 |
| **M4：契约、Handlers、插件同步与 NL-to-DAG**                | `packages/contract` 生成 Go 契约、`knowledgehandlers/bots_handlers.go`、`app/plugins` `contributes.bots` + `plugin_sync.go`、`nl_compile.go`       | `node scripts/go-contract/gen.mjs --check` 通过、插件同步与 NL-to-DAG 测试通过                                                                                                               |
| **M5：可视化 DAG 拖拽编辑器**                               | `@xyflow/react` + `@dagrejs/dagre` 画布、12 种节点卡片、连线校验、检查器、变量补全、双向 YAML 同步、X-Ray 运行态与单步重放                         | `pnpm check:licenses` / `pnpm check:frontend` / `pnpm lint` / `pnpm typecheck` / `pnpm check:i18n` + Vitest 全绿                                                                             |
| **M6：Bot 控制台、Blackboard 监视器、连接器向导与全量验收** | 懒加载 Bot 工作台（Ledger / Runs / HITL Inbox / DLQ / Blackboard 监视器 / 连接器向导）、侧栏状态栏角标、3 套模板、全量中英文 i18n                  | 全仓 CI 门禁全绿：`format:check`、`build`、`typecheck`、`lint`、`check:i18n`、`check:frontend`、`check:character-leak`、`check:licenses`、`pnpm test`、`go vet ./...`、`go test -race ./...` |

---

## 8. 2.6.0 实施基线与 `2.6.x` 收敛路线

### 8.1 2.6.0 实际实施现状与加固闭环

1. **存储与连接器现实架构**：
   - 2.6.0 分别使用 `bots.db` 与 `connectors.db`隔离自动化编排状态与连接器运行时数据，并以独立 GitHub / IMAP 轮询连接器引擎落地（与 `foundation/storage` 单库共享及 `ConnectionService`、`go-imap/v2` 的进一步收口规划至 `2.6.x`）。
   - 内置轻量 IMAP 客户端已支持 `{n}` 字面量精确字节读取，并在 `move_label` 动作中严格执行先 `UID COPY` 成功确认后再标记 `\Deleted` + `EXPUNGE`，避免网络异常丢失原邮件；游标状态与 `ExternalJournal` 幂等键持久化落盘以防重复触发或乱序跳过。
2. **高可靠入站与 Webhook 防护**：
   - Webhook 路由强绑定 `bot_id` 并强制校验 HMAC 签名、时间戳窗口与 nonce 防重放，监听端口冲突回退后的实际端口自动持久化保存。
   - Webhook 与轮询连接器先持久化 `bot_trigger_inbox`，再确认请求或推进外部游标。投递到每个 Bot 时，`(inbox_id, bot_id)` 回执与 Run 或批处理、防抖缓冲区在同一个事务提交。若尚有目标因熔断或存储失败等待重试，已投递的目标可以凭回执跳过。最终确认 inbox 时同时清除回执。
   - 计划触发的 `last_fire_at` 和 Run 或缓冲区一起提交。Cron 以本地时区匹配当前分钟，同一分钟内可以重试，跨过匹配窗口后跳过该次触发。间隔计划从首次观测建立基线，下一次成功接收后才推进游标。
   - 批处理和防抖在生成 Run 的同一事务清空缓冲区。停机时保留持久缓冲和未完成 Run。重启后按调度策略恢复执行，租约和步骤检查点用于协调接管，外部操作的幂等仍由各连接器负责。
3. **运行时治理与历史存储裁剪**：
   - `safe_outputs` 工具白名单、MCP 只读策略、`allowedPaths` 工作区边界及 `dailyTokenLimit`、`dailyCostUsdLimit` 预算由执行层检查。HITL 门将 Run 持久化为 `waiting_approval`，由审批流程继续。
   - 内置 30 天保留期与单 Bot 500 条历史 Run 自动裁剪，以裁剪已结束 Run 的历史记录。
   - 前端 Bot 控制台完成草稿冲突保护（保留未保存编辑并提示加载远端冲突）、按域防抖分批刷新、`useMainPages` 单一导航状态机及全量 `@nomi-ai/ui` 组件重构；尚未实现的节点 `cfg.worktree` 入口已从 UI 隐藏。

### 8.2 规划至 `2.6.x` 的收敛与增强项

- **底层存储与连接器收敛**：合并 `bots.db` / `connectors.db` 与主存储 schema 协同机制，将独立轮询器与凭证链路进一步收敛至统一 `ConnectionService` 与标准 `go-imap/v2`。
- **Agent 节点独立 Worktree 隔离**：完成并发 Agent 节点的 Git worktree 生命周期隔离后，再在 `NodeInspector` 重新开放配置入口。
