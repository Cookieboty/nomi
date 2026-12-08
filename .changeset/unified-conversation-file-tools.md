---
'@nomi-ai/ai-chat': patch
'@nomi-ai/desktop-go': patch
---

fix(chat): reuse existing filesystem tools for discovering and reading conversation attachments; keep view_image as the only attachment-specific model tool, preserving immutable snapshots and scoped cleanup.
