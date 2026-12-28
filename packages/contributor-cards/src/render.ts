import { isBot, isCodingAgent, isExcludedAccount } from './bots';
import { formatSerial, resolveRole, sinceLabel } from './issue';
import { assignRarities, percentileOf } from './rarity';
import { impactScore } from './score';
import {
  copyPngToClipboard,
  loadAvatarDataUrl,
  rasterizeSvgToPng,
  triggerBlobDownload,
} from './svg/rasterize';
import {
  CARD_PALETTE,
  RARITY_ACCENT,
  cardFileName,
  computeCardLayout,
  deriveContributorBadges,
  escapeXml,
  generateBarcodeBars,
  initials,
  renderCardSvg,
  safeAvatarHref,
  sizedAvatarUrl,
  type CardBadgePill,
  type CardBarcodeBar,
  type CardFrameRect,
  type CardLayout,
  type CardStatItem,
  type CardThemePalette,
  type RenderCardOptions,
} from './svg/render';
import {
  WORDMARK_PATHS,
  WORDMARK_VIEWBOX,
  resolveWordmarkPaths,
  type WordmarkPath,
  type WordmarkRole,
} from './svg/wordmark';
import {
  CARD_HEIGHT,
  CARD_REPO,
  CARD_SHARE_HEIGHT,
  CARD_SHARE_WIDTH,
  CARD_SLOGAN,
  CARD_THEMES,
  CARD_THEME_META,
  CARD_WIDTH,
  DEFAULT_CARD_THEME,
  RARITY_LABEL,
  type CardEdition,
  type CardRole,
  type CardTheme,
  type CardThemeMeta,
  type PublishedCard,
  type Rarity,
} from './types';

export { isBot, isCodingAgent, isExcludedAccount };
export { formatSerial, resolveRole, sinceLabel };
export { assignRarities, percentileOf, impactScore };
export { copyPngToClipboard, loadAvatarDataUrl, rasterizeSvgToPng, triggerBlobDownload };
export {
  CARD_PALETTE,
  RARITY_ACCENT,
  cardFileName,
  computeCardLayout,
  deriveContributorBadges,
  escapeXml,
  generateBarcodeBars,
  initials,
  renderCardSvg,
  safeAvatarHref,
  sizedAvatarUrl,
};
export { WORDMARK_PATHS, WORDMARK_VIEWBOX, resolveWordmarkPaths };
export {
  CARD_HEIGHT,
  CARD_REPO,
  CARD_SHARE_HEIGHT,
  CARD_SHARE_WIDTH,
  CARD_SLOGAN,
  CARD_THEMES,
  CARD_THEME_META,
  CARD_WIDTH,
  DEFAULT_CARD_THEME,
  RARITY_LABEL,
};
export type {
  CardBadgePill,
  CardBarcodeBar,
  CardEdition,
  CardFrameRect,
  CardLayout,
  CardRole,
  CardStatItem,
  CardTheme,
  CardThemeMeta,
  CardThemePalette,
  PublishedCard,
  Rarity,
  RenderCardOptions,
  WordmarkPath,
  WordmarkRole,
};

const VALID_RARITIES = new Set<Rarity>(['core', 'starlight', 'board', 'build', 'ink']);

function toCount(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? Math.floor(value) : 0;
}

