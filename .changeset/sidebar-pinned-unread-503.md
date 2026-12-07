---
'@nomi-ai/contract': minor
'@nomi-ai/i18n': patch
---

feat(sidebar): global Pinned section, clearer live/unread states, manual mark read/unread (#503 / 侧栏全局「已置顶」分区、运行与未读状态更醒目、手动标记已读/未读)

Adds `harness.tabMarkUnread` and an `unreadAt` field on `conversations.runtimeUpdateMeta` so a conversation's unread state is stored in its metadata (CLI tab or Nomi conversation) instead of only in memory: manual "Mark as unread / read" now survives switching conversations and restarting the app, and is cleared when the conversation is opened. Pinned conversations are collected into a collapsible "Pinned" section at the top of the sidebar (sorted by pin time, deduplicated from their project groups, with a project-name badge), running / queued rows show a spinner and row highlight, unread rows get a bold title and an end-of-row dot, and errors get a high-contrast warning badge. Adds the "Mark as unread" / "Mark as read" strings in both languages.

新增 `harness.tabMarkUnread` 与 `conversations.runtimeUpdateMeta` 的 `unreadAt`：会话未读状态写进元信息（CLI 标签或 Nomi 对话），不再只在内存里。手动「标记为未读 / 已读」切走会话、重启应用都还在，点开会话时清掉。置顶的会话集中到侧栏顶部可折叠的「已置顶」分区（按置顶时间排序、从项目组去重、带项目名角标）；运行中 / 排队显示转圈与行高亮，未读标题加粗并在行尾显示圆点，出错显示高对比度警示角标。中英文同步新增「标记为未读 / 标记为已读」。
