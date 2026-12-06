import { Button, Icon, Tooltip, t } from '@nomi-ai/ui';
import {
  IconBellRinging as NotifyIcon,
  IconBinaryTree2 as SwarmIcon,
  IconX as CloseIcon,
  IconFolder as FolderIcon,
  IconLink as LinkIcon,
  IconSearch as SearchIcon,
  IconUserCog as RoleIcon,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState } from 'react';

import { useSubagentPane } from '../../contexts/SubagentPaneContext';
import { useSwarmJoinables } from '../../hooks/useSwarm';
import { requestOpenConversation } from '../../services/conversationStore';
import {
  swarmClient,
  swarmEndpointKey,
  type SwarmNotification,
  type SwarmSnapshot,
} from '../../services/swarmClient';
import {
  editJoinableRolePrompt,
  toggleJoinableWithRolePrompt,
} from '../../utils/joinableRolePrompt';
import { promptDialog } from '../ConfirmDialog';
import { EndpointIcon } from '../EndpointIcon';

import styles from './SwarmBoardDrawer.module.css';
import { snapshotToCluster } from './swarmTraceUtils';
import { SwarmTraceView } from './SwarmTraceView';

function fmtTime(ts: number): string {
  try {
    return new Date(ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  } catch {
    return '';
  }
}

export interface PeerChoice {
  id: string;
  title: string;
  folderName?: string;
  folderPath?: string;
  sameWorkspace?: boolean;
  joinable?: boolean;
}

export const SwarmBoardDrawer: React.FC<{
  swarm: SwarmSnapshot | null;
  open: boolean;
  onClose: () => void;
  availablePeers?: readonly PeerChoice[];
  notifications?: readonly SwarmNotification[];
  selfTitle?: string;
  onToast?: (msg: string) => void;
}> = ({ swarm, open, onClose, availablePeers, notifications = [], selfTitle, onToast }) => {
  const pane = useSubagentPane();
  const joinables = useSwarmJoinables();
  const [tab, setTab] = useState<'trace' | 'board'>('trace');
  const [text, setText] = useState('');
  const [sending, setSending] = useState(false);
  const [peerBusy, setPeerBusy] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [peerQuery, setPeerQuery] = useState('');

  const cluster = useMemo(
    () => (swarm ? snapshotToCluster(swarm, notifications, selfTitle) : null),
    [swarm, notifications, selfTitle],
  );

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open || !swarm) return null;

  const linkedPeers = swarm.linkedPeers ?? [];
  const linkedSet = new Set(linkedPeers.map((p) => p.conversationId));
  const peerById = new Map((availablePeers ?? []).map((p) => [p.id, p]));
  const linkablePeers = (availablePeers ?? []).filter(
    (p) => p.id !== swarm.conversationId && !linkedSet.has(p.id),
  );
  const peerTokens = peerQuery.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const filteredLinkablePeers = peerTokens.length
    ? linkablePeers.filter((p) => {
        const hay = `${p.title} ${p.folderName ?? ''} ${p.folderPath ?? ''}`.toLowerCase();
        return peerTokens.every((tok) => hay.includes(tok));
      })
    : linkablePeers;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = text.trim();
    if (!trimmed || sending) return;
    setSending(true);
    try {
      await swarmClient.post({ swarmId: swarm.id, content: trimmed });
      setText('');
    } finally {
      setSending(false);
    }
  };

  const joinableEntry = joinables.get(swarm.conversationId);
  const isJoinable = Boolean(joinableEntry);
  const joinableRolePrompt = joinableEntry?.rolePrompt ?? '';

  const toggleJoinable = async () => {
    if (peerBusy || !swarmClient.available()) return;
    setPeerBusy(true);
    try {
      await toggleJoinableWithRolePrompt({
        conversationId: swarm.conversationId,
        currentJoinable: isJoinable,
        currentRolePrompt: joinableRolePrompt,
        onToast,
      });
    } finally {
      setPeerBusy(false);
    }
  };

  const handleEditRolePrompt = async () => {
    if (peerBusy || !swarmClient.available() || !isJoinable) return;
    setPeerBusy(true);
    try {
      await editJoinableRolePrompt({
        conversationId: swarm.conversationId,
        currentRolePrompt: joinableRolePrompt,
        onToast,
      });
    } finally {
      setPeerBusy(false);
    }
  };

  const handleLink = async (peerId: string) => {
    if (!peerId || peerBusy) return;
    const found = availablePeers?.find((p) => p.id === peerId);
    setPeerBusy(true);
    try {
      await swarmClient.linkPeer({
        swarmId: swarm.id,
        conversationId: peerId,
        ...(found?.title ? { title: found.title } : {}),
      });
      setPickerOpen(false);
      setPeerQuery('');
    } finally {
      setPeerBusy(false);
    }
  };

  const handleUnlink = async (peerId: string) => {
    if (peerBusy) return;
    setPeerBusy(true);
    try {
      await swarmClient.linkPeer({
        swarmId: swarm.id,
        conversationId: peerId,
        unlink: true,
      });
    } finally {
      setPeerBusy(false);
    }
  };

  const handleNotifyPeer = async (peerId: string, peerTitle: string) => {
    const content = (
      await promptDialog({
        title: t('ui.session-workspace.swarm-peers-notify-title', peerTitle),
        label: t('ui.session-workspace.swarm-peers-notify-label'),
        confirmLabel: t('ui.knowledge-local.send'),
      })
    )?.trim();
    if (!content) return;
    await swarmClient.notifyPeer({
      fromConversationId: swarm.conversationId,
      toConversationId: peerId,
      content,
      kind: 'handoff',
    });
    onToast?.(t('ui.session-workspace.swarm-peers-notify-sent', peerTitle));
  };

  return (
    <aside
      className={styles.drawer}
      aria-label={t('ui.session-workspace.swarm-board-title')}
      data-testid="swarm-board-drawer"
    >
      <div className={styles.head}>
        <h3 className={styles.headTitle}>{t('ui.session-workspace.swarm-board-title')}</h3>
        <Tooltip
          content={
            isJoinable
              ? t('ui.session-workspace.swarm-joinable-disable')
              : t('ui.session-workspace.swarm-joinable-enable')
          }
        >
          <button
            type="button"
            className={styles.joinableBtn}
            aria-pressed={isJoinable}
            aria-label={t('ui.session-workspace.swarm-joinable-tag')}
            disabled={peerBusy}
            onClick={() => void toggleJoinable()}
            data-testid="swarm-drawer-joinable-toggle"
          >
            <Icon icon={SwarmIcon} size={12} />
            <span>{t('ui.session-workspace.swarm-joinable-tag')}</span>
          </button>
        </Tooltip>
        <div
          className={styles.tabs}
          role="tablist"
          aria-label={t('ui.session-workspace.swarm-board-title')}
        >
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'trace'}
            className={styles.tabBtn}
            onClick={() => setTab('trace')}
            data-testid="swarm-tab-trace"
          >
            {t('ui.session-workspace.swarm-tab-trace')}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'board'}
            className={styles.tabBtn}
            onClick={() => setTab('board')}
            data-testid="swarm-tab-board"
          >
            {t('ui.session-workspace.swarm-tab-board')}
          </button>
        </div>
        <Tooltip content={t('ui.providers-schedule.close')}>
          <button
            type="button"
            className={styles.closeBtn}
            onClick={onClose}
            aria-label={t('ui.providers-schedule.close')}
            data-testid="swarm-board-close"
          >
            <Icon icon={CloseIcon} size={14} />
          </button>
        </Tooltip>
      </div>

      {isJoinable && joinableRolePrompt && (
        <button
          type="button"
          className={styles.roleBanner}
          disabled={peerBusy}
          onClick={() => void handleEditRolePrompt()}
          data-testid="swarm-drawer-role-prompt-banner"
        >
          <span className={styles.roleBannerLabel}>
            <Icon icon={RoleIcon} size={12} />
            <span>{t('ui.session-workspace.swarm-joinable-role-btn')}</span>
          </span>
          <span className={styles.roleBannerText}>{joinableRolePrompt}</span>
        </button>
      )}

      {tab === 'board' && swarm.workers.length > 0 && (
        <div className={styles.roster} data-testid="swarm-board-roster">
          {swarm.workers.map((w) => (
            <div key={w.name} className={styles.workerRow}>
              <EndpointIcon backend={swarmEndpointKey(w.cli)} size={13} decorative />
              <span className={styles.workerMeta}>
                @{w.name} · {w.role}
                {w.changedFiles.length > 0 ? ` (${w.changedFiles.length})` : ''}
              </span>
              <span className={styles.workerMode}>
                {w.workspaceMode === 'worktree'
                  ? t('ui.session-workspace.swarm-mode-worktree')
                  : t('ui.session-workspace.swarm-mode-inherit')}
              </span>
              {w.tabId && pane && (
                <button
                  type="button"
                  className={styles.viewBtn}
                  onClick={() => pane.openSubagent(w.tabId!)}
                >
                  {t('ui.session-workspace.view-subtask')}
                </button>
              )}
            </div>
          ))}
        </div>
      )}

      {(linkedPeers.length > 0 || linkablePeers.length > 0) && (
        <div className={styles.peersSection} data-testid="swarm-peers-section">
          <div className={styles.peersHeader}>
            <span className={styles.peersTitle}>
              <Icon icon={LinkIcon} size={12} />
              <span>{t('ui.session-workspace.swarm-peers-title')}</span>
            </span>
            {linkablePeers.length > 0 && (
              <button
                type="button"
                className={styles.peerPickerToggle}
                disabled={peerBusy}
                aria-expanded={pickerOpen}
                onClick={() => setPickerOpen((o) => !o)}
                data-testid="swarm-link-peer-toggle"
              >
                <Icon icon={SearchIcon} size={11} />
                <span>{t('ui.session-workspace.swarm-peers-add')}</span>
              </button>
            )}
          </div>
          {pickerOpen && linkablePeers.length > 0 && (
            <div className={styles.peerPicker} data-testid="swarm-link-peer-picker">
              <div className={styles.peerSearchWrap}>
                <Icon icon={SearchIcon} size={12} />
                <input
                  type="text"
                  className={styles.peerSearchInput}
                  value={peerQuery}
                  onChange={(e) => setPeerQuery(e.target.value)}
                  placeholder={t('ui.session-workspace.swarm-peers-search-placeholder')}
                  aria-label={t('ui.session-workspace.swarm-peers-search-placeholder')}
                  data-testid="swarm-link-peer-search"
                />
              </div>
              {filteredLinkablePeers.length === 0 ? (
                <p className={styles.peersEmpty} data-testid="swarm-link-peer-empty">
                  {t('ui.session-workspace.swarm-peers-no-match')}
                </p>
              ) : (
                <div className={styles.peerOptions}>
                  {filteredLinkablePeers.map((p) => (
                    <button
                      key={p.id}
                      type="button"
                      className={styles.peerOption}
                      disabled={peerBusy}
                      onClick={() => void handleLink(p.id)}
                      data-testid={`swarm-link-peer-option-${p.id}`}
                    >
                      <span className={styles.peerOptionTitle}>{p.title}</span>
                      <span
                        className={`${styles.peerFolderBadge} ${p.sameWorkspace ? styles.peerFolderSame : ''}`}
                      >
                        <Icon icon={FolderIcon} size={11} />
                        <span title={p.folderPath ?? p.folderName}>
                          {p.folderName || t('ui.session-workspace.at-peer-no-folder')}
                        </span>
                      </span>
                      {p.joinable && (
                        <span className={styles.peerJoinTag}>
                          {t('ui.session-workspace.swarm-joinable-tag')}
                        </span>
                      )}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}
          {linkedPeers.length === 0 ? (
            <p className={styles.peersEmpty}>{t('ui.session-workspace.swarm-peers-empty')}</p>
          ) : (
            <div className={styles.peersList}>
              {linkedPeers.map((p) => {
                const info = peerById.get(p.conversationId);
                return (
                  <div
                    key={p.conversationId}
                    className={styles.peerChip}
                    data-testid={`swarm-peer-${p.conversationId}`}
                  >
                    <span className={styles.peerName} title={p.title}>
                      {p.title}
                      {info?.folderName ? ` · ${info.folderName}` : ''}
                    </span>
                    <button
                      type="button"
                      className={styles.peerNotifyBtn}
                      onClick={() => void handleNotifyPeer(p.conversationId, p.title)}
                      data-testid={`swarm-peer-notify-${p.conversationId}`}
                    >
                      <Icon icon={NotifyIcon} size={11} />
                      <span>{t('ui.session-workspace.swarm-peers-notify-btn')}</span>
                    </button>
                    <Tooltip content={t('ui.session-workspace.swarm-peers-unlink-aria', p.title)}>
                      <button
                        type="button"
                        className={styles.peerUnlinkBtn}
                        aria-label={t('ui.session-workspace.swarm-peers-unlink-aria', p.title)}
                        disabled={peerBusy}
                        onClick={() => void handleUnlink(p.conversationId)}
                        data-testid={`swarm-peer-unlink-${p.conversationId}`}
                      >
                        <Icon icon={CloseIcon} size={11} />
                      </button>
                    </Tooltip>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {tab === 'trace' && cluster ? (
        <div className={styles.timeline} data-testid="swarm-trace-panel">
          <SwarmTraceView
            cluster={cluster}
            compact
            onOpenChat={(id) => {
              onClose();
              requestOpenConversation(id);
            }}
            onOpenTab={pane ? (tabId) => pane.openSubagent(tabId) : undefined}
          />
        </div>
      ) : (
        <div className={styles.timeline} data-testid="swarm-board-timeline">
          {swarm.board.length === 0 ? (
            <p className={styles.empty}>{t('ui.session-workspace.swarm-board-empty')}</p>
          ) : (
            swarm.board.map((p) => (
              <article key={p.id} className={styles.post} data-testid={`swarm-post-${p.seq}`}>
                <div className={styles.postHead}>
                  <span className={styles.postFrom}>@{p.from}</span>
                  <span className={styles.postKind}>{p.kind}</span>
                  <span className={styles.postTime}>{fmtTime(p.createdAt)}</span>
                </div>
                <div className={styles.postBody}>{p.content}</div>
              </article>
            ))
          )}
        </div>
      )}

      <form className={styles.composer} onSubmit={(e) => void submit(e)}>
        <input
          type="text"
          className={styles.input}
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={t('ui.session-workspace.swarm-board-input-placeholder')}
          aria-label={t('ui.session-workspace.swarm-board-input-placeholder')}
          data-testid="swarm-board-input"
        />
        <Button
          size="sm"
          variant="primary"
          type="submit"
          disabled={sending || !text.trim()}
          data-testid="swarm-board-send"
        >
          {t('ui.knowledge-local.send')}
        </Button>
      </form>
    </aside>
  );
};
