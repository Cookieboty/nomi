---
---

fix(cli): 修复 Windows 上「Agents 与账号」探测不到本机 CLI 的问题：识别 Codex 桌面端自带的 CLI（%LOCALAPPDATA%\OpenAI\Codex\bin\<hash>\codex.exe）与 ReClaude 托管的 Claude Code（~/.rec），不再显示为未安装。
