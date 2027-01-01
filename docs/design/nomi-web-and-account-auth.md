# `nomi-web` 官网 Next.js 迁移与用户登录系统架构设计

状态：设计定稿（待分阶段实施）。本文档定义将现有 GitHub Pages 静态官网（`withnomi.app`）全量迁移为基于 **Next.js App Router + `vinext` + Cloudflare Workers + D1** 的独立私有仓库 `nomi-agents/nomi-web`（本地与 `nomi-ai` 同级：`d:\self_git\nomi-web`），并在此之上构建「官网 + Web 个人中心 + Nomi 桌面端」一体化用户认证系统的完整方案。

> 关联架构与规范：[架构概览](../development/architecture.md)、[应用契约](../development/contract.md)、[跨机中继与远程桌面切换](./remote-desktop-relay.md)、[通用自定义面板引擎与多供应商工作台插件平台](./custom-panels-and-team-edition-plugin.md)。

---

## 0. 背景、目标与核心约束（不可违反的产品与工程边界）

### 0.1 仓库与本地目录拓扑

| 维度             | 规范                                        | 说明                                                                                                           |
| ---------------- | ------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| 远端 GitHub 仓库 | `nomi-agents/nomi-web`（`private`）         | 替代原 `nomi-agents/nomi` 仓内 `gh-pages` 纯静态分支模式，统一接管 `https://withnomi.app`                      |
| 本地工作目录     | `d:\self_git\nomi-web`                      | 与 `d:\self_git\nomi-ai`、`nomi-characters`、`nomi-themes`、`nomi-plugins`、`nomi-workbench` 同级并列          |
| 部署平台         | Cloudflare Workers + D1                     | 单一 Worker 同时托管 Next.js 官网静态/SSG 页面、Web 认证前端与认证 API                                         |
| 文档与截图同步源 | `../nomi-ai/docs`、`../nomi-ai/.site-shots` | 通过 `scripts/sync-docs.mjs` 与 `scripts/sync-screenshots.mjs` 单向同步，维持 `nomi-ai` 为文档与截图单一真相源 |

### 0.2 四大硬性产品边界

1. **零功能门槛、100% 不影响本地使用**
   - Nomi 始终保持 Local-first。未登录状态下，所有本地能力（主对话、9 大内置 CLI Agents、蜂群协作、知识库、长期记忆、日程与 Bots、手机控制面、自托管跨机中继）100% 完整可用。
   - 客户端绝不弹首屏强制登录框，不加未登录红点或角标骚扰；离线、断网或 Cloudflare 不可达时不影响任何本地工作流。
2. **不做 API 调度与模型计费**
   - 账号系统纯粹用于**用户身份识别、登录渠道绑定与多端设备台账管理**。
   - 数据库表结构、JWT Payload 与客户端契约中不包含任何 LLM API 转发、Token 计费、订阅档位（`plan`）或额度字段。
3. **首期仅开放 Google + GitHub OAuth，底层预留标准化多渠道扩展接口**
   - 无密码、无邮箱验证码（省去发信服务与验证码状态机）、无手机短信登录。
   - 通过服务端 `OAuthProviderAdapter` 注册表与统一 `/login` 授权中心解耦。客户端只对接 `https://withnomi.app` 的标准 PKCE 授权接口，**后续新增 Apple / 飞书 / 微信 / Discord 等渠道时数据库零改表，已发布的旧版桌面端无需升级即可直接使用**。
4. **强制获取真实、已验证的全局唯一邮箱（`users.email NOT NULL UNIQUE`）**
   - 无论是 Google 还是 GitHub 登录，都必须拿到**已验证（`verified === true`）的真实邮箱**。
   - 归一化规则统一为 `email.trim().toLowerCase()`（**保留 `.` 与 `+`**，避免误合并 Google Workspace 企业邮箱中的不同账号）。
   - 无法获取已验证真实邮箱（例如 GitHub 账号未验证邮箱、仅剩 `@users.noreply.github.com` 虚拟地址，或用户在授权页移除了 `user:email` 权限）时，一律 **Fail-Closed** 阻断登录并返回清晰指引。

---

## 1. 总体架构：Cloudflare 全栈合一部署（`withnomi.app`）

```mermaid
flowchart TB
  subgraph Clients["客户端层"]
    Browser["访客 / 已登录浏览器<br/>https://withnomi.app"]
    Desktop["Nomi Desktop (apps/desktop-go)<br/>127.0.0.1 回环 PKCE / nomi:// 兜底<br/>Token 仅存 OS 钥匙串"]
  end

  subgraph CF["Cloudflare 单一 Worker 项目 (nomi-web · Next.js App Router + vinext)"]
    subgraph StaticLayer["静态 / SSG 边缘缓存层（不读取 cookies()，不触发动态 SSR）"]
      Marketing["7 张双语营销/社区页<br/>/ · /features · /download · /changelog<br/>/privacy · /contributors · /sponsor<br/>及对应 /zh/* 路由"]
      Docs["双语文档中心<br/>/docs · /docs/[slug] · /zh/docs/*<br/>search.json · sitemap.xml · robots.txt · llms.txt"]
      PublicAssets["public/assets/*<br/>品牌素材 · 截图 · 贡献者卡片 · BingSiteAuth.xml"]
    end

    subgraph WebAuthUI["Web 认证与个人中心视图"]
      HeaderSlot["HeaderAuthSlot (客户端按需水合)<br/>静默查询 /api/auth/me"]
      LoginPage["/login · /zh/login<br/>二合一网页登录 & 客户端授权页"]
      AccountPage["/account · /zh/account<br/>资料 · Google/GitHub 绑定 · 设备管理"]
      DonePage["/auth/done<br/>回环回调完成提示 + nomi:// 兜底"]
    end

    subgraph ApiLayer["Next.js Route Handlers (import { env } from 'cloudflare:workers')"]
      OAuthAPI["/api/auth/[provider]/start & callback<br/>Google / GitHub OAuth Adapter<br/>强制校验真实已验证唯一邮箱"]
      SessionAPI["/api/auth/me · logout<br/>/api/auth/identities/[provider]<br/>/api/auth/devices · /api/auth/devices/[id]"]
      ClientOAuthAPI["/api/oauth/approve · token · refresh<br/>/.well-known/jwks.json<br/>PKCE + Refresh Token 轮转与重放检测"]
      ReleaseAPI["/api/releases/latest<br/>边缘缓存 GitHub Latest Release"]
    end

    D1[("Cloudflare D1 (SQLite 单主库强一致)<br/>users · user_identities · web_sessions<br/>devices · oauth_codes · refresh_tokens")]
  end

  IdPs["外部身份提供商<br/>Google OAuth / GitHub OAuth"]
  GHRelease["GitHub Releases API<br/>nomi-agents/nomi"]

  Browser --> StaticLayer
  Browser --> HeaderSlot
  Browser --> LoginPage & AccountPage & DonePage
  HeaderSlot & LoginPage & AccountPage --> SessionAPI
  LoginPage --> OAuthAPI & ClientOAuthAPI
  OAuthAPI --> IdPs
  ReleaseAPI --> GHRelease
  OAuthAPI & SessionAPI & ClientOAuthAPI <--> D1
  Desktop -. "1. 系统浏览器外跳授权" .-> LoginPage
  Desktop <-->|"2. HTTPS 换票 / 静默续期"| ClientOAuthAPI
```

