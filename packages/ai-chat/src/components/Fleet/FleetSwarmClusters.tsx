import { Button, EmptyState, Icon, Tooltip, t } from '@nomi-ai/ui';
import { IconBinaryTree2 as SwarmIcon, IconExternalLink as OpenIcon } from '@tabler/icons-react';
import React from 'react';

import { useProjects } from '../../services/projects';
import type { SwarmCluster, SwarmJoinableSession } from '../../services/swarmClient';
import { SwarmTraceView } from '../Swarm/SwarmTraceView';

import styles from './FleetSwarm.module.css';

const CLUSTER_STATUS_LABEL: Record<SwarmCluster['status'], string> = {
  proposing: 'ui.session-workspace.swarm-status-active',
  active: 'ui.session-workspace.swarm-status-active',
  paused: 'ui.providers-schedule.task-paused',
  merging: 'ui.session-workspace.swarm-status-merging',
  done: 'ui.foundation.done',
  stopped: 'ui.chat-settings.stopped',
  error: 'ui.session-workspace.swarm-status-error',
};

export const FleetSwarmClusters: React.FC<{
  clusters: readonly SwarmCluster[];
  joinables?: readonly SwarmJoinableSession[];
  onOpenChat?: (conversationId: string) => void;
  onOpenTab?: (tabId: string) => void;
  onDispatchSwarm?: () => void;
}> = ({ clusters, joinables = [], onOpenChat, onOpenTab, onDispatchSwarm }) => {
  const projects = useProjects();
  const projectNameById = React.useMemo(
    () => new Map(projects.map((p) => [p.id, p.name])),
    [projects],
  );
  const joinablesBar =
    joinables.length > 0 ? (
      <div className={styles.joinablesBar} data-testid="fleet-swarm-joinables">
        <span className={styles.joinablesLabel}>
          <Icon icon={SwarmIcon} size={13} />
          <span>{t('ui.cli-monitor.fleet-swarms-joinables-title', joinables.length)}</span>
        </span>
        <div className={styles.joinablesChips}>
          {joinables.map((j) => {
            const pName = j.projectId ? projectNameById.get(j.projectId) : undefined;
            const label = j.title || j.conversationId;
            const tip = j.rolePrompt || j.brief;
            const chip = (
              <button
                key={j.conversationId}
                type="button"
                className={styles.joinableChip}
                disabled={!onOpenChat}
                onClick={() => onOpenChat?.(j.conversationId)}
                data-testid={`fleet-swarm-joinable-${j.conversationId}`}
              >
                <span>{pName ? `${label} · ${pName}` : label}</span>
              </button>
            );
            return tip ? (
              <Tooltip key={j.conversationId} content={tip}>
                {chip}
              </Tooltip>
            ) : (
              chip
            );
          })}
        </div>
      </div>
    ) : null;

  if (!clusters.length) {
    return (
      <div className={styles.wrap}>
        {joinablesBar}
        <EmptyState
          icon={SwarmIcon}
          title={t('ui.cli-monitor.fleet-swarms-empty-title')}
          description={t('ui.cli-monitor.fleet-swarms-empty-desc')}
          action={
            onDispatchSwarm ? (
              <Button
                size="sm"
                variant="primary"
                onClick={onDispatchSwarm}
                data-testid="fleet-swarms-empty-dispatch"
              >
                {t('ui.cli-monitor.fleet-dispatch-swarm')}
              </Button>
            ) : undefined
          }
          data-testid="fleet-swarms-empty"
        />
      </div>
    );
  }

  const totalNomis = clusters.reduce((sum, c) => sum + c.nomiCount, 0);
  const totalWorkers = clusters.reduce((sum, c) => sum + c.workerCount, 0);
  const totalHops = clusters.reduce((sum, c) => sum + c.hopCount, 0);

  return (
    <div className={styles.wrap} data-testid="fleet-swarm-clusters">
      {joinablesBar}
      <div className={styles.summaryBar} data-testid="fleet-swarm-summary">
        <span className={styles.summaryItem}>
          {t('ui.cli-monitor.fleet-swarms-stat-groups', clusters.length)}
        </span>
        <span className={styles.summaryDot} aria-hidden>
          ·
        </span>
        <span className={styles.summaryItem}>
          {t('ui.cli-monitor.fleet-swarms-stat-nomis', totalNomis)}
        </span>
        <span className={styles.summaryDot} aria-hidden>
          ·
        </span>
        <span className={styles.summaryItem}>
          {t('ui.cli-monitor.fleet-swarms-stat-workers', totalWorkers)}
        </span>
        <span className={styles.summaryDot} aria-hidden>
          ·
        </span>
        <span className={styles.summaryItem}>
          {t('ui.cli-monitor.fleet-swarms-stat-hops', totalHops)}
        </span>
      </div>

      <div className={styles.list}>
        {clusters.map((cluster) => {
          const primaryConvId = cluster.superagents[0]?.conversationId;
          return (
            <article
              key={cluster.clusterId}
              className={styles.clusterCard}
              data-testid={`fleet-swarm-cluster-${cluster.clusterId}`}
            >
              <header className={styles.clusterHead}>
                <div className={styles.clusterTitleWrap}>
                  <span className={styles.clusterIcon} aria-hidden>
                    <Icon icon={SwarmIcon} size={16} />
                  </span>
                  <h3 className={styles.clusterTitle}>{cluster.title}</h3>
                  <span className={styles.statusPill} data-status={cluster.status}>
                    <span className={styles.statusDot} aria-hidden />
                    <span>{t(CLUSTER_STATUS_LABEL[cluster.status])}</span>
                  </span>
                  {cluster.nomiCount > 1 && (
                    <span className={styles.multiBadge}>
                      {t('ui.cli-monitor.fleet-swarms-multi-nomi', cluster.nomiCount)}
                    </span>
                  )}
                </div>
                <div className={styles.clusterMeta}>
                  <span>{t('ui.cli-monitor.fleet-swarms-stat-workers', cluster.workerCount)}</span>
                  <span>·</span>
                  <span>{t('ui.session-workspace.swarm-turns', cluster.totalTurns)}</span>
                  {primaryConvId && onOpenChat && (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => onOpenChat(primaryConvId)}
                      data-testid={`fleet-swarm-open-chat-${cluster.clusterId}`}
                    >
                      <Icon icon={OpenIcon} size={13} />
                      <span>{t('ui.cli-monitor.fleet-open-chat')}</span>
                    </Button>
                  )}
                </div>
              </header>

              <SwarmTraceView cluster={cluster} onOpenChat={onOpenChat} onOpenTab={onOpenTab} />
            </article>
          );
        })}
      </div>
    </div>
  );
};
