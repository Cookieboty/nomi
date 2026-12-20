import { Badge, Button, EmptyState, Icon, t } from '@nomi-ai/ui';
import { IconHistory, IconPlayerStop, IconRadar } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import { useBrowserAssistStates } from '../../hooks/useBrowserAssist';
import { api, hasTransport } from '../../services/api';

import { BotFailure } from './BotRecovery';
import styles from './Bots.module.css';
import type { BotHITLInboxItem, BotRun } from './DagEditor/types';
import {
  computeRunDurationMs,
  formatDurationMs,
  formatRunStatus,
  formatTriggerKind,
  runStatusTone,
} from './DagEditor/xrayFormat';

interface BotRunsPanelProps {
  runs: BotRun[];
  botName?: string;
  inbox?: BotHITLInboxItem[];
  onOpenConnectors: () => void;
  onOpenSettings: () => void;
  onSwitchToDag: () => void;
  busy: boolean;
  onInspectXRay: (runId: string) => void;
  onCancelRun: (runId: string) => void;
}

const BROWSER_PHASE_KEYS: Record<string, string> = {
  opening: 'ui.bots.browser-phase-opening',
  reading: 'ui.bots.browser-phase-reading',
  acting: 'ui.bots.browser-phase-acting',
  verifying: 'ui.bots.browser-phase-verifying',
  handoff: 'ui.bots.browser-phase-handoff',
  done: 'ui.bots.browser-phase-done',
  failed: 'ui.bots.browser-phase-failed',
};

function browserPhaseLabel(phase: string | undefined): string {
  const key = phase ? BROWSER_PHASE_KEYS[phase] : undefined;
  return key ? t(key) : '';
}

