import { Badge, Button, EmptyState, Icon, t } from '@nomi-ai/ui';
import { IconHistory, IconPlayerStop, IconRadar } from '@tabler/icons-react';
import React from 'react';

import { useBrowserAssistStates } from '../../hooks/useBrowserAssist';

import { BotFailure } from './BotRecovery';
import styles from './Bots.module.css';
import type { BotRun } from './DagEditor/types';

interface BotRunsPanelProps {
  runs: BotRun[];
  onOpenConnectors: () => void;
  onOpenSettings: () => void;
  onSwitchToDag: () => void;
  busy: boolean;
  onInspectXRay: (runId: string) => void;
  onCancelRun: (runId: string) => void;
}

function statusTone(status: string): 'success' | 'danger' | 'warning' | 'accent' | 'neutral' {
  if (status === 'completed') return 'success';
  if (status === 'failed' || status === 'dead_lettered' || status === 'cancelled') return 'danger';
  if (status === 'waiting_approval') return 'warning';
  if (status === 'running' || status === 'queued') return 'accent';
  return 'neutral';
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
  onOpenConnectors,
  onOpenSettings,
  onSwitchToDag,
  busy,
  onInspectXRay,
  onCancelRun,
}) => {
  const browserAssist = useBrowserAssistStates();
  const botBrowserAssist = browserAssist.filter((event) => event.runId);
  return (
    <div className={styles.content}>
      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.runs-history')}</strong>
          {botBrowserAssist.length > 0 ? (
            <span className={styles.browserActivity} role="status" aria-live="polite">
              <span className={styles.browserActivityDot} aria-hidden="true" />
              {t('ui.bots.browser-agent-active')}
            </span>
          ) : null}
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
                <th>{t('ui.bots.xray-tokens')}</th>
                <th>{t('ui.foundation.action')}</th>
              </tr>
            </thead>
            <tbody>
              {runs.map((r) => (
                <tr key={r.id}>
                  <td>
                    <code>{r.id.slice(0, 8)}</code>
                  </td>
                  <td>
                    <Badge tone={statusTone(r.status)}>{r.status}</Badge>
                  </td>
                  <td>
                    {r.triggerKind}
                    {(() => {
                      const assist = browserAssist.find((event) => event.runId === r.id);
                      return assist?.phase ? (
                        <span className={styles.browserPhase} data-agent-phase={assist.phase}>
                          {browserPhaseLabel(assist.phase)}
                        </span>
                      ) : null;
                    })()}
                  </td>
                  <td>{r.usage?.totalTokens ?? 0}</td>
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
