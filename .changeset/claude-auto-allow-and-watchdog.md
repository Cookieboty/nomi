---
'@nomi-ai/desktop-go': patch
---

fix(harness,tasks): 修复 Claude Code 会话级自动放行误包 control_request 导致永久卡死的协议缺陷；为 Claude 轮次补充 15 分钟静默超时看守并打通后台同步委派真实活动心跳，防止子任务卡死后长时间无法被看守发现。
