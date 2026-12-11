import { createLogger, t } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { selectFirstMessageId, useAiChatSelector } from '../../contexts/aiChatStore';
import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { api, hasTransport } from '../../services/api';
import { onHostTransportReconnect } from '../../services/hostReconnect';
import { lazyComponent } from '../lazyPanels';
import { SIDEBAR_ICONS } from '../Sidebar/icons';
import { SideNavItem } from '../Sidebar/SideNavItem';

import { BRAND_AVATAR_PRESETS } from './botAvatarPresets';
import {
  BOT_PREVIEW_EVENT,
  buildNewBotSpec,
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
  const [previewTick, setPreviewTick] = useState(0);
  const seqRef = useRef(0);

  const refresh = useCallback(() => {
    if (!enabled || !hasTransport()) return;
    const seq = ++seqRef.current;
    void Promise.all([api.bots.list(), api.bots.listInbox({ status: 'pending' })])
      .then(([botList, inboxList]) => {
        if (seq !== seqRef.current) return;
        setBots(botList);
        setInbox(inboxList);
      })
      .catch((err: unknown) => {
        log.warn('sidebar bots summary refresh failed', err);
      });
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
    const timer = setTimeout(refresh, 0);
    const onPreview = () => setPreviewTick((v) => v + 1);
    const unsubs = [
      api.on('bots.changed', scheduleRefresh),
      api.on('bots.inboxChanged', scheduleRefresh),
      api.on('bots.runUpdated', scheduleRefresh),
      onHostTransportReconnect(refresh),
    ];
    window.addEventListener(BOT_PREVIEW_EVENT, onPreview);
    return () => {
      seqRef.current += 1;
      clearTimeout(timer);
      if (debounceTimer) clearTimeout(debounceTimer);
      for (const u of unsubs) u();
      window.removeEventListener(BOT_PREVIEW_EVENT, onPreview);
    };
  }, [enabled, refresh]);

  const sidebarBots = useMemo<SidebarBotItem[]>(() => {
    void previewTick;
    const pendingByBot = new Map<string, number>();
    for (const item of inbox) {
      pendingByBot.set(item.botId, (pendingByBot.get(item.botId) ?? 0) + 1);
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
      }));
  }, [bots, inbox, previewTick]);

  const addBot = useCallback(
    (bot: BotSpec) => {
      seqRef.current += 1;
      setBots((prev) => [...prev.filter((item) => item.id !== bot.id), bot]);
      refresh();
    },
    [refresh],
  );

  return {
    inboxCount: inbox.length,
    sidebarBots,
    addBot,
  };
}

export interface BotsHostControl {
  open: boolean;
  navActive?: boolean;
  onOpen: () => void;
  onClose: () => void;
}

export function useBotsHost(collapsed: boolean, control?: BotsHostControl) {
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

  const { inboxCount, sidebarBots, addBot } = useBotsSummary(available);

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

  const botCount = sidebarBots.length;
  const createSidebarBot = useCallback(
    async (name: string, roleText: string) => {
      const icon = BRAND_AVATAR_PRESETS[botCount % BRAND_AVATAR_PRESETS.length]?.id;
      const saved = await api.bots.create(buildNewBotSpec({ name, roleText, icon }));
      if (!saved?.id) throw new Error('Missing Bot ID after create');
      addBot(saved);
      openBotChat(saved.id);
    },
    [addBot, botCount, openBotChat],
  );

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
      createSidebarBot: undefined,
    };
  }

  const page = effectiveMounted ? (
    <div className={styles.hostMain} hidden={!open} data-testid="bots-main">
      <BotsPage
        active={open}
        onBack={close}
        routeTarget={routeTarget}
        onActiveBotChange={setActiveStudioBotId}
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
    createSidebarBot,
  };
}