### 1.1 为什么选择 Next.js App Router + `vinext` + Cloudflare Workers + D1

| 技术选型                          | 核心理由                                                                                                                                                                                                                                                                                                                                                     |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Next.js App Router + `vinext`** | Cloudflare 官方推荐的新一代 Next.js on Workers 运行时方案：保留标准 `app/` 目录、React Server Components、Route Handlers、`generateMetadata` 与 `next/*` 导入；底层基于 Vite + `@cloudflare/vite-plugin` 运行在真实 `workerd` 中，本地开发与线上语义一致，可直接 `import { env } from "cloudflare:workers"` 访问 D1 绑定，无需 `getPlatformProxy()` 胶水层。 |
| **同域合一（`withnomi.app`）**    | 官网、登录页、个人中心和认证 API 全部同源：Web 端直接使用最高安全级别的 `__Host-nomi_session`（`HttpOnly; Secure; SameSite=Lax; Path=/`）Cookie，零 CORS 配置，前端 JS 无法触碰会话凭证（防 XSS）。同时实现「官网登录 → 打开桌面端免二次跳 Google/GitHub」与「桌面端登录 → 浏览器顺带登录官网」的双端互通体验。                                              |
| **仅依赖 D1，零额外付费中间件**   | D1 底层为单主库 SQLite，单条 `DELETE ... RETURNING *` 与 `UPDATE ... WHERE replaced_by IS NULL RETURNING *` **天然强一致原子执行**，可严格保障一次性授权码单次消费与 Refresh Token 轮转防重放。首期无需引入最终一致性的 KV 或额外维护 Durable Objects，整体架构可稳定运行在 Cloudflare 免费额度内。                                                          |

### 1.2 `cloudflare.config.ts` 关键配置规范

新项目遵循 Cloudflare 官方 `cf` CLI 工作流，使用 `cloudflare.config.ts`（不新建 `wrangler.toml`），并严格启用当前兼容日期、日志与链路追踪：

```ts
import { bindings, defineConfig, defineWorker } from 'cf/config';

export default defineConfig({
  worker: defineWorker({
    name: 'nomi-web',
    compatibility_date: '2026-12-31',
    observability: {
      enabled: true,
      traces: {
        enabled: true,
      },
    },
    env: {
      DB: bindings.d1({
        name: 'nomi-web-db',
        // 首次创建后填入真实 UUID（`cf d1 create --name nomi-web-db`）
      }),
    },
  }),
});
```

- 敏感环境变量（`GOOGLE_CLIENT_ID`、`GOOGLE_CLIENT_SECRET`、`GITHUB_CLIENT_ID`、`GITHUB_CLIENT_SECRET`、`JWT_PRIVATE_KEY_PEM`、`JWT_KEY_ID`、`OAUTH_STATE_SECRET`）一律通过 Cloudflare Secrets 注入，严禁写入源码或配置文件。
- 变更绑定后运行 `cf workers types` 更新 `.cloudflare/types` 并在 `tsconfig.json` 中纳入类型检查。
- 营销页与文档页的 RSC **严禁读取 `cookies()` / `headers()`**，确保 Next.js 保持静态/可缓存输出，不因引入登录体系而把官网每个静态访问变成动态 SSR。

---

## 2. 官网迁移方案：`gh-pages` → `nomi-web`（Next.js App Router 全量迁移）

### 2.1 现有官网资产盘点（源自 `nomi-ai` 的 `origin/gh-pages` / `site/remote-desktop-relay`）

- **视觉与设计系统**：Warm Ink 暖墨暗黑主题（画布 `#14110F`、抬升表面 `#1B1613`、卡片表面 `#221C18`、奶油主字 `#F5EDE6`、品牌橙 `#FB9466` / `#FFA47E`），使用系统字体栈（零外链字体请求），遵循 WCAG AA 对比度与 `prefers-reduced-motion`。
- **7 张核心营销与社区页**（英文默认在根路径 `/`，中文在 `/zh/*`）：
  1. 首页（`index`）：OS 自动预选下载按钮、交互式 Showcase Tabs、核心能力概览、FAQ；
  2. 功能（`features`）：Agent 看板、蜂群、Bot 工作台、手机伴侣、跨机与无头服务端、统一网关、侧边工作区、知识库与沙箱；
  3. 下载（`download`）：按访问者系统自动高亮当前平台卡片、最新版本号与校验命令一键复制；
  4. 更新日志（`changelog`）；
  5. 隐私说明（`privacy`）；
  6. 贡献者纪念卡（`contributors`）：基于 `public/assets/contributor-cards/edition.json` 渲染；
  7. 赞助与社群（`sponsor`）：微信群与作者联系二维码。
- **文档中心**：`content/docs/**/*.md`（7 大主题分组，共 37+ 篇 Markdown 文档，由 `nomi-ai/docs` 同步）及中英文全文检索索引 `search.json`。
- **SEO / GEO 资产**：完整 `canonical`、`hreflang`（`en` / `zh-CN` / `x-default`）、Open Graph、Twitter Card、多实体 JSON-LD（`Organization`、`WebSite`、`WebPage`、`SoftwareApplication`、`FAQPage`、`TechArticle`、`BreadcrumbList`，包含与 `nomi.ai`、`withnomi.com`、`withnomi.io`、`app.withnomi.ai` 的消歧声明）、`sitemap.xml`、`robots.txt`、`llms.txt`、`BingSiteAuth.xml`。

