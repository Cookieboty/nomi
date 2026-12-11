import { t } from '@nomi-ai/ui';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { MAX_RESULTS, useHistorySearchIndex } from '../../hooks/useHistorySearchIndex';
import type { HarnessTabMeta } from '../../services/harnessClient';
import type { HistoryBackend, HistorySession } from '../../services/historyClient';
import { rankItems } from '../../utils/fuzzy';

import { firstUserMessageCache, fieldsOf, useDebounced, type SearchEntry } from './searchSupport';
import type { Meta } from './types';
import { useSidebarSearchShortcut } from './useSidebarRename';

interface SidebarSearchOptions {
  isDev: boolean;
  visible: Meta[];
  tabById: Map<string, HarnessTabMeta>;
  ipc:
    | { conversationStore?: () => { firstUserPreview?: (id: string) => string } | undefined }
    | null
    | undefined;
  histBackends: readonly HistoryBackend[];
  tabsKey: string;
  historyItems: (backend?: HistoryBackend) => HistorySession[];
  openSessionKeys: ReadonlySet<string>;
}

/** 侧栏搜索：展开状态、防抖查询、对话结果排序 */
export function useSidebarSearch({
  isDev,
  visible,
  tabById,
  ipc,
  histBackends,
  tabsKey,
  historyItems,
  openSessionKeys,
}: SidebarSearchOptions) {
  const [searchOpen, setSearchOpen] = useState(false);
  const [query, setQuery] = useState('');
  const inputRef = useRef<HTMLInputElement>(null);
  const debounced = useDebounced(query, 150);
  const hasDebouncedQuery = searchOpen && debounced.trim() !== '';
  const searching = hasDebouncedQuery && debounced === query;
  const searchIndex = useHistorySearchIndex(isDev && hasDebouncedQuery, histBackends, tabsKey);

  useSidebarSearchShortcut(setSearchOpen, inputRef);
  useEffect(() => {
    if (searchOpen) inputRef.current?.focus();
  }, [searchOpen]);

  const firstUserMessage = useCallback(
    (m: Meta): string => {
      if (m.tabId) return '';
      const k = `${m.id}:${m.updatedAt}`;
      const hit = firstUserMessageCache.get(k);
      if (hit !== undefined) return hit;
      let text = '';
      try {
        // 只取预览。getMessages 会把整段历史留在缓存里，搜索一次就会钉住列表里的全部对话。
        text = ipc?.conversationStore?.()?.firstUserPreview?.(m.id) ?? '';
      } catch {
        /* 取不到就只搜标题 */
      }
      if (firstUserMessageCache.size > 2000) firstUserMessageCache.clear();
      firstUserMessageCache.set(k, text);
      return text;
    },
    [ipc],
  );

  const results = useMemo(() => {
    if (!searching) return [];
    const seen = new Set<string>();
    const entries: SearchEntry[] = [];
    for (const m of visible) {
      seen.add(m.id);
      entries.push({
        kind: 'conv',
        id: m.id,
        meta: m,
        title: m.name ? t(m.name) : t('ui.chat-settings.new-chat'),
        first: firstUserMessage(m),
        cwd: (m.tabId ? tabById.get(m.tabId)?.cwd : '') ?? '',
      });
    }
    if (isDev) {
      // 已加载的分页 + 搜索索引合并，同一会话（backend:sessionId）只保留一条
      for (const h of [...historyItems(), ...searchIndex.items]) {
        if (openSessionKeys.has(h.key)) continue;
        if (seen.has(h.key)) continue;
        seen.add(h.key);
        entries.push({ kind: 'hist', id: h.key, h });
      }
    }
    return rankItems(entries, debounced, fieldsOf);
  }, [
    searching,
    visible,
    tabById,
    isDev,
    historyItems,
    openSessionKeys,
    searchIndex.items,
    debounced,
    firstUserMessage,
  ]);
  const shown = results.slice(0, MAX_RESULTS);

  const closeSearch = () => {
    setQuery('');
    setSearchOpen(false);
  };
  const canSearchMore = isDev && searchIndex.hasMore;

  return {
    searchOpen,
    setSearchOpen,
    query,
    setQuery,
    inputRef,
    searching,
    searchIndex,
    results,
    shown,
    closeSearch,
    canSearchMore,
  };
}
