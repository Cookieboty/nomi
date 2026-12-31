import { createLogger, t } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { selectFirstMessageId, useAiChatSelector } from '../../contexts/aiChatStore';
import { useHarnessTabsCore } from '../../contexts/HarnessTabsContext';
import type { SubagentPaneActions } from '../../contexts/subagentPaneActions';
import { api, hasTransport } from '../../services/api';
import { onHostTransportReconnect } from '../../services/hostReconnect';
import { lazyComponent } from '../lazyPanels';
import { SIDEBAR_ICONS } from '../Sidebar/icons';
import { SideNavItem } from '../Sidebar/SideNavItem';

import {
  deriveSidebarBotAvatarState,
  reduceSidebarRunStream,
  type BotAvatarExpression,
  type RawSidebarStreamEvent,
  type SidebarRunStreamState,
  type SidebarTerminalRun,
} from './botAvatarExpression';
import {
  BOT_PREVIEW_EVENT,
  readBotPreview,
  type BotsRouteTarget,
  type BotTab,
  type SidebarBotItem,
} from './botDefaults';
import styles from './Bots.module.css';
import { BotTitleBarTrigger, type BotStudioHeaderState } from './BotTitleMenu';
import type { BotHITLInboxItem, BotSpec } from './DagEditor/types';

const log = createLogger('bots-host');
const BotsPage = lazyComponent(() => import('./BotsPage').then((m) => m.BotsPage));

export type { SidebarBotItem, BotsRouteTarget };

export const BotsNav: React.FC<{
  collapsed: boolean;
  active: boolean;
  inboxCount: number;
  onOpen: () => void;
}> = ({ collapsed, active, inboxCount, onOpen }) => (
  <SideNavItem
    icon={SIDEBAR_ICONS.bots}
    label={t('ui.bots.nav-title')}
    collapsed={collapsed}
    active={active}
    badge={inboxCount}
    onOpen={onOpen}
    plain
    variant="tile"
    testId="bots-open"
  />
);

type ActiveRun = { id: string; botId: string; status: 'running' | 'queued' };
type RunStreamFlag = { botId: string; hasText: boolean; hasActiveTool: boolean };
type ChatAvatarMemory = Record<string, { expression: BotAvatarExpression | null; at: number }>;

const TERMINAL_RUN_STATUSES = new Set(['completed', 'failed', 'timed_out', 'cancelled']);