### 2.2 `nomi-web` 目标目录结构

```text
d:\self_git\nomi-web\
├── cloudflare.config.ts              # Cloudflare Worker + D1 绑定 + observability 配置
├── vite.config.ts                    # vinext + @cloudflare/vite-plugin
├── next.config.mjs                   # images: { unoptimized: true }、全量旧链接 301 redirects()
├── tsconfig.json                     # 包含 .cloudflare/types
├── package.json
├── migrations/
│   └── 0001_init_auth.sql            # D1 完整建表 DDL（users / identities / sessions / devices / codes / refresh_tokens）
├── content/
│   └── docs/                         # 由 scripts/sync-docs.mjs 从 ../nomi-ai/docs 同步
├── public/
│   ├── BingSiteAuth.xml
│   ├── favicon.ico
│   ├── apple-touch-icon.png
│   └── assets/
│       ├── brand/                    # logo、og-image、favicon-96、avatar
│       ├── contact/                  # 社群二维码
│       ├── contributor-cards/        # edition.json 与纪念卡资源
│       ├── docs/                     # 文档内嵌截图
│       └── screenshots/              # 首页与功能页多倍图 webp
├── scripts/
│   ├── sync-docs.mjs                 # node scripts/sync-docs.mjs ../nomi-ai/docs
│   ├── sync-screenshots.mjs          # node scripts/sync-screenshots.mjs ../nomi-ai/.site-shots
│   └── check-i18n.mjs                # 校验 src/i18n/en.ts 与 zh.ts 双向 key 对齐
└── src/
    ├── i18n/
    │   ├── en.ts                     # 由原 js/i18n.js 迁移为强类型 TS 词典
    │   ├── zh.ts
    │   └── index.ts                  # 类型安全 t(locale, key) 与 locale 元数据
    ├── lib/
    │   ├── docs.ts                   # Markdown 解析、GROUPS 分组树、目录与 search.json 构建
    │   ├── seo.ts                    # generateMetadata、JSON-LD 构造器（含 nomi.ai 消歧声明）
    │   └── releases.ts               # GitHub Release asset 模式匹配与 OS 自动识别
    ├── server/
    │   ├── db.ts                     # env.DB 辅助封装、ULID/随机 ID、Web Crypto 哈希与定长比对
    │   ├── auth/
    │   │   ├── config.ts             # Cookie 名称、TTL、重定向白名单（127.0.0.1 / nomi://）
    │   │   ├── state-cookie.ts       # AES-256-GCM / HMAC 签名的短期 HttpOnly OAuth 事务 Cookie
    │   │   ├── session.ts            # __Host-nomi_session 签发、校验、30 天滑窗续期、CSRF Origin 校验
    │   │   ├── jwt.ts                # jose ES256 Access Token 签发与 /.well-known/jwks.json 导出
    │   │   ├── accounts.ts           # 唯一邮箱驱动的用户查询、自动归并、手动绑定与原子建号
    │   │   ├── oauth-codes.ts        # PKCE 60 秒一次性授权码签发与 DELETE ... RETURNING 原子消费
    │   │   ├── refresh-tokens.ts     # 30 天 Refresh Token 轮转、10 秒并发宽限与重放整族吊销
    │   │   └── providers/
    │   │       ├── types.ts          # OAuthProviderAdapter 与 ExternalIdentityProfile 标准契约
    │   │       ├── index.ts          # 注册表（首期仅 google / github，后续扩展只需在此注册）
    │   │       ├── google.ts         # arctic Google 适配器（强制校验 id_token sub + email_verified）
    │   │       └── github.ts         # arctic GitHub 适配器（强制 user:email + 过滤 noreply + 数字 id）
    ├── styles/
    │   ├── tokens.css                # Warm Ink 暖墨令牌（对齐 nomi-ai packages/ui/src/tokens.css）
    │   ├── site.css                  # 全局基础样式、排版、页头页脚
    │   ├── home.css
    │   ├── docs.css
    │   ├── contributors.css
    │   ├── sponsor.css
    │   └── auth.css                  # /login、/account、/auth/done 专属样式
    ├── components/
    │   ├── SiteHeader.tsx            # 导航栏 + 语言切换 + 客户端挂载的 HeaderAuthSlot
    │   ├── SiteFooter.tsx
    │   ├── HeaderAuthSlot.tsx        # 'use client' 静默拉取 /api/auth/me，零阻塞静态首屏
    │   ├── JsonLd.tsx
    │   ├── DownloadButtons.tsx       # 'use client' OS 检测 + /api/releases/latest 刷新直链
    │   ├── ShowcaseTabs.tsx
    │   ├── DocsShell.tsx             # 侧栏分组、搜索弹窗（消费 search.json）、右侧 TOC
    │   ├── LoginView.tsx             # 'use client' 二合一登录与桌面端授权确认视图
    │   └── AccountView.tsx           # 'use client' 资料编辑、渠道绑定/解绑、设备管理、注销
    └── app/
        ├── layout.tsx                # 根布局（加载 tokens.css 与 site.css）
        ├── not-found.tsx
        ├── sitemap.ts                # 动态生成完整中英文 sitemap.xml
        ├── robots.ts                 # robots.txt（Disallow /api/ /auth/ /account /login）
        ├── llms.txt/route.ts         # GEO 摘要索引
        ├── .well-known/jwks.json/route.ts
        ├── docs/search.json/route.ts
        ├── zh/docs/search.json/route.ts
        ├── (site)/                   # 英文默认路由（无 URL 前缀）
        │   ├── page.tsx
        │   ├── features/page.tsx
        │   ├── download/page.tsx
        │   ├── changelog/page.tsx
        │   ├── privacy/page.tsx
        │   ├── contributors/page.tsx
        │   ├── sponsor/page.tsx
        │   ├── docs/page.tsx
        │   ├── docs/[slug]/page.tsx
        │   ├── login/page.tsx
        │   ├── account/page.tsx
        │   └── auth/done/page.tsx
        ├── zh/                       # 中文路由（复用共享视图组件，locale="zh"）
        │   ├── page.tsx
        │   ├── features/page.tsx
        │   ├── download/page.tsx
        │   ├── changelog/page.tsx
        │   ├── privacy/page.tsx
        │   ├── contributors/page.tsx
        │   ├── sponsor/page.tsx
        │   ├── docs/page.tsx
        │   ├── docs/[slug]/page.tsx
        │   ├── login/page.tsx
        │   └── account/page.tsx
        └── api/
            ├── auth/
            │   ├── [provider]/start/route.ts
            │   ├── [provider]/callback/route.ts
            │   ├── me/route.ts
            │   ├── logout/route.ts
            │   ├── identities/[provider]/route.ts
            │   ├── devices/route.ts
            │   └── devices/[id]/route.ts
            ├── oauth/
            │   ├── approve/route.ts
            │   ├── token/route.ts
            │   └── refresh/route.ts
            └── releases/
                └── latest/route.ts   # Cloudflare 边缘缓存（TTL 10 分钟）代理 GitHub Latest Release
```

