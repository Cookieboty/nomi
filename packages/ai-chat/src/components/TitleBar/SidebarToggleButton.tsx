/**
 * 顶栏左上角侧栏开关按钮：
 * - 圆角侧栏图标（18px，stroke 1.75）；
 * - 侧栏收起且后台会话有消息状态改变（未读/已完成/出错/进行中）时，
 *   右上角显示 SVG 镂空蓝色状态圆点（--cd-color-notify-dot），并在 Tooltip / aria-label 展示状态摘要；
 * - 收到新变更瞬间可展示一枚紧凑状态胶囊，点击直接展开侧栏查看。
 */
import { t, Tooltip, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useId, useMemo, useRef, useState } from 'react';

import {
  selectBusyConvos,
  selectConvoOutcomes,
  selectDoneConvos,
  selectIpcClient,
  selectUnreadConvos,
  selectViewConvoId,
  useAiChatSelector,
} from '../../contexts/aiChatStore';
import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { useSessionPanes } from '../../contexts/SessionPanesContext';
import { useSwarmUnreadInboxCounts } from '../../hooks/useSwarm';
import {
  CONVERSATIONS_CHANGED_EVENT,
  type ConversationStore,
} from '../../services/conversationStore';
import { MAIN_TAB_ID } from '../../services/harnessClient';
import { parseSessionKey } from '../../utils/sessionPanes';

import styles from './SidebarToggleButton.module.css';

import { sidebarToggleLabels } from './index';

const TOAST_MS = 4500;

export interface SidebarStatusSummary {
  updatedCount: number;
  runningCount: number;
  latestTitle: string;
}

function useSidebarStatusSummary(enabled: boolean): SidebarStatusSummary {
  const ipc = useAiChatSelector(selectIpcClient);
  const busyConvos = useAiChatSelector(selectBusyConvos);
  const doneConvos = useAiChatSelector(selectDoneConvos);
  const unreadConvos = useAiChatSelector(selectUnreadConvos);
  const convoOutcomes = useAiChatSelector(selectConvoOutcomes);
  const viewConvoId = useAiChatSelector(selectViewConvoId);
  const tabs = useHarnessTabs();
  const sessionPanes = useSessionPanes();
  const swarmInboxCounts = useSwarmUnreadInboxCounts();
  const [storeRev, setStoreRev] = useState(0);

  useEffect(() => {
    const bump = () => setStoreRev((v) => v + 1);
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, bump);
    return () => window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, bump);
  }, []);

  return useMemo(() => {
    void storeRev;
    if (!enabled) return { updatedCount: 0, runningCount: 0, latestTitle: '' };

    const visibleNomiIds = new Set<string>();
    const visibleTabIds = new Set<string>();
    if (viewConvoId) visibleNomiIds.add(viewConvoId);
    const activeTabId = tabs.state?.activeTabId;
    if (activeTabId && activeTabId !== MAIN_TAB_ID) visibleTabIds.add(activeTabId);
    for (const p of sessionPanes?.panes ?? []) {
      const parsed = parseSessionKey(p.sessionKey);
      if (parsed?.kind === 'nomi') visibleNomiIds.add(parsed.id);
    }

    const store = ipc?.conversationStore?.() as ConversationStore | undefined;
    const convList = store?.list?.() ?? [];
    const convById = new Map(convList.map((c) => [c.id, c]));

    const updatedIds = new Set<string>();
    const runningIds = new Set<string>();
    let latestTitle = '';
    let latestAt = -1;

    const noteLatest = (title: string | undefined, at: number) => {
      if (!title?.trim()) return;
      if (at >= latestAt) {
        latestAt = at;
        latestTitle = t(title.trim());
      }
    };

    for (const id of unreadConvos ?? []) {
      if (!id) continue;
      const meta = convById.get(id);
      if (meta?.archivedAt) continue;
      updatedIds.add(`nomi:${id}`);
      noteLatest(meta?.name, meta?.updatedAt ?? 0);
    }
    for (const id of doneConvos ?? []) {
      if (!id || visibleNomiIds.has(id)) continue;
      const meta = convById.get(id);
      if (meta?.archivedAt) continue;
      updatedIds.add(`nomi:${id}`);
      noteLatest(meta?.name, meta?.updatedAt ?? 0);
    }
    if (convoOutcomes) {
      for (const [id, outcome] of Object.entries(convoOutcomes)) {
        if (!id || visibleNomiIds.has(id) || outcome !== 'error') continue;
        const meta = convById.get(id);
        if (meta?.archivedAt) continue;
        updatedIds.add(`nomi:${id}`);
        noteLatest(meta?.name, meta?.updatedAt ?? 0);
      }
    }
    for (const id of busyConvos ?? []) {
      if (!id || visibleNomiIds.has(id)) continue;
      const meta = convById.get(id);
      if (meta?.archivedAt) continue;
      runningIds.add(`nomi:${id}`);
      if (!updatedIds.size) noteLatest(meta?.name, meta?.updatedAt ?? 0);
    }

    for (const tab of tabs.state?.tabs ?? []) {
      if (tab.id === MAIN_TAB_ID) continue;
      const visible = visibleTabIds.has(tab.id);
      const hasManualUnread = Boolean(tab.unreadAt);
      const hasChange =
        hasManualUnread || (!visible && (tab.finished || tab.unread > 0 || tab.status === 'error'));
      if (hasChange) {
        updatedIds.add(`tab:${tab.id}`);
        noteLatest(tab.title, tab.updatedAt ?? 0);
      } else if (!visible && (tab.status === 'running' || tab.status === 'queued')) {
        runningIds.add(`tab:${tab.id}`);
        if (!updatedIds.size) noteLatest(tab.title, tab.updatedAt ?? 0);
      }
    }

    for (const [swarmId, count] of Object.entries(swarmInboxCounts ?? {})) {
      if (count > 0) updatedIds.add(`swarm:${swarmId}`);
    }

    return {
      updatedCount: updatedIds.size,
      runningCount: runningIds.size,
      latestTitle,
    };
  }, [
    enabled,
    storeRev,
    viewConvoId,
    tabs.state,
    sessionPanes?.panes,
    ipc,
    unreadConvos,
    doneConvos,
    convoOutcomes,
    busyConvos,
    swarmInboxCounts,
  ]);
}