function sanitizeCard(value: unknown): PublishedCard | null {
  if (!value || typeof value !== 'object') return null;
  const raw = value as Record<string, unknown>;
  if (
    typeof raw.id !== 'number' ||
    !Number.isFinite(raw.id) ||
    typeof raw.login !== 'string' ||
    !raw.login.trim() ||
    typeof raw.serial !== 'string' ||
    !raw.serial.trim()
  ) {
    return null;
  }
  const displayName =
    typeof raw.displayName === 'string' && raw.displayName.trim() ? raw.displayName : raw.login;
  if (isExcludedAccount(raw.login, 'User', displayName)) return null;

  const rarity: Rarity =
    typeof raw.rarity === 'string' && VALID_RARITIES.has(raw.rarity as Rarity)
      ? (raw.rarity as Rarity)
      : 'ink';
  const role: CardRole = raw.role === 'Maintainer' ? 'Maintainer' : 'Contributor';
  const firstContribution = typeof raw.firstContribution === 'string' ? raw.firstContribution : '';
  const since =
    typeof raw.sinceLabel === 'string' && raw.sinceLabel
      ? raw.sinceLabel
      : (sinceLabel(firstContribution) ?? '');

  return {
    id: raw.id,
    login: raw.login,
    displayName,
    avatarUrl: typeof raw.avatarUrl === 'string' ? safeAvatarHref(raw.avatarUrl) : null,
    role,
    rarity,
    rarityLabel:
      typeof raw.rarityLabel === 'string' && raw.rarityLabel
        ? raw.rarityLabel
        : RARITY_LABEL[rarity],
    mergedPrs: toCount(raw.mergedPrs),
    commits: toCount(raw.commits),
    prReviews: toCount(raw.prReviews),
    closedIssues: toCount(raw.closedIssues),
    firstContribution,
    sinceLabel: since,
    serial: raw.serial,
  };
}

const ACCEPTED_CARD_REPOS = new Set<string>([CARD_REPO, 'Cookieboty/nomi', 'Cookieboty/nomi-ai']);

/** 校验并清洗快照 JSON：剔除残余 bot / 编码代理，并保证各字段安全可用。 */
export function sanitizeEdition(value: unknown): CardEdition | null {
  if (!value || typeof value !== 'object') return null;
  const raw = value as Record<string, unknown>;
  if (
    typeof raw.repo !== 'string' ||
    !ACCEPTED_CARD_REPOS.has(raw.repo) ||
    !Array.isArray(raw.cards)
  ) {
    return null;
  }
  if (typeof raw.editionYear !== 'number' || !Number.isFinite(raw.editionYear)) return null;
  if (typeof raw.generatedAt !== 'string') return null;
  const cards = raw.cards.flatMap((item) => {
    const clean = sanitizeCard(item);
    return clean ? [clean] : [];
  });
  return {
    repo: CARD_REPO,
    editionYear: raw.editionYear,
    generatedAt: raw.generatedAt,
    permissions: raw.permissions === 'resolved' ? 'resolved' : 'unavailable',
    cards,
  };
}

export function emptyEdition(): CardEdition {
  return {
    repo: CARD_REPO,
    editionYear: 2026,
    generatedAt: '2026-12-05T00:00:00.000Z',
    permissions: 'unavailable',
    cards: [],
  };
}

export interface LoadEditionOptions {
  remoteUrl?: string | null;
  fallback?: CardEdition;
  signal?: AbortSignal;
  fetchImpl?: typeof fetch;
}

/**
 * 优先按需拉取远端轻量 JSON 快照；失败、超时或被宿主策略拦截时平滑回退到内置快照。
 */
export async function loadEdition(options: LoadEditionOptions = {}): Promise<CardEdition> {
  const fallback = sanitizeEdition(options.fallback) ?? emptyEdition();
  const remoteUrl = options.remoteUrl?.trim();
  if (!remoteUrl) return fallback;

  const fetchImpl = options.fetchImpl ?? (typeof fetch === 'function' ? fetch : null);
  if (!fetchImpl) return fallback;

  const controller = options.signal ? null : new AbortController();
  const timer = controller ? setTimeout(() => controller.abort(), 5000) : null;
  try {
    const response = await fetchImpl(remoteUrl, {
      signal: options.signal ?? controller?.signal,
    });
    if (!response.ok) return fallback;
    const json: unknown = await response.json();
    return sanitizeEdition(json) ?? fallback;
  } catch {
    return fallback;
  } finally {
    if (timer !== null) clearTimeout(timer);
  }
}
