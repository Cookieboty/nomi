import {
  CARD_SHARE_HEIGHT,
  CARD_SHARE_WIDTH,
  CARD_THEMES,
  CARD_THEME_META,
  DEFAULT_CARD_THEME,
  RARITY_ACCENT,
  RARITY_LABEL,
  cardFileName,
  initials,
  loadAvatarDataUrl,
  rasterizeSvgToPng,
  renderCardSvg,
  sanitizeEdition,
  sizedAvatarUrl,
  triggerBlobDownload,
  type CardEdition,
  type CardTheme,
  type PublishedCard,
  type Rarity,
} from './render';

const THEME_KEY = 'nomi:site:contribTheme';
const RARITY_ORDER: readonly Rarity[] = ['core', 'starlight', 'board', 'build', 'ink'];

const root = document.querySelector<HTMLElement>('[data-contributor-cards]');
if (root) void boot(root);

function readInitialTheme(params: URLSearchParams): CardTheme {
  const fromQuery = params.get('theme');
  if (fromQuery && CARD_THEMES.includes(fromQuery as CardTheme)) {
    return fromQuery as CardTheme;
  }
  try {
    const saved = window.localStorage.getItem(THEME_KEY);
    if (saved && CARD_THEMES.includes(saved as CardTheme)) return saved as CardTheme;
  } catch {
    /* ignore */
  }
  return DEFAULT_CARD_THEME;
}

function saveTheme(theme: CardTheme): void {
  try {
    window.localStorage.setItem(THEME_KEY, theme);
  } catch {
    /* ignore */
  }
}

function syncUrl(login: string, theme: CardTheme): void {
  try {
    const next = new URL(window.location.href);
    next.searchParams.set('u', login);
    next.searchParams.set('theme', theme);
    window.history.replaceState(null, '', next.toString());
  } catch {
    /* ignore */
  }
}

async function boot(host: HTMLElement): Promise<void> {
  const cardsUrl = host.dataset.cards;
  const status = host.querySelector<HTMLElement>('[data-contrib-status]');
  const detail = host.querySelector<HTMLElement>('[data-contrib-detail]');
  const wall = host.querySelector<HTMLElement>('[data-contrib-wall]');
  const filtersHost = host.querySelector<HTMLElement>('[data-contrib-filters]');
  const form = host.querySelector<HTMLFormElement>('[data-contrib-lookup]');
  const input = host.querySelector<HTMLInputElement>('[data-contrib-login]');
  if (!cardsUrl || !wall || !detail) return;

  let edition: CardEdition | null;
  try {
    const response = await fetch(cardsUrl);
    if (!response.ok) throw new Error(String(response.status));
    edition = sanitizeEdition(await response.json());
  } catch {
    detail.replaceChildren();
    if (status) status.textContent = label(host, 'load', 'Could not load this edition.');
    return;
  }

  const cards = edition?.cards ?? [];
  if (cards.length === 0) {
    detail.replaceChildren();
    if (status) {
      status.textContent = label(host, 'empty', 'This snapshot has no contributor cards yet.');
    }
    return;
  }

  updateStats(host, edition, cards);

  const params = new URLSearchParams(window.location.search);
  const queryUser = (params.get('u') || params.get('user') || params.get('login') || '')
    .trim()
    .replace(/^@/, '');

  let currentTheme = readInitialTheme(params);
  let activeRarity: 'all' | Rarity = 'all';
  let activeCard: PublishedCard = findCard(cards, queryUser) ?? cards[0]!;

  if (queryUser && input) input.value = queryUser;

  const wallItems: Array<{ card: PublishedCard; button: HTMLButtonElement }> = [];

  const applyFilter = (nextRarity: 'all' | Rarity): void => {
    activeRarity = nextRarity;
    if (filtersHost) {
      for (const btn of filtersHost.querySelectorAll<HTMLButtonElement>('button[data-rarity]')) {
        btn.setAttribute('aria-pressed', String(btn.dataset.rarity === activeRarity));
      }
    }
    for (const item of wallItems) {
      item.button.hidden = activeRarity !== 'all' && item.card.rarity !== activeRarity;
    }
  };

  const renderSelected = (card: PublishedCard, scrollToView: boolean): void => {
    activeCard = card;
    syncUrl(card.login, currentTheme);
    detail.hidden = false;
    detail.dataset.activeTheme = currentTheme;
    detail.replaceChildren(
      detailView(host, card, currentTheme, (nextTheme) => {
        currentTheme = nextTheme;
        saveTheme(nextTheme);
        renderSelected(activeCard, false);
      }),
    );
    for (const item of wallItems) {
      item.button.setAttribute('aria-pressed', String(item.card.id === card.id));
    }
    if (status) status.textContent = '';
    if (scrollToView) detail.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  };

  for (const card of cards) {
    const button = wallButton(card, () => renderSelected(card, true));
    wallItems.push({ card, button });
    wall.append(button);
  }

  if (filtersHost) {
    buildFilters(host, filtersHost, cards, (nextRarity) => applyFilter(nextRarity));
  }

  renderSelected(activeCard, false);

  form?.addEventListener('submit', (event) => {
    event.preventDefault();
    const raw = input?.value.trim().replace(/^@/, '') ?? '';
    if (!raw) {
      applyFilter('all');
      if (status) status.textContent = '';
      return;
    }
    const matched = findCard(cards, raw);
    if (!matched) {
      if (status) {
        status.textContent = label(host, 'missing', 'This snapshot has no card for that account.');
      }
      return;
    }
    applyFilter('all');
    if (input) input.value = matched.login;
    renderSelected(matched, true);
  });
}

