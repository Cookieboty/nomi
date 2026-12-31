import { t } from '@nomi-ai/ui';
import React from 'react';

import { switchActiveHost } from '../../services/hostSwitch';
import {
  remotePeersClient,
  useRemotePeersState,
  type RemotePeerPath,
} from '../../services/remotePeersClient';

import styles from './RemoteHostBanner.module.css';

function pathLabel(path: RemotePeerPath): string {
  switch (path) {
    case 'lan':
      return t('ui.chat-settings.remote-path-lan');
    case 'tunnel':
      return t('ui.chat-settings.mobile-reachability-tunnel');
    case 'relay':
      return t('ui.chat-settings.remote-path-relay');
    case 'ssh-tunnel':
      return t('ui.chat-settings.remote-path-ssh-tunnel');
    default:
      return '';
  }
}

export const RemoteHostBanner: React.FC = () => {
  const st = useRemotePeersState();
  if (!st.activeHostId || st.activeHostId === 'local') return null;

  const peer = st.peers.find((p) => p.id === st.activeHostId);
  const name = peer?.name || peer?.hostname || st.activeHostId;
  const status = peer?.status ?? 'disconnected';
  const via = peer?.path ? pathLabel(peer.path) : '';

  const message =
    status === 'conflict'
      ? t('ui.chat-settings.remote-banner-conflict', name)
      : status === 'online'
        ? t('ui.chat-settings.remote-banner-operating', name)
        : t('ui.chat-settings.remote-banner-offline', name);

  return (
    <div
      className={styles.banner}
      data-status={status}
      data-testid="remote-host-banner"
      role="status"
      aria-live="polite"
    >
      <span className={styles.dot} data-status={status} aria-hidden="true" />
      <span className={styles.text}>{message}</span>
      {via && status === 'online' && <span className={styles.pathTag}>{via}</span>}
      <span className={styles.spacer} />
      {peer && status !== 'online' && (
        <button
          type="button"
          className={styles.actionBtn}
          onClick={() => void remotePeersClient.reconnect(peer.id)}
          data-testid="remote-host-retry"
        >
          {t('ui.workbench.market-retry')}
        </button>
      )}
      <button
        type="button"
        className={styles.actionBtn}
        onClick={() => void switchActiveHost('local')}
        data-testid="remote-host-back-local"
      >
        {t('ui.chat-settings.remote-switch-back-local')}
      </button>
    </div>
  );
};
