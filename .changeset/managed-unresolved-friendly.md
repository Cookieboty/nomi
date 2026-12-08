---
'@nomi-ai/ai-chat': patch
'@nomi-ai/desktop-go': patch
---

fix(chat): 会话恢复待确认时返回 RUNTIME_UNRESOLVED 并展示恢复提示

托管发送遇到「binding state unknown; caller must resolve」（重启后冷恢复无法证明、需要用户显式选择恢复方式）时，发送路径返回 `RUNTIME_UNRESOLVED`；界面提示改为「需要先确认会话恢复方式」，引导按恢复横幅选择处理方式后再发送。其他契约路径（如取消）的错误码保持不变。
