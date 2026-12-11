import { cliName } from '@nomi-ai/cli-catalog';
import { brand } from '@nomi-ai/types';
import { Button, Icon, IconButton, ModelPicker, SegmentedControl, t, useLocale } from '@nomi-ai/ui';
import { IconAdjustmentsHorizontal, IconChevronDown, IconX } from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { refSlashLabel } from '../../services/cliSource';
import {
  delegateClient,
  type DelegateCli,
  type DelegateSettingsView,
  type RunnerEffort,
  type RunnerSource,
} from '../../services/delegateClient';
import { nomiMainRef, pickerProviders, splitRef, useGatewayState } from '../../services/nomiModel';
import { EndpointIcon } from '../EndpointIcon';
import { thinkingLevelLabel } from '../ModelControls/effortLabel';
import { RunnerModelPicker, type RunnerSpecValue } from '../RunnerModelPicker';

import styles from './BotRuntimeModelPicker.module.css';

export type BotRuntimeModelValue =
  | { kind: 'nomi'; modelRef: string | null }
  | {
      kind: 'cli';
      cli: DelegateCli;
      source: RunnerSource;
      accountId?: string | null;
      model?: string | null;
      reasoningEffort?: RunnerEffort | null;
    };

interface BotRuntimeModelPickerProps {
  value: BotRuntimeModelValue;
  onChange: (next: BotRuntimeModelValue) => void;
}

