/**
 * 贡献者纪念卡懒加载弹窗：
 * - 打开时才加载快照数据（优先远端轻量 JSON + 内置快照回退），并用 sanitizeEdition 过滤非人类账号。
 * - 列表仅渲染轻量头像与文字；仅选中单人时动态渲染 React SVG 卡面，支持 4 套风格实时切换与 3D 微倾全息交互。
 * - 仅在点击导出或复制时按需转码当前头像并合成所选风格的 SVG / 2x PNG。
 */
import { bundledEdition } from '@nomi-ai/contributor-cards/edition';
import {
  CARD_THEMES,
  CARD_THEME_META,
  DEFAULT_CARD_THEME,
  RARITY_ACCENT,
  cardFileName,
  copyPngToClipboard,
  initials,
  loadAvatarDataUrl,
  loadEdition,
  rasterizeSvgToPng,
  renderCardSvg,
  sanitizeEdition,
  sizedAvatarUrl,
  triggerBlobDownload,
  type CardEdition,
  type CardTheme,
  type PublishedCard,
} from '@nomi-ai/contributor-cards/render';
import { Button, FormField, Input, Modal, ModalHostContext, t } from '@nomi-ai/ui';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import styles from './ContributorCards.module.css';
import { ContributorCardSvg } from './ContributorCardSvg';

const LOGIN_KEY = 'ai-chat:about:contributorLogin';
const THEME_KEY = 'ai-chat:about:contributorTheme';

const THEME_LABEL_KEYS = {
  cyber: 'ui.chat-settings.contributor-cards-theme-cyber',
  holo: 'ui.chat-settings.contributor-cards-theme-holo',
  terminal: 'ui.chat-settings.contributor-cards-theme-terminal',
  atelier: 'ui.chat-settings.contributor-cards-theme-atelier',
} as const satisfies Record<CardTheme, Parameters<typeof t>[0]>;

function readLogin(): string {
  try {
    return window.localStorage.getItem(LOGIN_KEY) ?? '';
  } catch {
    return '';
  }
}

function writeLogin(login: string): void {
  try {
    if (login) window.localStorage.setItem(LOGIN_KEY, login);
    else window.localStorage.removeItem(LOGIN_KEY);
  } catch {
    /* ignore */
  }
}

function readTheme(): CardTheme {
  try {
    const raw = window.localStorage.getItem(THEME_KEY);
    if (raw && CARD_THEMES.includes(raw as CardTheme)) return raw as CardTheme;
  } catch {
    /* ignore */
  }
  return DEFAULT_CARD_THEME;
}

function writeTheme(theme: CardTheme): void {
  try {
    window.localStorage.setItem(THEME_KEY, theme);
  } catch {
    /* ignore */
  }
}

const WallAvatar: React.FC<{ card: PublishedCard }> = ({ card }) => {
  const thumbUrl = sizedAvatarUrl(card.avatarUrl, 64);
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const showImage = Boolean(thumbUrl && failedSrc !== thumbUrl);

  return (
    <span className={styles.avatar}>
      <span className={styles.avatarFallback} aria-hidden="true">
        {initials(card.displayName, card.login)}
      </span>
      {showImage && thumbUrl ? (
        <img
          src={thumbUrl}
          alt=""
          width={32}
          height={32}
          loading="lazy"
          decoding="async"
          className={styles.avatarImg}
          onError={() => setFailedSrc(thumbUrl)}
        />
      ) : null}
    </span>
  );
};

export interface ContributorCardsModalProps {
  open: boolean;
  onClose: () => void;
  edition?: CardEdition;
  remoteUrl?: string;
}

