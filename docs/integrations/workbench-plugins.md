# 工作台插件的安装与热重载

从 2.6.3 起，桌面端的 `.nomiplugin` 统一在 **「设置 → 插件市场」** 安装与管理。应用安装包和市场目录本身都不会启用插件。旧版注册表没有记录可验证的下载来源，升级后旧插件会标记为「需从市场重新安装」。原设置和已保存的 Studio 文档仍然保留，无需卸载。

## 安装和替换

Nomi 默认预置三个官方只读联邦市场源：[`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters)、[`nomi-agents/nomi-themes`](https://github.com/nomi-agents/nomi-themes) 与 [`nomi-agents/nomi-workbench`](https://github.com/nomi-agents/nomi-workbench)（首批含空间画板 `nomi.studio.canvas` 与产物库 `nomi.artifact-library`）。应用启动时会在后台异步预拉取目录索引（自动走当前激活代理）并缓存到 `userData/plugins/marketplace-cache.json`，同时支持直接从本地导入 `.nomiplugin` 归档包。

1. 打开 **「设置 → 插件市场」**（统一筛选 **全部 / 角色 / 主题 / 工作台扩展 / 模型供应商 / 已安装**）。添加发布者提供的 HTTPS 目录地址，或刷新已有目录。
2. 选择插件并安装。纯资产角色/主题包（`TierSafe`）校验通过后自动启用；下载或本地导入的主题 `.nomiplugin` 会**自动启用并切换激活**，主题套装附带的布局、动态背景和样式仅在该主题激活期间生效。沙箱和原生插件需要确认权限并启用。若旧插件尚未在任何目录发布，需要先让发布者提供目录。
3. 后续可在同一目录下「重新安装」同一个版本，也可以选择另一个版本并确认「替换版本」。市场按需下载，校验 SHA-256、清单身份及入口文件。下载、校验或安装登记失败时保留原包。
4. 同一来源且权限没有增加时，替换保留启用状态。更换目录来源、提升信任等级或新增权限时，宿主清除原授权并停用插件。请核对新版声明再启用。
5. 已安装卡片上的「重载插件」会重新读取当前安装包，不会向市场下载新包。更新市场目录后需要手动选择要安装的版本。

## 发布

使用 `nomi-plugin pack <dir> [out.nomiplugin]` 打包。目录 JSON 的 `plugins` 数组中，每项提供 `id`、`version`、本地化 `name`、HTTPS `downloadUrl` 和包的十六进制 `sha256`。包根目录的 `manifest.json` 应和目录中的 ID、版本一致。同版本替换文件时也要更新摘要。

## 保留画板视图

宿主在同一标签页重建 iframe 和通信通道，并重新传入原文档的 `docId`、项目和会话。已保存的内容由 Studio 管理。插件应及时保存编辑，重载会销毁旧脚本的内存。

使用 `@nomi-ai/plugin-sdk/client` 时，可以在缩放或选区变更结束时保存视图状态。每个视图最多保存 64 KiB 的 JSON，宿主只在内存中保留该视图最近一次成功保存的快照。关闭页面、切换文档、停用插件或重启应用后不可依赖该快照。

```ts
import { defineStudioPlugin } from '@nomi-ai/plugin-sdk/client';

const client = await defineStudioPlugin();
const saved = client.init.viewState;
const zoom = typeof saved?.zoom === 'number' ? saved.zoom : 1;

async function onZoomEnd(nextZoom: number) {
  await client.saveViewState({ zoom: nextZoom });
}
```

插件应使用新的握手信息发起调用。上一次加载的 `mountId` 和端口会在替换时失效。
