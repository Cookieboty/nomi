---
'@nomi-ai/ai-chat': patch
'@nomi-ai/contract': patch
'@nomi-ai/desktop-go': patch
'@nomi-ai/i18n': patch
---

Wire managed-conversation custom agents and prompt hooks via runtimeSend systemExtra, register enabled external agent drivers into mainchat as ext.<id> (exec/HTTP/ACP/stream-json), and fire turn:finished hooks after chat turns.
