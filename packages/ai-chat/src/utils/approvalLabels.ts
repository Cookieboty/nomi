import { t } from '@nomi-ai/ui';

export type ApprovalOptionLike = {
  id: string;
  kind?: string;
  name?: string;
};

export type ApprovalRiskView = {
  label: string;
  tone: 'low' | 'medium' | 'high' | 'neutral';
};

export function isRejectOptionKind(kind?: string): boolean {
  if (!kind) return false;
  const k = kind.toLowerCase();
  return k.includes('reject') || k.includes('deny');
}

export function isPrimaryAllowOption(opt: { id?: string; kind?: string }): boolean {
  const kind = opt.kind?.trim().toLowerCase() ?? '';
  if (kind === 'allow_once') return true;
  if (kind === 'allow_always' || isRejectOptionKind(kind)) return false;
  return true;
}

function fallbackOptionLabel(kind?: string): string {
  switch (kind?.toLowerCase()) {
    case 'allow_once':
      return t('ui.usage-tools.allow-once');
    case 'allow_always':
      return t('ui.chat-settings.sandbox-allow-always');
    case 'reject_once':
      return t('ui.usage-tools.reject-once');
    case 'reject_always':
      return t('ui.usage-tools.reject-always');
    default:
      return isRejectOptionKind(kind) ? t('ui.chat-settings.deny') : t('ui.chat-settings.allow');
  }
}

/**
 * 将 ACP CLI（如 Grok）下发的英文权限按钮文本映射为当前界面语言的文案；
 * 无法识别的自定义选项保留原文，缺失 name 时按 kind 回退。
 */
export function localizeApprovalOptionLabel(opt: ApprovalOptionLike): string {
  const raw = opt.name?.trim() ?? '';
  const low = raw.toLowerCase();
  const id = opt.id.trim().toLowerCase();

  if (!raw) {
    return fallbackOptionLabel(opt.kind);
  }

  if (
    low === 'yes, proceed' ||
    low === 'yes, allow once' ||
    low === 'allow once' ||
    low === 'yes' ||
    low === 'allow'
  ) {
    return t('ui.usage-tools.allow-once');
  }

  if (/^yes,\s*and\s+don't\s+ask\s+again\s+for\s+(?:bash|shell)\s+commands$/i.test(raw)) {
    return t('ui.chat-settings.approval-allow-always-commands');
  }

  if (
    id === 'allow-edits-session' ||
    /^yes,\s*allow\s+all\s+edits\s+during\s+this\s+session$/i.test(raw)
  ) {
    return t('ui.chat-settings.approval-allow-edits-session');
  }

  if (/^yes,\s*and\s+don't\s+ask\s+again\s+for\s+anything/i.test(raw)) {
    return t('ui.chat-settings.approval-allow-always-all');
  }

  const allowTargetMatch =
    /^yes,\s*always\s+allow\s+(.+?)\s+for\s+this\s+project$/i.exec(raw) ??
    /^always\s+allow:\s*(.+)$/i.exec(raw);
  if (allowTargetMatch?.[1]) {
    return t('ui.chat-settings.approval-allow-always-target', allowTargetMatch[1].trim());
  }

  if (low === 'always allow') {
    return t('ui.chat-settings.sandbox-allow-always');
  }

  if (low === 'allow for this session') {
    return t('ui.chat-settings.sandbox-allow-session');
  }

  if (low === 'allow for this turn') {
    return t('ui.chat-settings.approval-allow-turn');
  }

  if (low === 'always allow similar commands') {
    return t('ui.chat-settings.approval-allow-similar-commands');
  }

  if (low === 'always allow network host') {
    return t('ui.chat-settings.approval-allow-network-host');
  }

  if (low === 'yes, send once') {
    return t('ui.chat-settings.approval-send-once');
  }

  if (low === 'yes, save draft') {
    return t('ui.chat-settings.approval-save-draft');
  }

  if (/^no,\s*and\s+tell\s+.+?\s+what\s+to\s+do\s+differently$/i.test(raw)) {
    return t('ui.chat-settings.approval-reject-and-guide');
  }

  if (/^no,\s*and\s+don't\s+ask\s+again\s+for\s+this\s+command$/i.test(raw)) {
    return t('ui.chat-settings.approval-reject-this-command');
  }

  const rejectTargetMatch =
    /^no,\s*never\s+allow\s+(.+?)\s+for\s+this\s+project$/i.exec(raw) ??
    /^never\s+allow:\s*(.+)$/i.exec(raw);
  if (rejectTargetMatch?.[1]) {
    return t('ui.chat-settings.approval-reject-always-target', rejectTargetMatch[1].trim());
  }

  if (
    low === 'reject once' ||
    low === 'deny once' ||
    low === 'no' ||
    low === 'deny' ||
    low === 'reject'
  ) {
    return t('ui.usage-tools.reject-once');
  }

  if (low === 'never allow' || low === 'always reject' || low === 'always deny') {
    return t('ui.usage-tools.reject-always');
  }

  return raw;
}

