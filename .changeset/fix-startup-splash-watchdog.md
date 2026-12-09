---
'@nomi-ai/desktop-go': patch
'@nomi-ai/ai-chat': patch
---

fix(startup): 开屏不再可能永久卡住 —— 页面侧加一条不依赖 JS 定时器的 CSS 退场（跑在合成线程上），宿主侧在页面加载 10 秒后用探针确认对话页还活着：开屏没退就藏起来，整页 JS 停摆就重载（最多 2 次，日志写进 app.log）。修 Win10 上「一直停在启动动画、点跳过也没反应」