export const ContributorCardsModal: React.FC<ContributorCardsModalProps> = ({
  open,
  onClose,
  edition: propEdition,
  remoteUrl,
}) => {
  const baseEdition = useMemo(
    () => sanitizeEdition(propEdition ?? bundledEdition) ?? bundledEdition,
    [propEdition],
  );
  const [remoteState, setRemoteState] = useState<{
    url: string;
    edition: CardEdition;
  } | null>(null);
  const [login, setLogin] = useState(readLogin);
  const [query, setQuery] = useState(readLogin);
  const [theme, setTheme] = useState<CardTheme>(readTheme);
  const [notice, setNotice] = useState<string | null>(null);
  const [exporting, setExporting] = useState(false);
  const stageRef = useRef<HTMLDivElement>(null);

  const edition = remoteUrl && remoteState?.url === remoteUrl ? remoteState.edition : baseEdition;

  useEffect(() => {
    if (!open || !remoteUrl) return undefined;
    const controller = new AbortController();
    void loadEdition({
      remoteUrl,
      fallback: baseEdition,
      signal: controller.signal,
    }).then((next) => {
      if (!controller.signal.aborted) setRemoteState({ url: remoteUrl, edition: next });
    });
    return () => controller.abort();
  }, [open, remoteUrl, baseEdition]);

  const card = useMemo(() => {
    const target = query.trim().replace(/^@/, '').toLowerCase();
    if (!target) return null;
    return (
      edition.cards.find(
        (item) => item.login.toLowerCase() === target || item.displayName.toLowerCase() === target,
      ) ?? null
    );
  }, [edition.cards, query]);

  const onSubmit = (event: React.FormEvent) => {
    event.preventDefault();
    const next = login.trim().replace(/^@/, '');
    setLogin(next);
    setQuery(next);
    writeLogin(next);
    setNotice(null);
  };

  const selectTheme = (nextTheme: CardTheme) => {
    setTheme(nextTheme);
    writeTheme(nextTheme);
    setNotice(null);
  };

  const handlePointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const stage = stageRef.current;
    if (!stage) return;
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
  };

  const resetPointerTilt = () => {
    const stage = stageRef.current;
    if (!stage) return;
    stage.style.removeProperty('--card-rx');
    stage.style.removeProperty('--card-ry');
    stage.style.removeProperty('--card-gx');
    stage.style.removeProperty('--card-gy');
  };

  const renderExportSvg = async (
    target: PublishedCard,
    activeTheme: CardTheme = theme,
  ): Promise<string> => {
    const avatarData = await loadAvatarDataUrl(target.avatarUrl, 292);
    return renderCardSvg(target, { avatarHref: avatarData, standalone: true, theme: activeTheme });
  };

  const downloadPng = async () => {
    if (!card || exporting) return;
    setExporting(true);
    setNotice(null);
    try {
      const svg = await renderExportSvg(card);
      const png = await rasterizeSvgToPng(svg);
      triggerBlobDownload(png, cardFileName(card, 'png'));
    } catch {
      setNotice(t('ui.chat-settings.contributor-cards-download-failed'));
    } finally {
      setExporting(false);
    }
  };

  const downloadSvg = async () => {
    if (!card || exporting) return;
    setExporting(true);
    setNotice(null);
    try {
      const svg = await renderExportSvg(card);
      triggerBlobDownload(
        new Blob([svg], { type: 'image/svg+xml;charset=utf-8' }),
        cardFileName(card, 'svg'),
      );
    } catch {
      setNotice(t('ui.chat-settings.contributor-cards-download-failed'));
    } finally {
      setExporting(false);
    }
  };

  const copyShareImage = async () => {
    if (!card || exporting) return;
    const target = card;
    const activeTheme = theme;
    setExporting(true);
    setNotice(null);
    try {
      await copyPngToClipboard(async () => {
        const svg = await renderExportSvg(target, activeTheme);
        return rasterizeSvgToPng(svg);
      });
      setNotice(t('ui.chat-settings.contributor-cards-copied'));
    } catch {
      setNotice(t('ui.chat-settings.contributor-cards-copy-failed'));
    } finally {
      setExporting(false);
    }
  };

  return (
    <ModalHostContext.Provider value={null}>
      <Modal
        open={open}
        onClose={onClose}
        size="lg"
        title={t('ui.chat-settings.contributor-cards-title')}
        data-testid="contributor-cards-modal"
      >
        {open ? (
          <div className={styles.modalBody} data-testid="contributor-cards">
            <div className={styles.header}>
              <p className={styles.intro}>{t('ui.chat-settings.contributor-cards-intro')}</p>
              <p className={styles.meta}>
                {t(
                  'ui.chat-settings.contributor-cards-snapshot',
                  String(edition.editionYear),
                  String(edition.cards.length),
                  edition.generatedAt.slice(0, 10),
                )}
              </p>
              {edition.permissions === 'unavailable' ? (
                <p className={styles.status}>
                  {t('ui.chat-settings.contributor-cards-permissions')}
                </p>
              ) : null}
            </div>

            <form className={styles.lookup} onSubmit={onSubmit}>
              <FormField
                label={t('ui.chat-settings.contributor-cards-login')}
                className={styles.field}
              >
                <Input
                  size="sm"
                  value={login}
                  autoComplete="username"
                  spellCheck={false}
                  data-testid="contributor-cards-login"
                  onChange={(event) => setLogin(event.target.value)}
                />
              </FormField>
              <Button
                type="submit"
                size="sm"
                variant="primary"
                data-testid="contributor-cards-view"
              >
                {t('ui.chat-settings.contributor-cards-view')}
              </Button>
            </form>

            {edition.cards.length === 0 ? (
              <p className={styles.status}>{t('ui.chat-settings.contributor-cards-empty')}</p>
            ) : null}

            {query && !card ? (
              <p className={styles.status} role="status" data-testid="contributor-cards-missing">
                {t('ui.chat-settings.contributor-cards-not-found')}
              </p>
            ) : null}

            <div className={styles.workspace}>
              {edition.cards.length > 0 ? (
                <div className={styles.wallPane}>
                  <h3 className={styles.wallTitle}>
                    {t('ui.chat-settings.contributor-cards-wall')}
                  </h3>
                  <ul className={styles.wall}>
                    {edition.cards.map((item) => {
                      const selected = card?.id === item.id;
                      return (
                        <li key={item.id}>
                          <button
                            type="button"
                            className={styles.person}
                            aria-pressed={selected}
                            onClick={() => {
                              setLogin(item.login);
                              setQuery(item.login);
                              writeLogin(item.login);
                              setNotice(null);
                            }}
                          >
                            <WallAvatar card={item} />
                            <span className={styles.personText}>
                              <span className={styles.personName}>{item.displayName}</span>
                              <span className={styles.personMeta}>
                                <span
                                  className={styles.rarityDot}
                                  style={{ backgroundColor: RARITY_ACCENT[item.rarity] }}
                                  aria-hidden="true"
                                />
                                <span className={styles.handle}>
                                  @{item.login} · {item.rarityLabel}
                                </span>
                              </span>
                            </span>
                          </button>
                        </li>
                      );
                    })}
                  </ul>
                </div>
              ) : null}

              <div className={styles.previewPane}>
                <div
                  className={styles.themeBar}
                  role="radiogroup"
                  aria-label={t('ui.chat-settings.contributor-cards-style')}
                >
                  {CARD_THEMES.map((item) => {
                    const meta = CARD_THEME_META[item];
                    const active = item === theme;
                    return (
                      <button
                        key={item}
                        type="button"
                        role="radio"
                        aria-checked={active}
                        className={styles.themeChip}
                        data-testid={`contributor-cards-theme-${item}`}
                        onClick={() => selectTheme(item)}
                      >
                        <span
                          className={styles.themeSwatch}
                          style={{
                            backgroundColor: meta.surface,
                            borderColor: meta.accent,
                          }}
                          aria-hidden="true"
                        >
                          <span
                            className={styles.themeSwatchDot}
                            style={{ backgroundColor: meta.accent }}
                          />
                        </span>
                        <span>{t(THEME_LABEL_KEYS[item])}</span>
                      </button>
                    );
                  })}
                </div>

                {card ? (
                  <>
                    <div
                      ref={stageRef}
                      className={styles.previewStage}
                      onPointerMove={handlePointerMove}
                      onPointerLeave={resetPointerTilt}
                    >
                      <div className={styles.previewCard}>
                        <ContributorCardSvg
                          card={card}
                          theme={theme}
                          ariaLabel={t(
                            'ui.chat-settings.contributor-cards-preview',
                            card.displayName,
                          )}
                          className={styles.previewSvg}
                        />
                        <div className={styles.holoSheen} aria-hidden="true" />
                      </div>
                    </div>
                    <div className={styles.actions}>
                      <Button
                        type="button"
                        size="sm"
                        disabled={exporting}
                        data-testid="contributor-cards-png"
                        onClick={() => void downloadPng()}
                      >
                        {t('ui.chat-settings.contributor-cards-download-png')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        disabled={exporting}
                        data-testid="contributor-cards-svg"
                        onClick={() => void downloadSvg()}
                      >
                        {t('ui.chat-settings.contributor-cards-download-svg')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        disabled={exporting}
                        data-testid="contributor-cards-copy"
                        onClick={() => void copyShareImage()}
                      >
                        {t('ui.chat-settings.contributor-cards-copy')}
                      </Button>
                    </div>
                    {notice ? (
                      <p
                        className={styles.status}
                        role="status"
                        data-testid="contributor-cards-notice"
                      >
                        {notice}
                      </p>
                    ) : null}
                  </>
                ) : (
                  <p className={styles.placeholder}>
                    {t('ui.chat-settings.contributor-cards-select-hint')}
                  </p>
                )}
              </div>
            </div>
          </div>
        ) : null}
      </Modal>
    </ModalHostContext.Provider>
  );
};

export default ContributorCardsModal;
