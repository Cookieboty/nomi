import { Button, Checkbox, Input, Select, t } from '@nomi-ai/ui';
import React from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { BotSpec } from './DagEditor/types';

export type BotTab = 'dag' | 'runs' | 'ledger' | 'dlq';

interface BotHeaderBarProps {
  draftBot: BotSpec;
  displayedEnabled: boolean;
  botTab: BotTab;
  settingsOpen: boolean;
  busy: boolean;
  runsCount: number;
  ledgerCount: number;
  dlqCount: number;
  onSelectTab: (tab: BotTab) => void;
  onToggleSettings: () => void;
  onUpdateDraft: (updater: (prev: BotSpec) => BotSpec) => void;
  onToggleEnabled: (enabled: boolean) => void;
  onDeleteBot: (botId: string) => Promise<void>;
}

export const BotHeaderBar: React.FC<BotHeaderBarProps> = ({
  draftBot,
  displayedEnabled,
  botTab,
  settingsOpen,
  busy,
  runsCount,
  ledgerCount,
  dlqCount,
  onSelectTab,
  onToggleSettings,
  onUpdateDraft,
  onToggleEnabled,
  onDeleteBot,
}) => (
  <>
    <div className={styles.topbar}>
      <div className={styles.tabs} role="tablist" aria-label={t('ui.bots.nav-title')}>
        <button
          type="button"
          role="tab"
          aria-selected={botTab === 'dag'}
          className={`${styles.tab} ${botTab === 'dag' ? styles.tabActive : ''}`}
          onClick={() => onSelectTab('dag')}
        >
          {t('ui.bots.tab-dag')}
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={botTab === 'runs'}
          className={`${styles.tab} ${botTab === 'runs' ? styles.tabActive : ''}`}
          onClick={() => onSelectTab('runs')}
        >
          {t('ui.bots.tab-runs')} ({runsCount})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={botTab === 'ledger'}
          className={`${styles.tab} ${botTab === 'ledger' ? styles.tabActive : ''}`}
          onClick={() => onSelectTab('ledger')}
        >
          {t('ui.bots.tab-ledger')} ({ledgerCount})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={botTab === 'dlq'}
          className={`${styles.tab} ${botTab === 'dlq' ? styles.tabActive : ''}`}
          onClick={() => onSelectTab('dlq')}
        >
          {t('ui.bots.tab-dlq')} ({dlqCount})
        </button>
      </div>

      <div className={styles.row}>
        <Button size="sm" variant="secondary" onClick={onToggleSettings}>
          {t('ui.bots.bot-settings')}
        </Button>
        <Select
          size="sm"
          aria-label={t('ui.bots.schedule-mode')}
          value={draftBot.schedulePolicy.mode}
          onChange={(e) =>
            onUpdateDraft((prev) => ({
              ...prev,
              schedulePolicy: { ...prev.schedulePolicy, mode: e.target.value },
            }))
          }
          options={[
            { value: 'serial', label: t('ui.bots.schedule-mode-serial') },
            { value: 'concurrent', label: t('ui.bots.schedule-mode-concurrent') },
            { value: 'batch', label: t('ui.bots.schedule-mode-batch') },
            { value: 'reactive', label: t('ui.bots.schedule-mode-reactive') },
          ]}
        />
        <label className={styles.muted}>
          <Checkbox
            checked={displayedEnabled}
            onChange={(e) => onToggleEnabled(e.target.checked)}
          />{' '}
          {t('ui.bots.bot-enabled')}
        </label>
        {draftBot.id && (
          <Button
            size="sm"
            variant="danger"
            disabled={busy}
            onClick={() => {
              const targetId = draftBot.id;
              const targetName = draftBot.name;
              if (!targetId) return;
              void (async () => {
                if (
                  !(await confirmDialog({
                    message: t('ui.bots.confirm-delete-bot', targetName),
                    danger: true,
                  }))
                ) {
                  return;
                }
                await onDeleteBot(targetId);
              })();
            }}
          >
            {t('ui.bots.delete-action')}
          </Button>
        )}
      </div>
    </div>

    {settingsOpen && (
      <div className={styles.settingsBar}>
        <Input
          size="sm"
          aria-label={t('ui.bots.bot-name')}
          placeholder={t('ui.bots.bot-name')}
          value={draftBot.name}
          onChange={(e) => onUpdateDraft((prev) => ({ ...prev, name: e.target.value }))}
        />
        <Input
          size="sm"
          aria-label={t('ui.bots.bot-description')}
          placeholder={t('ui.bots.bot-description')}
          value={draftBot.description ?? ''}
          onChange={(e) => onUpdateDraft((prev) => ({ ...prev, description: e.target.value }))}
        />
        {draftBot.schedulePolicy.mode === 'concurrent' && (
          <Input
            size="sm"
            aria-label={t('ui.bots.schedule-concurrency')}
            type="number"
            min={1}
            max={16}
            value={draftBot.schedulePolicy.maxConcurrency ?? 3}
            onChange={(e) =>
              onUpdateDraft((prev) => ({
                ...prev,
                schedulePolicy: {
                  ...prev.schedulePolicy,
                  maxConcurrency: Math.max(1, Math.min(16, Number(e.target.value) || 1)),
                },
              }))
            }
          />
        )}
        {draftBot.schedulePolicy.mode === 'batch' && (
          <>
            <Input
              size="sm"
              aria-label={t('ui.bots.schedule-batch-max')}
              type="number"
              min={1}
              value={draftBot.schedulePolicy.batchMaxItems ?? 20}
              onChange={(e) =>
                onUpdateDraft((prev) => ({
                  ...prev,
                  schedulePolicy: {
                    ...prev.schedulePolicy,
                    batchMaxItems: Math.max(1, Number(e.target.value) || 1),
                  },
                }))
              }
            />
            <Input
              size="sm"
              aria-label={t('ui.bots.schedule-batch-window')}
              type="number"
              min={100}
              value={draftBot.schedulePolicy.batchWindowMs ?? 5000}
              onChange={(e) =>
                onUpdateDraft((prev) => ({
                  ...prev,
                  schedulePolicy: {
                    ...prev.schedulePolicy,
                    batchWindowMs: Math.max(100, Number(e.target.value) || 1000),
                  },
                }))
              }
            />
          </>
        )}
        {draftBot.schedulePolicy.mode === 'reactive' && (
          <Input
            size="sm"
            aria-label={t('ui.bots.schedule-debounce')}
            type="number"
            min={0}
            value={draftBot.schedulePolicy.debounceMs ?? 200}
            onChange={(e) =>
              onUpdateDraft((prev) => ({
                ...prev,
                schedulePolicy: {
                  ...prev.schedulePolicy,
                  debounceMs: Math.max(0, Number(e.target.value) || 0),
                },
              }))
            }
          />
        )}
        <Input
          size="sm"
          aria-label={t('ui.bots.budget-max-steps')}
          type="number"
          min={1}
          value={draftBot.budget.maxStepsPerRun ?? 30}
          onChange={(e) =>
            onUpdateDraft((prev) => ({
              ...prev,
              budget: { ...prev.budget, maxStepsPerRun: Math.max(1, Number(e.target.value) || 1) },
            }))
          }
        />
        <Input
          size="sm"
          aria-label={t('ui.bots.budget-max-hops')}
          type="number"
          min={1}
          value={draftBot.budget.maxHops ?? 5}
          onChange={(e) =>
            onUpdateDraft((prev) => ({
              ...prev,
              budget: { ...prev.budget, maxHops: Math.max(1, Number(e.target.value) || 1) },
            }))
          }
        />
        <span className={styles.muted}>
          {t('ui.bots.triggers-config')}:{' '}
          {draftBot.triggers.map((tr) => tr.kind).join(', ') || t('ui.bots.trigger-kind-manual')}
        </span>
      </div>
    )}
  </>
);
