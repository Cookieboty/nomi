import { createLogger, t } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { selectFirstMessageId, useAiChatSelector } from '../../contexts/aiChatStore';
import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { api, hasTransport } from '../../services/api';
import { onHostTransportReconnect } from '../../services/hostReconnect';
import { lazyComponent } from '../lazyPanels';
import { SIDEBAR_ICONS } from '../Sidebar/icons';
import { SideNavItem } from '../Sidebar/SideNavItem';
import type { SubagentPaneActions } from '../SubagentPane';

import {
  BOT_PREVIEW_EVENT,
  readBotPreview,
  type BotsRouteTarget,
  type SidebarBotItem,
} from './botDefaults';
import styles from './Bots.module.css';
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
    testId="bots-open"
  />
);

function useBotsSummary(enabled: boolean) {
  const [bots, setBots] = useState<BotSpec[]>([]);
  const [inbox, setInbox] = useState<BotHITLInboxItem[]>([]);
  const [activeRunsById, setActiveRunsById] = useState<Record<string, string>>({});
  const [previewTick, setPreviewTick] = useState(0);
  const seqRef = useRef(0);
  const runSeqRef = useRef(0);

  const refreshRuns = useCallback(() => {
    if (!enabled || !hasTransport() || typeof api.bots.listRuns !== 'function') return;
    const seq = ++runSeqRef.current;
    void api.bots
      .listRuns({ limit: 60 })
      .then((items) => {
        if (seq !== runSeqRef.current) return;
        const next: Record<string, string> = {};
        for (const r of items ?? []) {
          if (r.id && r.botId && (r.status === 'running' || r.status === 'queued')) {
            next[r.id] = r.botId;
          }
        }
        setActiveRunsById(next);
      })
      .catch(() => undefined);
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
      const ev = raw as { id?: string; botId?: string; status?: string } | null;
      if (ev?.id && ev?.botId) {
        const { id, botId, status } = ev;
        const active = status === 'running' || status === 'queued';
        setActiveRunsById((prev) => {
          if (active) {
            if (prev[id] === botId) return prev;
            return { ...prev, [id]: botId };
          }
          if (!(id in prev)) return prev;
          const next = { ...prev };
          delete next[id];
          return next;
        });
      }
      scheduleRefresh();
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
      onHostTransportReconnect(onReconnect),
    ];
    window.addEventListener(BOT_PREVIEW_EVENT, onPreview);
    return () => {
      seqRef.current += 1;
      runSeqRef.current += 1;
      clearTimeout(timer);
      if (debounceTimer) clearTimeout(debounceTimer);
      for (const u of unsubs) u();
      window.removeEventListener(BOT_PREVIEW_EVENT, onPreview);
    };
  }, [enabled, refresh, refreshRuns]);

  const sidebarBots = useMemo<SidebarBotItem[]>(() => {
    void previewTick;
    const pendingByBot = new Map<string, number>();
    for (const item of inbox) {
      pendingByBot.set(item.botId, (pendingByBot.get(item.botId) ?? 0) + 1);
    }
    const activeRunIdByBot = new Map<string, string>();
    for (const [runId, botId] of Object.entries(activeRunsById)) {
      if (!activeRunIdByBot.has(botId)) {
        activeRunIdByBot.set(botId, runId);
      }
    }
    return bots
      .filter((b): b is BotSpec & { id: string } => Boolean(b.id))
      .map((b) => ({
        id: b.id,
        name: b.name,
        description: b.description,
        icon: b.icon,
        enabled: b.enabled,
        preview: readBotPreview(b.id) || undefined,
        pendingCount: pendingByBot.get(b.id) ?? 0,
        running: activeRunIdByBot.has(b.id),
        activeRunId: activeRunIdByBot.get(b.id),
      }));
  }, [activeRunsById, bots, inbox, previewTick]);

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
  const routeNonceRef = useRef(0);

  const open = control ? control.open : localOpen;
  const navActive = control?.navActive ?? open;
  const effectiveMounted = mounted || open;
  useEffect(() => {
    if (open) setMounted(true);
  }, [open]);

  const { inboxCount, sidebarBots } = useBotsSummary(available);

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

  const openBotChat = useCallback(
    (botId: string) => {
      if (!botId) return;
      setRouteTarget({
        mode: 'studio',
        botId,
        tab: 'chat',
        nonce: ++routeNonceRef.current,
      });
      setActiveStudioBotId(botId);
      show();
    },
    [show],
  );

  const openBotWorkflow = useCallback(
    (botId: string) => {
      if (!botId) return;
      setRouteTarget({
        mode: 'studio',
        botId,
        tab: 'dag',
        nonce: ++routeNonceRef.current,
      });
      setActiveStudioBotId(botId);
      show();
    },
    [show],
  );

  const cancelBotRun = useCallback((runId: string) => {
    if (!runId || !hasTransport() || typeof api.bots.cancelRun !== 'function') return;
    void api.bots
      .cancelRun({ id: runId })
      .catch((err: unknown) => log.warn('sidebar cancel bot run failed', err));
  }, []);

  const openCreateBot = useCallback(() => {
    setRouteTarget({ mode: 'create', nonce: ++routeNonceRef.current, returnToChat: !open });
    setActiveStudioBotId(null);
    show();
  }, [open, show]);

  const first = useAiChatSelector(selectFirstMessageId);
  const tabId = useHarnessTabs().state?.activeTabId;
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
      cancelBotRun,
      openCreateBot: undefined,
    };
  }

  const page = effectiveMounted ? (
    <div className={styles.hostMain} hidden={!open} data-testid="bots-main">
      <BotsPage
        active={open}
        onBack={close}
        routeTarget={routeTarget}
        onActiveBotChange={setActiveStudioBotId}
        paneActions={paneActions}
      />
    </div>
  ) : null;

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
    cancelBotRun,
    openCreateBot,
  };
}
