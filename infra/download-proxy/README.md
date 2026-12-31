# Nomi Download Proxy (`https://download.withnomi.app`)

Cloudflare Worker 代理，专门加速 Nomi 官方应用更新与 4 个官方插件市场仓库，**不代理**任何第三方仓库或 HuggingFace 模型。

允许的仓库白名单：

- `nomi-agents/nomi`
- `nomi-agents/nomi-characters`
- `nomi-agents/nomi-themes`
- `nomi-agents/nomi-workbench`
- `nomi-agents/nomi-plugins`

## 路由规则

| 代理路径                                                            | 上游源站                                | 缓存策略                                  |
| ------------------------------------------------------------------- | --------------------------------------- | ----------------------------------------- |
| `/health`                                                           | Worker 本地                             | `no-store`                                |
| `/github/nomi-agents/<repo>/releases/latest/download/<file>`        | `https://github.com/...`                | 60s（更新清单及时生效）                   |
| `/github/nomi-agents/<repo>/releases/download/catalog/<file>`       | `https://github.com/...`                | 60s（插件目录及时生效）                   |
| `/github/nomi-agents/<repo>/releases/download/<tag>/latest-go.json` | `https://github.com/...`                | 60s                                       |
| `/github/nomi-agents/<repo>/releases/download/<tag>/<file>`         | `https://github.com/...`                | 7d `immutable`（版本安装包与插件包）      |
| `/raw/nomi-agents/<repo>/<commit-sha>/<path...>`                    | `https://raw.githubusercontent.com/...` | 7d `immutable`（40 位 SHA）；其它 ref 60s |
| `/codeload/nomi-agents/<repo>/zip/<ref>`                            | `https://codeload.github.com/...`       | 60s                                       |

## 前提

- `withnomi.app` 域名已托管在 Cloudflare DNS。

## 一键部署

```bash
cd infra/download-proxy
npx wrangler login
npx wrangler deploy
```

`wrangler.jsonc` 使用 Custom Domain 绑定 `download.withnomi.app`，部署后 Cloudflare 会自动创建 DNS 记录与 HTTPS 证书。

## 部署后验收

```bash
# 健康检查
curl -sf https://download.withnomi.app/health

# 应用更新清单
curl -sI https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json

# 插件市场目录
curl -sI https://download.withnomi.app/github/nomi-agents/nomi-plugins/releases/download/catalog/catalog.json

# 断点续传 Range 验证（应返回 206 Partial Content 与 Content-Range）
curl -sI -H "Range: bytes=0-1023" https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json
```

## 应急开关

- **客户端侧**：设置环境变量 `NOMI_DOWNLOAD_MIRROR_URL=off` 可强制直连 GitHub；或指定其它 HTTPS 镜像基址。
- **发版清单侧**：在 GitHub Repository Variables 中设置 `NOMI_DOWNLOAD_MIRROR_BASE=off` 后重新生成清单即可切回纯 GitHub 下载地址。

## 后续无缝迁至 Cloudflare R2

`worker.mjs` 已预留 `env.DOWNLOAD_BUCKET` 优先读取逻辑（支持 `HEAD`、`304`、`Range` / `206` 与未命中回源 GitHub）：

1. 创建桶：`npx wrangler r2 bucket create nomi-downloads`
2. 取消 `wrangler.jsonc` 中 `r2_buckets` 的注释并执行 `npx wrangler deploy`
3. 按 `r2Key`（去掉前缀斜杠的路径，如 `github/nomi-agents/nomi/releases/download/v2.7.0/Nomi-2.7.0-arm64.dmg`）同步对象即可。
