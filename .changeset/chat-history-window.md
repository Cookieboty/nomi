---
'@nomi-ai/contract': patch
'@nomi-ai/ai-chat': patch
---

首屏分页加载会话消息（display 瘦身 + 字节预算），向上翻页真实拉取更早历史；发送/压缩再取 full（含 steps）。
