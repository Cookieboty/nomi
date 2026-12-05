import {
  CARD_SHARE_HEIGHT,
  CARD_SHARE_WIDTH,
  CARD_THEMES,
  CARD_THEME_META,
  DEFAULT_CARD_THEME,
  RARITY_ACCENT,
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
} from './render';

const root = document.querySelector<HTMLElement>('[data-contributor-cards]');
if (root) void boot(root);

async function boot(host: HTMLElement): Promise<void> {
  const cardsUrl = host.dataset.cards;
  const status = host.querySelector<HTMLElement>('[data-contrib-status]');
  const detail = host.querySelector<HTMLElement>('[data-contrib-detail]');
  const wall = host.querySelector<HTMLElement>('[data-contrib-wall]');
  const form = host.querySelector<HTMLFormElement>('[data-contrib-lookup]');
  const input = host.querySelector<HTMLInputElement>('[data-contrib-login]');
  if (!cardsUrl || !wall || !detail) return;

  let edition: CardEdition | null;
  try {
    const response = await fetch(cardsUrl);
    if (!response.ok) throw new Error(String(response.status));
    edition = sanitizeEdition(await response.json());
  } catch {
    if (status) status.textContent = label(host, 'load', 'Could not load this edition.');
    return;
  }

  const cards = edition?.cards ?? [];
  if (cards.length === 0) {
    if (status) {
      status.textContent = label(host, 'empty', 'This snapshot has no contributor cards yet.');
    }
    return;
  }

  const meta = host.querySelector<HTMLElement>('[data-contrib-meta]');
  if (meta && edition) {
    const day = (edition.generatedAt || '').slice(0, 10);
    meta.textContent = meta.textContent
      .replace('{0}', String(edition.editionYear))
      .replace('{1}', String(cards.length))
      .replace('{2}', day);
  }

  let currentTheme: CardTheme = DEFAULT_CARD_THEME;
  let activeCard: PublishedCard | null = null;

  const show = (card: PublishedCard): void => {
    activeCard = card;
    detail.hidden = false;
    detail.replaceChildren(
      detailView(host, card, currentTheme, status, (nextTheme) => {
        currentTheme = nextTheme;
        if (activeCard) show(activeCard);
      }),
    );
    if (status) status.textContent = '';
    detail.scrollIntoView({ block: 'nearest' });
  };

  for (const card of cards) wall.append(wallButton(card, () => show(card)));

  form?.addEventListener('submit', (event) => {
    event.preventDefault();
    const login = input?.value.trim().replace(/^@/, '') ?? '';
    const card = cards.find((item) => item.login.toLowerCase() === login.toLowerCase());
    if (!card) {
      activeCard = null;
      detail.hidden = true;
      detail.replaceChildren();
      if (status) {
        status.textContent = label(host, 'missing', 'This snapshot has no card for that account.');
      }
      return;
    }
    show(card);
  });
}

function label(host: HTMLElement, name: string, fallback: string): string {
  return host.querySelector<HTMLElement>(`[data-label="${name}"]`)?.textContent?.trim() || fallback;
}

function wallButton(card: PublishedCard, onSelect: () => void): HTMLButtonElement {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'contrib-person';

  const avatarBox = document.createElement('span');
  avatarBox.className = 'contrib-avatar';
  const fallbackMark = document.createElement('span');
  fallbackMark.className = 'contrib-avatar-fallback';
  fallbackMark.textContent = initials(card.displayName, card.login);
  avatarBox.append(fallbackMark);

  const thumbUrl = sizedAvatarUrl(card.avatarUrl, 80);
  if (thumbUrl) {
    const img = document.createElement('img');
    img.alt = '';
    img.width = 40;
    img.height = 40;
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

  button.append(avatarBox, info);
  button.addEventListener('click', onSelect);
  return button;
}

function parseSvgNode(svgMarkup: string): SVGSVGElement | null {
  const parsed = new DOMParser().parseFromString(svgMarkup, 'image/svg+xml');
  const root = parsed.documentElement;
  if (!(root instanceof SVGSVGElement) || root.querySelector('parsererror')) return null;
  return document.importNode(root, true);
}

function detailView(
  host: HTMLElement,
  card: PublishedCard,
  theme: CardTheme,
  status: HTMLElement | null,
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
    btn.textContent = label(host, `theme-${item}`, meta.label);
    btn.addEventListener('click', () => {
      if (item !== theme) onThemeChange(item);
    });
    themesBar.append(btn);
  }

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

  const actions = document.createElement('div');
  actions.className = 'contrib-actions';
  const svgButton = actionButton(label(host, 'svg', 'Download SVG'), () => {
    void downloadSvg(host, card, theme, status);
  });
  const pngButton = actionButton(label(host, 'png', 'Download PNG'), () => {
    void downloadPng(host, card, theme, status);
  });
  actions.append(svgButton, pngButton);
  fragment.append(themesBar, previewWrap, actions);
  return fragment;
}

function actionButton(text: string, onClick: () => void): HTMLButtonElement {
  const element = document.createElement('button');
  element.type = 'button';
  element.className = 'btn btn-ghost';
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
  status: HTMLElement | null,
): Promise<void> {
  try {
    const svg = await renderStandaloneSvg(card, theme);
    const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' });
    triggerBlobDownload(blob, cardFileName(card, 'svg'));
    if (status) status.textContent = '';
  } catch {
    if (status) {
      status.textContent = label(host, 'download', 'Could not download this card.');
    }
  }
}

async function downloadPng(
  host: HTMLElement,
  card: PublishedCard,
  theme: CardTheme,
  status: HTMLElement | null,
): Promise<void> {
  try {
    const svg = await renderStandaloneSvg(card, theme);
    const png = await rasterizeSvgToPng(svg, CARD_SHARE_WIDTH, CARD_SHARE_HEIGHT);
    triggerBlobDownload(png, cardFileName(card, 'png'));
    if (status) status.textContent = '';
  } catch {
    if (status) {
      status.textContent = label(host, 'download', 'Could not download this card.');
    }
  }
}
