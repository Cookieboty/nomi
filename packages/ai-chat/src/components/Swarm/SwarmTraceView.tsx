import { Icon, t } from '@nomi-ai/ui';
import {
  IconArrowRight as ArrowRight,
  IconBolt as BoltIcon,
  IconCheck as CheckIcon,
  IconExternalLink as ExternalIcon,
  IconX as ClearIcon,
} from '@tabler/icons-react';
import React, { useId, useMemo, useState } from 'react';

import type { SwarmCluster, SwarmTraceAction, SwarmTraceHop } from '../../services/swarmClient';

import { buildTopologyLayout } from './swarmTraceUtils';
import styles from './SwarmTraceView.module.css';

const ACTION_LABEL: Record<SwarmTraceAction, string> = {
  dispatch: 'ui.session-workspace.swarm-trace-action-dispatch',
  handoff: 'ui.session-workspace.swarm-trace-action-handoff',
  review: 'ui.session-workspace.swarm-trace-action-review',
  report: 'ui.session-workspace.swarm-trace-action-report',
  question: 'ui.session-workspace.swarm-trace-action-question',
  decision: 'ui.session-workspace.swarm-trace-action-decision',
  consult: 'ui.session-workspace.swarm-trace-action-consult',
  peer_notify: 'ui.session-workspace.swarm-trace-action-peer-notify',
  guard: 'ui.session-workspace.swarm-trace-action-guard',
  merge: 'ui.session-workspace.swarm-trace-action-merge',
};

