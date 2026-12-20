import { brand } from '@nomi-ai/types';
import { Icon, t, useLocale } from '@nomi-ai/ui';
import { IconChevronDown } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import {
  delegateClient,
  formatRunnerSummary,
  type DelegateSettingsView,
} from '../../services/delegateClient';
import { nomiMainRef, refLabel, useGatewayState } from '../../services/nomiModel';
import { effectiveProviderLabel, providerOverrideActive } from '../../services/providerClient';
import { EndpointIcon } from '../EndpointIcon';
import { thinkingLevelLabel } from '../ModelControls/effortLabel';
import { RunnerModelPicker, type RunnerSpecValue } from '../RunnerModelPicker';

import styles from './BotRuntimeModelPicker.module.css';

export type BotRuntimeModelValue =
  { kind: 'nomi'; modelRef: string | null } | ({ kind: 'cli' } & RunnerSpecValue);

interface BotRuntimeModelPickerProps {
  value: BotRuntimeModelValue;
  onChange: (next: BotRuntimeModelValue) => void;
  disabled?: boolean;
  workflow?: boolean;
  field?: boolean;
  testId?: string;
}

const initialCli: RunnerSpecValue = { cli: 'claude', source: 'official' };

export function BotRuntimeModelPicker({
  value,
  onChange,
  disabled = false,
  workflow = false,
  field = false,
  testId,
}: BotRuntimeModelPickerProps) {
  useLocale();
  const gateway = useGatewayState();
  const [open, setOpen] = useState(false);
  const [settings, setSettings] = useState<DelegateSettingsView>();
  useEffect(() => {
    if (!open || !delegateClient.available()) return;
    let alive = true;
    void delegateClient
      .settings()
      .then((result) => {
        if (alive) setSettings(result);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [open]);
  const locked = workflow && providerOverrideActive();
  const mainRef = !locked && nomiMainRef(gateway);
  const mainLabel = mainRef ? refLabel(gateway, mainRef) : effectiveProviderLabel();
  const defaultLabel = mainLabel
    ? t('ui.slash-commands.default-model', mainLabel)
    : t('ui.bots.workflow-model-unavailable');
  const modelRef = value.kind === 'nomi' && !locked ? value.modelRef : null;
  const summary =
    value.kind === 'nomi'
      ? [brand.appName, modelRef ? refLabel(gateway, modelRef) : defaultLabel].join(' · ')
      : [
          formatRunnerSummary(value, gateway),
          !value.model && t('ui.models.runner-picker-default-model'),
          value.reasoningEffort && thinkingLevelLabel(value.reasoningEffort),
        ]
          .filter(Boolean)
          .join(' · ');
  const label = workflow ? t('ui.bots.workflow-model') : t('ui.bots.runtime-picker-title');
  const confirm = (next: BotRuntimeModelValue) => {
    setOpen(false);
    onChange(next);
  };
  return (
    <>
      <button
        type="button"
        className={styles.chip}
        data-field={field || workflow || undefined}
        aria-label={label + ' · ' + summary}
        aria-haspopup="dialog"
        aria-expanded={open}
        disabled={disabled}
        onClick={() => setOpen(true)}
        data-testid={testId ?? (workflow ? 'workflow-model-picker' : 'bot-runtime-picker-trigger')}
      >
        <EndpointIcon backend={value.kind === 'cli' ? value.cli : 'nomi'} size={16} decorative />
        <span className={styles.chipLabel} title={summary}>
          {summary}
        </span>
        <Icon icon={IconChevronDown} size={14} />
      </button>
      {open && !disabled && (
        <RunnerModelPicker
          open
          title={label}
          value={value.kind === 'cli' ? value : initialCli}
          installed={settings?.installed}
          localAvailable={settings?.localAvailable}
          gateway={gateway}
          nomi={{
            selected: value.kind === 'nomi',
            modelRef,
            defaultLabel,
            locked,
            onConfirm: (ref) => confirm({ kind: 'nomi', modelRef: ref }),
          }}
          onConfirm={(next) => confirm({ ...next, kind: 'cli' })}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}
