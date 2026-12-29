import { Button, Icon, Input, Select, t } from '@nomi-ai/ui';
import {
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconRefresh as RefreshCw,
} from '@tabler/icons-react';
import React, { useState } from 'react';

import {
  gatewayClient,
  type BalanceAuth,
  type BalanceMethod,
  type BalanceMode,
  type BalanceResult,
  type BalanceSpec,
} from '../../services/gatewayClient';

import { formatBalanceAmount } from './balanceFormat';
import styles from './index.module.css';

interface Props {
  providerId: string;
  readOnly: boolean;
  value: BalanceSpec | null;
  hasCustom: boolean;
  source?: string;
  currentResult?: BalanceResult;
  freshKey?: string;
  onChange: (next: BalanceSpec | null) => void;
}

const DEFAULT_SPEC: BalanceSpec = {
  url: '',
  method: 'GET',
  auth: 'bearer',
  mode: 'field',
};

export const ProviderBalanceSection: React.FC<Props> = ({
  providerId,
  readOnly,
  value,
  hasCustom,
  source,
  currentResult,
  freshKey,
  onChange,
}) => {
  const [open, setOpen] = useState(Boolean(hasCustom || value?.url));
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<BalanceResult | null>(null);
  const [testError, setTestError] = useState('');

  const spec = value ?? DEFAULT_SPEC;
  const mode: BalanceMode = spec.mode ?? 'field';
  const auth: BalanceAuth = spec.auth ?? 'bearer';
  const method: BalanceMethod = spec.method ?? 'GET';

  const patchSpec = (part: Partial<BalanceSpec>) => {
    const next: BalanceSpec = { ...spec, ...part };
    onChange(next);
  };

  const runTest = async () => {
    if (!spec.url.trim()) return;
    setTesting(true);
    setTestError('');
    try {
      const res = await gatewayClient.testBalance({
        providerId,
        ...(freshKey ? { key: freshKey } : {}),
        balance: { ...spec, url: spec.url.trim() },
      });
      setTestResult(res);
      if (res.status === 'error') {
        setTestError(res.error || t('ui.models.balance-unavailable'));
      } else if (res.status === 'no_key') {
        setTestError(t('ui.models.balance-no-key'));
      }
    } catch (e) {
      setTestError(e instanceof Error ? e.message : String(e));
    } finally {
      setTesting(false);
    }
  };

  const shownResult = testResult ?? currentResult;
  const sourceLabel =
    source === 'custom'
      ? t('ui.models.balance-source-custom')
      : source
        ? t('ui.models.balance-source-preset')
        : null;

  return (
    <section className={styles.pdCard} data-testid="pd-balance-section">
      <button
        type="button"
        className={styles.advToggle}
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        data-testid="pd-balance-toggle"
      >
        <Icon icon={open ? ChevronDown : ChevronRight} size={14} />
        <span>{t('ui.models.balance-title')}</span>
        {sourceLabel && <span className={styles.badgeMuted}>{sourceLabel}</span>}
        {shownResult?.status === 'ok' && (
          <span className={styles.badgeSoft}>{formatBalanceAmount(shownResult)}</span>
        )}
      </button>

      {open && (
        <div className={styles.advBody}>
          <p className={styles.detailHint}>{t('ui.models.balance-hint')}</p>
          <div className={styles.balanceGrid}>
            <label className={`${styles.field} ${styles.balanceWide}`}>
              <span>{t('ui.models.balance-url')}</span>
              <Input
                size="sm"
                value={spec.url}
                readOnly={readOnly}
                placeholder={t('ui.models.balance-url-placeholder')}
                onChange={(e) => patchSpec({ url: e.target.value })}
                data-testid="pd-balance-url"
              />
            </label>
            <label className={styles.field}>
              <span>{t('ui.models.balance-method')}</span>
              <Select
                size="sm"
                value={method}
                disabled={readOnly}
                options={[
                  { value: 'GET', label: 'GET' },
                  { value: 'POST', label: 'POST' },
                ]}
                onChange={(e) => patchSpec({ method: e.target.value as BalanceMethod })}
                data-testid="pd-balance-method"
              />
            </label>
            <label className={styles.field}>
              <span>{t('ui.models.balance-auth')}</span>
              <Select
                size="sm"
                value={auth}
                disabled={readOnly}
                options={[
                  { value: 'bearer', label: t('ui.models.balance-auth-bearer') },
                  { value: 'x-api-key', label: t('ui.models.balance-auth-x-api-key') },
                  { value: 'header', label: t('ui.models.balance-auth-header') },
                  { value: 'none', label: t('ui.models.balance-auth-none') },
                ]}
                onChange={(e) => patchSpec({ auth: e.target.value as BalanceAuth })}
                data-testid="pd-balance-auth"
              />
            </label>
            {auth === 'header' && (
              <label className={styles.field}>
                <span>{t('ui.models.balance-auth-header-name')}</span>
                <Input
                  size="sm"
                  value={spec.authHeader ?? ''}
                  readOnly={readOnly}
                  placeholder="Authorization"
                  onChange={(e) => patchSpec({ authHeader: e.target.value })}
                  data-testid="pd-balance-auth-header"
                />
              </label>
            )}
            <label className={styles.field}>
              <span>{t('ui.models.balance-mode')}</span>
              <Select
                size="sm"
                value={mode}
                disabled={readOnly}
                options={[
                  { value: 'field', label: t('ui.models.balance-mode-field') },
                  { value: 'subtract', label: t('ui.models.balance-mode-subtract') },
                  { value: 'deepseek', label: t('ui.models.balance-mode-deepseek') },
                  { value: 'quota', label: t('ui.models.balance-mode-quota') },
                ]}
                onChange={(e) => patchSpec({ mode: e.target.value as BalanceMode })}
                data-testid="pd-balance-mode"
              />
            </label>
            {mode === 'field' && (
              <label className={styles.field}>
                <span>{t('ui.models.balance-value-path')}</span>
                <Input
                  size="sm"
                  value={spec.valuePath ?? ''}
                  readOnly={readOnly}
                  placeholder="data.available_balance"
                  onChange={(e) => patchSpec({ valuePath: e.target.value })}
                  data-testid="pd-balance-value-path"
                />
              </label>
            )}
            {mode === 'subtract' && (
              <>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-total-path')}</span>
                  <Input
                    size="sm"
                    value={spec.totalPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.total_credits"
                    onChange={(e) => patchSpec({ totalPath: e.target.value })}
                    data-testid="pd-balance-total-path"
                  />
                </label>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-used-path')}</span>
                  <Input
                    size="sm"
                    value={spec.usedPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.total_usage"
                    onChange={(e) => patchSpec({ usedPath: e.target.value })}
                    data-testid="pd-balance-used-path"
                  />
                </label>
              </>
            )}
            {mode === 'quota' && (
              <>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-used-percent-path')}</span>
                  <Input
                    size="sm"
                    value={spec.usedPercentPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.used_percent"
                    onChange={(e) => patchSpec({ usedPercentPath: e.target.value })}
                    data-testid="pd-balance-used-percent-path"
                  />
                </label>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-total-path')}</span>
                  <Input
                    size="sm"
                    value={spec.totalPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.limit"
                    onChange={(e) => patchSpec({ totalPath: e.target.value })}
                    data-testid="pd-balance-total-path"
                  />
                </label>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-used-path')}</span>
                  <Input
                    size="sm"
                    value={spec.usedPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.used"
                    onChange={(e) => patchSpec({ usedPath: e.target.value })}
                    data-testid="pd-balance-used-path"
                  />
                </label>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-remaining-path')}</span>
                  <Input
                    size="sm"
                    value={spec.remainingPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.remaining"
                    onChange={(e) => patchSpec({ remainingPath: e.target.value })}
                    data-testid="pd-balance-remaining-path"
                  />
                </label>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-plan-path')}</span>
                  <Input
                    size="sm"
                    value={spec.planPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.plan"
                    onChange={(e) => patchSpec({ planPath: e.target.value })}
                    data-testid="pd-balance-plan-path"
                  />
                </label>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-reset-at-path')}</span>
                  <Input
                    size="sm"
                    value={spec.resetAtPath ?? ''}
                    readOnly={readOnly}
                    placeholder="data.reset_at"
                    onChange={(e) => patchSpec({ resetAtPath: e.target.value })}
                    data-testid="pd-balance-reset-at-path"
                  />
                </label>
                <label className={styles.field}>
                  <span>{t('ui.models.balance-unit')}</span>
                  <Input
                    size="sm"
                    value={spec.unit ?? ''}
                    readOnly={readOnly}
                    placeholder="req / token"
                    onChange={(e) => patchSpec({ unit: e.target.value })}
                    data-testid="pd-balance-unit"
                  />
                </label>
              </>
            )}
            <label className={styles.field}>
              <span>{t('ui.models.balance-currency')}</span>
              <Input
                size="sm"
                value={spec.currency ?? ''}
                readOnly={readOnly}
                placeholder="USD / CNY"
                onChange={(e) => patchSpec({ currency: e.target.value })}
                data-testid="pd-balance-currency"
              />
            </label>
            <label className={styles.field}>
              <span>{t('ui.models.balance-currency-path')}</span>
              <Input
                size="sm"
                value={spec.currencyPath ?? ''}
                readOnly={readOnly}
                placeholder="balance_infos.0.currency"
                onChange={(e) => patchSpec({ currencyPath: e.target.value })}
                data-testid="pd-balance-currency-path"
              />
            </label>
            <label className={styles.field}>
              <span>{t('ui.models.balance-scale')}</span>
              <Input
                size="sm"
                type="number"
                step="any"
                value={spec.scale !== undefined ? String(spec.scale) : ''}
                readOnly={readOnly}
                placeholder="1"
                onChange={(e) => {
                  const raw = e.target.value.trim();
                  const num = raw ? Number(raw) : undefined;
                  patchSpec({
                    scale: num !== undefined && Number.isFinite(num) ? num : undefined,
                  });
                }}
                data-testid="pd-balance-scale"
              />
            </label>
          </div>
          <div className={styles.balanceActions}>
            <Button
              size="sm"
              variant="secondary"
              disabled={testing || !spec.url.trim()}
              onClick={() => void runTest()}
              data-testid="pd-balance-test"
            >
              <Icon icon={RefreshCw} size={14} />
              {testing ? t('ui.foundation.testing') : t('ui.models.balance-test')}
            </Button>
            {!readOnly && (hasCustom || value?.url) && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setTestResult(null);
                  setTestError('');
                  onChange(null);
                }}
                data-testid="pd-balance-clear"
              >
                {t('ui.models.balance-reset')}
              </Button>
            )}
            {testResult?.status === 'ok' && (
              <span className={styles.badgeSoft} data-testid="pd-balance-test-result">
                {t('ui.models.balance-test-ok', formatBalanceAmount(testResult))}
              </span>
            )}
            {testError && (
              <span className={styles.errorText} role="alert" data-testid="pd-balance-test-error">
                {testError}
              </span>
            )}
          </div>
        </div>
      )}
    </section>
  );
};
