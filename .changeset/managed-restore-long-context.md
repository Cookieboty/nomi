---
'@nomi-ai/desktop-go': patch
---

fix(chat): 重启后还原托管会话的长上下文设置，避免绑定失效

应用重启恢复托管会话时只还原了来源、模型、账号、权限档与思考深度，长上下文 / 上下文窗口没有还原；它们参与原生启动身份（LaunchFingerprint），导致目标身份与持久化绑定不一致，发送与「重试」被 fail-closed 拒绝（`conversationruntime: binding incompatible with target identity`）。现在按会话 meta 里记录的长上下文（与所选模型一致时）一并还原。
