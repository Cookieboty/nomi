import { Badge, Button, Icon, IconButton, Tooltip, t, useLocale } from '@nomi-ai/ui';
import {
  IconAlertCircle,
  IconCheck,
  IconCopy,
  IconLoader2,
  IconRotateClockwise,
  IconTool,
  IconX,
} from '@tabler/icons-react';
import React, { useMemo, useState } from 'react';

import { Markdown } from '../../Conversation/Markdown';

import { prettyJson } from './nodeConfigHelpers';
import styles from './NodeInspector.module.css';
import type { StepCheckpoint } from './types';
import {
  extractReadableOutput,
  extractSettledToolTrace,
  extractStructuredInputEntries,
  formatDurationMs,
  formatRunStatus,
  resolveCheckpointTokens,
  runStatusTone,
} from './xrayFormat';

interface XRayCheckpointCardProps {
  checkpoint: StepCheckpoint;
  onReplayFromStep?: (nodeId: string) => void;
  onOpenHITL?: () => void;
}

export const XRayCheckpointCard: React.FC<XRayCheckpointCardProps> = ({
  checkpoint,
  onReplayFromStep,
  onOpenHITL,
}) => {
  useLocale();
  const [rawInput, setRawInput] = useState(false);
  const [rawOutput, setRawOutput] = useState(false);
  const [copied, setCopied] = useState<'in' | 'out' | null>(null);

  const structuredInput = useMemo(
    () => extractStructuredInputEntries(checkpoint.input),
    [checkpoint.input],
  );
  const readableOutput = useMemo(
    () => extractReadableOutput(checkpoint.output),
    [checkpoint.output],
  );
  const toolTrace = useMemo(() => extractSettledToolTrace(checkpoint.trace), [checkpoint.trace]);
  const tokInfo = useMemo(() => resolveCheckpointTokens(checkpoint), [checkpoint]);

  const copyText = (slot: 'in' | 'out', text: string) => {
    void navigator.clipboard?.writeText(text).catch(() => {});
    setCopied(slot);
    window.setTimeout(() => {
      setCopied((prev) => (prev === slot ? null : prev));
    }, 1500);
  };

  const canReplay =
    Boolean(onReplayFromStep) &&
    (checkpoint.status === 'completed' ||
      checkpoint.status === 'failed' ||
      checkpoint.status === 'waiting_approval');

  const inputRawText = checkpoint.input !== undefined ? prettyJson(checkpoint.input, '') : '';
  const outputRawText = checkpoint.output !== undefined ? prettyJson(checkpoint.output, '') : '';

  return (
    <div className={styles.xrayCard} data-testid="xray-checkpoint-detail">
      <div className={styles.xrayHeader}>
        <div className={styles.xrayHeaderLeft}>
          <span className={styles.xrayCardTitle}>{t('ui.bots.xray-inspector')}</span>
          <Badge tone={runStatusTone(checkpoint.status)}>
            {formatRunStatus(checkpoint.status)}
          </Badge>
          {checkpoint.attempt > 1 && (
            <Badge tone="neutral">{t('ui.bots.xray-attempt', checkpoint.attempt)}</Badge>
          )}
        </div>
        <div className={styles.xrayHeaderActions}>
          {checkpoint.status === 'waiting_approval' && onOpenHITL && (
            <Button size="sm" variant="secondary" onClick={onOpenHITL}>
              {t('ui.bots.hitl-review')}
            </Button>
          )}
          {canReplay && (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => onReplayFromStep?.(checkpoint.nodeId)}
            >
              <Icon icon={IconRotateClockwise} size={13} />
              {t('ui.bots.replay-step')}
            </Button>
          )}
        </div>
      </div>

      <div className={styles.xrayMetricsGrid}>
        <div className={styles.metricTile}>
          <span className={styles.metricLabel}>{t('ui.bots.xray-duration')}</span>
          <span className={styles.metricValue}>{formatDurationMs(checkpoint.durationMs)}</span>
        </div>
        <div className={styles.metricTile}>
          <span className={styles.metricLabel}>{t('ui.bots.xray-tokens')}</span>
          <span className={styles.metricValue}>
            {tokInfo.tokens > 0
              ? `${tokInfo.estimated ? '~' : ''}${tokInfo.tokens.toLocaleString()}`
              : '—'}
          </span>
        </div>
      </div>

      {checkpoint.selectedPorts && checkpoint.selectedPorts.length > 0 && (
        <div className={styles.xrayPortsRow}>
          <span className={styles.label}>{t('ui.bots.xray-ports')}</span>
          <div className={styles.portList}>
            {checkpoint.selectedPorts.map((port) => (
              <Badge key={port} tone="neutral">
                {port}
              </Badge>
            ))}
          </div>
        </div>
      )}

      {checkpoint.error && (
        <div className={styles.xrayErrorBox} role="alert">
          <div className={styles.xrayErrorTitle}>
            <Icon icon={IconAlertCircle} size={13} />
            <span>{t('ui.bots.xray-error')}</span>
          </div>
          <div className={styles.xrayErrorText}>{checkpoint.error}</div>
        </div>
      )}

      {toolTrace.length > 0 && (
        <div className={styles.xraySection}>
          <div className={styles.xraySectionHead}>
            <span className={styles.label}>
              <Icon icon={IconTool} size={12} /> {t('ui.bots.xray-tool-trace', toolTrace.length)}
            </span>
          </div>
          <div className={styles.toolTraceList}>
            {toolTrace.map((item) => {
              const ToolIcon =
                item.status === 'error' ? IconX : item.status === 'start' ? IconLoader2 : IconCheck;
              return (
                <details key={item.id} className={styles.toolTraceItem} data-status={item.status}>
                  <summary className={styles.toolTraceSummary}>
                    <Icon icon={ToolIcon} size={12} className={styles.toolTraceIcon} />
                    <code className={styles.toolTraceName}>{item.name}</code>
                  </summary>
                  <div className={styles.toolTraceBody}>
                    {item.input && <pre className={styles.toolTracePre}>{item.input}</pre>}
                    {item.output && <pre className={styles.toolTracePre}>{item.output}</pre>}
                    {item.error && <pre className={styles.toolTraceError}>{item.error}</pre>}
                  </div>
                </details>
              );
            })}
          </div>
        </div>
      )}

      {checkpoint.input !== undefined && (
        <div className={styles.xraySection}>
          <div className={styles.xraySectionHead}>
            <span className={styles.label}>{t('ui.bots.xray-input')}</span>
            <div className={styles.sectionControls}>
              {structuredInput && (
                <button
                  type="button"
                  className={styles.modeToggleBtn}
                  onClick={() => setRawInput((v) => !v)}
                >
                  {rawInput ? t('ui.bots.xray-view-structured') : t('ui.bots.xray-view-raw')}
                </button>
              )}
              <Tooltip
                content={copied === 'in' ? t('ui.usage-tools.copied') : t('ui.bots.xray-copy')}
              >
                <IconButton
                  size="sm"
                  variant="ghost"
                  label={t('ui.bots.xray-copy')}
                  icon={<Icon icon={copied === 'in' ? IconCheck : IconCopy} size={13} />}
                  onClick={() => copyText('in', inputRawText)}
                />
              </Tooltip>
            </div>
          </div>
          {structuredInput && !rawInput ? (
            <div className={styles.kvList}>
              {structuredInput.map((entry) => (
                <div key={entry.key} className={styles.kvItem}>
                  <span className={styles.kvKey}>{entry.key}</span>
                  <div className={styles.kvValue}>{entry.value}</div>
                </div>
              ))}
            </div>
          ) : (
            <pre className={styles.xrayPre}>{inputRawText || t('ui.bots.xray-empty-value')}</pre>
          )}
        </div>
      )}

      {checkpoint.output !== undefined && (
        <div className={styles.xraySection}>
          <div className={styles.xraySectionHead}>
            <span className={styles.label}>{t('ui.bots.xray-output')}</span>
            <div className={styles.sectionControls}>
              {readableOutput.prose !== null && (
                <button
                  type="button"
                  className={styles.modeToggleBtn}
                  onClick={() => setRawOutput((v) => !v)}
                >
                  {rawOutput ? t('ui.bots.xray-view-structured') : t('ui.bots.xray-view-raw')}
                </button>
              )}
              <Tooltip
                content={copied === 'out' ? t('ui.usage-tools.copied') : t('ui.bots.xray-copy')}
              >
                <IconButton
                  size="sm"
                  variant="ghost"
                  label={t('ui.bots.xray-copy')}
                  icon={<Icon icon={copied === 'out' ? IconCheck : IconCopy} size={13} />}
                  onClick={() =>
                    copyText(
                      'out',
                      readableOutput.prose !== null && !rawOutput
                        ? readableOutput.prose
                        : outputRawText,
                    )
                  }
                />
              </Tooltip>
            </div>
          </div>
          {readableOutput.prose !== null && !rawOutput ? (
            <div className={styles.xrayProse}>
              <Markdown text={readableOutput.prose} settled />
            </div>
          ) : (
            <pre className={styles.xrayPre}>{outputRawText || t('ui.bots.xray-empty-value')}</pre>
          )}
        </div>
      )}
    </div>
  );
};
