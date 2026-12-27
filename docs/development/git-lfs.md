# Git LFS（大资源）

本仓库用 [Git LFS](https://git-lfs.com/) 跟踪体积较大的 Rive / 立绘源文件，**不重写历史**（无 `filter-repo`、无 force-push）。

## 跟踪规则（见仓库根 `.gitattributes`）

| 模式                              | 说明                                       |
| --------------------------------- | ------------------------------------------ |
| `*.riv`                           | Rive 运行时模型（含 `characters/*/rive/`） |
| `*.rml`                           | Rive 源工程                                |
| `rive/**/*.png` / `rive/**/*.svg` | `rive/` 下参考立绘与母版 SVG               |

## 贡献者设置

```bash
# 一次性（系统级）
git lfs install

# 克隆本仓库（会按 pointer 拉取 LFS 对象）
git clone git@github.com:nomi-agents/nomi.git
# 若已克隆但缺少大文件：
git lfs pull
```

## CI 策略：日常 CI 与打包不拉 LFS

GitHub LFS 的带宽有限，所以只有**发布远程素材**的工作流拉取 LFS，其余一律不拉：

| 工作流                                     | `lfs: true` | 原因                                                              |
| ------------------------------------------ | ----------- | ----------------------------------------------------------------- |
| `.github/workflows/characters-publish.yml` | 要          | 把真 `.riv` 传到 Release `characters`；不拉的话上传的只是指针文本 |
| `.github/workflows/ci.yml`                 | 不要        | 只需代码与测试；用到真二进制的用例在指针 checkout 下跳过          |
| `.github/workflows/desktop-go.yml`         | 不要        | 同上                                                              |
| `.github/workflows/desktop-go-package.yml` | 不要        | 安装包不带 `.riv`（见下），打包不需要 LFS                         |

改工作流时别顺手加 `lfs: true`：那会把每次 CI 都变成 LFS 下载。

不拉 LFS 的 checkout 里，被跟踪的文件只有约 132 字节的指针文本（内容以
`version https://git-lfs.github.com/` 开头）。各处按下面的办法处理：

- **角色包校验**（`validatePack`，TS 与 Go 同一套规则）：rive 文件在磁盘上但内容是 LFS 指针时，
  声明了 `assets.remote: ["rive"]` 就当作「本地没有的远程素材」——通过，运行时再下载；
  没声明 remote（要求本地就有真文件）则报 `asset-missing`，提示先 `git lfs pull`。
  不是指针的小文件仍然报 `asset-too-small`。目录来源（`readPackDir` / `ReadPackDirSync`）
  对很小的文件会读开头判断是不是指针，测试里也可以把指针文本直接当 `readText` 的内容喂进去。
- **测试**：需要真 `.riv` 的用例（`packages/avatar-runtime/tests/rive.test.ts` 里逐字节比对的几条、
  `scripts/__tests__/remote-catalog.test.ts` 里生成目录的那条）在文件缺或是指针时 `skipIf` 跳过；
  本地 `git lfs pull` 之后照常跑。`characters-publish` 有 LFS，所以那边不会被跳过。
- **测量脚本**：`scripts/character/seed-remote-cache.mjs` 本地有真文件就复制；缺文件或只有指针时
  从 Release `characters` 的 `catalog.json` 下载并校验 sha256，绝不把指针当模型。测量脚本（
  `apps/desktop-go/ci/measure-*`）在这步失败时只打 `::warning::` 并继续。

## 运行时与打包

- 官方角色包 `characters/nomi` 的 manifest 声明 `assets.remote: ["rive"]`：`.riv` **不随安装包发**，
  切到 Rive 时由内核按远程角色目录（GitHub Release `characters`，`scripts/character/remote-catalog.mjs`
  生成）下载到 `<userData>/character-assets/<packId>/`（Go `internal/core/companion/characterassets`）。
  所以打包与日常 CI 不需要 LFS 对象。
- 开发 / 测试：本地直接读 `characters/nomi/rive/character.riv`（Vitest；Vite 经角色包插件提供），
  需要真实的渲染效果时先 `git lfs pull`。
- 生产：`packages/renderer/dist` 经 `apps/desktop-go/frontend/build.mjs` 复制后内嵌进 Go 程序。
- 切勿对 LFS 文件做「历史 rewrite」；新增大文件时先确认已被 `.gitattributes` 覆盖，再 `git add`。

## 本地把已跟踪大文件转为 pointer（维护者）

```bash
git lfs install
# 已写好 .gitattributes 后：
git lfs migrate import --no-rewrite --include="*.riv,*.rml,rive/**/*.png,rive/**/*.svg"
# 然后普通 push（不要 force）
```
