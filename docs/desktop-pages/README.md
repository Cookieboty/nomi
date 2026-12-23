# Nomi Desktop 全页面截图（v2.6.7 · 当前 UI）

用于视觉 review 的桌面端实拍图，1600×1000 PNG，共 21 张。由隔离环境中的真实 Go 内核 + 当前前端构建拍摄，不改动正式版数据，也不涉及真实对话内容。

- `png/`：原始 PNG，文件名带序号，方便按顺序翻阅。
- `manifest.json`：标题 / 文件 / 尺寸清单，顺序与产物库画板一致。

## 已收入产物库

- 画板（ui-canvas）：**Nomi Desktop 全页面截图 · 视觉审查**，`doc_97895022fa4ee596`，前 21 个节点是桌面端页面实拍，末尾另附 4 个视觉方向的桌面稿（共 25 个图片节点，按 3 列网格排列，480×300 卡位），存放在 `.nomi/studios/doc_97895022fa4ee596/`。

> 说明：由于当前运行的 Nomi 2.6.7 宿主二进制早于画板图片能力（`artifact_import_images` 等新代码仍在工作区里、未重新构建进运行实例），画板清单是按 ui-canvas 的磁盘格式直接写入并校验的；如果产物库里暂时只看到空画板或旧条目，重启一次 Nomi 即可重新加载磁盘上的 25 个节点。原始 PNG 始终在 `docs/desktop-pages/png/` 可直接查看。

## 页面清单

### 首次引导（3）

1. 首次引导 · 语言与外观 — `00-onboarding.png`
2. 首次引导 · Agents 与模型 — `01-onboarding-agents.png`
3. 首次引导 · 个性化 — `02-onboarding-persona.png`

### 对话 / 弹层与切换菜单（7）

4. 对话首页 — `03-home-first-run.png`
5. 创建项目 — `05-create-project.png`
6. 创建 Bot（Bot 编排） — `06-create-bot.png`
7. 输入框 · 更多功能 — `07-more-actions.png`
8. 模型选择（底座） — `08-model-picker.png`
9. 权限模式 — `09-permission-modes.png`
10. 协作模式 — `10-collab-modes.png`

### 设置（11）

11. 设置 · 通用 — `20-settings-general.png`
12. 设置 · 工作台定制 — `21-settings-workbench.png`
13. 设置 · Nomi — `22-settings-nomi.png`
14. 设置 · 模型与 Agents — `23-settings-models-agents.png`
15. 设置 · 知识与记忆 — `24-settings-knowledge.png`
16. 设置 · 扩展 / MCP — `26-settings-extensions.png`
17. 设置 · 插件市场 — `27-settings-plugins.png`
18. 设置 · 应用与账号 — `28-settings-accounts.png`
19. 设置 · 隐私与权限 — `30-settings-privacy.png`
20. 设置 · 实验性功能 — `31-settings-experimental.png`
21. 设置 · 关于 — `32-settings-about.png`

## 未收入与注意

- **设置 · Computer Use**：隔离构建中只渲染出标题、正文区域空白（`computer.state` 契约校验报错），未收入；等该页恢复后可补拍。
- **设置 · 用量与分析**：含本机真实用量金额与订阅额度，出于隐私未收入产物库，也未留在仓库里。
- 各设置分区只截了首屏；长表单内的后续内容未拼接。
- 顶栏的内存/CPU 小胶囊是拍摄时的瞬时读数，Review 视觉风格时忽略即可。
- 本轮是无障碍树驱动的自动巡览；以下入口本轮未单独成页：个人资料菜单（点击后无独立弹层）、新建会话（回到同一对话首页）、手机客户端入口（会打开 设置 → 实验性功能）、Agent 看板（会展示本机真实进程信息，按隐私原则跳过）。
