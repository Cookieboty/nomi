import { Icon, t, Tooltip } from '@nomi-ai/ui';
import { IconCheck, IconCopy, IconPencil, IconSquare } from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { splitFileAttachments } from '../../services/fileAttachments';
import type { HarnessTraceEvent } from '../../services/harnessClient';
import { deriveStatus } from '../../utils/convStatus';
import { formatClock, formatFullTime } from '../../utils/convTime';
import { ENDPOINT_NAME, type EndpointKey } from '../../utils/endpointBadge';
import { countActiveLiveSteps } from '../../utils/minimalTurn';
import { buildTimeline } from '../../utils/toolTrace';
import { AssistantBody } from '../Conversation/Messages';
import { StatusLine } from '../Conversation/StatusLine';
import { useTranscriptViewMode } from '../Conversation/transcriptViewContext';
import { UserMessageLinks } from '../Conversation/UserMessageLinks';
import { FileChipRow } from '../FileAttachment';

import styles from './BotChatPanel.module.css';
import type { BotRun } from './DagEditor/types';
import { buildTraceEntries, countToolEntries } from './useBotRunStream';

export const CopyIconAction: React.FC<{ text: string; testId?: string }> = ({ text, testId }) => {
  const [done, setDone] = useState(false);
  const timerRef = useRef(0);
  useEffect(() => () => window.clearTimeout(timerRef.current), []);
  const label = done ? t('ui.usage-tools.copied') : t('ui.knowledge-local.copy');
  return (
    <Tooltip content={label} placement="top">
      <button
        type="button"
        className={styles.metaActionBtn}
        aria-label={label}
        data-testid={testId}
        onClick={() => {
          void navigator.clipboard
            ?.writeText(text)
            .then(() => {
              setDone(true);
              window.clearTimeout(timerRef.current);
              timerRef.current = window.setTimeout(() => setDone(false), 1500);
            })
            .catch(() => undefined);
        }}
      >
        <Icon icon={done ? IconCheck : IconCopy} size={13} />
      </button>
    </Tooltip>
  );
};

export const BotUserMessage: React.FC<{
  text: string;
  conversationId?: string;
  at?: number;
  onEditRetry?: () => void;
}> = ({ text, conversationId, at, onEditRetry }) => {
  const { text: bodyText, files } = useMemo(() => splitFileAttachments(text), [text]);
  if (!bodyText && files.length === 0) return null;
  const clock = at && at > 0 ? formatClock(at) : '';
  const full = at && at > 0 ? formatFullTime(at) : '';
  return (
    <div className={styles.userRow}>
      {clock && (
        <time className={styles.userTime} dateTime={new Date(at!).toISOString()}>
          {clock}
        </time>
      )}
      <div className={styles.userStack}>
        {files.length > 0 && (
          <FileChipRow files={files} conversationId={conversationId} className={styles.userFiles} />
        )}
        {bodyText && (
          <div className={styles.userBubble}>
            <UserMessageLinks text={bodyText} />
          </div>
        )}
      </div>
      {(full || bodyText || onEditRetry) && (
        <div className={styles.userActions} role="toolbar">
          {full && <span className={styles.userFullTime}>{full}</span>}
          {bodyText && <CopyIconAction text={bodyText} />}
          {onEditRetry && (
            <Tooltip content={t('ui.foundation.edit')} placement="top">
              <button
                type="button"
                className={styles.metaActionBtn}
                aria-label={t('ui.foundation.edit')}
                onClick={onEditRetry}
              >
                <Icon icon={IconPencil} size={13} />
              </button>
            </Tooltip>
          )}
        </div>
      )}
    </div>
  );
};

export const BotRunningBody: React.FC<{
  run: BotRun;
  startedAt: number;
  text: string;
  trace: HarnessTraceEvent[];
  thinking?: boolean;
  backend: EndpointKey;
  onCancel: () => void;
}> = ({ run, startedAt, text, trace, thinking, backend, onCancel }) => {
  const transcriptView = useTranscriptViewMode();
  const entries = useMemo(() => buildTraceEntries(trace), [trace]);
  const items = useMemo(() => buildTimeline(entries, false), [entries]);
  const phase = run.status === 'queued' ? 'queued' : 'running';
  const statusInfo = useMemo(
    () =>
      deriveStatus({
        phase,
        live: { text, thinking, trace, startedAt },
        items,
      }),
    [items, phase, startedAt, text, thinking, trace],
  );
  const activeSteps = countActiveLiveSteps(entries, thinking);
  const toolCount = countToolEntries(entries);
  const statusEmbeddedInMinimal = transcriptView === 'minimal' && activeSteps > 0;
  const stopButton = (
    <Tooltip content={t('ui.bots.cancel-run')}>
      <button
        type="button"
        className={styles.stopBtn}
        aria-label={t('ui.bots.cancel-run')}
        onClick={onCancel}
        data-testid="bot-cancel-run"
      >
        <Icon icon={IconSquare} size={10} />
      </button>
    </Tooltip>
  );
  return (
    <div className={styles.runningBlock}>
      <AssistantBody
        text={text}
        trace={trace}
        live
        streaming
        thinking={thinking}
        backend={backend}
        identity={{ backend, label: ENDPOINT_NAME[backend] }}
        liveStatus={
          statusInfo ? { status: statusInfo, startedAt, trailing: stopButton } : undefined
        }
        minimalStateKey={run.id}
      />
      {!statusEmbeddedInMinimal && (
        <div className={styles.statusActionsRow}>
          {statusInfo && (
            <StatusLine
              status={statusInfo}
              startedAt={startedAt}
              stepCount={toolCount > 0 ? toolCount : undefined}
            />
          )}
          {stopButton}
        </div>
      )}
    </div>
  );
};
