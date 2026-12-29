# Release Notes · {{VERSION}}

> 发布流程：[docs/RELEASE.md](../docs/RELEASE.md) · 精简规范与模板：[docs/development/release-notes.md](../docs/development/release-notes.md)

GitHub Release 正文唯一来源为 `docs/releases/v{{VERSION}}.md`（`desktop-go-package` 工作流自动读取它创建 Release 并写入 `latest-go.json`），不要在此手动维护重复表格或产物校验值。

## 发版前检查清单

- [ ] `docs/releases/v{{VERSION}}.md` 符合精简上限并通过 `scripts/__tests__/release-notes.test.ts`
- [ ] `pnpm changeset status` 无未消费 changeset
- [ ] `pnpm changelog:check` 通过，根目录 `CHANGELOG.md` 已包含本版本
- [ ] `pnpm release:check` 全绿（typecheck / lint / 单元测试 / 契约漂移 / go vet）
- [ ] `main` 上 [CI](workflows/ci.yml) 与 [desktop-go](workflows/desktop-go.yml) 全绿后再打 `v{{VERSION}}` tag
