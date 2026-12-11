---
'@nomi-ai/ai-chat': patch
'@nomi-ai/desktop-go': patch
---

**chat:** retrying an interrupted turn now resumes from the last completed step instead of replaying the whole turn. When a turn dies mid-flight (gateway disconnect, dropped stream) the retry used to rewind the conversation back to the user message and send that text again — every completed tool call was thrown away and re-run, the context doubled, and the workspace was left unrolled-back. The retry button now reuses the same user entry (`runtimeSend` with `retry: true`, an entry point that already existed but was not wired to the button): completed steps and tool results stay in the conversation, and the kernel keeps the interrupted half-written reply out of the request history, so the model picks up where it stopped. Editing the message before resending still rewinds as before.
