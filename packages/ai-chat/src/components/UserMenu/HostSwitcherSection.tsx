import { t } from '@nomi-ai/ui';
import { IconCheck as Check, IconPlus as Plus, IconTrash as Trash } from '@tabler/icons-react';
import React from 'react';

import { switchActiveHost } from '../../services/hostSwitch';
import {
  remotePeersClient,
  useRemotePeersState,
  type RemotePeerView,
} from '../../services/remotePeersClient';
import { AppIcon } from '../AppIcons';
import { confirmDialog } from '../ConfirmDialog';

import styles from './HostSwitcherSection.module.css';

function peerMeta(peer: RemotePeerView): string {
  if (peer.status === 'conflict') return t('ui.chat-settings.remote-status-conflict');
  if (peer.status === 'connecting') return t('ui.foundation.connecting');
  if (peer.status !== 'online') return t('ui.chat-settings.remote-status-offline');
  if (peer.path === 'lan') return t('ui.chat-settings.remote-path-lan');
  if (peer.path === 'tunnel') return t('ui.chat-settings.mobile-reachability-tunnel');
  if (peer.path === 'ssh-tunnel') return t('ui.chat-settings.remote-path-ssh-tunnel');
  return t('ui.chat-settings.remote-path-relay');
}

export interface HostSwitcherSectionProps {
  localName: string;
  onOpenConnect: () => void;
  onSwitched?: () => void;
}

export const HostSwitcherSection: React.FC<HostSwitcherSectionProps> = ({
  localName,
  onOpenConnect,
  onSwitched,
}) => {
  const st = useRemotePeersState();
  const activeId = st.activeHostId || 'local';

  const handleSelect = async (peerId: string) => {
    onSwitched?.();
    if (peerId === activeId) return;
    await switchActiveHost(peerId);
  };

  const handleRemove = async (e: React.MouseEvent, peer: RemotePeerView) => {
    e.stopPropagation();
    const ok = await confirmDialog({
      title: t('ui.knowledge-local.remove'),
      message: t('ui.chat-settings.remote-remove-confirm', peer.name),
      danger: true,
    });
    if (!ok) return;
    const wasActive = activeId === peer.id;
    await remotePeersClient.removePeer(peer.id, false);
    if (wasActive) {
      await switchActiveHost('local');
    }
  };

  return (
    <div className={styles.section} data-testid="user-menu-hosts">
      <div className={styles.head}>{t('ui.chat-settings.remote-section')}</div>
      <div className={styles.list}>
        <button
          type="button"
          className={styles.row}
          data-active={activeId === 'local' || undefined}
          onClick={() => void handleSelect('local')}
          data-testid="user-menu-host-local"
        >
          <span className={styles.dot} data-status="online" aria-hidden="true" />
          <span className={styles.name}>{localName}</span>
          <span className={styles.meta}>{t('ui.foundation.local')}</span>
          {activeId === 'local' && <AppIcon icon={Check} size={13} />}
        </button>
        {st.peers.map((peer) => {
          const isActive = activeId === peer.id;
          return (
            <div key={peer.id} className={styles.rowWrap}>
              <button
                type="button"
                className={styles.row}
                data-active={isActive || undefined}
                onClick={() => void handleSelect(peer.id)}
                data-testid={`user-menu-host-${peer.id}`}
              >
                <span className={styles.dot} data-status={peer.status} aria-hidden="true" />
                <span className={styles.name}>{peer.name || peer.hostname || peer.id}</span>
                <span className={styles.meta}>{peerMeta(peer)}</span>
                {isActive && <AppIcon icon={Check} size={13} />}
              </button>
              <button
                type="button"
                className={styles.removeBtn}
                data-keep-open="true"
                aria-label={`${t('ui.knowledge-local.remove')} ${peer.name}`}
                onClick={(e) => void handleRemove(e, peer)}
                data-testid={`user-menu-host-remove-${peer.id}`}
              >
                <AppIcon icon={Trash} size={12} />
              </button>
            </div>
          );
        })}
      </div>
      <button
        type="button"
        className={styles.addBtn}
        onClick={() => {
          onSwitched?.();
          onOpenConnect();
        }}
        data-testid="user-menu-host-connect"
      >
        <AppIcon icon={Plus} size={13} />
        <span>{t('ui.chat-settings.remote-connect-entry')}</span>
      </button>
    </div>
  );
};
