# Nomi Download Proxy (`https://download.withnomi.app`)

Cloudflare Worker + R2（`nomi-downloads`，亚太区 `APAC`）加速代理，专门托管与分发 Nomi 官方应用更新及 4 个官方插件市场仓库，**不代理**任何第三方仓库或 HuggingFace 模型。

允许的仓库白名单：

- `nomi-agents/nomi`
- `nomi-agents/nomi-characters`
- `nomi-agents/nomi-themes`
- `nomi-agents/nomi-workbench`
- `nomi-agents/nomi-plugins`

## 存储与缓存架构

`nomi-downloads` 为私有 R2 桶（不开启 `r2.dev`），统一经 `nomi-download-proxy` Worker 的 `DOWNLOAD_BUCKET` binding 对外提供访问：

| 路径                                                                | 上游源站                                | R2 / 缓存策略                                                                           |
| ------------------------------------------------------------------- | --------------------------------------- | --------------------------------------------------------------------------------------- |
| `/health`                                                           | Worker 本地                             | `no-store`                                                                              |
| `/github/nomi-agents/<repo>/releases/latest/download/<file>`        | `https://github.com/...`                | CI 权威对象直出 `cf-r2`；写穿对象 TTL 60s（过期刷新，GitHub 异常时返回 `cf-r2-stale`）  |
| `/github/nomi-agents/<repo>/releases/download/catalog/<file>`       | `https://github.com/...`                | 写穿对象 TTL 60s（过期刷新，GitHub 异常时返回 `cf-r2-stale`）                           |
| `/github/nomi-agents/<repo>/releases/download/<tag>/latest-go.json` | `https://github.com/...`                | CI 权威对象直出 `cf-r2`；写穿对象 TTL 60s                                               |
| `/github/nomi-agents/<repo>/releases/download/<tag>/<file>`         | `https://github.com/...`                | 7d `immutable`；首次 `GET 200`（≤ 200 MiB、无 `Range`、无压缩编码）流式写穿 R2 永久缓存 |
| `/raw/nomi-agents/<repo>/<commit-sha>/<path...>`                    | `https://raw.githubusercontent.com/...` | 40 位 SHA 永久写穿 + 7d `immutable`；其它 ref TTL 60s                                   |
| `/codeload/nomi-agents/<repo>/zip/<ref>`                            | `https://codeload.github.com/...`       | TTL 60s                                                                                 |

## 响应头标识

- `X-Nomi-Proxy: cf-r2`：直接命中 R2（零回源 GitHub）
- `X-Nomi-Proxy: cf-r2-stale`：可变元数据已过期且 GitHub 回源异常，降级返回 R2 中的旧副本
- `X-Nomi-Proxy: cf-worker`：本次回源 GitHub（符合条件的响应会后台异步写穿进 R2）

## CI 自动同步 R2（推荐）

在 GitHub 仓库 **Settings → Secrets and variables → Actions** 配置以下 3 个 Secret（使用仅授予 `nomi-downloads` 桶读写权限的 R2 API Token），发版时 `desktop-go-package.yml` 和 `mobile.yml` 会自动把桌面安装包、清单与移动端包推送到 R2（未配置时自动跳过，不阻塞 GitHub Release）：

- `CLOUDFLARE_ACCOUNT_ID`
- `R2_ACCESS_KEY_ID`
- `R2_SECRET_ACCESS_KEY`

可选 Repository Variable：`R2_BUCKET`（默认 `nomi-downloads`）。

## 部署

```bash
cd infra/download-proxy
npx wrangler login
npx wrangler deploy
```

`wrangler.jsonc` 已绑定自定义域名 `download.withnomi.app` 与 R2 桶 `nomi-downloads`。

## 线上验收

```bash
# 健康检查
curl -sf https://download.withnomi.app/health

# 首次预热触发写穿
curl -sf https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json > /dev/null

# 二次请求应返回 x-nomi-proxy: cf-r2 与 206 Partial Content
curl -sI -H "Range: bytes=0-1023" https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json
```

## 应急开关

- **客户端侧**：设置环境变量 `NOMI_DOWNLOAD_MIRROR_URL=off` 可强制直连 GitHub；或指定其它 HTTPS 镜像基址。
- **发版清单侧**：在 GitHub Repository Variables 中设置 `NOMI_DOWNLOAD_MIRROR_BASE=off` 后重新生成清单即可切回纯 GitHub 下载地址。
