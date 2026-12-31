# Releasing Nomi · 发布指南

Nomi 的安装包（`apps/desktop-go`，Go 内核 + Wails v3）由
[`.github/workflows/desktop-go-package.yml`](../.github/workflows/desktop-go-package.yml) 构建并发布到
[GitHub Releases](https://github.com/nomi-agents/nomi/releases)。应用读 Release 里的
`latest-go.json`，下载新版并在用户点「重启更新」后安装（mac 用 `-mac.zip` 原地替换，Windows 静默安装，见
[自动更新](features/auto-update.md)）；
同一个 Release 还附 `latest.yml` / `latest-mac.yml` / `latest-linux.yml`，给还装着 **2.0.4（Electron）** 的用户在应用内升级
（见下文「2.0.4 → 新版」）。2.2.0 起不再发布 Electron 版（`Nomi-Electron-*`），仓库里也已删除它的代码。

## 发布流程

| 事件                                 | 做什么                                                                                                                                             |
| ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| push `main`                          | `desktop-go.yml`（三平台 go vet / go test、构建）+ `ci.yml`（三平台 quality）；不打安装包                                                          |
| PR → `main`                          | `desktop-go.yml`（只改 Go / 视图 / 内核时）；带 `ci:full` 标签才打安装包                                                                           |
| push tag `v*`（≥ v2.0.5）            | **不重跑测试**（打 tag 前 main 上必须已全绿）→ 三平台打包 + 安装/启动验证 → `latest-go.json` → draft Release → 产物齐全后**自动发布**并标为 latest |
| `workflow_dispatch`（在 tag ref 上） | 补跑：`publish=true` 才发布                                                                                                                        |
| `workflow_dispatch`（在 `main` 上）  | 打包并验证，勾选 `notarize` 可试跑正式签名和公证，不创建 Release                                                                                   |

发一版：

1. 改版本号（根目录 `package.json` 的 `version`，打包与 tag 校验都读它），按
   [发版说明模板](development/release-notes.md) 写 `docs/releases/vX.Y.Z.md`。
   这份文件是更新说明的唯一来源：它是 GitHub Release 正文，也由 `update-manifest.py --notes` 写进该版本的
   `latest-go.json`（`releaseNotes`）。应用内「更新日志」弹层经 `updates.releaseNotes` 按版本号取
   `releases/download/vX.Y.Z/latest-go.json` 并缓存，界面里不内置任何版本的文案，发版不用改代码。
   新说明先写中文短句，再用 `## English` 另开英文。2.3.9 及更早的说明仍是每行「中文 / English」，弹层两种都认。只写给用户看的内容。
   自 `2.6.13` 起必须遵守 [发版说明模板](development/release-notes.md) 的精简上限：导语 ≤ 45 字、主列表 1–5 条、细节 ≤ 4 条、单条 ≤ 60 字，禁止套话前缀与内部实现细节（由 `scripts/__tests__/release-notes.test.ts` 自动校验）。
   同时把待发布的 changeset 归档：`pnpm changeset:version`（= `node scripts/release/changelog.mjs --release`
   把 `## Unreleased` 定版成当前版本号 + 日期，再 `changeset version` 删除已消费的 `.changeset/*.md`），
   连同 `CHANGELOG.md` 一起提交。只加 changeset 不跑 `pnpm changelog` 时，`CI` 的 `changelog --check` 会红；
   `.changeset/` 的积压上限由 `scripts/__tests__/changesets.test.ts` 守着（消费完把上限调小）。
2. 在 `main` 上等 `desktop-go` 与 `CI` 都绿（tag 上不再重跑测试，直接打包发布）。

   发版分支（`release/X.Y.Z` → PR → `main`）怎么少等一轮：
   - 普通 PR 上 `CI` 只跑 Linux `quality` 与 `changeset status`；三平台 `quality` 要到 push `main` 才跑。`desktop-go` 在 PR 与
     `main` 上跑的是同一组任务。
   - 发版 PR 加 `ci:full` 标签：完整矩阵（含安装包打包与安装验证）在合并前就跑完。
   - 合并后先比较代码树：`git rev-parse <合并提交>^{tree}` 与 `git rev-parse <PR 最后一个提交>^{tree}` 相同（发版分支从当时的
     `main` 拉出、期间 `main` 没有新提交），说明合并后的代码就是 PR 测过的那份，PR 带 `ci:full` 全绿即可直接打 tag；
     树不同，或 PR 没带 `ci:full`，就等 `main` 上的 `CI` 与 `desktop-go` 跑完再打 tag。

3. 打 tag 并推送：`git tag -a vX.Y.Z -m "Nomi X.Y.Z" && git push origin vX.Y.Z`。
4. 等 `desktop-go-package` 跑完：Release 应有 `Nomi-X.Y.Z-arm64.dmg`、`Nomi-X.Y.Z-arm64-mac.zip`、`Nomi-X.Y.Z.dmg`、
   `Nomi-X.Y.Z-mac.zip`、`Nomi-Setup-X.Y.Z.exe`、`Nomi-X.Y.Z.AppImage`、`nomi_X.Y.Z_amd64.deb`、`latest-go.json`、`SHA256SUMS`、
   `latest.yml`、`latest-mac.yml`、`latest-linux.yml`。`release-draft` 检查这些文件齐全后把草稿发布为 latest。
   任一平台失败时 Release 停在 draft：修好后在该 tag 上手动重跑 `desktop-go-package`（勾选 `publish`）。

## macOS 签名与公证

正式版由团队 `5MGG282G34` 签名。Apple 芯片和 Intel 都发布 DMG，应用内更新使用 ZIP。
`Developer ID Application` 用于签署 Nomi.app 和 DMG。`Developer ID Installer` 用于签署 PKG，当前流程无需上传这份证书。

### 准备凭据

1. 在生成 Application 证书申请文件（CSR）的 Mac 上导入 Apple 签发的 `.cer`。打开「钥匙串访问 → 登录 → 我的证书」，展开 `Developer ID Application`，确认下方有配对的私钥。用 `security find-identity -v -p codesigning` 核对团队。
2. 选中该签名身份，导出包含私钥的加密 `.p12`。只有 `.cer` 无法签名。找不到原私钥或备份时，在同一团队用新 CSR 重新申请 Application 证书。
3. 在 App Store Connect 获取同一团队的 API 密钥、Key ID 和 Issuer ID。使用有公证权限的团队密钥。不要把密码或私钥放进仓库、工单或聊天。
4. 在仓库 Settings → Secrets and variables → Actions 中配置下表的五项 `NOMI_*` 凭据。发布只使用 Nomi 的专用证书和公证凭据。换证时，将工作流的 `MAC_CERT_FINGERPRINT` 同步更新为 `security find-identity -v -p codesigning` 列出的新证书 40 位指纹。

| Secret                  | 用途                                                        |
| ----------------------- | ----------------------------------------------------------- |
| `NOMI_MAC_P12`          | Developer ID Application 签名身份的加密 `.p12` 的 Base64    |
| `NOMI_MAC_P12_PASSWORD` | 该 `.p12` 的导出密码                                        |
| `NOMI_APPLE_API_KEY`    | App Store Connect 团队密钥 `.p8` 的 Base64                  |
| `NOMI_APPLE_API_KEY_ID` | 该密钥的 Key ID                                             |
| `NOMI_APPLE_API_ISSUER` | 签发该密钥的团队 Issuer ID                                  |
| `WIN_CSC_LINK`          | Windows Authenticode 代码签名证书 `.pfx` / `.p12` 的 Base64 |
| `WIN_CSC_KEY_PASSWORD`  | Windows 证书的密码                                          |

可在仓库根目录用 GitHub CLI 更新 Mac 凭据。先用 `gh repo view` 确认目标仓库，替换下方路径，按提示输入密码和标识符。

```bash
set -o pipefail
base64 -i /path/to/DeveloperIDApplication.p12 | gh secret set NOMI_MAC_P12
gh secret set NOMI_MAC_P12_PASSWORD
base64 -i /path/to/AuthKey_KEYID.p8 | gh secret set NOMI_APPLE_API_KEY
gh secret set NOMI_APPLE_API_KEY_ID
gh secret set NOMI_APPLE_API_ISSUER
```

### 试跑与验收

- 在 Actions → desktop-go-package → Run workflow 选 `main` 并勾选 `notarize`。PR 与普通分支构建使用临时签名，不注入 Mac 签名和公证密钥。所有 `v*` 标签构建都要求正式签名与公证，包括手动重跑。
- CI 在临时钥匙串中校验签名团队和公证凭据。先用 Hardened Runtime 和安全时间戳签署应用，提交临时 ZIP，等 Apple 返回 `Accepted` 后把票据附加到 Nomi.app。用它生成更新 ZIP 与 DMG，再签署、公证 DMG 并附加票据。两种架构都检查票据和 Gatekeeper，随后计算更新哈希。任何一步失败都会阻止发布。
- 公证超时可用日志里的提交 ID 查询 `xcrun notarytool info <ID> --keychain-profile nomi-notary`。拒绝时查看同一 ID 的 `notarytool log`。在另一台 Mac 上用浏览器下载正式试跑的 DMG，拖入「应用程序」后打开，保留系统的下载隔离标记做验收。
- 本地试跑前先在钥匙串保存公证凭据，将下方的路径、Key ID 和 Issuer ID 替换为团队密钥对应的值。将下方的签名身份替换为 `security find-identity` 显示的 40 位指纹。运行打包命令会提交应用和镜像到 Apple。

```bash
xcrun notarytool store-credentials nomi-notary --key /path/to/AuthKey_KEYID.p8 --key-id '<Key ID>' --issuer '<Issuer ID>'
MAC_SIGN_IDENTITY='<Application 指纹>' MAC_NOTARY_PROFILE=nomi-notary apps/desktop-go/packaging/package.sh mac-arm64
```

**从旧签名团队迁移**时，旧版 Go 客户端会通过 DMG 提示用户手动覆盖一次。发布清单只在 `macUpdate` 下列出 ZIP，保留顶层 DMG 信息。不要同时写回原来的 `update` 字段，否则旧客户端会尝试用 ZIP 跨团队替换并被拒绝。新版仍校验签名、Bundle ID 和 Team ID。旧版 Electron 用户请直接下载 DMG 安装。

Windows 仍在有证书时签署 `Nomi.exe` 与安装器，无证书时跳过签名。

### 2.0.4 → 新版（应用内升级）

2.0.4 用 electron-updater 6.8.9：读最新 Release 的 `latest*.yml` → 下载 → 校验 sha512 → 用户点「重启并安装」。
`packaging/update-manifest.py` 按 electron-builder 的格式生成这三个文件，指向 Go 版安装包：

| 平台    | 2.0.4 下载                   | 安装方式                                                                                                                                      |
| ------- | ---------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| Windows | `Nomi-Setup-X.Y.Z.exe`       | 以 `--updated --force-run` 运行 Go 安装器：沿用 2.0.4 的目录与卸载项，先静默跑 2.0.4 卸载器（保留数据），装完自动启动；签过名时要求同一发布者 |
| macOS   | `Nomi-X.Y.Z[-arm64]-mac.zip` | Squirrel.Mac 要求同一 Team ID，签名团队更换后需手动安装 DMG                                                                                   |
| Linux   | `Nomi-X.Y.Z.AppImage`        | 替换原 AppImage 文件后启动                                                                                                                    |

不出 blockmap：electron-updater 取不到 blockmap 时整包下载。

2.1.1 起 CI 不再验证这条升级路径（2.0.4 → 新版的应用内升级、electron-updater 解析 `latest*.yml`、Squirrel.Mac 签名标识、
与 2.0.4 的 Info.plist 对比都已去掉）：`latest*.yml` 照常生成，但不保证 2.0.4 能升级成功。`verify` 只验证新安装包本身
（安装、启动、桌面角色窗口），`manifest` 只校验应用自己读的 `latest-go.json`。

## 下载加速（`download.withnomi.app` · Cloudflare R2）

应用更新、更新日志、官网下载页与官方插件市场（`nomi-characters`、`nomi-themes`、`nomi-workbench`、`nomi-plugins`）默认优先通过 Cloudflare R2 公开自定义域名 `https://download.withnomi.app`（直连桶 `nomi-downloads`，`APAC`，无需 Worker）提供服务，失败时自动静默回退至 GitHub Releases。

- **保留策略**：R2 桶保留主仓最新 **5 个正式版本**（`v*`）的完整安装包（可通过 Repository Variable `R2_KEEP_RELEASES` 调整）、**全部历史版本的 `latest-go.json`**（供应用内更新日志弹窗读取）、`releases/latest/download/*` 以及 4 个官方插件仓库的全量 `catalog` 资产；旧版本安装包在 GitHub Releases 永久保留，且客户端遇到 404 时会自动回退 GitHub。
- **缓存头（对象级 `Cache-Control`）**：清单元数据（`latest-go.json`、`latest*.yml`、`SHA256SUMS`、`catalog.json`）设为 `public, max-age=60, s-maxage=60`；插件包与预览图（`catalog/` 下原地覆盖）设为 `public, max-age=300, s-maxage=300`；带版本号安装包设为 `public, max-age=604800, immutable`。
- **自动同步入口**：
  - 主仓 [`desktop-go-package.yml`](../.github/workflows/desktop-go-package.yml)：发版时上传完整安装包与清单、刷新 `releases/latest/download/*`，并自动清理超出 `R2_KEEP_RELEASES` 的旧安装包（保留各版本 `latest-go.json`）。
  - 主仓 [`mobile.yml`](../.github/workflows/mobile.yml)：同步 Android APK、iOS 无签名 IPA、HarmonyOS 无签名 HAP。
  - 4 个官方插件仓库各自的 `.github/workflows/publish-catalog.yml`：先传插件包与预览图，最后覆盖 `catalog.json` 保证原子性。
  - 主仓 [`r2-backfill.yml`](../.github/workflows/r2-backfill.yml)：`workflow_dispatch` 手动补传最新 N 个正式版本安装包、全部历史 `latest-go.json` 与 4 个插件仓全量 `catalog` 资产，并支持预览（`dry_run`）和裁剪旧安装包。
- **Secrets 配置**：推荐在 `nomi-agents` 组织级 Secrets 中配置 `CLOUDFLARE_ACCOUNT_ID`、`R2_ACCESS_KEY_ID`、`R2_SECRET_ACCESS_KEY`（共享给主仓与 4 个插件仓；未配置时自动跳过 R2 同步，不阻塞 GitHub Release）。可选 Repository Variables：`R2_BUCKET`（默认 `nomi-downloads`）、`R2_KEEP_RELEASES`（默认 `5`）。
- `update-manifest.py` 对官方仓库 `nomi-agents/nomi` 默认将 `latest-go.json` 中的 `url` 写入加速域名并在 `originUrl` 保留 GitHub 原地址；如需临时应急切回纯 GitHub 清单，在 GitHub Repository Variables 中设置 `NOMI_DOWNLOAD_MIRROR_BASE=off` 后重新生成清单即可。
- 客户端可通过环境变量 `NOMI_DOWNLOAD_MIRROR_URL` 覆盖加速基址或设为 `off` 强制仅用 GitHub 官方源。

## 手机端（Android / iOS）

手机 App（`apps/mobile`，Flutter）由
[`.github/workflows/mobile.yml`](../.github/workflows/mobile.yml) 构建。它不是桌面安装包的替代，电脑仍要开着、在线；设置里「允许手机连接」默认关闭。

| 事件                                                                              | 做什么                                                                                                                |
| --------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| push `main` / `release/**` 或 PR（改动了 `apps/mobile` / 图标脚本 / 本 workflow） | 分析、测试，并构建 Android arm64 APK 与 iOS 无签名 IPA，产物留在 artifact                                             |
| `workflow_dispatch` 或 tag `mobile-v*`                                            | 同上                                                                                                                  |
| `desktop-go-package` 发布 `v*` 后直接调用，或手动正式发布 `v*` Release            | 再跑一遍测试与双平台构建，并把 `Nomi-X.Y.Z-android-arm64.apk`、`Nomi-X.Y.Z-ios-unsigned.ipa` 附加到**同一个** Release |

如果桌面 Release 已发布、移动端构建或上传失败，在原 `desktop-go-package` 运行中选择 **Re-run failed jobs** 补跑。

签名：Android 若仓库里没有正式 `key.properties` / 密钥，release 构建会回退到 debug 签名，这样的包不能上架。iOS 使用 `flutter build ios --release --no-codesign`，产物是无签名 IPA。不要把这两个包称为已签名。