> **亮点顺手优化**：`/api/releases/latest` 在服务端拉取 `https://api.github.com/repos/nomi-agents/nomi/releases/latest` 并配合 Cloudflare Cache 缓存 10 分钟，彻底解决原静态官网由访客浏览器直连 `api.github.com` 触发 60 次/小时未认证限流的问题。

### 2.3 旧链接 100% 无损 301 重定向矩阵

为防止 `README.md`、桌面端内置外链及搜索引擎已收录的 `.html` 链接出现 404，在 `next.config.mjs` 的 `redirects()` 中配置永久重定向（`permanent: true` / 301）：

| 旧路径（GitHub Pages）                                                                | 新路径（Next.js） | 状态码 |
| ------------------------------------------------------------------------------------- | ----------------- | ------ |
| `/index.html`                                                                         | `/`               | 301    |
| `/zh/index.html`                                                                      | `/zh`             | 301    |
| `/:page(features\|download\|changelog\|privacy\|contributors\|sponsor\|docs).html`    | `/:page`          | 301    |
| `/zh/:page(features\|download\|changelog\|privacy\|contributors\|sponsor\|docs).html` | `/zh/:page`       | 301    |
| `/docs/index.html`                                                                    | `/docs`           | 301    |
| `/zh/docs/index.html`                                                                 | `/zh/docs`        | 301    |
| `/docs/:slug.html`                                                                    | `/docs/:slug`     | 301    |
| `/zh/docs/:slug.html`                                                                 | `/zh/docs/:slug`  | 301    |
| `/en`                                                                                 | `/`               | 301    |
| `/en/:path*.html`                                                                     | `/:path*`         | 301    |
| `/en/:path*`                                                                          | `/:path*`         | 301    |

### 2.4 从 GitHub Pages 平滑切流至 Cloudflare Workers

1. 在 `*.workers.dev` 预览域名完成全量页面验收（含中英文、文档检索、301 重定向矩阵、JSON-LD 校验、OAuth Google/GitHub 回调与 D1 迁移）。
2. 在 Cloudflare 控制台为 `nomi-web` Worker 绑定 Custom Domain：`withnomi.app`（及可选 `www.withnomi.app` → `withnomi.app` 301 跳转）。
3. 确认生产域名 DNS 与 TLS 证书生效、全量接口 200 后，移除 `nomi-agents/nomi` 仓库 GitHub Pages 的自定义域名绑定并归档旧 `gh-pages` 自动发布路径，实现零停机切换。
4. 同步更新 `nomi-agents/nomi` 的 `README.md` 与桌面端外链为无 `.html` 规范路径（旧 `.html` 链接依然被 301 永久兜底）。

---

## 3. 用户认证与账号后端设计（Cloudflare Workers + D1）

### 3.1 可插拔 OAuth 适配器契约（`OAuthProviderAdapter`）

底层采用 **MIT 许可**、基于 Web Fetch / Web Crypto 原生实现（零 Node 专属依赖）的轻量库：**`arctic`**（OAuth 2.0 授权与回调封装）与 **`jose`**（ES256 JWT 签发与 JWKS）。

```ts
// src/server/auth/providers/types.ts
export type AuthProviderId = 'google' | 'github'; // 后续新增渠道在此扩展

export interface ExternalIdentityProfile {
  provider: AuthProviderId;
  /** 第三方永久唯一不可变 ID（Google sub / GitHub 数字 user.id），绝不用邮箱或可变用户名 */
  providerSub: string;
  /** 归一化（trim + lowercase）且已验证的真实邮箱（必填，Fail-Closed） */
  verifiedEmail: string;
  displayName: string;
  /** 如 GitHub @handle，用于账号页展示 "GitHub (@xxx)" */
  providerUsername?: string;
  avatarUrl?: string;
}

export interface OAuthProviderAdapter {
  readonly id: AuthProviderId;
  createAuthorizationUrl(state: string, codeVerifier?: string): Promise<URL>;
  verifyCallback(code: string, codeVerifier?: string): Promise<ExternalIdentityProfile>;
}
```

> **后续扩展规范**：未来接入 Apple、Discord、飞书或微信等登录方式时，仅需在 `src/server/auth/providers/` 新增一个实现该接口的适配器并在注册表中登记；若新渠道不直接返回已验证邮箱（如微信），只需在 `/api/auth/:provider/callback` 阶段增加一次“补充验证邮箱”引导步骤，即可继续严守 `users.email NOT NULL UNIQUE` 约束，数据库零改表。

### 3.2 强制获取真实已验证邮箱的实现细则（核心红线）

#### GitHub OAuth（规避隐藏邮箱与 `noreply` 虚拟地址陷阱）

