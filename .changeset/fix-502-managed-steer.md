---
'@nomi-ai/contract': minor
'@nomi-ai/i18n': patch
---

fix(chat): managed main Steer — honest insert/queue UX and queue-only fallback (#502 / 托管主对话运行中插入与排队提示)

Adds `capabilities.steer` and the `conversations.runtimeSteer` procedure so the view can insert a message into a running managed turn (Enter) while Ctrl/⌘+Enter still queues until the turn ends. Backends that cannot take a mid-turn insert report `capabilities.steer` as unsupported, the composer then honestly shows queue-only copy and sends as a queue instead of pretending the message was inserted; `accepted: false` (turn already finished / backend refuses) also falls back to queueing. Pending messages can switch between queue and insert, and stopping to send now uses the explicit "Stop and send now" control instead of Esc. Updates the pending/steer copy in both languages.

新增 `capabilities.steer` 与 `conversations.runtimeSteer` 契约：托管的进行中主对话可以用 Enter 插入一条消息，Ctrl/⌘+Enter 仍按排队处理到本轮结束。不支持中途插入的底座会如实显示「仅排队」提示并按排队发送，不假装插进去了；返回 `accepted: false`（本轮已结束或后端不收）同样回退为排队。待发消息可在排队与插入之间切换，打断本轮改用「停止并立即发送」按钮而不是 Esc。同步更新中英文提示文案。
