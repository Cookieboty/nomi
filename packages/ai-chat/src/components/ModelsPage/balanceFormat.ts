import { cliName, isBuiltinCliId } from '@nomi-ai/cli-catalog';

import {
  WIRES,
  type BalanceResult,
  type GatewayState,
  type ProviderView,
  type Wire,
} from '../../services/gatewayClient';

/**
 * 格式化余额金额：仅当 status 为 'ok' 且 amount 为有限数值时返回带币种符号的金额，
 * 其他情况（未配置、不支持、缺少 Key、查询出错）统一返回 '—'。
 */
export function formatBalanceAmount(res?: BalanceResult): string {
  if (
    !res ||
    res.status !== 'ok' ||
    typeof res.amount !== 'number' ||
    !Number.isFinite(res.amount)
  ) {
    return '—';
  }
  const num = res.amount.toFixed(2);
  const cur = (res.currency ?? '').trim().toUpperCase();
  if (cur === 'CNY' || cur === 'RMB') return `¥${num}`;
  if (cur === 'USD') return `$${num}`;
  if (cur === 'EUR') return `€${num}`;
  if (cur) return `${cur} ${num}`;
  return num;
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
