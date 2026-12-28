# Git LFS（大资源）

本仓库在 `.gitattributes` 中保留了 [Git LFS](https://git-lfs.com/) 规则（`*.riv` / `*.rml`），**不重写历史**（无 `filter-repo`、无 force-push）。

自 Zero-Character Core 演进起，官方角色 `Nomi·诺米` 及其 `.riv` / `.rml` 大体积源文件已迁至独立仓库 [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters)，打包在自包含 `.nomiplugin` 插件中分发。主仓库与默认安装包不再包含官方角色素材或 `rive/nomi-complete/`；`.gitattributes` 中的 LFS 规则仅用于本地角色开发或可选的 `CHARACTER_PACK` OEM 定制构建。

## 跟踪规则（见仓库根 `.gitattributes`）

| 模式    | 说明                                     |
| ------- | ---------------------------------------- |
| `*.riv` | Rive 运行时模型（用于本地或 OEM 角色包） |
| `*.rml` | Rive 源工程                              |

## 贡献者设置

```bash
# 如需在本地使用或调试带 Rive 的外部角色包
git lfs install
git clone git@github.com:nomi-agents/nomi.git
```

## CI 策略：日常 CI 与打包不拉 LFS

GitHub LFS 的带宽有限，主仓库的所有日常 CI 与打包工作流均**不拉取 LFS**（`lfs: false`）：

| 工作流                                     | `lfs: true` | 原因                                     |
| ------------------------------------------ | ----------- | ---------------------------------------- |
| `.github/workflows/ci.yml`                 | 不要        | 只需代码与测试；主仓默认零内置角色       |
| `.github/workflows/desktop-go.yml`         | 不要        | 同上                                     |
| `.github/workflows/desktop-go-package.yml` | 不要        | 默认安装包不带 `.riv` 或任何官方角色素材 |

改工作流时别顺手加 `lfs: true`：那会把每次 CI 都变成 LFS 下载。

在不拉 LFS 的 checkout 里，LFS 指针文件只有约 132 字节（内容以 `version https://git-lfs.github.com/` 开头）：

- **角色包校验**（`validatePack`，TS 与 Go 同一套规则）：rive 文件在磁盘上但内容是 LFS 指针时，声明了 `assets.remote: ["rive"]` 就当作「本地没有的远程素材」通过校验；没声明 remote 则报 `asset-missing`，提示先 `git lfs pull`。不是指针的小文件仍然报 `asset-too-small`。
- **测试**：需要真 `.riv` 的用例在文件缺失或仅为指针时自动跳过（`skipIf`）。

## 运行时与打包

- **零内置角色默认构建**：未设置 `CHARACTER_PACK` 时，默认安装包不包含任何 `.riv` 或官方角色资产，也不再使用旧的独立远程 `.riv` 下载器。
- **官方角色分发**：用户按需在「设置 → 插件市场 → 角色」或「设置 → 通用」从 [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters) 安装自包含 `com.nomi.character.nomi.nomiplugin`（内含静态立绘、Rive 动画与中文语音，离线即用）。
- **本地开发**：主仓保留极小的 CC0 替身夹具 `characters/test-dummy`；如需用真实 Rive 角色调试，可通过 `CHARACTER_PACK=<角色目录>` 指定外部角色包。
- 切勿对 LFS 文件做历史 rewrite；新增大文件时先确认已被 `.gitattributes` 覆盖，再 `git add`。

## 本地把已跟踪大文件转为 pointer（维护者）

```bash
git lfs install
git lfs migrate import --no-rewrite --include="*.riv,*.rml"
# 然后普通 push（不要 force）
```