export const SidebarToggleButton: React.FC<{
  sidebarCollapsed: boolean;
  onClick: () => void;
}> = ({ sidebarCollapsed, onClick }) => {
  useLocale();
  const maskId = useId();
  const status = useSidebarStatusSummary(sidebarCollapsed);
  const hasChange = sidebarCollapsed && (status.updatedCount > 0 || status.runningCount > 0);

  // 侧栏收起期间数量新增时，短暂在按钮右侧浮现一条轻量状态胶囊
  const [pulseText, setPulseText] = useState<string | null>(null);
  const prevUpdatedRef = useRef(status.updatedCount);
  const timerRef = useRef<number | null>(null);

  const summaryParts = useMemo(() => {
    const parts: string[] = [];
    if (status.updatedCount > 0) {
      parts.push(t('ui.chat-settings.sidebar-unread-updates', status.updatedCount));
    }
    if (status.runningCount > 0) {
      parts.push(t('ui.chat-settings.sidebar-running-chats', status.runningCount));
    }
    if (status.latestTitle) {
      parts.push(t('ui.chat-settings.sidebar-latest-update', status.latestTitle));
    }
    return parts;
  }, [status.updatedCount, status.runningCount, status.latestTitle]);

  useEffect(() => {
    const prev = prevUpdatedRef.current;
    prevUpdatedRef.current = status.updatedCount;
    if (!sidebarCollapsed) {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
      timerRef.current = null;
      return;
    }
    if (status.updatedCount > prev) {
      const nextText =
        status.latestTitle || t('ui.chat-settings.sidebar-unread-updates', status.updatedCount);
      setPulseText(nextText);
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null;
        setPulseText(null);
      }, TOAST_MS);
    }
  }, [sidebarCollapsed, status.updatedCount, status.latestTitle]);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, []);

  const labels = sidebarToggleLabels(sidebarCollapsed);
  const ariaLabel = hasChange ? `${labels.label} · ${summaryParts.join(' · ')}` : labels.label;
  const tipContent = hasChange ? `${labels.title}\n${summaryParts.join(' · ')}` : labels.title;

  return (
    <span className={styles.wrap}>
      <Tooltip content={tipContent} placement="bottom">
        <button
          type="button"
          className="app-titlebar-toggle"
          onClick={() => {
            setPulseText(null);
            onClick();
          }}
          aria-label={ariaLabel}
          aria-pressed={!sidebarCollapsed}
          data-testid="pill-sidebar-toggle"
          data-has-status={hasChange ? 'true' : undefined}
        >
          <svg
            className={styles.icon}
            viewBox="0 0 24 24"
            width="18"
            height="18"
            fill="none"
            aria-hidden="true"
            focusable="false"
          >
            {hasChange && (
              <mask id={maskId}>
                <rect x="0" y="0" width="24" height="24" fill="#fff" />
                <circle cx="19" cy="5.5" r="4.8" fill="#000" />
              </mask>
            )}
            <g mask={hasChange ? `url(#${maskId})` : undefined}>
              <rect
                x="3.5"
                y="4.5"
                width="17"
                height="15"
                rx="4"
                stroke="currentColor"
                strokeWidth="1.75"
              />
              <line
                x1="8.75"
                y1="9"
                x2="8.75"
                y2="15"
                stroke="currentColor"
                strokeWidth="1.75"
                strokeLinecap="round"
              />
            </g>
            {hasChange && (
              <circle
                cx="19"
                cy="5.5"
                r="3.1"
                fill="var(--cd-color-notify-dot)"
                data-testid="sidebar-status-dot"
              />
            )}
          </svg>
        </button>
      </Tooltip>
      {hasChange && pulseText && (
        <button
          type="button"
          className={styles.statusPill}
          data-testid="sidebar-status-pill"
          onClick={() => {
            setPulseText(null);
            onClick();
          }}
        >
          <span className={styles.pillDot} aria-hidden="true" />
          <span className={styles.pillText}>{pulseText}</span>
        </button>
      )}
    </span>
  );
};