1. **强制请求 `user:email`**：授权 URL 固定 `scope=read:user user:email`。
2. **校验实际授予的 `scope`**：换取 Access Token 后检查返回的 `scope` 列表必须包含 `user:email`（防范用户在授权确认或 URL 中删减权限）。
3. **固定取不可变数字 ID**：请求 `GET https://api.github.com/user`，强制使用 `String(user.id)` 作为 `providerSub`（严禁用可修改、可被他人回收注册的 `user.login`）。
4. **不依赖 `GET /user` 的 `email` 字段**：即使开发者开启了 “Keep my email addresses private”，`GET /user` 会返回 `email: null`；服务端统一调用 `GET https://api.github.com/user/emails` 并严格过滤：

   ```ts
   const validEmails = emails.filter(
     (item) => item.verified === true && !item.email.toLowerCase().endsWith('@users.noreply.github.com'),
   );
   const picked = validEmails.find((item) => item.primary) ?? validEmails[0];
   if (!picked) {
     throw new AuthError('verified_email_required');
   }
   const verifiedEmail = picked.email.trim().toLowerCase();
   ```

#### Google OAuth

1. 固定请求 `scope=openid email profile`（使用 PKCE `S256`）。
2. 通过 `arctic` 校验 `id_token`（签名、`aud`、`iss`、`exp`），提取不可变的 `sub` 作为 `providerSub`。
3. 强制要求 `typeof claims.email === 'string' && claims.email.includes('@') && claims.email_verified === true`；任一不满足即抛 `AuthError('verified_email_required')`。
4. 统一执行 `claims.email.trim().toLowerCase()`（保留 `.` 与 `+`，兼容 Google Workspace 企业域名）。

### 3.3 唯一邮箱驱动的账号决策与自动合并状态机

```mermaid
flowchart TD
  Start["回调拿到 ExternalIdentityProfile<br/>(provider, providerSub, verifiedEmail)"] --> Mode{"请求模式?"}

  Mode -->|"mode = link (已登录态手动绑定)"| CheckSession["校验当前 Web Session<br/>得到 currentUserId"]
  CheckSession --> LinkLookup{"user_identities 是否已存在<br/>(provider, providerSub)?"}
  LinkLookup -->|"属于其他 user_id"| LinkConflict["拒绝并提示 identity_already_linked<br/>（绝不静默吞并他人账号）"]
  LinkLookup -->|"已属于自己"| LinkNoop["刷新身份资料并返回 /account"]
  LinkLookup -->|"不存在"| LinkInsert["插入 user_identities 指向 currentUserId<br/>（保留原 users.email 主邮箱不变）"]

  Mode -->|"mode = login (常规登录 / 注册)"| Step1{"1. 查 user_identities<br/>(provider, providerSub)"}
  Step1 -->|"已存在"| HitSub["直接登录对应 user_id<br/>更新 provider_email / username / avatar<br/>若仅此身份且新邮箱未被占用则同步 users.email"]
  Step1 -->|"不存在"| Step2{"2. 按归一化 verifiedEmail<br/>查 users.email"}
  Step2 -->|"命中已有用户"| AutoMerge["自动合并：插入新 user_identities<br/>关联到该已有 user_id 并登录"]
  Step2 -->|"不存在"| CreateNew["env.DB.batch 原子建号：<br/>插入 users (唯一 email) + user_identities"]
```

**解绑约束**：在 `DELETE /api/auth/identities/:provider` 中，后端强制检查该用户当前 `COUNT(*) FROM user_identities WHERE user_id = ?1` 必须 `> 1`，至少保留一种登录方式，防止账号变为不可登录的死号。

### 3.4 Cloudflare D1 完整表结构（`migrations/0001_init_auth.sql`）

```sql
-- 1. 用户主表（纯身份资料，零计费/API调度字段，强制非空全局唯一真实邮箱）
CREATE TABLE users (
  id              TEXT PRIMARY KEY,                  -- usr_<ulid>
  email           TEXT NOT NULL UNIQUE
                  CHECK (length(email) > 3 AND instr(email, '@') > 1),
  display_name    TEXT NOT NULL,
  avatar_url      TEXT,
  created_at      INTEGER NOT NULL,                  -- Unix ms
  updated_at      INTEGER NOT NULL
);

-- 2. 第三方身份绑定表（1 对多，天然支持后续拓展 Apple / 飞书 / 微信等渠道）
CREATE TABLE user_identities (
  id                TEXT PRIMARY KEY,                -- idn_<ulid>
  user_id           TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider          TEXT NOT NULL,                   -- 首期: 'google' | 'github'
  provider_sub      TEXT NOT NULL,                   -- Google sub / GitHub 数字 user.id
  provider_email    TEXT NOT NULL,                   -- 回调拿到的已验证真实邮箱
  provider_username TEXT,                            -- 如 GitHub @handle
  avatar_url        TEXT,
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL,
  UNIQUE(provider, provider_sub)
);
CREATE INDEX idx_identities_user ON user_identities(user_id);
CREATE INDEX idx_identities_email ON user_identities(provider_email);

-- 3. 官网 Web 会话表（对应 __Host-nomi_session HttpOnly Cookie，仅存哈希）
CREATE TABLE web_sessions (
  id              TEXT PRIMARY KEY,                  -- ws_<ulid>
  user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash      TEXT NOT NULL UNIQUE,              -- SHA-256(raw_session_token)
  user_agent      TEXT,
  ip_country      TEXT,                              -- 取 request.cf.country
  last_seen_at    INTEGER NOT NULL,
  expires_at      INTEGER NOT NULL,                  -- 30 天滑窗过期
  revoked_at      INTEGER,
  created_at      INTEGER NOT NULL
);
CREATE INDEX idx_web_sessions_user ON web_sessions(user_id);

-- 4. 客户端设备台账表（desktop | daemon | mobile）
CREATE TABLE devices (
  id              TEXT PRIMARY KEY,                  -- dev_<ulid>
  user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind            TEXT NOT NULL,                     -- 'desktop' | 'daemon' | 'mobile'
  name            TEXT NOT NULL,                     -- 主机名（脱敏截断）
  platform        TEXT NOT NULL,                     -- darwin-arm64 | windows-amd64 | linux-amd64 | ...
  app_version     TEXT,
  last_ip_country TEXT,
  last_seen_at    INTEGER NOT NULL,
  revoked_at      INTEGER,
  created_at      INTEGER NOT NULL
);
CREATE INDEX idx_devices_user ON devices(user_id);

-- 5. 客户端 PKCE 一次性授权码表（60 秒有效，DELETE ... RETURNING 原子单次消费）
CREATE TABLE oauth_codes (
  code_hash       TEXT PRIMARY KEY,                  -- SHA-256(raw_code)
  user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  client_id       TEXT NOT NULL,                     -- 'nomi-desktop' | 'nomi-mobile'
  redirect_uri    TEXT NOT NULL,
  code_challenge  TEXT NOT NULL,                     -- S256 PKCE challenge
  expires_at      INTEGER NOT NULL,
  created_at      INTEGER NOT NULL
);

-- 6. 客户端 Refresh Token 家族表（30 天有效，支持轮转与重放检测）
CREATE TABLE refresh_tokens (
  id              TEXT PRIMARY KEY,                  -- rtk_<ulid>
  family_id       TEXT NOT NULL,
  user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_id       TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  token_hash      TEXT NOT NULL UNIQUE,              -- SHA-256(raw_refresh_token)
  replaced_by     TEXT,
  used_at         INTEGER,
  expires_at      INTEGER NOT NULL,
  revoked_at      INTEGER,
  created_at      INTEGER NOT NULL
);
CREATE INDEX idx_rt_family ON refresh_tokens(family_id);
CREATE INDEX idx_rt_device ON refresh_tokens(device_id);
```

