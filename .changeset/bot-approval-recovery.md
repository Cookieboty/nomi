---
'@nomi-ai/ai-chat': patch
'@nomi-ai/desktop-go': patch
'@nomi-ai/i18n': patch
---

fix(bots,chat): Restrict parallel connector steps to automatic reads, stop external writes when the journal is unavailable, and recover approved steps after a restart. Show editable action parameters in both chat and the approval inbox. Retain the original custom agent prompt and model when retrying an interrupted turn.
