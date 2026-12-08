---
'@nomi-ai/ai-sdk-client': patch
'@nomi-ai/ai-chat': patch
'@nomi-ai/desktop-go': patch
---

fix(chat): 会话恢复待确认时显示「需要先确认会话恢复方式」而不是未知错误

托管发送遇到「binding state unknown; caller must resolve」（重启后冷恢复无法证明、需要用户显式选择恢复方式）时，内核发送路径返回 `RUNTIME_UNRESOLVED`；客户端把它包装为 `E_RUNTIME_UNRESOLVED`，提示标题为「需要先确认会话恢复方式」，说明提示按横幅选择恢复方式后再发送，不再显示「发生了未知错误」和英文原始报文。其他契约路径（如取消）错误码不变。