- 上游 OAuth 临时上下文（`state`、Google PKCE `code_verifier`、`mode`、`returnTo` 以及客户端 `client_id` / `redirect_uri` / `code_challenge` / `client_state`）存入**签名加密（AES-256-GCM，密钥来自 `OAUTH_STATE_SECRET`）的短期 HttpOnly Cookie（TTL 10 分钟）**，避免在 D1 中堆积未完成的登录脏行。
- 定时清理过期的 `oauth_codes`、`web_sessions` 与 `refresh_tokens` 可通过 Worker Cron Trigger 每日执行一次 SQL 删除。

### 3.5 双端会话与「官网 ↔ 桌面端」免二次登录协同流

```mermaid
sequenceDiagram
  autonumber
  participant UI as Nomi 视图 (UserMenu / 设置)
  participant Go as Go 内核 (internal/core/app/account)
  participant Keyring as OS 钥匙串 (go-keyring)
  participant Browser as 系统浏览器
  participant Web as nomi-web (https://withnomi.app)
  participant IdP as Google / GitHub

  UI->>Go: account.startLogin({ provider })
  Go->>Go: 生成 PKCE verifier/challenge + state<br/>启动本机 127.0.0.1:0/callback (5min 超时)
  Go->>Browser: shell.OpenExternal("https://withnomi.app/login?client_id=nomi-desktop&redirect_uri=http://127.0.0.1:PORT/callback&code_challenge=...&state=...&provider=...")

  alt 浏览器已有有效 __Host-nomi_session
    Browser->>Web: 加载 /login（携带同源 Cookie）
    Web-->>Browser: 展示「继续以 头像 昵称 (email) 授权登录 Nomi 桌面端」<br/>（及「切换其他账号」）
    Browser->>Web: 用户点击确认 -> POST /api/oauth/approve
  else 浏览器未登录（或用户点击指定 provider 直跳）
    Browser->>Web: GET /api/auth/:provider/start（写 AES-GCM 事务 Cookie）
    Web-->>Browser: 302 跳转至 Google / GitHub
    Browser->>IdP: 用户完成授权
    IdP-->>Browser: 302 回 /api/auth/:provider/callback?code=...&state=...
    Web->>IdP: 换 Token + 校验不可变 ID 与已验证真实邮箱
    Web->>Web: D1 查/归并/建号 + 写 web_sessions Cookie
  end

  Web->>Web: 签发 60 秒一次性 nomi_code（存 SHA-256 哈希）
  Web-->>Browser: 302 -> http://127.0.0.1:PORT/callback?code=nomi_code&state=...
  Browser->>Go: 命中本机回环回调，返回 302 -> https://withnomi.app/auth/done
  Go->>Go: 常量时间校验 state，关闭监听
  Go->>Web: POST /api/oauth/token (nomi_code + code_verifier + deviceMeta)
  Web->>Web: D1 DELETE ... RETURNING 原子单次消费 + 校验 S256 PKCE
  Web-->>Go: accessToken (15m ES256 JWT) + refreshToken (30d) + deviceId + user
  Go->>Keyring: 存储令牌（绝不落明文文件）
  Go-->>UI: 广播 account.changed({ status: 'signed_in', user })
```

#### 安全细节与防重放策略

- **Web 端 CSRF 防护**：所有状态变更接口（`/api/auth/logout`、`/api/auth/identities/*`、`/api/auth/devices/*`、`/api/oauth/approve`）均校验请求头 `Origin` 必须严格等于 `https://withnomi.app`（本地开发为 `http://localhost:3000`）。
- **Access Token**：ES256（ECDSA P-256）JWT，有效期 **15 分钟**，Payload 仅包含 `{ sub, did, iat, exp, jti }`；公钥通过 `/.well-known/jwks.json` 暴露并做边缘缓存。
- **Refresh Token 轮转与并发宽限**：每次刷新签发新 32 字节随机 Refresh Token，用条件更新将旧令牌标记 `used_at` 与 `replaced_by`；设置 **10 秒弱网并发宽限窗口**（防止双请求竞态误杀）；超出宽限窗口再次携带已轮转的旧令牌，立即触发 **Reuse Detection**，吊销整个 `family_id` 并将对应 `device_id` 标为 `revoked_at` 强制重新登录。
- **重定向 URI 白名单**：`/api/oauth/approve` 与 `/api/oauth/token` 严格校验 `client_id=nomi-desktop` 的 `redirect_uri` 必须匹配 `^http://127\.0\.0\.1:\d{1,5}/callback$` 或 `nomi://auth/callback`，杜绝开放重定向漏洞。

---

## 4. Web 前端设计（`nomi-web` 新增页面与顶栏挂件）

1. **官网顶栏 `<HeaderAuthSlot />`（客户端组件）**
   - 静态/SSG 页面首屏不依赖 Cookie；浏览器挂载后静默请求 `GET /api/auth/me`。
   - 未登录：渲染克制的 `Sign in / 登录` 链接（跳转 `/login` 或 `/zh/login`）。
   - 已登录：渲染圆形头像（`<img>` `onError` 自动回退首字母头像，避免个别网络环境拉取 Google/GitHub 头像失败出现破图）+ 下拉菜单（主邮箱、进入 `/account`、退出登录）。
