/**
 * 侧栏搜索（Codex 式）：点放大镜或 Mod+F 弹出居中的搜索窗。
 * 没输入时是「快捷操作」（新对话）+「最近对话」；输入后是对话与本机历史的模糊搜索结果。
 * ↑↓ 选择、Enter 打开；Esc 先清空再关闭，点窗外也关闭。
 */
import { Icon, t, useLocale } from '@nomi-ai/ui';
import {
  IconListCheck as ListChecks,
  IconFileText,
  IconStack2,
  IconEdit as SquarePen,
  IconX as X,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import { useSubagentPane } from '../../contexts/SubagentPaneContext';
import { usePrismRim } from '../../hooks/usePrismRim';
import { hostAssetUrl } from '../../services/api';
import { useSessionArtifacts } from '../../services/artifacts';
import type { HarnessTabMeta } from '../../services/harnessClient';
import type { HistorySession } from '../../services/historyClient';
import { sessionPlace } from '../../services/projects';
import { sessionEndpointKey } from '../../utils/endpointBadge';
import { rankItems, type Ranked } from '../../utils/fuzzy';
import { isImeComposing } from '../../utils/keyboard';
import { sourceName, type AssetItem } from '../AssetLibrary/ImageViewer';
import { useAssets } from '../AssetLibrary/useAssets';
import { BotAvatar } from '../Bots/BotAvatar';
import type { SidebarBotItem } from '../Bots/botDefaults';
import { EndpointIcon } from '../EndpointIcon';
import { useTasks } from '../Tasks';

import styles from './SearchDialog.module.css';
import { Highlight, SearchIcon, type SearchEntry } from './searchSupport';
import { liveOf, rel } from './SidebarRows';
import type { Meta } from './types';

const TAB_LABELS = {
  all: 'ui.providers-schedule.all',
  chats: 'ui.chat-settings.chats',
  bots: 'ui.bots.quick-nav-bots',
  tasks: 'ui.providers-schedule.tasks',
  assets: 'ui.media.asset-library',
} as const;

type SearchTab = keyof typeof TAB_LABELS;

const parseKeyHints = (raw: string) =>
  raw
    .split(' · ')
    .filter((_, idx) => idx === 0 || idx === 1 || idx === 3)
    .map((part) => {
      const sp = part.indexOf(' ');
      return sp > 0
        ? { key: part.slice(0, sp), label: part.slice(sp + 1) }
        : { key: part, label: '' };
    });

/** 素材的标题：生成时的提示词，没有就用文件名 */
const assetTitle = (x: AssetItem) => x.prompt?.trim() || baseName(x.file);

const baseName = (p: string) =>
  p
    .replace(/[\\/]+$/, '')
    .split(/[\\/]/)
    .pop() || p;

export const SearchDialog: React.FC<{
  query: string;
  onQuery: (q: string) => void;
  inputRef: React.RefObject<HTMLInputElement | null>;
  onClose: () => void;
  /** 有输入（防抖后）：显示搜索结果 */
  searching: boolean;
  shown: ReadonlyArray<Ranked<SearchEntry>>;
  total: number;
  max: number;
  indexing: boolean;
  canSearchMore: boolean;
  onSearchMore: () => void;
  openingKey: string | null | undefined;
  tabById: Map<string, HarnessTabMeta>;
  onOpenConv: (id: string) => void;
  onOpenHist: (h: HistorySession) => void;
  onCtx: (id: string, e: React.MouseEvent) => void;
  /** 没输入时列出的最近对话 */
  recent: readonly Meta[];
  newLabel: string;
  newHint: string;
  onNew: () => void;
  /** 打开某个任务 / 素材（没有时不显示对应的标签页） */
  bots?: readonly SidebarBotItem[];
  onOpenBot?: (id: string) => void;
  onOpenTask?: (id: string) => void;
  onOpenAsset?: (file: string) => void;
}> = ({
  query,
  onQuery,
  inputRef,
  onClose,
  searching,
  shown,
  total,
  max,
  indexing,
  canSearchMore,
  onSearchMore,
  openingKey,
  tabById,
  onOpenConv,
  onOpenHist,
  onCtx,
  recent,
  newLabel,
  newHint,
  onNew,
  bots,
  onOpenBot,
  onOpenTask,
  onOpenAsset,
}) => {
  useLocale();
  const [tab, setTab] = useState<SearchTab>('all');
  // 只在搜索窗开着时读任务与素材（各自的页面也用同一份接口）
  const { data } = useTasks(!!onOpenTask);
  const { items: assetItems } = useAssets(!!onOpenAsset);
  const q = query.trim();
  const tasks = useMemo(
    () =>
      rankItems(
        [...(data?.tasks ?? [])].sort((a, b) => b.updatedAt - a.updatedAt),
        q,
        (x) => [
          { text: x.title, weight: 3, highlight: true },
          { text: x.goal, weight: 1 },
        ],
      ),
    [data, q],
  );
  const assets = useMemo(
    () =>
      rankItems(
        [...(assetItems ?? [])].sort((a, b) => b.createdAt - a.createdAt),
        q,
        (x) => [
          { text: assetTitle(x), weight: 3, highlight: true },
          { text: sourceName(x.source), weight: 1 },
        ],
      ),
    [assetItems, q],
  );
  const searchLabel = onOpenBot
    ? t('ui.bots.sidebar-search')
    : t('ui.cli-monitor.search-conversations');
  const showBots = !!onOpenBot && (tab === 'bots' || (tab === 'all' && !!q));
  const botResults = useMemo(
    () =>
      showBots
        ? rankItems(
            (bots ?? []).filter((bot) => bot.enabled),
            q,
            (bot) => [
              { text: bot.name, weight: 3, highlight: true },
              { text: bot.description ?? '', weight: 1 },
            ],
            tab === 'all' ? 5 : 50,
          )
        : [],
    [bots, q, showBots, tab],
  );
  const tabs: SearchTab[] = ['all', 'chats'];
  if (onOpenBot) tabs.push('bots');
  if (onOpenTask) tabs.push('tasks');
  if (onOpenAsset) tabs.push('assets');
  const showChats = tab === 'all' || tab === 'chats';
  // 「全部」里任务 / 素材只在有输入时出现（没输入时是快捷操作 + 最近对话），各取前几条
  const showTasks = !!onOpenTask && (tab === 'tasks' || (tab === 'all' && !!q));
  const showAssets = !!onOpenAsset && (tab === 'assets' || (tab === 'all' && !!q));
  const library = useLibrary();
  const pane = useSubagentPane();
  const { studioDocs } = useSessionArtifacts({
    scopeMode: 'all',
    includeImages: false,
    active: showAssets && !!library?.enabled,
  });
  const docs = useMemo(
    () =>
      showAssets && pane
        ? rankItems(
            studioDocs,
            q,
            (doc) => [{ text: doc.title, weight: 3, highlight: true }],
            tab === 'all' ? 5 : 50,
          )
        : [],
    [studioDocs, q, tab, showAssets, pane],
  );
  const libraryMatch =
    !!library &&
    tab === 'all' &&
    !!q &&
    t('ui.media.asset-library').toLowerCase().includes(q.toLowerCase());
  const openLibraryResult = (docId?: string) => {
    onClose();
    if (docId) pane?.openArtifacts({ docId });
    else if (library?.enabled) library.openLibrary();
    else library?.openMarket();
  };
  const cap = <T,>(list: T[]) => (tab === 'all' ? list.slice(0, 5) : list.slice(0, 50));
  const { onPointerMove: onRimMove, onPointerLeave: onRimLeave } = usePrismRim<HTMLDivElement>();
  const [activeIdx, setActiveIdx] = useState(0);
  const showRecent = showChats && !q;
  const showChatResults = showChats && searching;
  const chatCount = showChatResults ? shown.length : 0;
  const libraryStart = chatCount + botResults.length;
  const docsStart = libraryStart + Number(libraryMatch);
  const resultCount = showRecent ? 1 + recent.length : docsStart + docs.length;
  const selected = Math.min(activeIdx, Math.max(resultCount - 1, 0));
  useEffect(() => {
    inputRef.current?.focus();
  }, [inputRef]);
  useEffect(() => {
    if (!showRecent && resultCount > 0) {
      document.getElementById(`sb-result-${selected}`)?.scrollIntoView?.({ block: 'nearest' });
    }
  }, [resultCount, selected, showRecent]);
  const placeOf = (m: Meta) => sessionPlace(m, m.tabId ? tabById.get(m.tabId) : undefined);
  const keyHints = parseKeyHints(t('ui.slash-commands.select-enter-run-tab-complete-esc-close'));
  const updateQuery = (text: string) => {
    setActiveIdx(0);
    onQuery(text);
  };
  const openBot = (id: string) => {
    onClose();
    onOpenBot?.(id);
  };
  const openSelected = () => {
    if (showRecent) {
      if (selected === 0) {
        onClose();
        onNew();
      } else {
        const target = recent[selected - 1];
        if (target) onOpenConv(target.id);
      }
      return;
    }
    const chat = selected < chatCount ? shown[selected]?.item : undefined;
    if (chat?.kind === 'conv') onOpenConv(chat.id);
    else if (chat?.kind === 'hist') onOpenHist(chat.h);
    else {
      const bot = botResults[selected - chatCount]?.item;
      if (bot) openBot(bot.id);
      else if (selected >= libraryStart) openLibraryResult(docs[selected - docsStart]?.item.id);
    }
  };
  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    e.stopPropagation();
    if (isImeComposing(e)) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      if (query) updateQuery('');
      else onClose();
    } else if (resultCount > 0 && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      e.preventDefault();
      const next = selected + (e.key === 'ArrowDown' ? 1 : -1);
      setActiveIdx(
        showRecent
          ? (next + resultCount) % resultCount
          : Math.max(0, Math.min(next, resultCount - 1)),
      );
    } else if (resultCount > 0 && e.key === 'Enter') {
      e.preventDefault();
      openSelected();
    }
  };

  return createPortal(
    <div
      className={styles.overlay}
      data-testid="sidebar-search-overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        onPointerMove={onRimMove}
        onPointerLeave={onRimLeave}
        className={styles.dialog}
        role="dialog"
        aria-modal="true"
        aria-label={searchLabel}
        data-testid="sidebar-search"
      >
        <div className={styles.header}>
          <div className={styles.searchWell} role="search">
            <span className={styles.searchGlyph} aria-hidden>
              <SearchIcon />
            </span>
            <input
              ref={inputRef}
              className={styles.searchInput}
              type="text"
              role="searchbox"
              value={query}
              placeholder={
                onOpenBot ? searchLabel : t('ui.cli-monitor.search-conversations-ellipsis')
              }
              aria-label={searchLabel}
              aria-controls={showChatResults || showBots ? 'sidebar-search-results' : undefined}
              aria-activedescendant={
                !showRecent && resultCount ? `sb-result-${selected}` : undefined
              }
              autoComplete="off"
              spellCheck={false}
              data-testid="sidebar-search-input"
              onChange={(e) => updateQuery(e.target.value)}
              onKeyDown={handleKeyDown}
            />
            <button
              type="button"
              className={styles.searchClear}
              aria-label={
                query ? t('ui.cli-monitor.clear-search') : t('ui.cli-monitor.close-search')
              }
              data-testid="sidebar-search-clear"
              onClick={() => (query ? (updateQuery(''), inputRef.current?.focus()) : onClose())}
            >
              <Icon icon={X} size={13} />
            </button>
          </div>
        </div>

        <div className={styles.body}>
          {showRecent && (
            <>
              <div className={styles.groupLabel}>{t('ui.cli-monitor.quick-actions')}</div>
              <button
                type="button"
                className={`${styles.row} ${selected === 0 ? styles.rowActive : ''}`}
                data-testid="search-new-chat"
                onMouseMove={() => setActiveIdx(0)}
                onClick={() => {
                  onClose();
                  onNew();
                }}
              >
                <span className={`${styles.iconBadge} ${styles.iconBadgeAccent}`} aria-hidden>
                  <Icon icon={SquarePen} size={14} />
                </span>
                <span className={styles.rowMain}>
                  <span className={styles.rowTitle}>{newLabel}</span>
                </span>
                {newHint && (
                  <span className={styles.rowMeta}>
                    <kbd className={styles.kbdBadge}>{newHint}</kbd>
                  </span>
                )}
              </button>
              {recent.length > 0 && (
                <div className={styles.groupLabel}>{t('ui.cli-monitor.recent-chats')}</div>
              )}
              {recent.map((c, idx) => {
                const rowIdx = idx + 1;
                const live = liveOf(c.tabId ? tabById.get(c.tabId) : undefined);
                const place = placeOf(c);
                return (
                  <button
                    key={c.id}
                    type="button"
                    className={`${styles.row} ${selected === rowIdx ? styles.rowActive : ''}`}
                    data-testid="search-recent"
                    data-conversation-id={c.id}
                    onMouseMove={() => setActiveIdx(rowIdx)}
                    onClick={() => onOpenConv(c.id)}
                  >
                    <span className={styles.iconBadge} aria-hidden>
                      <EndpointIcon
                        backend={sessionEndpointKey(c)}
                        size={15}
                        variant="color"
                        decorative
                      />
                      {live && <span className={styles.liveDot} data-live={live} />}
                    </span>
                    <span className={styles.rowMain}>
                      <span className={styles.rowTitle}>
                        {c.name ? t(c.name) : t('ui.chat-settings.new-chat')}
                      </span>
                    </span>
                    <span className={styles.rowMeta}>
                      {place.label && <span className={styles.placePill}>{place.label}</span>}
                      <span className={styles.timeMono}>{rel(c.updatedAt)}</span>
                    </span>
                  </button>
                );
              })}
            </>
          )}
          {(showChatResults || showBots) && (
            <div
              id="sidebar-search-results"
              role="listbox"
              aria-label={t('ui.cli-monitor.search-results')}
              data-testid="sidebar-search-results"
            >
              {showChatResults &&
                (total > 0 || !botResults.length || canSearchMore || indexing) && (
                  <div role="group" aria-label={t('ui.chat-settings.chats')}>
                    <div
                      className={styles.groupLabel}
                      aria-live="polite"
                      data-testid="sidebar-search-count"
                    >
                      {onOpenBot && tab === 'all' && `${t(TAB_LABELS.chats)} · `}
                      {t('ui.cli-monitor.search-results-count', total)}
                      {indexing ? ['', t('ui.cli-monitor.indexing-history')].join(' · ') : ''}
                    </div>
                    {shown.map(({ item, ranges }, i) => {
                      const isSelected = i === selected;
                      const cls = `${styles.row} ${isSelected ? styles.rowActive : ''}`;
                      if (item.kind === 'conv') {
                        const c = item.meta;
                        const live = liveOf(c.tabId ? tabById.get(c.tabId) : undefined);
                        const place = placeOf(c);
                        return (
                          <button
                            key={item.id}
                            id={`sb-result-${i}`}
                            type="button"
                            role="option"
                            aria-selected={isSelected}
                            className={cls}
                            data-testid="search-result"
                            data-kind="conv"
                            data-backend={c.backend}
                            data-conversation-id={c.id}
                            onMouseMove={() => setActiveIdx(i)}
                            onClick={() => onOpenConv(c.id)}
                            onContextMenu={(e) => onCtx(c.id, e)}
                          >
                            <span className={styles.iconBadge} aria-hidden>
                              <EndpointIcon
                                backend={sessionEndpointKey(c)}
                                size={15}
                                variant="color"
                                decorative
                              />
                              {live && <span className={styles.liveDot} data-live={live} />}
                            </span>
                            <span className={styles.rowMain}>
                              <span className={styles.rowTitle}>
                                <Highlight text={item.title} ranges={ranges} />
                              </span>
                            </span>
                            <span className={styles.rowMeta}>
                              {place.label && (
                                <span className={styles.placePill}>{place.label}</span>
                              )}
                              <span className={styles.timeMono}>{rel(c.updatedAt)}</span>
                            </span>
                          </button>
                        );
                      }
                      const h = item.h;
                      return (
                        <button
                          key={item.id}
                          id={`sb-result-${i}`}
                          type="button"
                          role="option"
                          aria-selected={isSelected}
                          className={cls}
                          data-testid="search-result"
                          data-kind="hist"
                          data-backend={h.backend}
                          data-session-id={h.sessionId}
                          data-cwd-missing={h.cwdMissing || undefined}
                          aria-busy={openingKey === h.key}
                          onMouseMove={() => setActiveIdx(i)}
                          onClick={() => onOpenHist(h)}
                        >
                          <span className={styles.iconBadge} aria-hidden>
                            <EndpointIcon
                              backend={h.backend}
                              size={15}
                              variant="color"
                              decorative
                            />
                          </span>
                          <span className={styles.rowMain}>
                            <span className={styles.rowTitle}>
                              <Highlight text={h.title} ranges={ranges} />
                            </span>
                          </span>
                          <span className={styles.rowMeta}>
                            <span className={styles.timeMono}>{rel(h.updatedAt)}</span>
                          </span>
                        </button>
                      );
                    })}
                    {total > max && (
                      <div className={styles.cappedNote} data-testid="sidebar-search-capped">
                        {t('ui.cli-monitor.showing-the-first-only-type-more-to-narrow', max)}
                      </div>
                    )}
                    {total === 0 && !botResults.length && (
                      <div className={styles.empty} data-testid="sidebar-search-empty">
                        {indexing
                          ? t('ui.cli-monitor.searching')
                          : t('ui.cli-monitor.no-matching-conversations')}
                      </div>
                    )}
                    {canSearchMore && (
                      <button
                        type="button"
                        className={styles.moreBtn}
                        onClick={onSearchMore}
                        disabled={indexing}
                        data-testid="sidebar-search-more"
                      >
                        {indexing
                          ? t('ui.mascot-theme.loading')
                          : t('ui.cli-monitor.search-older-history')}
                      </button>
                    )}
                  </div>
                )}
              {showBots && (tab === 'bots' || botResults.length > 0) && (
                <div role="group" aria-label={t(TAB_LABELS.bots)}>
                  <div className={styles.groupLabel}>{t(TAB_LABELS.bots)}</div>
                  {botResults.map(({ item: bot, ranges }, index) => {
                    const i = chatCount + index;
                    const isSelected = i === selected;
                    return (
                      <button
                        key={bot.id}
                        id={`sb-result-${i}`}
                        type="button"
                        role="option"
                        aria-selected={isSelected}
                        className={`${styles.row} ${isSelected ? styles.rowActive : ''}`}
                        data-testid="search-bot"
                        onMouseMove={() => setActiveIdx(i)}
                        onClick={() => openBot(bot.id)}
                      >
                        <span className={styles.iconBadge} aria-hidden>
                          <BotAvatar seed={bot.id} icon={bot.icon} size="xs" />
                        </span>
                        <span className={styles.rowMain}>
                          <span className={styles.rowTitle}>
                            <Highlight text={bot.name} ranges={ranges} />
                          </span>
                          {bot.description && (
                            <span className={styles.rowSnippet}>{bot.description}</span>
                          )}
                        </span>
                      </button>
                    );
                  })}
                  {botResults.length === 0 && (
                    <div className={styles.empty} role="status">
                      {q
                        ? t('ui.bots.sidebar-search-no-results')
                        : t('ui.bots.sidebar-search-empty')}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
          {showTasks && (
            <>
              <div className={styles.groupLabel}>{t('ui.providers-schedule.tasks')}</div>
              {tasks.length === 0 && (
                <div className={styles.empty}>{t('ui.cli-monitor.no-matching-tasks')}</div>
              )}
              {cap(tasks).map(({ item, ranges }) => (
                <button
                  key={item.id}
                  type="button"
                  className={styles.row}
                  data-testid="search-task"
                  onClick={() => {
                    onClose();
                    onOpenTask?.(item.id);
                  }}
                >
                  <span className={styles.iconBadge} aria-hidden>
                    <Icon icon={ListChecks} size={14} />
                  </span>
                  <span className={styles.rowMain}>
                    <span className={styles.rowTitle}>
                      <Highlight text={item.title} ranges={ranges} />
                    </span>
                  </span>
                  <span className={styles.rowMeta}>
                    <span className={styles.timeMono}>{rel(item.updatedAt)}</span>
                  </span>
                </button>
              ))}
            </>
          )}
          {libraryMatch && (
            <button
              type="button"
              className={`${styles.row} ${selected === libraryStart ? styles.rowActive : ''}`}
              id={`sb-result-${libraryStart}`}
              onMouseMove={() => setActiveIdx(libraryStart)}
              onClick={() => openLibraryResult()}
            >
              <Icon icon={IconStack2} size={14} />
              {t(library?.enabled ? 'ui.media.artifact-open' : 'ui.media.artifact-enable')}
            </button>
          )}
          {showAssets && (
            <>
              <div className={styles.groupLabel}>{t('ui.media.asset-library')}</div>
              {docs.map(({ item, ranges }, i) => (
                <button
                  type="button"
                  key={item.id}
                  id={`sb-result-${docsStart + i}`}
                  className={`${styles.row} ${selected === docsStart + i ? styles.rowActive : ''}`}
                  onMouseMove={() => setActiveIdx(docsStart + i)}
                  onClick={() => openLibraryResult(item.id)}
                >
                  <span className={styles.iconBadge}>
                    <Icon icon={IconFileText} size={14} />
                  </span>
                  <span className={styles.rowMain}>
                    <span className={styles.rowTitle}>
                      <Highlight text={item.title} ranges={ranges} />
                    </span>
                  </span>
                  <span className={styles.rowMeta}>
                    v{item.contentVersion ?? item.headRevision}
                  </span>
                </button>
              ))}
              {assets.length === 0 && !docs.length && !libraryMatch && (
                <div className={styles.empty}>{t('ui.cli-monitor.no-matching-assets')}</div>
              )}
              {tab === 'assets' ? (
                // 素材库标签：缩略图网格，下面一行提示词
                <div className={styles.assetGrid}>
                  {cap(assets).map(({ item }) => (
                    <button
                      key={item.file}
                      type="button"
                      className={styles.assetTile}
                      data-testid="search-asset"
                      onClick={() => {
                        onClose();
                        onOpenAsset?.(item.file);
                      }}
                    >
                      <img
                        src={hostAssetUrl(item.url)}
                        alt=""
                        loading="lazy"
                        referrerPolicy="no-referrer"
                      />
                      <span className={styles.assetName}>{assetTitle(item)}</span>
                    </button>
                  ))}
                </div>
              ) : (
                cap(assets).map(({ item, ranges }) => (
                  <button
                    key={item.file}
                    type="button"
                    className={styles.row}
                    data-testid="search-asset"
                    onClick={() => {
                      onClose();
                      onOpenAsset?.(item.file);
                    }}
                  >
                    <img
                      className={styles.thumb}
                      src={hostAssetUrl(item.url)}
                      alt=""
                      loading="lazy"
                      referrerPolicy="no-referrer"
                    />
                    <span className={styles.rowMain}>
                      <span className={styles.rowTitle}>
                        <Highlight text={assetTitle(item)} ranges={ranges} />
                      </span>
                    </span>
                    <span className={styles.rowMeta}>
                      <span className={styles.placePill}>{sourceName(item.source)}</span>
                    </span>
                  </button>
                ))
              )}
            </>
          )}
        </div>

        {/* 底部栏：左侧内凹分段胶囊（全部 / 对话 / 任务 / 素材库），右侧键盘提示 */}
        <div className={styles.footer}>
          <div className={styles.tabs} role="tablist" aria-label={searchLabel}>
            {tabs.map((id) => (
              <button
                key={id}
                type="button"
                role="tab"
                aria-selected={tab === id}
                className={styles.tab}
                onClick={() => {
                  setTab(id);
                  setActiveIdx(0);
                  inputRef.current?.focus();
                }}
                data-testid={`search-tab-${id}`}
              >
                {t(TAB_LABELS[id])}
              </button>
            ))}
          </div>
          <div className={styles.keyHints} aria-hidden="true">
            {keyHints.map((h) => (
              <span key={h.key} className={styles.keyHint}>
                <kbd className={styles.keyCap}>{h.key}</kbd>
                <span>{h.label}</span>
              </span>
            ))}
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
};
