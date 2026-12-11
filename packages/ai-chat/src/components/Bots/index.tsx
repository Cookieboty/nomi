import { createLogger, t } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { selectFirstMessageId, useAiChatSelector } from '../../contexts/aiChatStore';
import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { api, hasTransport } from '../../services/api';
import { onHostTransportReconnect } from '../../services/hostReconnect';
import { lazyComponent } from '../lazyPanels';
import { SIDEBAR_ICONS } from '../Sidebar/icons';
import { SideNavItem } from '../Sidebar/SideNavItem';

import styles from './Bots.module.css';

const log = createLogger('bots-host');
const BotsPage = lazyComponent(() => import('./BotsPage').then((m) => m.BotsPage));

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

function usePendingInboxCount(enabled: boolean): number {
  const [count, setCount] = useState(0);
  const seqRef = useRef(0);

  useEffect(() => {
    if (!enabled || !hasTransport()) return;
    let alive = true;
    let debounceTimer: ReturnType<typeof setTimeout> | null = null;
    const refresh = () => {
      const seq = ++seqRef.current;
      void api.bots
        .listInbox({ status: 'pending' })
        .then((items) => {
          if (alive && seq === seqRef.current) setCount(items.length);
        })
        .catch((err: unknown) => {
          log.warn('listInbox badge refresh failed', err);
        });
    };
    const scheduleRefresh = () => {
      if (debounceTimer) return;
      debounceTimer = setTimeout(() => {
        debounceTimer = null;
        refresh();
      }, 150);
    };
    const timer = setTimeout(refresh, 0);
    const unsub = api.on('bots.inboxChanged', scheduleRefresh);
    const unsubReconnect = onHostTransportReconnect(refresh);
    return () => {
      alive = false;
      seqRef.current += 1;
      clearTimeout(timer);
      if (debounceTimer) clearTimeout(debounceTimer);
      unsub();
      unsubReconnect();
    };
  }, [enabled]);

  return count;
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
  const open = control ? control.open : localOpen;
  const navActive = control?.navActive ?? open;
  const effectiveMounted = mounted || open;
  useEffect(() => {
    if (open) setMounted(true);
  }, [open]);
  const inboxCount = usePendingInboxCount(available);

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
        <BotsNav collapsed={collapsed} active={navActive} inboxCount={inboxCount} onOpen={show} />
      ) : null,
    [available, collapsed, navActive, inboxCount, show],
  );

  if (!available) {
    return {
      nav: null,
      page: null,
      chatHidden: false,
      close,
      inboxCount: 0,
      show,
    };
  }

  const page = effectiveMounted ? (
    <div className={styles.hostMain} hidden={!open} data-testid="bots-main">
      <BotsPage active={open} onBack={close} />
    </div>
  ) : null;

  return {
    nav,
    page,
    chatHidden: open,
    close,
    inboxCount,
    show,
  };
}
