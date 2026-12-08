---
'@nomi-ai/desktop-go': patch
---

fix(chat): 发送遇到失效绑定时自动重新绑定一次

原生底座升级（可执行文件大小 / 时间或驱动版本变化）后，托管会话持久化的绑定与当前目标身份不再一致，此前发送与「重试」会直接失败并报 `conversationruntime: binding incompatible with target identity`。现在桌面发送按手机端同一策略自愈一次：可安全放弃的中断态先放弃，再同底座重新选择（按当前配置重建绑定并交接历史），然后用新的 generation 重发；仍失败时保留原错误。