export const BotRunsPanel: React.FC<BotRunsPanelProps> = ({
  runs,
  botName,
  inbox = [],
  onOpenConnectors,
  onOpenSettings,
  onSwitchToDag,
  busy,
  onInspectXRay,
  onCancelRun,
}) => {
  const browserAssist = useBrowserAssistStates();
  const runIdSet = new Set(runs.map((r) => r.id));
  const botBrowserAssist = browserAssist.filter(
    (event) =>
      event.runId &&
      runIdSet.has(event.runId) &&
      event.phase !== 'done' &&
      event.phase !== 'failed',
  );
  const [computerActive, setComputerActive] = useState<string[]>([]);

  useEffect(() => {
    if (!hasTransport() || !api.computer?.active) return;
    let alive = true;
    void api.computer
      .active()
      .then((res) => {
        if (alive && Array.isArray(res?.active)) {
          setComputerActive(res.active);
        }
      })
      .catch(() => {});
    const off = api.on('computer.activity', (ev) => {
      if (alive && ev && Array.isArray((ev as { active?: unknown }).active)) {
        setComputerActive((ev as { active: string[] }).active);
      }
    });
    return () => {
      alive = false;
      off?.();
    };
  }, []);

  const targetActor = botName?.trim() ? `Bot · ${botName.trim()}` : '';
  const desktopActive = computerActive.some((actor) =>
    targetActor ? actor === targetActor : actor.startsWith('Bot · '),
  );

  const pendingHandoffApp = (runId: string): { found: boolean; app: string } => {
    const item = inbox.find(
      (x) =>
        x.runId === runId && x.targetAction === 'bot.desktop_handoff' && x.status === 'pending',
    );
    if (!item) return { found: false, app: '' };
    const diff = item.impactDiff;
    const rawApp = diff && typeof diff === 'object' ? (diff as Record<string, unknown>).app : '';
    return { found: true, app: typeof rawApp === 'string' ? rawApp.trim() : '' };
  };

  return (
    <div className={styles.content}>
      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.runs-history')}</strong>
          <div className={styles.row}>
            {botBrowserAssist.length > 0 ? (
              <span className={styles.browserActivity} role="status" aria-live="polite">
                <span className={styles.browserActivityDot} aria-hidden="true" />
                {t('ui.bots.browser-agent-active')}
              </span>
            ) : null}
            {desktopActive ? (
              <span
                className={styles.browserActivity}
                role="status"
                aria-live="polite"
                data-testid="bot-desktop-active"
              >
                <span className={styles.browserActivityDot} aria-hidden="true" />
                {t('ui.bots.desktop-agent-active')}
              </span>
            ) : null}
          </div>
        </div>
        {runs.length === 0 ? (
          <EmptyState
            icon={IconHistory}
            title={t('ui.bots.empty-runs')}
            description={t('ui.bots.runs-empty-desc')}
          />
        ) : (
          <table className={styles.table}>
            <thead>
              <tr>
                <th>{t('ui.bots.col-id')}</th>
                <th>{t('ui.cli-monitor.status')}</th>
                <th>{t('ui.bots.node-trigger')}</th>
                <th>{t('ui.bots.xray-duration')}</th>
                <th>{t('ui.bots.xray-tokens')}</th>
                <th>{t('ui.foundation.action')}</th>
              </tr>
            </thead>
            <tbody>
              {runs.map((r) => (
                <tr key={r.id}>
                  <td>
                    <code>{r.id.slice(0, 8)}</code>
                    <div className={styles.muted}>
                      {r.workflowName ||
                        (r.workflowId && r.workflowId !== 'primary'
                          ? r.workflowId
                          : t('ui.bots.route-primary'))}
                    </div>
                  </td>
                  <td>
                    <Badge tone={runStatusTone(r.status)}>{formatRunStatus(r.status)}</Badge>
                  </td>
                  <td>
                    {formatTriggerKind(r.triggerKind)}
                    {(() => {
                      const assist = browserAssist.find((event) => event.runId === r.id);
                      return assist?.phase ? (
                        <span className={styles.browserPhase} data-agent-phase={assist.phase}>
                          {browserPhaseLabel(assist.phase)}
                        </span>
                      ) : null;
                    })()}
                    {(() => {
                      const handoff =
                        r.status === 'waiting_approval'
                          ? pendingHandoffApp(r.id)
                          : { found: false, app: '' };
                      if (handoff.found) {
                        return (
                          <span
                            className={styles.browserPhase}
                            data-agent-phase="handoff"
                            data-desktop-phase="handoff"
                          >
                            {handoff.app
                              ? t('ui.bots.desktop-phase-handoff', handoff.app)
                              : t('ui.bots.work-desktop-handoff')}
                          </span>
                        );
                      }
                      if (r.status === 'running' && desktopActive) {
                        return (
                          <span
                            className={styles.browserPhase}
                            data-agent-phase="acting"
                            data-desktop-phase="acting"
                          >
                            {t('ui.bots.desktop-phase-acting')}
                          </span>
                        );
                      }
                      return null;
                    })()}
                  </td>
                  <td>{formatDurationMs(computeRunDurationMs(r))}</td>
                  <td>
                    {(r.usage?.totalTokens ?? 0) > 0 ? r.usage.totalTokens.toLocaleString() : '—'}
                  </td>
                  <td>
                    <div className={styles.row}>
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={busy}
                        onClick={() => onInspectXRay(r.id)}
                      >
                        <Icon icon={IconRadar} size={14} />
                        {t('ui.bots.inspect-xray')}
                      </Button>
                      {r.error && (r.status === 'failed' || r.status === 'dead_lettered') && (
                        <BotFailure
                          message={r.error}
                          onOpenSettings={onOpenSettings}
                          onOpenConnectors={onOpenConnectors}
                          onSwitchToDag={onSwitchToDag}
                        />
                      )}
                      {(r.status === 'running' || r.status === 'queued') && (
                        <Button
                          size="sm"
                          variant="danger"
                          disabled={busy}
                          onClick={() => onCancelRun(r.id)}
                        >
                          <Icon icon={IconPlayerStop} size={14} />
                          {t('ui.bots.cancel-run')}
                        </Button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
};
