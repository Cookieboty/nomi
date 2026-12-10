---
'@nomi-ai/contract': patch
'@nomi-ai/i18n': patch
---

fix(desktop): 蜂群首次启动报 Invalid output、历史会话缺原件时整轮失败

- swarm 快照的 preferredCLIs / workers / board / mentions / changedFiles 保持 `[]`，不再因为
  `append([]T(nil), 空...)` 变成 JSON null 而让 `swarm.start` 输出校验失败；顺手补契约侧回归测试
- 加附件索引之前的历史会话，图片 / 文件引用找不到原件时降级成一行说明，其余内容照常发送；
  老图还留在 chat/images 下时补登记后照旧能看
