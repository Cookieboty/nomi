---
'@nomi-ai/ai-sdk-client': patch
---

fix(chat): 新增 E_RUNTIME_UNRESOLVED 提示，恢复待确认时不再显示未知错误

`ai-sdk-client` 的错误提示映射新增 `E_RUNTIME_UNRESOLVED`：标题「需要先确认会话恢复方式」、说明提示按恢复横幅选择处理方式后再发送，不再落到「发生了未知错误」的兜底文案。
