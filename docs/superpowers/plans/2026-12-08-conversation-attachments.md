# 会话附件上下文实现计划与验收

依据：[设计](../specs/2026-12-08-conversation-image-context-design.md)。
本清单按依赖组织，不代表分期交付。

- [x] 不可变附件资产服务：原始字节、SHA-256、会话所有权、跨实例锁、完整性校验。
- [x] 接入图片/文件上传、粘贴、拖入与截图；保存失败保留草稿；大文件分块上传。
- [x] 复用 fs_list/fs_search/fs_read_text 等现有文件工具；仅保留 view_image 附件工具，scoped MCP、类型化多模态结果、协议与网关投影。
- [x] 活跃图片重放、压缩后的附件索引、重启恢复、排队引用与分支共享。
- [x] ZIP 全量导出、完整历史冻结、原件校验、取消与原子发布；保留 MD/JSON。
- [x] ZIP 校验导入、新会话 ID/引用映射、事务日志与崩溃回滚。
- [x] 永久删除栅栏、独占资源清理、共享保护、原生普通关闭/永久删除区分、失败重试。
- [x] 单元、协议、恢复、race、真实应用 E2E；契约生成、双语文案和 changeset。

## 实现入口

- `internal/core/chat/convassets`：原件、索引、工具、只读投递、ZIP 容器与物理回收。
- `internal/core/chat/convstore`：完整历史、原生追加日志、压缩后图片定位、导入事务、删除任务。
- `internal/ai/runtime/aisdk`、`internal/gateway/request`：发送前展开引用、多模态工具协议适配。
- `internal/core/chat/mainchat`、`internal/core/coding/cli/harness`、bootstrap：托管/原生 CLI 投递和 MCP。
- `packages/ai-chat`：发送前保存、原件预览/另存为、ZIP 导入导出、清理任务提示。

完整行为、限制与验收说明见 [开发文档](../../development/conversation-attachments.md)。

## 已核验

- 全量 E2E：6 个套件、20 个用例，最终代码连续两轮通过（包含导入后经原文件工具重读与重启后的看图）。
- 初次附件闭环的 `pnpm test`：全部包测试和根脚本测试通过；包括 ai-chat 的 396 个测试文件。文件工具统一调整另跑历史与导入相关的 51 条前端回归。
- 全仓 typecheck/lint、Go 全量 vet/test、附件/存储/模型运行时 race 检查。
- 契约生成一致性、双语同步、前端规范、角色名隔离与 changelog 检查。

原生历史如果早已被截断、旧附件只有外部路径或原件丢失，仍必须报错，不能伪造“全量成功”。
真实收费模型和第三方 CLI 账号未调用；本机 E2E 使用真实应用和 mock 供应商/CLI。

## 文件工具统一调整（2026-12-08）

- [x] 移除附件专用列举和文本读取工具及重复文本解析/分页实现。
- [x] 现有 fs_list/fs_stat/fs_search/fs_read_text/fs_summarize 接入会话原件命名空间。
- [x] 保留 view_image、不可变原件校验、会话隔离和删除撤销。
- [x] API 与托管/传统 CLI 的 Context MCP 使用同一文件工具实现。
- [x] 补充原件重读、分页、PDF、隔离、删除/篡改竞态、实际接收者和 MCP 回归测试。