function findCard(cards: readonly PublishedCard[], query: string): PublishedCard | null {
  if (!query) return null;
  const target = query.toLowerCase();
  return (
    cards.find(
      (item) => item.login.toLowerCase() === target || item.displayName.toLowerCase() === target,
    ) ?? null
  );
}

function updateStats(
  host: HTMLElement,
  edition: CardEdition | null,
  cards: readonly PublishedCard[],
): void {
  const totalPrs = cards.reduce((sum, item) => sum + item.mergedPrs, 0);
  const totalCommits = cards.reduce((sum, item) => sum + item.commits, 0);
  const totalIssues = cards.reduce((sum, item) => sum + (item.closedIssues ?? 0), 0);
  const values: Record<string, number> = {
    count: cards.length,
    prs: totalPrs,
    commits: totalCommits,
    issues: totalIssues,
  };
  for (const [key, value] of Object.entries(values)) {
    const el = host.querySelector<HTMLElement>(`[data-contrib-stat="${key}"]`);
    if (el) el.textContent = value.toLocaleString();
  }
  const meta = host.querySelector<HTMLElement>('[data-contrib-meta]');
  if (meta && edition) {
    const day = (edition.generatedAt || '').slice(0, 10);
    meta.textContent = meta.textContent
      .replace('{0}', String(edition.editionYear))
      .replace('{1}', String(cards.length))
      .replace('{2}', day);
  }
}

function buildFilters(
  host: HTMLElement,
  container: HTMLElement,
  cards: readonly PublishedCard[],
  onSelect: (rarity: 'all' | Rarity) => void,
): void {
  const counts = new Map<Rarity, number>();
  for (const card of cards) {
    counts.set(card.rarity, (counts.get(card.rarity) ?? 0) + 1);
  }

  const allBtn = document.createElement('button');
  allBtn.type = 'button';
  allBtn.className = 'contrib-filter-chip';
  allBtn.dataset.rarity = 'all';
  allBtn.setAttribute('aria-pressed', 'true');
  allBtn.textContent = `${label(host, 'filter-all', 'All')} (${cards.length})`;
  allBtn.addEventListener('click', () => onSelect('all'));
  container.append(allBtn);

  for (const rarity of RARITY_ORDER) {
    const count = counts.get(rarity) ?? 0;
    if (count === 0) continue;
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'contrib-filter-chip';
    btn.dataset.rarity = rarity;
    btn.setAttribute('aria-pressed', 'false');

    const dot = document.createElement('span');
    dot.className = 'contrib-rarity-dot';
    dot.style.backgroundColor = RARITY_ACCENT[rarity];
    dot.setAttribute('aria-hidden', 'true');

    const text = document.createElement('span');
    text.textContent = `${RARITY_LABEL[rarity]} (${count})`;

    btn.append(dot, text);
    btn.addEventListener('click', () => onSelect(rarity));
    container.append(btn);
  }
}

function label(host: HTMLElement, name: string, fallback: string): string {
  return host.querySelector<HTMLElement>(`[data-label="${name}"]`)?.textContent?.trim() || fallback;
}

function formatMetrics(card: PublishedCard): string {
  const parts: string[] = [];
  if (card.mergedPrs > 0) parts.push(`${card.mergedPrs} PR`);
  if (card.commits > 0) parts.push(`${card.commits} Commits`);
  if (card.prReviews > 0) parts.push(`${card.prReviews} Reviews`);
  if ((card.closedIssues ?? 0) > 0) parts.push(`${card.closedIssues} Issues`);
  return parts.length > 0 ? parts.join(' · ') : 'Open Source';
}

