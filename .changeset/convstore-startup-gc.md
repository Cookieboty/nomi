---
'@nomi-ai/desktop-go': patch
---

**desktop-go:** the conversation store now tidies itself up at startup (`convstore.GC`) — it reaps empty shells that were never used (no messages, no CLI tab, not the current or most recent conversation, older than 24 hours), previews and per-conversation lock files that no longer belong to anything, and nothing else: conversations with messages, deletion fences, CLI tab mirrors and detached records are never touched, and historical orphan message files are left exactly as they are. Losing an index row is no longer silent either — rows without a usable id, duplicate rows (the one with more messages wins) and message files that have no index row and no fence are all logged, while `TestNewConversationStaysAcrossRestartsAndWrites` pins the invariant that a conversation without an explicit permanent delete keeps both its row and its content across restarts, GC and index healing.
