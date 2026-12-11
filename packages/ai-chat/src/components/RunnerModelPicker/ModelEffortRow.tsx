import { cliName } from '@nomi-ai/cli-catalog';
import { t } from '@nomi-ai/ui';
import React from 'react';

import type { DelegateCli, RunnerEffort, RunnerSource } from '../../services/delegateClient';
import type { GatewayState } from '../../services/gatewayClient';
import type { BackendModelCatalog, ReasoningEffort } from '../../services/harnessClient';
import { isNativeThirdPartyModel, thinkingProfileOf } from '../../services/thinkingDepth';
import { thinkingLevelLabel } from '../ModelControls/effortLabel';

import styles from './index.module.css';

const NO_REASONING_BACKENDS = new Set(['gemini', 'dsh']);
const EFFORT_ORDER: readonly ReasoningEffort[] = [
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
  'ultra',
];

export interface ModelEffortSpec {
  supported: boolean;
  levels: readonly RunnerEffort[];
  defaultLevel: RunnerEffort | null;
  hint: string | null;
}

export function resolveModelEffortSpec(params: {
  draft: {
    cli: DelegateCli;
    source: RunnerSource;
    model?: string | null;
  };
  gateway: GatewayState | null;
  catalog: BackendModelCatalog | null;
}): ModelEffortSpec {
  const { draft, gateway, catalog } = params;
  if (draft.source === 'thirdParty') {
    if (!draft.model) {
      return { supported: false, levels: [], defaultLevel: null, hint: null };
    }
    const profile = thinkingProfileOf(gateway, draft.model);
    if (!profile) {
      return {
        supported: false,
        levels: [],
        defaultLevel: null,
        hint: t('ui.chat-settings.this-model-has-no-reasoning-effort'),
      };
    }
    const native = isNativeThirdPartyModel(draft.cli, gateway, draft.model);
    return {
      supported: true,
      levels: profile.levels as RunnerEffort[],
      defaultLevel: native ? null : (profile.default as RunnerEffort),
      hint: null,
    };
  }
  if (NO_REASONING_BACKENDS.has(draft.cli)) {
    return {
      supported: false,
      levels: [],
      defaultLevel: null,
      hint: t(
        'ui.chat-settings.has-no-documented-reasoning-effort-control-nomi-will',
        cliName(draft.cli),
      ),
    };
  }
  const info = draft.model
    ? (catalog?.models.find((m) => m.id === draft.model) ?? null)
    : (catalog?.defaultModel ?? null);
  if (info && !info.reasoning) {
    return {
      supported: false,
      levels: [],
      defaultLevel: null,
      hint: t('ui.chat-settings.this-model-has-no-reasoning-effort'),
    };
  }
  if (info && info.efforts.length > 0) {
    const def =
      info.defaultEffort && info.efforts.includes(info.defaultEffort) ? info.defaultEffort : null;
    return {
      supported: true,
      levels: info.efforts as RunnerEffort[],
      defaultLevel: def as RunnerEffort | null,
      hint: null,
    };
  }
  const unionLevels = EFFORT_ORDER.filter((e) =>
    catalog?.models.some((m) => m.efforts.includes(e)),
  );
  return {
    supported: true,
    levels: unionLevels.length > 0 ? unionLevels : (['low', 'medium', 'high'] as const),
    defaultLevel: null,
    hint: null,
  };
}

export const ModelEffortRow: React.FC<{
  spec: ModelEffortSpec;
  value: RunnerEffort | null;
  onChange: (next: RunnerEffort | null) => void;
}> = ({ spec, value, onChange }) => {
  if (!spec.supported) {
    if (!spec.hint) return null;
    return (
      <div className={styles.modelEffortRow} data-testid="runner-picker-effort-unavailable">
        <span className={styles.effortLabel}>{t('ui.chat-settings.reasoning-effort')}</span>
        <span className={styles.effortUnavailableHint}>{spec.hint}</span>
      </div>
    );
  }
  const autoLabel = spec.defaultLevel
    ? `${t('ui.providers-schedule.default')} (${thinkingLevelLabel(spec.defaultLevel)})`
    : t('ui.providers-schedule.default');
  return (
    <div
      className={styles.modelEffortRow}
      role="group"
      aria-label={t('ui.chat-settings.reasoning-effort')}
      data-testid="runner-picker-effort-group"
    >
      <span className={styles.effortLabel}>{t('ui.chat-settings.reasoning-effort')}</span>
      <div className={styles.effortPills}>
        <button
          type="button"
          className={styles.effortBtn}
          aria-pressed={value === null}
          data-testid="runner-picker-effort-auto"
          onClick={() => onChange(null)}
        >
          {autoLabel}
        </button>
        {spec.levels.map((lv) => (
          <button
            key={lv}
            type="button"
            className={styles.effortBtn}
            aria-pressed={value === lv}
            data-testid={`runner-picker-effort-${lv}`}
            onClick={() => onChange(lv)}
          >
            {thinkingLevelLabel(lv)}
          </button>
        ))}
      </div>
    </div>
  );
};