function fmtHopTime(ts: number): string {
  try {
    return new Date(ts).toLocaleTimeString([], {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  } catch {
    return '';
  }
}

function shortNodeLabel(text: string, max = 14): string {
  return text.length <= max ? text : `${text.slice(0, max - 1)}…`;
}

export const SwarmTraceView: React.FC<{
  cluster: SwarmCluster;
  compact?: boolean;
  onOpenChat?: (conversationId: string) => void;
  onOpenTab?: (tabId: string) => void;
}> = ({ cluster, compact = false, onOpenChat, onOpenTab }) => {
  const markerUid = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [expandedHopId, setExpandedHopId] = useState<string | null>(null);

  const layout = useMemo(() => buildTopologyLayout(cluster), [cluster]);
  const selectedNode = useMemo(
    () => layout.nodes.find((n) => n.id === selectedNodeId) ?? null,
    [layout.nodes, selectedNodeId],
  );

  const visibleHops = useMemo(() => {
    const base = !selectedNodeId
      ? cluster.hops
      : cluster.hops.filter((h) => h.fromId === selectedNodeId || h.toId === selectedNodeId);
    // 默认按时间顺序正序呈现整条调用链，方便从派发看到互审/跨主交接
    return base;
  }, [cluster.hops, selectedNodeId]);

  const markerId = `swarm-arrow-${markerUid}`;
  const activeMarkerId = `swarm-arrow-active-${markerUid}`;

  const renderHopTargetAction = (hop: SwarmTraceHop) => {
    if (hop.action === 'peer_notify' && onOpenChat) {
      const targetConv = hop.toId.startsWith('nomi:') ? hop.toId.slice('nomi:'.length) : '';
      if (!targetConv) return null;
      return (
        <button
          type="button"
          className={styles.hopLink}
          onClick={() => onOpenChat(targetConv)}
          data-testid={`swarm-hop-open-chat-${hop.id}`}
        >
          <Icon icon={ExternalIcon} size={11} />
          <span>{t('ui.cli-monitor.fleet-open-chat')}</span>
        </button>
      );
    }
    if (hop.toKind === 'worker' && onOpenTab) {
      const node = layout.nodes.find((n) => n.id === hop.toId);
      if (!node?.tabId) return null;
      return (
        <button
          type="button"
          className={styles.hopLink}
          onClick={() => onOpenTab(node.tabId!)}
          data-testid={`swarm-hop-open-tab-${hop.id}`}
        >
          <Icon icon={ExternalIcon} size={11} />
          <span>{t('ui.session-workspace.view-subtask')}</span>
        </button>
      );
    }
    return null;
  };

  return (
    <div
      className={`${styles.root} ${compact ? styles.compact : ''}`}
      data-testid="swarm-trace-view"
    >
      <div className={styles.graphCard}>
        <div className={styles.graphHead}>
          <span className={styles.graphTitle}>
            {t('ui.session-workspace.swarm-topology-graph')}
          </span>
          {selectedNode ? (
            <button
              type="button"
              className={styles.filterReset}
              onClick={() => setSelectedNodeId(null)}
              data-testid="swarm-topology-clear-filter"
            >
              <span>{t('ui.session-workspace.swarm-trace-filtered-by', selectedNode.label)}</span>
              <Icon icon={ClearIcon} size={11} />
            </button>
          ) : (
            <span className={styles.graphHint}>
              {t('ui.session-workspace.swarm-topology-click-hint')}
            </span>
          )}
        </div>
        <div className={styles.svgScroll}>
          <svg
            className={styles.svg}
            viewBox={`0 0 ${layout.width} ${layout.height}`}
            style={{ minWidth: Math.min(layout.width, 520), height: layout.height }}
            role="img"
            aria-label={t('ui.session-workspace.swarm-topology-graph')}
            data-testid="swarm-topology-graph"
          >
            <defs>
              <marker
                id={markerId}
                viewBox="0 0 10 10"
                refX="8"
                refY="5"
                markerWidth="6"
                markerHeight="6"
                orient="auto-start-reverse"
              >
                <path d="M 0 1 L 10 5 L 0 9 z" className={styles.arrowHead} />
              </marker>
              <marker
                id={activeMarkerId}
                viewBox="0 0 10 10"
                refX="8"
                refY="5"
                markerWidth="6"
                markerHeight="6"
                orient="auto-start-reverse"
              >
                <path d="M 0 1 L 10 5 L 0 9 z" className={styles.arrowHeadActive} />
              </marker>
            </defs>

            {layout.edges.map((e) => {
              const related =
                !selectedNodeId || e.fromId === selectedNodeId || e.toId === selectedNodeId;
              const highlight = e.live || (selectedNodeId !== null && related);
              return (
                <g
                  key={e.key}
                  className={`${styles.edgeGroup} ${highlight ? styles.edgeActive : ''} ${!related ? styles.edgeDim : ''} ${e.live ? styles.edgeLive : ''}`}
                  data-testid={`swarm-edge-${e.fromId}-${e.toId}`}
                >
                  <path
                    d={e.path}
                    fill="none"
                    className={`${styles.edgePath} ${e.crossNomi ? styles.edgeCross : ''}`}
                    markerEnd={`url(#${highlight ? activeMarkerId : markerId})`}
                  />
                  {e.count > 0 && (
                    <g transform={`translate(${e.labelX}, ${e.labelY})`}>
                      <rect
                        x="-10"
                        y="-8"
                        width="20"
                        height="16"
                        rx="8"
                        className={styles.edgePill}
                      />
                      <text
                        textAnchor="middle"
                        dominantBaseline="central"
                        className={styles.edgeCount}
                      >
                        {e.count}
                      </text>
                    </g>
                  )}
                </g>
              );
            })}

            {layout.nodes.map((n) => {
              const isSelected = selectedNodeId === n.id;
              const dimmed =
                selectedNodeId !== null &&
                !isSelected &&
                !layout.edges.some(
                  (e) =>
                    (e.fromId === selectedNodeId && e.toId === n.id) ||
                    (e.toId === selectedNodeId && e.fromId === n.id),
                );
              const isLive = n.status === 'working' || n.status === 'active';
              return (
                <g
                  key={n.id}
                  transform={`translate(${n.x}, ${n.y})`}
                  className={`${styles.node} ${n.kind === 'nomi' ? styles.nodeNomi : styles.nodeWorker} ${isSelected ? styles.nodeSelected : ''} ${dimmed ? styles.nodeDim : ''}`}
                  onClick={() => setSelectedNodeId((cur) => (cur === n.id ? null : n.id))}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      setSelectedNodeId((cur) => (cur === n.id ? null : n.id));
                    }
                  }}
                  role="button"
                  tabIndex={0}
                  aria-pressed={isSelected}
                  aria-label={n.label}
                  data-testid={`swarm-node-${n.id}`}
                >
                  <rect
                    width={n.w}
                    height={n.h}
                    rx={n.kind === 'nomi' ? 10 : 8}
                    className={styles.nodeBox}
                  />
                  <circle
                    cx="11"
                    cy={n.sublabel ? 12 : n.h / 2}
                    r="3.5"
                    className={`${styles.nodeDot} ${isLive ? styles.nodeDotLive : ''}`}
                  />
                  <text
                    x="19"
                    y={n.sublabel ? 13 : n.h / 2}
                    dominantBaseline="central"
                    className={styles.nodeTitle}
                  >
                    {shortNodeLabel(n.label, n.kind === 'nomi' ? 13 : 11)}
                  </text>
                  {n.sublabel && (
                    <text x="11" y={n.h - 9} dominantBaseline="central" className={styles.nodeSub}>
                      {shortNodeLabel(n.sublabel, n.kind === 'nomi' ? 16 : 14)}
                    </text>
                  )}
                </g>
              );
            })}
          </svg>
        </div>
      </div>

      <div className={styles.hopSection}>
        <div className={styles.hopHead}>
          <span className={styles.hopHeadTitle}>
            {t('ui.session-workspace.swarm-trace-hops-title', visibleHops.length)}
          </span>
        </div>
        {visibleHops.length === 0 ? (
          <p className={styles.empty}>{t('ui.session-workspace.swarm-trace-empty')}</p>
        ) : (
          <ol className={styles.hopList} data-testid="swarm-hop-list">
            {visibleHops.map((hop, idx) => {
              const expanded = expandedHopId === hop.id;
              return (
                <li
                  key={hop.id}
                  className={`${styles.hopRow} ${hop.action === 'peer_notify' ? styles.hopCross : ''}`}
                  data-testid={`swarm-hop-${hop.id}`}
                >
                  <div className={styles.hopTop}>
                    <span className={styles.hopSeq}>#{idx + 1}</span>
                    <span className={styles.hopActor} data-kind={hop.fromKind}>
                      {hop.fromLabel}
                    </span>
                    <span className={styles.hopArrow}>
                      <Icon icon={ArrowRight} size={11} />
                    </span>
                    <span className={styles.hopAction}>{t(ACTION_LABEL[hop.action])}</span>
                    <span className={styles.hopArrow}>
                      <Icon icon={ArrowRight} size={11} />
                    </span>
                    <span className={styles.hopActor} data-kind={hop.toKind}>
                      {hop.toLabel}
                    </span>
                    {hop.triggered && (
                      <span className={styles.hopTriggered} data-kind={hop.action}>
                        <Icon
                          icon={hop.action === 'peer_notify' ? CheckIcon : BoltIcon}
                          size={10}
                        />
                        <span>
                          {t(
                            hop.action === 'peer_notify'
                              ? 'ui.session-workspace.swarm-trace-peer-acked'
                              : 'ui.session-workspace.swarm-trace-triggered',
                          )}
                        </span>
                      </span>
                    )}
                    <span className={styles.hopTime}>{fmtHopTime(hop.at)}</span>
                  </div>
                  <button
                    type="button"
                    className={`${styles.hopSummaryBtn} ${expanded ? styles.hopSummaryExpanded : ''}`}
                    onClick={() => setExpandedHopId((cur) => (cur === hop.id ? null : hop.id))}
                  >
                    {hop.summary}
                  </button>
                  {renderHopTargetAction(hop)}
                </li>
              );
            })}
          </ol>
        )}
      </div>
    </div>
  );
};
