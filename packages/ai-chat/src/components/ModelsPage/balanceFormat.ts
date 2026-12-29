import { cliName, isBuiltinCliId } from '@nomi-ai/cli-catalog';
import { t } from '@nomi-ai/ui';

import {
  WIRES,
  type BalanceResult,
  type GatewayState,
  type ProviderView,
  type Wire,
} from '../../services/gatewayClient';

/**
 * 格式化余额或 Coding Plan 配额摘要：
 * - 有数值 amount 时返回带币种符号的金额；
 * - 无 amount 但有 usedPercent / windows 时返回剩余百分比文案；
 * - 其他情况统一返回 '—'。
 */
export function formatBalanceAmount(res?: BalanceResult): string {
  if (!res || res.status !== 'ok') return '—';
  if (typeof res.amount === 'number' && Number.isFinite(res.amount)) {
    const num = res.amount.toFixed(2);
    const cur = (res.currency ?? '').trim().toUpperCase();
    if (cur === 'CNY' || cur === 'RMB') return `¥${num}`;
    if (cur === 'USD') return `$${num}`;
    if (cur === 'EUR') return `€${num}`;
    if (cur) return `${cur} ${num}`;
    return num;
  }
  const pct =
    typeof res.usedPercent === 'number' && Number.isFinite(res.usedPercent)
      ? res.usedPercent
      : res.windows && res.windows.length > 0
        ? Math.max(...res.windows.map((w) => w.usedPercent))
        : undefined;
  if (typeof pct === 'number' && Number.isFinite(pct)) {
    const rem = Math.max(0, Math.min(100, Math.round(100 - pct)));
    return t('ui.usage-tools.remaining', rem);
  }
  return '—';
}

/**
 * 查找当前服务商被哪些客户端（主对话与各外部智能体）引用。
 */
export function providerUsedBy(
  providerId: string,
  clients: GatewayState['clients'] | undefined,
  appName: string,
): string[] {
  if (!clients || !providerId) return [];
  const prefix = `${providerId}/`;
  const used: string[] = [];
  for (const [clientId, entry] of Object.entries(clients)) {
    if (!entry?.models) continue;
    const hit = Object.values(entry.models).some(
      (ref) => typeof ref === 'string' && ref.startsWith(prefix),
    );
    if (!hit) continue;
    const label =
      clientId === 'nomi' ? appName : isBuiltinCliId(clientId) ? cliName(clientId) : clientId;
    if (!used.includes(label)) used.push(label);
  }
  return used;
}

/**
 * 生成行副标题左侧的协议摘要（如「Anthropic · OpenAI Chat」或「自定义 · OpenAI Responses」）。
 */
export function providerWireSummary(
  p: ProviderView,
  wireLabel: Record<Wire, string>,
  customLabel: string,
): string {
  const wires = WIRES.filter((w) => p.detected?.[w]?.ok ?? Boolean(p.urls[w]));
  const names = wires.map((w) => wireLabel[w]);
  if (!p.presetId) {
    return [customLabel, ...names].join(' · ');
  }
  return names.length ? names.join(' · ') : customLabel;
}