export const BotRuntimeModelPicker: React.FC<BotRuntimeModelPickerProps> = ({
  value,
  onChange,
}) => {
  useLocale();
  const gateway = useGatewayState();
  const [menuOpen, setMenuOpen] = useState(false);
  const [cliModalOpen, setCliModalOpen] = useState(false);
  const [delegateState, setDelegateState] = useState<DelegateSettingsView | null>(null);
  const rootRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!menuOpen && !cliModalOpen) return;
    if (!delegateClient.available()) return;
    let alive = true;
    void delegateClient
      .settings()
      .then((s) => {
        if (alive) setDelegateState(s);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [menuOpen, cliModalOpen]);

  useEffect(() => {
    if (!menuOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setMenuOpen(false);
      }
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [menuOpen]);

  const providers = useMemo(() => pickerProviders(gateway?.providers ?? []), [gateway]);
  const mainRef = useMemo(() => nomiMainRef(gateway), [gateway]);

  const summaryLabel = useMemo(() => {
    if (value.kind === 'nomi') {
      const activeRef = value.modelRef ?? mainRef;
      if (!activeRef) return `${brand.appName} · ${t('ui.providers-schedule.default-model')}`;
      const parts = splitRef(activeRef);
      const prov = parts ? gateway?.providers.find((p) => p.id === parts.provider) : undefined;
      const modelLabel = parts
        ? (prov?.models.find((m) => m.id === parts.model)?.label ?? parts.model)
        : activeRef;
      const suffix = value.modelRef
        ? modelLabel
        : `${t('ui.providers-schedule.default-model')} (${modelLabel})`;
      return `${brand.appName} · ${suffix}`;
    }
    const baseName = cliName(value.cli);
    const modelPart =
      value.source === 'thirdParty'
        ? value.model
          ? refSlashLabel(gateway, value.model)
          : t('ui.cli-monitor.third-party')
        : value.model || t('ui.providers-schedule.default-model');
    const effortPart = value.reasoningEffort ? thinkingLevelLabel(value.reasoningEffort) : null;
    return [baseName, modelPart, effortPart].filter(Boolean).join(' · ');
  }, [gateway, mainRef, value]);

  const defaultCliValue: RunnerSpecValue = useMemo(() => {
    if (value.kind === 'cli') {
      return {
        cli: value.cli,
        source: value.source,
        accountId: value.accountId ?? null,
        model: value.model ?? null,
        reasoningEffort: value.reasoningEffort ?? null,
      };
    }
    const firstCli = delegateState?.installed?.[0] ?? 'claude';
    return {
      cli: firstCli,
      source: 'official',
      accountId: null,
      model: null,
      reasoningEffort: null,
    };
  }, [delegateState?.installed, value]);

  return (
    <div ref={rootRef} className={styles.root}>
      <button
        type="button"
        className={styles.chip}
        aria-label={t('ui.bots.runtime-picker-title')}
        aria-expanded={menuOpen}
        onClick={() => setMenuOpen((v) => !v)}
        data-testid="bot-runtime-picker-trigger"
      >
        <EndpointIcon backend={value.kind === 'cli' ? value.cli : 'nomi'} size={14} decorative />
        <span className={styles.chipLabel}>{summaryLabel}</span>
        <Icon icon={IconChevronDown} size={12} />
      </button>

      {menuOpen && (
        <div
          className={`${styles.popover} cd-motion-pop`}
          role="dialog"
          aria-label={t('ui.bots.runtime-picker-title')}
          data-testid="bot-runtime-picker-popover"
        >
          <div className={styles.popHead}>
            <span>{t('ui.bots.runtime-picker-title')}</span>
            <IconButton
              size="sm"
              variant="ghost"
              label={t('ui.providers-schedule.close')}
              icon={<Icon icon={IconX} size={14} />}
              onClick={() => setMenuOpen(false)}
            />
          </div>

          <SegmentedControl<'nomi' | 'cli'>
            aria-label={t('ui.bots.runtime-picker-title')}
            value={value.kind}
            onChange={(nextKind) => {
              if (nextKind === 'nomi') {
                onChange({ kind: 'nomi', modelRef: null });
              } else {
                onChange({
                  kind: 'cli',
                  cli: defaultCliValue.cli,
                  source: defaultCliValue.source,
                  accountId: defaultCliValue.accountId,
                  model: defaultCliValue.model,
                  reasoningEffort: defaultCliValue.reasoningEffort,
                });
              }
            }}
            options={[
              {
                value: 'nomi',
                label: t('ui.bots.runtime-kind-nomi', brand.appName),
                testId: 'runtime-kind-nomi',
              },
              {
                value: 'cli',
                label: t('ui.bots.runtime-kind-cli'),
                testId: 'runtime-kind-cli',
              },
            ]}
          />

          {value.kind === 'nomi' ? (
            providers.length > 0 ? (
              <ModelPicker
                inline
                browse
                inlineMaxHeight={240}
                providers={providers}
                value={value.modelRef ?? '__default__'}
                extraOptions={[
                  {
                    value: '__default__',
                    label: String(t('ui.providers-schedule.default-model')),
                  },
                ]}
                onChange={(ref) => {
                  onChange({
                    kind: 'nomi',
                    modelRef: ref === '__default__' ? null : ref,
                  });
                  setMenuOpen(false);
                }}
              />
            ) : (
              <div className={styles.emptyNotice}>
                <span>{t('ui.bots.runtime-no-models')}</span>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    onChange({ kind: 'nomi', modelRef: null });
                    setMenuOpen(false);
                  }}
                >
                  {t('ui.providers-schedule.default-model')}
                </Button>
              </div>
            )
          ) : (
            <div className={styles.cliCard}>
              <div className={styles.cliInfo}>
                <EndpointIcon backend={defaultCliValue.cli} size={16} decorative />
                <span>{summaryLabel}</span>
              </div>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  setMenuOpen(false);
                  setCliModalOpen(true);
                }}
                data-testid="runtime-cli-open-picker"
              >
                <Icon icon={IconAdjustmentsHorizontal} size={13} />
                {t('ui.bots.runtime-cli-configure')}
              </Button>
            </div>
          )}
        </div>
      )}

      {cliModalOpen && (
        <RunnerModelPicker
          open
          value={defaultCliValue}
          installed={delegateState?.installed}
          localAvailable={delegateState?.localAvailable}
          gateway={gateway}
          onConfirm={(next) => {
            setCliModalOpen(false);
            onChange({
              kind: 'cli',
              cli: next.cli,
              source: next.source,
              accountId: next.accountId ?? null,
              model: next.model ?? null,
              reasoningEffort: next.reasoningEffort ?? null,
            });
          }}
          onClose={() => setCliModalOpen(false)}
        />
      )}
    </div>
  );
};