2. **`/login` 与 `/zh/login`（二合一登录与授权页）**
   - 延续 Warm Ink 暖墨极简风格；未登录态仅展示「Continue with GitHub」与「Continue with Google」两个高对比按钮，并附清晰隐私说明：“登录完全可选；Nomi 不会上传你的本地对话、代码或模型 API Key”。
   - 携带桌面端 PKCE 参数且已登录态：直接展示当前用户卡片与「授权登录 Nomi 桌面端」主按钮（附「切换其他账号」入口）。
   - 错误态友好映射：
     - `verified_email_required`：明确提示未能获取到已验证的真实邮箱，引导前往 GitHub Settings → Emails（或 Google 账号设置）完成邮箱验证后重试；
     - `identity_already_linked`：提示该第三方账号已绑定到另一个 Nomi 账号；
     - `oauth_state_invalid` / `oauth_cancelled`：提示授权已过期或已取消，提供一键重试按钮。
3. **`/auth/done`（回调完成页）**
   - 桌面端本机回环命中后浏览器跳转至此，显示「已完成登录，可关闭此标签页返回 Nomi」。
   - 若用户因防火墙拦截回环端口未能自动回传，提供 `nomi://auth/callback` 深链手动唤醒兜底说明与按钮。
4. **`/account` 与 `/zh/account`（Web 个人中心）**
   - **个人资料卡**：头像、可编辑显示名、只读唯一验证邮箱徽章。
   - **登录方式管理卡**：展示 Google 与 GitHub 绑定状态（含身份邮箱与 `@handle`），支持一键绑定另一个渠道或解绑（后端强校验至少保留 1 个渠道）。
   - **已登录设备与会话列表**：区分当前浏览器会话、其他网页会话以及 Nomi Desktop 设备（展示主机名、平台、版本、最近活跃国家与时间），支持单台踢出或「退出其他所有设备」。
   - **危险操作区**：永久注销并删除当前账号及所有关联数据（`ON DELETE CASCADE`）。

---

## 5. Nomi 桌面端前后端接入设计（`nomi-ai` 主仓）

### 5.1 Go 内核后端（严守 `AGENTS.md` 与 `internal/archguard` 红线）

- **包位置**：`apps/desktop-go/internal/core/app/account/`（不新增 `internal/core` 顶层目录，满足 `archguard` 的 `TestCoreTopLevelLayout`）。
- **单文件职责拆分**（严格保证单文件 `< 1000` 行）：
  - `types.go`：领域模型、脱敏快照结构与状态枚举；
  - `pkce.go`：提炼复用 `internal/core/app/plugins/oauth_bridge.go` 中的回环 `127.0.0.1:0` 监听、PKCE S256、常量时间 `state` 校验与回调 HTML/重定向响应；
  - `client.go`：调用 `NOMI_AUTH_BASE_URL`（默认 `https://withnomi.app`，开发联调可覆写为 `http://localhost:3000`）的 `/api/oauth/token`、`/api/oauth/refresh` 与设备/资料接口；
  - `service.go`：生命周期管理、定时静默续期、深链回调接入与事件广播。
- **壳层隔离**：严禁导入 `internal/shell/wailsshell`；拉起系统浏览器一律通过既有 `shell` 端口。
- **凭据安全存储**：
  - 复用 `apps/desktop-go/internal/core/foundation/security`（`go-keyring`），将 `access_token` 与 `refresh_token` 仅写入系统钥匙串（服务名自动隔离正式版 `Nomi` 与开发版 `Nomi Dev`）。
  - `userData/account/profile.json`（权限 `0600`，原子写）仅缓存非敏感快照：`{ userId, email, displayName, avatarUrl, providers, deviceId, updatedAt }`，用于离线冷启动即时展示。
- **离线宽容策略**：
  - 启动或后台续期遇到断网、DNS 失败、超时或服务端 5xx 时，保留本地钥匙串与已登录资料快照（仅标记 `online: false`），**绝不因为一次网络抖动就把用户踢下线**。
  - 仅当服务端明确返回 `401 invalid_grant`（设备被远程踢出或 Refresh Token 被吊销）时，才清空钥匙串与本地快照并推送 `account.changed({ status: 'signed_out', reason: 'session_revoked' })`。
- **深链兜底**：在 `nomi://` 协议分发中增加 `nomi://auth/callback?code=...&state=...` 路由，交由 `account.Service.HandleDeepLinkCallback` 完成换票（仍严格校验进程内保存的 `state` 与 `code_verifier`）。

### 5.2 契约层（`packages/contract`）

在 `packages/contract/src/app/shell.ts`（或拆分对应子模块）新增 `account.*` 命名空间，改完后运行 `node scripts/go-contract/gen.mjs` 生成 Go 类型与路由表：

| 过程 / 事件              | 类型     | 作用                                                                                               | `remotePolicy` |
| ------------------------ | -------- | -------------------------------------------------------------------------------------------------- | -------------- |
| `account.state`          | query    | 返回脱敏登录态（`signedOut` / `signingIn` / `signedIn`）、`online`、`user`、`deviceId`（零 Token） | `local-only`   |
| `account.startLogin`     | mutation | 入参 `{ provider?: 'google' \| 'github' }`，开启本机回环并拉起系统浏览器                           | `local-only`   |
| `account.cancelLogin`    | mutation | 中止进行中的登录并立即销毁回环监听                                                                 | `local-only`   |
| `account.signOut`        | mutation | 尽力通知服务端撤销当前设备 Refresh Token，并彻底清空本地钥匙串与快照                               | `local-only`   |
| `account.refreshProfile` | mutation | 手动向云端拉取最新昵称、头像与已绑定渠道列表                                                       | `local-only`   |
| `account.listDevices`    | query    | 获取当前账号下的已登录设备台账                                                                     | `local-only`   |
| `account.revokeDevice`   | mutation | 入参 `{ deviceId: string }`，远程踢出指定设备                                                      | `local-only`   |
| `account.openWebAccount` | mutation | 通过系统浏览器打开 `https://withnomi.app/account`                                                  | `local-only`   |
| `account.changed`        | event    | 登录态、离线态或资料变更实时推送给 `['chat', 'settings']`                                          | `local-only`   |