function wallButton(card: PublishedCard, onSelect: () => void): HTMLButtonElement {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'contrib-person';
  button.dataset.rarity = card.rarity;
  button.setAttribute('aria-pressed', 'false');

  const top = document.createElement('span');
  top.className = 'contrib-person-top';

  const avatarBox = document.createElement('span');
  avatarBox.className = 'contrib-avatar';
  avatarBox.style.borderColor = RARITY_ACCENT[card.rarity];
  const fallbackMark = document.createElement('span');
  fallbackMark.className = 'contrib-avatar-fallback';
  fallbackMark.textContent = initials(card.displayName, card.login);
  avatarBox.append(fallbackMark);

  const thumbUrl = sizedAvatarUrl(card.avatarUrl, 88);
  if (thumbUrl) {
    const img = document.createElement('img');
    img.alt = '';
    img.width = 44;
    img.height = 44;
    img.loading = 'lazy';
    img.decoding = 'async';
    img.src = thumbUrl;
    img.addEventListener('error', () => img.remove());
    avatarBox.append(img);
  }

  const info = document.createElement('span');
  info.className = 'contrib-person-info';
  const name = document.createElement('strong');
  name.textContent = card.displayName;
  const meta = document.createElement('span');
  meta.className = 'contrib-person-meta';
  const dot = document.createElement('span');
  dot.className = 'contrib-rarity-dot';
  dot.style.backgroundColor = RARITY_ACCENT[card.rarity];
  dot.setAttribute('aria-hidden', 'true');
  const handle = document.createElement('span');
  handle.textContent = `@${card.login} · ${card.rarityLabel}`;
  meta.append(dot, handle);
  info.append(name, meta);

  const serial = document.createElement('span');
  serial.className = 'contrib-serial';
  serial.textContent = `#${card.serial.split('#')[1] ?? card.serial}`;

  top.append(avatarBox, info, serial);

  const metrics = document.createElement('span');
  metrics.className = 'contrib-person-metrics';
  metrics.textContent = formatMetrics(card);

  button.append(top, metrics);
  button.addEventListener('click', onSelect);
  return button;
}

function parseSvgNode(svgMarkup: string): SVGSVGElement | null {
  const parsed = new DOMParser().parseFromString(svgMarkup, 'image/svg+xml');
  const parsedRoot = parsed.documentElement;
  if (!(parsedRoot instanceof SVGSVGElement) || parsedRoot.querySelector('parsererror')) {
    return null;
  }
  return document.importNode(parsedRoot, true);
}

function detailView(
  host: HTMLElement,
  card: PublishedCard,
  theme: CardTheme,
  onThemeChange: (nextTheme: CardTheme) => void,
): DocumentFragment {
  const fragment = document.createDocumentFragment();

  const themesBar = document.createElement('div');
  themesBar.className = 'contrib-themes';
  themesBar.setAttribute('role', 'radiogroup');
  themesBar.setAttribute('aria-label', label(host, 'style', 'Card style'));
  for (const item of CARD_THEMES) {
    const meta = CARD_THEME_META[item];
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'contrib-theme-chip';
    btn.setAttribute('role', 'radio');
    btn.setAttribute('aria-checked', String(item === theme));

    const swatch = document.createElement('span');
    swatch.className = 'contrib-theme-swatch';
    swatch.style.backgroundColor = meta.surface;
    swatch.style.borderColor = meta.accent;
    swatch.setAttribute('aria-hidden', 'true');
    const swatchDot = document.createElement('span');
    swatchDot.className = 'contrib-theme-swatch-dot';
    swatchDot.style.backgroundColor = meta.accent;
    swatch.append(swatchDot);

    const text = document.createElement('span');
    text.textContent = label(host, `theme-${item}`, meta.label);
    btn.append(swatch, text);
    btn.addEventListener('click', () => {
      if (item !== theme) onThemeChange(item);
    });
    themesBar.append(btn);
  }

  const stage = document.createElement('div');
  stage.className = 'contrib-stage';
  const card3d = document.createElement('div');
  card3d.className = 'contrib-card-3d';

  const previewWrap = document.createElement('div');
  previewWrap.className = 'contrib-detail-card';
  previewWrap.setAttribute('role', 'img');
  previewWrap.setAttribute('aria-label', `${card.displayName} (@${card.login})`);

  const svgMarkup = renderCardSvg(card, {
    avatarHref: sizedAvatarUrl(card.avatarUrl, 292),
    standalone: false,
    idPrefix: 'site-detail',
    theme,
  });
  const svgNode = parseSvgNode(svgMarkup);
  if (svgNode) previewWrap.append(svgNode);

  const sheen = document.createElement('div');
  sheen.className = 'contrib-holo-sheen';
  sheen.setAttribute('aria-hidden', 'true');

  card3d.append(previewWrap, sheen);
  stage.append(card3d);

  stage.addEventListener('pointermove', (event) => {
    const rect = stage.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const px = (event.clientX - rect.left) / rect.width;
    const py = (event.clientY - rect.top) / rect.height;
    const ry = ((px - 0.5) * 12).toFixed(2);
    const rx = ((0.5 - py) * 12).toFixed(2);
    stage.style.setProperty('--card-rx', `${rx}deg`);
    stage.style.setProperty('--card-ry', `${ry}deg`);
    stage.style.setProperty('--card-gx', `${(px * 100).toFixed(1)}%`);
    stage.style.setProperty('--card-gy', `${(py * 100).toFixed(1)}%`);
  });

  stage.addEventListener('pointerleave', () => {
    stage.style.removeProperty('--card-rx');
    stage.style.removeProperty('--card-ry');
    stage.style.removeProperty('--card-gx');
    stage.style.removeProperty('--card-gy');
  });

  const actionStatus = document.createElement('p');
  actionStatus.className = 'contrib-action-status';
  actionStatus.setAttribute('role', 'status');

  const actions = document.createElement('div');
  actions.className = 'contrib-actions';
  const pngButton = actionButton(
    label(host, 'png', 'Download PNG'),
    'btn btn-primary btn-sm',
    () => {
      void downloadPng(host, card, theme, actionStatus);
    },
  );
  const svgButton = actionButton(label(host, 'svg', 'Download SVG'), 'btn btn-ghost btn-sm', () => {
    void downloadSvg(host, card, theme, actionStatus);
  });
  const copyImgButton = actionButton(
    label(host, 'copy-image', 'Copy image'),
    'btn btn-ghost btn-sm',
    () => {
      void copyShareImage(host, card, theme, actionStatus);
    },
  );
  const copyLinkButton = actionButton(
    label(host, 'copy-link', 'Copy link'),
    'btn btn-ghost btn-sm',
    () => {
      void copyCardLink(host, actionStatus);
    },
  );
  actions.append(pngButton, svgButton, copyImgButton, copyLinkButton);

  fragment.append(themesBar, stage, actions, actionStatus);
  return fragment;
}

