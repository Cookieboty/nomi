/**
 * 不发卡、不进百分位、其事件也不记到任何人头上的账号：
 * - 普通 bot：type 为 Bot，login 含 `[bot]`，或以 bot 结尾 / 把 bot 当作独立片段
 *   （dependabot、renovate[bot]）。不按任意子串排除，以免误伤 Cookieboty。
 * - 能认出的 AI 编程代理 GitHub 身份：Cursor（cursoragent、cursor-agent、cursor[bot]）
 *   与 Claude（claude、claude[bot]、claude-code）。只认账号本身，不猜某次提交是不是人用这些工具写的。
 */

const CODING_AGENT_KEYS = new Set([
  'cursor',
  'cursoragent',
  'cursorbot',
  'cursoragentbot',
  'cursorai',
  'claude',
  'claudecode',
  'claudebot',
  'claudeagent',
  'claudecodebot',
  'claudecodeagent',
  'anthropicclaude',
  'anthropicclaudecode',
  'claudeai',
  'copilot',
  'githubcopilot',
  'copilotsweagent',
  'codex',
  'openaicodex',
  'codexagent',
  'devin',
  'devinai',
  'cognitiondevin',
  'sweepai',
  'coderabbitai',
  'sourceryai',
  'geminicodeassist',
  'googlelabsjules',
  'windsurf',
  'aider',
  'junie',
]);

const CODING_AGENT_NAMES = new Set([
  'cursor agent',
  'cursor bot',
  'claude',
  'claude code',
  'github copilot',
  'copilot',
  'openai codex',
  'codex',
  'devin',
  'devin ai',
  'coderabbit',
  'gemini code assist',
  'jules',
]);

function loginKey(login: string): string {
  return login
    .toLowerCase()
    .replace(/\[bot\]$/i, '')
    .replace(/[^a-z0-9]+/g, '');
}

export function isBot(login: string, type?: string | null): boolean {
  if ((type ?? '').toLowerCase() === 'bot') return true;
  const value = login.toLowerCase();
  if (value.includes('[bot]')) return true;
  return value.endsWith('bot') || /(^|[^a-z0-9])bot([^a-z0-9]|$)/.test(value);
}

/** Cursor / Claude 这类编程代理的 GitHub 登录名或显示名。 */
export function isCodingAgent(login: string, name?: string | null): boolean {
  const key = loginKey(login);
  if (CODING_AGENT_KEYS.has(key) || key.startsWith('cursoragent') || key.startsWith('claudecode')) {
    return true;
  }
  const display = (name ?? '').trim().toLowerCase().replace(/\s+/g, ' ');
  return CODING_AGENT_NAMES.has(display);
}

/** bot 或可识别的 AI 编程代理。这些账号的贡献整段丢弃。 */
export function isExcludedAccount(
  login: string,
  type?: string | null,
  name?: string | null,
): boolean {
  return isBot(login, type) || isCodingAgent(login, name);
}