function useBotsSummary(
  enabled: boolean,
  activeHeader: BotStudioHeaderState | null,
  chatMemoryByBotId: ChatAvatarMemory,
) {
  const [bots, setBots] = useState<BotSpec[]>([]);
  const [inbox, setInbox] = useState<BotHITLInboxItem[]>([]);
  const [activeRunsById, setActiveRunsById] = useState(new Map<string, ActiveRun>());
  const [streamFlags, setStreamFlags] = useState<Record<string, RunStreamFlag>>({});
  const [terminalByBotId, setTerminalByBotId] = useState<Record<string, SidebarTerminalRun>>({});
  const [previewTick, setPreviewTick] = useState(0);
  const seqRef = useRef(0);
  const streamRef = useRef(new Map<string, SidebarRunStreamState>());
  // Overlay events received while the initial/reconnect snapshot is in flight.
  const pendingEvents = useRef<Map<string, ActiveRun | null> | null>(null);
  const refreshRuns = useCallback(() => {
    if (!enabled || !hasTransport() || typeof api.bots.listActiveRuns !== 'function') return;
    const events = new Map<string, ActiveRun | null>();
    pendingEvents.current = events;
    void api.bots
      .listActiveRuns()
      .then((items) => {
        if (pendingEvents.current !== events) return;
        const next = new Map(items.map((item) => [item.id, item]));
        for (const [id, run] of events) {
          if (run) next.set(id, run);
          else next.delete(id);
        }
        setActiveRunsById(next);
        let pruned = false;
        for (const id of streamRef.current.keys()) {
          if (!next.has(id)) {
            streamRef.current.delete(id);
            pruned = true;
          }
        }
        if (pruned) {
          setStreamFlags((prev) => {
            let changed = false;
            const cleaned: Record<string, RunStreamFlag> = {};
            for (const [id, flag] of Object.entries(prev)) {
              if (next.has(id)) cleaned[id] = flag;
              else changed = true;
            }
            return changed ? cleaned : prev;
          });
        }
      })
      .catch((err: unknown) => log.warn('sidebar runs refresh failed', err))
      .finally(() => {
        if (pendingEvents.current === events) pendingEvents.current = null;
      });
  }, [enabled]);

  const refresh = useCallback(() => {
    if (!enabled || !hasTransport()) return;
    const seq = ++seqRef.current;
    // 审批计数请求缓慢或失败时，仍然及时展示已保存的 Bot。
    void api.bots
      .list()
      .then((items) => {
        if (seq === seqRef.current) setBots(items);
      })
      .catch((err: unknown) => log.warn('sidebar bots refresh failed', err));
    void api.bots
      .listInbox({ status: 'pending' })
      .then((items) => {
        if (seq === seqRef.current) setInbox(items);
      })
      .catch((err: unknown) => log.warn('sidebar bots inbox refresh failed', err));
  }, [enabled]);

  useEffect(() => {
    if (!enabled || !hasTransport()) return;
    let debounceTimer: ReturnType<typeof setTimeout> | null = null;
    const scheduleRefresh = () => {
      if (debounceTimer) return;
      debounceTimer = setTimeout(() => {
        debounceTimer = null;
        refresh();
      }, 150);
    };
    const onRunUpdated = (raw: unknown) => {
      const ev = raw as { id?: string; botId?: string; status?: string; error?: string } | null;
      if (ev?.id && ev?.botId) {
        const { id, botId, status } = ev;
        const run: ActiveRun | null =
          status === 'running' || status === 'queued' ? { id, botId, status } : null;
        pendingEvents.current?.set(id, run);
        setActiveRunsById((prev) => {
          const old = prev.get(id);
          if (run ? old?.botId === botId && old.status === run.status : !old) return prev;
          const next = new Map(prev);
          if (run) next.set(id, run);
          else next.delete(id);
          return next;
        });
        if (status && TERMINAL_RUN_STATUSES.has(status)) {
          streamRef.current.delete(id);
          setStreamFlags((prev) => {
            if (!(id in prev)) return prev;
            const next = { ...prev };
            delete next[id];
            return next;
          });
          setTerminalByBotId((prev) => ({
            ...prev,
            [botId]: {
              runId: id,
              status,
              error: typeof ev.error === 'string' && ev.error ? ev.error : undefined,
              at: Date.now(),
            },
          }));
        }
      }
      scheduleRefresh();
    };
    const onRunStream = (raw: unknown) => {
      const ev = raw as RawSidebarStreamEvent | null;
      if (!ev?.runId || !ev?.botId) return;
      const runId = ev.runId;
      const prev = streamRef.current.get(runId);
      const next = reduceSidebarRunStream(prev, ev);
      if (!next || next === prev) return;
      streamRef.current.set(runId, next);
      const hasText = next.hasText;
      const hasActiveTool = next.openToolIds.size > 0 || next.anonToolActive;
      setStreamFlags((old) => {
        const cur = old[runId];
        if (
          cur &&
          cur.botId === next.botId &&
          cur.hasText === hasText &&
          cur.hasActiveTool === hasActiveTool
        ) {
          return old;
        }
        return { ...old, [runId]: { botId: next.botId, hasText, hasActiveTool } };
      });
    };
    const onReconnect = () => {
      refresh();
      refreshRuns();
    };
    const timer = setTimeout(() => {
      refresh();
      refreshRuns();
    }, 0);
    const onPreview = () => setPreviewTick((v) => v + 1);
    const unsubs = [
      api.on('bots.changed', scheduleRefresh),
      api.on('bots.inboxChanged', scheduleRefresh),
      api.on('bots.runUpdated', onRunUpdated),
      api.on('bots.runStream', onRunStream),
      onHostTransportReconnect(onReconnect),
    ];
    window.addEventListener(BOT_PREVIEW_EVENT, onPreview);
    return () => {
      seqRef.current += 1;
      pendingEvents.current = null;
      clearTimeout(timer);
      if (debounceTimer) clearTimeout(debounceTimer);
      for (const u of unsubs) if (typeof u === 'function') u();
      window.removeEventListener(BOT_PREVIEW_EVENT, onPreview);
    };
  }, [enabled, refresh, refreshRuns]);

  const sidebarBots = useMemo<SidebarBotItem[]>(() => {
    void previewTick;
    const pendingByBot = new Map<string, number>();
    for (const item of inbox) {
      pendingByBot.set(item.botId, (pendingByBot.get(item.botId) ?? 0) + 1);
    }
    const byBot = new Map<string, ActiveRun[]>();
    for (const run of activeRunsById.values()) {
      const group = byBot.get(run.botId);
      if (group) group.push(run);
      else byBot.set(run.botId, [run]);
    }
    return bots
      .filter((b): b is BotSpec & { id: string } => Boolean(b.id))
      .map((b) => {
        const runs = byBot.get(b.id) ?? [];
        const preview = readBotPreview(b.id) || undefined;
        const pendingCount = pendingByBot.get(b.id) ?? 0;
        const running = runs.length > 0;
        const hasLiveText = runs.some((r) => Boolean(streamFlags[r.id]?.hasText));
        const hasActiveTool = runs.some((r) => Boolean(streamFlags[r.id]?.hasActiveTool));
        const avatarState = deriveSidebarBotAvatarState({
          botId: b.id,
          enabled: b.enabled,
          pendingCount,
          running,
          hasLiveText,
          hasActiveTool,
          preview,
          terminal: terminalByBotId[b.id],
          chatMemory: chatMemoryByBotId[b.id],
          activeHeader: activeHeader?.botId === b.id ? activeHeader : null,
        });
        return {
          id: b.id,
          name: b.name,
          description: b.description,
          icon: b.icon,
          enabled: b.enabled,
          preview,
          pendingCount,
          running,
          queuedOnly: running && runs.every((r) => r.status === 'queued'),
          activeRunId: runs.length === 1 ? runs[0]?.id : undefined,
          multipleRuns: runs.length > 1,
          mood: avatarState.mood,
          expression: avatarState.expression,
        };
      });
  }, [
    activeHeader,
    activeRunsById,
    bots,
    chatMemoryByBotId,
    inbox,
    previewTick,
    streamFlags,
    terminalByBotId,
  ]);

  return {
    inboxCount: inbox.length,
    sidebarBots,
  };
}