> **跨机隔离**：全部 `account.*` 过程强制标注 `remotePolicy: 'local-only'`、`surfaces: ['chat', 'settings']`。当用户在左下角切换到远程电脑或无头服务器 `nomi-daemon` 时，绝不会向远端转发本机账号凭据或操作。

### 5.3 React 视图层（`packages/ai-chat` + `packages/i18n`）

1. **左下角控制中心（`packages/ai-chat/src/components/UserMenu/index.tsx`）**
   - **未登录**：底栏触发按钮维持当前计算机名与首字母头像不变；展开菜单最顶部放一行克制的紧凑登录条（高度令牌 `--cd-control-h-sm`），左侧显示「登录 Nomi」，右侧放 GitHub / Google 两个快捷图标按钮（只用 `aria-label` + `FloatingTip`，**严禁加原生 `title`**）。
   - **已登录**：菜单顶部展示用户卡片（头像 + 昵称 + 唯一邮箱 + 跳转设置账号页）；底栏触发按钮优先展示用户昵称（若当前切到了远程主机，保留远程主机状态点与副标识，确保跨机状态清晰无混淆）。
2. **设置页账号区块**
   - 在 `设置 → 常规` 顶部（或独立 `账号` 分区）渲染账号管理卡片：
     - 未登录：简短说明“登录可选，不影响本地使用”，提供「使用 GitHub 登录」「使用 Google 登录」按钮；
     - 已登录：展示头像、昵称、唯一验证邮箱、已绑定渠道徽章（Google / GitHub）、设备管理列表、「在官网管理账号」按钮与「退出登录」（二次确认统一使用 `ConfirmDialog` 的 `confirmDialog`，严禁 `window.confirm`）。
3. **工程与合规约束**
   - 样式严格使用 CSS Modules + `var(--cd-*)` 设计令牌（通过 `pnpm check:frontend` 校验）。
   - 所有新增界面文案同步写入 `packages/i18n/src/locales/{zh,en}`，并执行 `pnpm i18n:sync` 同步至 `apps/desktop-go/internal/core/i18n/locales`（通过 `pnpm check:i18n`）。
   - 产品名使用 `@nomi-ai/types` 的 `brand.appName` 或 `Nomi`，禁止在源码/文案中单独出现硬编码角色中文名（通过 `pnpm check:character-leak`）。

---

## 6. 分阶段落地实施计划（Roadmap & Checklist）

### Phase 1：创建私有仓库 `nomi-agents/nomi-web` 与 Next.js (`vinext`) 基座初始化

- [ ] 在 `nomi-agents` 组织下创建私有仓库 `nomi-agents/nomi-web`。
- [ ] 在与 `nomi-ai` 同级的 `d:\self_git\nomi-web` 初始化 Next.js App Router + `vinext` 工程并关联远端。
- [ ] 配置 `cloudflare.config.ts`（`compatibility_date`、`observability.enabled` + `observability.traces.enabled`、`DB` D1 绑定）与 `migrations/0001_init_auth.sql`。
- [ ] 迁移 `public/assets/*`、`content/docs/**` 与 `scripts/sync-docs.mjs`、`scripts/sync-screenshots.mjs`、`scripts/check-i18n.mjs`。

### Phase 2：官网全量页面与文档中心 Next.js 化迁移

- [ ] 迁移 Warm Ink 样式令牌（`src/styles/*`）与双语强类型词典（`src/i18n/{en,zh}.ts`）。
- [ ] 迁移 7 张双语营销/社区页（`/`、`features`、`download`、`changelog`、`privacy`、`contributors`、`sponsor` 及 `/zh/*`）。
- [ ] 迁移文档中心（`/docs`、`/docs/[slug]`、`/zh/docs/*` 及全文搜索索引 `search.json`）。
- [ ] 实现 `/api/releases/latest` 边缘缓存代理，接入 OS 自动预选下载按钮。
- [ ] 完整迁移 SEO / GEO 资产（`sitemap.ts`、`robots.ts`、`llms.txt/route.ts`、JSON-LD 消歧声明）与 `next.config.mjs` 全量旧 `.html` & `/en/*` 301 重定向并逐条验证。

### Phase 3：Cloudflare D1 认证后端 + Web `/login` & `/account` 前端

- [ ] 实现 `OAuthProviderAdapter`、`google.ts` 与 `github.ts`（强制校验 `user:email`、过滤 `@users.noreply.github.com`、验证 `email_verified === true`、不可变 `provider_sub`）。
- [ ] 实现 D1 账号查询/自动归并/手动绑定/解绑门禁、`web_sessions` 同源 Cookie 会话、ES256 JWT + `/.well-known/jwks.json`。
- [ ] 实现 PKCE 一次性 `oauth_codes` 原子消费、Refresh Token 家族轮转 + 10 秒宽限 + 重放整族吊销。
- [ ] 实现 `<HeaderAuthSlot />`、`/login`（及 `/zh/login`）、`/auth/done`、`/account`（及 `/zh/account`）。
- [ ] 补齐单元测试与本地 `workerd` + D1 集成测试（重点覆盖：隐藏邮箱 GitHub 登录、无已验证邮箱阻断、同邮箱双渠道自动合并、跨账号绑定冲突、Refresh Token 重放检测）。

### Phase 4：`nomi-ai` 桌面端接入与双端联调上线

- [ ] Go 内核实现 `apps/desktop-go/internal/core/app/account`（回环 PKCE、`nomi://auth/callback` 兜底、Keyring 存储、离线宽容）并在 `main.go` 接线。
- [ ] `packages/contract` 新增 `account.*`（全量 `local-only`），运行 `node scripts/go-contract/gen.mjs` 同步 Go 侧。
- [ ] `packages/ai-chat` 接入 `UserMenu` 顶部登录入口/用户卡片与设置页账号管理区块，补齐 `packages/i18n` 并执行 `pnpm i18n:sync`。
- [ ] 全量门禁通过：`pnpm typecheck`、`pnpm lint`、`pnpm check:i18n`、`pnpm check:frontend`、`pnpm check:character-leak`、`cd apps/desktop-go && go vet ./... && go test ./...`。
- [ ] 部署 `nomi-web` 至 Cloudflare Workers，配置 Google / GitHub OAuth 生产回调 URL 与 Secrets，完成 `withnomi.app` DNS 零停机切换并核验旧链接 301。
