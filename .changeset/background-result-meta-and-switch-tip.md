---
'@nomi-ai/desktop-go': patch
'@nomi-ai/ai-chat': patch
---

fix(delegate,ai-chat): 后台任务与委派回写消息补齐实际执行底座、模型、耗时与用量元信息，并在主对话切换底座/模型提示比对时跳过后台回写与纯占位卡片，避免从后台返回后误报切换底座。