function optionSortRank(kind?: string): number {
  switch (kind?.trim().toLowerCase()) {
    case 'allow_once':
      return 0;
    case 'allow_always':
      return 1;
    case 'reject_once':
      return 2;
    case 'reject_always':
      return 3;
    default:
      return isRejectOptionKind(kind) ? 2 : 1;
  }
}

export function sortApprovalOptions<T extends { kind?: string }>(options: readonly T[]): T[] {
  return [...options].sort((a, b) => optionSortRank(a.kind) - optionSortRank(b.kind));
}

export function localizeApprovalRisk(risk?: string): ApprovalRiskView | null {
  const raw = risk?.trim();
  if (!raw) return null;
  switch (raw.toLowerCase()) {
    case 'low':
      return { label: t('ui.chat-settings.risk-low'), tone: 'low' };
    case 'medium':
      return { label: t('ui.chat-settings.risk-medium'), tone: 'medium' };
    case 'high':
      return { label: t('ui.chat-settings.risk-high'), tone: 'high' };
    default:
      return { label: t('ui.chat-settings.managed-approval-risk', raw), tone: 'neutral' };
  }
}

export function localizeApprovalDanger(danger?: string): string {
  const raw = danger?.trim();
  if (!raw) return '';
  switch (raw.toLowerCase()) {
    case 'read':
      return t('ui.foundation.read-only');
    case 'write':
      return t('ui.chat-settings.write');
    case 'destructive':
      return t('ui.chat-settings.approval-danger-destructive');
    default:
      return raw;
  }
}

function stripExecutePrefix(text: string): string | null {
  const trimmed = text.trim();
  if (!trimmed) return null;
  const backtickClosed = /^Execute\s+`([\s\S]+?)`$/i.exec(trimmed);
  if (backtickClosed?.[1]) return backtickClosed[1].trim();
  const backtickOpen = /^Execute\s+`([\s\S]+)$/i.exec(trimmed);
  if (backtickOpen?.[1]) return backtickOpen[1].trim();
  const plain = /^Execute\s+([\s\S]+)$/i.exec(trimmed);
  if (plain?.[1]) return plain[1].trim();
  return null;
}

export function formatApprovalContent(item: {
  id: string;
  tool?: string;
  summary?: string;
  argsPreview?: string;
}): { title: string; previewSummary: string; previewArgs: string } {
  const rawTool = item.tool?.trim() ?? '';
  const rawSummary = item.summary?.trim() ?? '';
  const rawArgs = item.argsPreview?.trim() ?? '';

  const toolExec = stripExecutePrefix(rawTool);
  const summaryExec = stripExecutePrefix(rawSummary);

  let title: string;
  let previewSummary: string;

  if (toolExec !== null || (!rawTool && summaryExec !== null)) {
    title = t('ui.chat-settings.approval-tool-execute');
    previewSummary = summaryExec || toolExec || rawSummary;
  } else {
    title = rawTool || item.id;
    const truncatedMatch =
      rawTool.endsWith('…') &&
      rawSummary &&
      rawSummary !== rawTool &&
      rawSummary.startsWith(rawTool.slice(0, -1));
    previewSummary = rawSummary && (rawSummary !== rawTool || truncatedMatch) ? rawSummary : '';
  }

  const previewArgs =
    rawArgs && rawArgs !== previewSummary && rawArgs !== rawSummary ? rawArgs : '';

  return { title, previewSummary, previewArgs };
}