export interface BotsHostControl {
  open: boolean;
  navActive?: boolean;
  onOpen: () => void;
  onClose: () => void;
}

export function useBotsHost(
  collapsed: boolean,
  control?: BotsHostControl,
  paneActions?: SubagentPaneActions,
) {
  const available = hasTransport();
  const [localOpen, setLocalOpen] = useState(false);
  const [mounted, setMounted] = useState(false);
  const [routeTarget, setRouteTarget] = useState<BotsRouteTarget>({ mode: 'hub', nonce: 0 });
  const [activeStudioBotId, setActiveStudioBotId] = useState<string | null>(null);
  const [studioHeader, setStudioHeader] = useState<BotStudioHeaderState | null>(null);
  const [chatMemoryByBotId, setChatMemoryByBotId] = useState<ChatAvatarMemory>({});
  const routeNonceRef = useRef(0);

  const open = control ? control.open : localOpen;
  const navActive = control?.navActive ?? open;
  if (open && !mounted) setMounted(true);

  const handleStudioHeaderChange = useCallback((next: BotStudioHeaderState | null) => {
    setStudioHeader(next);
    const botId = next?.botId;
    const expr = next?.expression;
    if (!botId || !expr) return;
    const exprSig = `${expr.key}:${expr.action}`;
    setChatMemoryByBotId((prev) => {
      const cur = prev[botId]?.expression;
      const curSig = cur ? `${cur.key}:${cur.action}` : '';
      if (curSig === exprSig) return prev;
      return {
        ...prev,
        [botId]: { expression: expr, at: Date.now() },
      };
    });
  }, []);

  const activeHeader = open && studioHeader?.botTab === 'chat' ? studioHeader : null;
  const { inboxCount, sidebarBots } = useBotsSummary(available, activeHeader, chatMemoryByBotId);

  const onOpenCtrl = control?.onOpen;
  const onCloseCtrl = control?.onClose;
  const show = useCallback(() => {
    setMounted(true);
    if (onOpenCtrl) onOpenCtrl();
    else setLocalOpen(true);
  }, [onOpenCtrl]);

  const close = useCallback(() => {
    if (onCloseCtrl) onCloseCtrl();
    else setLocalOpen(false);
  }, [onCloseCtrl]);

  const openHub = useCallback(() => {
    setRouteTarget({ mode: 'hub', nonce: ++routeNonceRef.current });
    setActiveStudioBotId(null);
    show();
  }, [show]);

  const openBotTab = useCallback(
    (botId: string, tab: BotTab, openSettings = false) => {
      if (!botId) return;
      setRouteTarget({
        mode: 'studio',
        botId,
        tab,
        nonce: ++routeNonceRef.current,
        ...(openSettings ? { openSettings: true } : {}),
      });
      setActiveStudioBotId(botId);
      show();
    },
    [show],
  );

  const openBotChat = useCallback((botId: string) => openBotTab(botId, 'chat'), [openBotTab]);

  const openBotWorkflow = useCallback((botId: string) => openBotTab(botId, 'dag'), [openBotTab]);

  const openBotSettings = useCallback(
    (botId: string) => openBotTab(botId, 'chat', true),
    [openBotTab],
  );

  const openBotRuns = useCallback((botId: string) => openBotTab(botId, 'runs'), [openBotTab]);

  const cancelBotRun = useCallback(
    (botId: string, runId?: string) => {
      const chooseRun = () => {
        setRouteTarget({ mode: 'studio', botId, tab: 'runs', nonce: ++routeNonceRef.current });
        setActiveStudioBotId(botId);
        show();
      };
      if (!runId) return chooseRun();
      if (!hasTransport()) return;
      void api.bots.cancelRun({ id: runId, onlyActive: true }).catch((err: unknown) => {
        log.warn('sidebar cancel bot run failed', err);
        chooseRun();
      });
    },
    [show],
  );

  const openCreateBot = useCallback(() => {
    setRouteTarget({ mode: 'create', nonce: ++routeNonceRef.current, returnToChat: !open });
    setActiveStudioBotId(null);
    show();
  }, [open, show]);

  const first = useAiChatSelector(selectFirstMessageId);
  const tabId = useHarnessTabsCore().activeTabId;
  const last = useRef({ first, tabId });
  useEffect(() => {
    if (!control && (last.current.first !== first || last.current.tabId !== tabId)) {
      setLocalOpen(false);
    }
    last.current = { first, tabId };
  }, [control, first, tabId]);

  const nav = useMemo(
    () =>
      available ? (
        <BotsNav
          collapsed={collapsed}
          active={navActive}
          inboxCount={inboxCount}
          onOpen={openHub}
        />
      ) : null,
    [available, collapsed, navActive, inboxCount, openHub],
  );

  if (!available) {
    return {
      nav: null,
      page: null,
      chatHidden: false,
      close,
      inboxCount: 0,
      sidebarBots: [] as SidebarBotItem[],
      activeBotId: null as string | null,
      show: openHub,
      openHub,
      openBotChat,
      openBotWorkflow,
      openBotSettings,
      openBotRuns,
      cancelBotRun,
      openCreateBot: undefined,
      titlebarTitle: null as React.ReactNode,
    };
  }

  const page = mounted ? (
    <div className={styles.hostMain} hidden={!open} data-testid="bots-main">
      <BotsPage
        active={open}
        onBack={close}
        routeTarget={routeTarget}
        onActiveBotChange={setActiveStudioBotId}
        onStudioHeaderChange={handleStudioHeaderChange}
        paneActions={paneActions}
      />
    </div>
  ) : null;

  const titlebarTitle = open && studioHeader ? <BotTitleBarTrigger state={studioHeader} /> : null;

  return {
    nav,
    page,
    chatHidden: open,
    close,
    inboxCount,
    sidebarBots,
    activeBotId: open ? activeStudioBotId : null,
    show: openHub,
    openHub,
    openBotChat,
    openBotWorkflow,
    openBotSettings,
    openBotRuns,
    cancelBotRun,
    openCreateBot,
    titlebarTitle,
  };
}