function actionButton(text: string, className: string, onClick: () => void): HTMLButtonElement {
  const element = document.createElement('button');
  element.type = 'button';
  element.className = className;
  element.textContent = text;
  element.addEventListener('click', onClick);
  return element;
}

async function renderStandaloneSvg(card: PublishedCard, theme: CardTheme): Promise<string> {
  const avatarData = await loadAvatarDataUrl(card.avatarUrl, 292);
  return renderCardSvg(card, { avatarHref: avatarData, standalone: true, theme });
}

async function downloadSvg(
  host: HTMLElement,
  card: PublishedCard,
  theme: CardTheme,
  status: HTMLElement,
): Promise<void> {
  try {
    const svg = await renderStandaloneSvg(card, theme);
    const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' });
    triggerBlobDownload(blob, cardFileName(card, 'svg'));
    status.textContent = '';
  } catch {
    status.textContent = label(host, 'download', 'Could not download this card.');
  }
}

async function downloadPng(
  host: HTMLElement,
  card: PublishedCard,
  theme: CardTheme,
  status: HTMLElement,
): Promise<void> {
  try {
    const svg = await renderStandaloneSvg(card, theme);
    const png = await rasterizeSvgToPng(svg, CARD_SHARE_WIDTH, CARD_SHARE_HEIGHT);
    triggerBlobDownload(png, cardFileName(card, 'png'));
    status.textContent = '';
  } catch {
    status.textContent = label(host, 'download', 'Could not download this card.');
  }
}

async function copyShareImage(
  host: HTMLElement,
  card: PublishedCard,
  theme: CardTheme,
  status: HTMLElement,
): Promise<void> {
  try {
    const svg = await renderStandaloneSvg(card, theme);
    const png = await rasterizeSvgToPng(svg, CARD_SHARE_WIDTH, CARD_SHARE_HEIGHT);
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': png })]);
    status.textContent = label(host, 'copied-image', 'Share image copied.');
  } catch {
    status.textContent = label(
      host,
      'copy-image-failed',
      "Couldn't copy image. Download PNG instead.",
    );
  }
}

async function copyCardLink(host: HTMLElement, status: HTMLElement): Promise<void> {
  try {
    await navigator.clipboard.writeText(window.location.href);
    status.textContent = label(host, 'copied-link', 'Card link copied.');
  } catch {
    status.textContent = label(
      host,
      'copy-image-failed',
      "Couldn't copy image. Download PNG instead.",
    );
  }
}
