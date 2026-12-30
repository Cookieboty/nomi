/**
 * Nomi 普通对话在统一会话视图里的扩展内容：参考记忆、图片、知识库引用 / 来源、知识库标签、委派结果的改动。
 * 这些是 Nomi 独有的数据（ChatMessage.raw），视图本身只认统一的 ConvMessage。
 */
import { Disclosure, t } from '@nomi-ai/ui';
import React, { useContext, useEffect, useState, useSyncExternalStore } from 'react';

import { AiChatStoreContext } from '../../contexts/aiChatStore';
import { useResourceContext } from '../../contexts/ResourceContext';
import { plainSummary } from '../../services/delegateMessage';
import type { KbSource } from '../../services/kbClient';
import { requestOpenTask, tasksApi, tasksAvailable, type Task } from '../../services/tasksClient';
import type { ChatMessage } from '../../types/chat';
import type { ConvMessage } from '../../types/conversation';
import { ENDPOINT_NAME } from '../../utils/endpointBadge';
import { aggregateTurnChanges } from '../../utils/sessionChanges';
import {
  buildTimeline,
  entriesFromLegacyTools,
  hasRunning,
  reduceTrace,
} from '../../utils/toolTrace';
import { TurnEditSummaryCard } from '../SessionWorkspace/TurnEditSummaryCard';

import { SourceList, SourcePreview } from './Citations';
import styles from './Citations.module.css';
import { CiteProvider } from './citeRefs';
import { DelegateChangesCard } from './DelegateChangesCard';
import { Markdown } from './Markdown';
import type { ConvSlots } from './Messages';
import { TurnImageArtifacts } from './TurnImageArtifacts';
import { UserImages } from './UserImages';

const rawOf = (m: ConvMessage): ChatMessage | undefined =>
  m.raw && typeof m.raw === 'object' && 'timestamp' in m.raw && 'content' in m.raw
    ? (m.raw as ChatMessage)
    : undefined;

/** 带来源的回答：正文里的 [n] 可点击，来源列表 + 预览 */
const CitedBody: React.FC<{ message: ChatMessage }> = ({ message }) => {
  const [pick, setPick] = useState<KbSource | null>(null);
  const sources = message.sources ?? [];
  return (
    <>
      {/* 与普通回复同一个 Markdown 渲染器；[n] 由 CiteProvider 变成可点击的引用 */}
      <CiteProvider sources={sources} onPick={setPick}>
        <Markdown text={message.content} settled citations />
      </CiteProvider>
      <Disclosure
        className={styles.stepRow}
        summaryClassName={styles.stepSummary}
        defaultOpen
        summary={
          <>
            {message.kb ? t('ui.foundation.knowledge-base') : t('ui.knowledge-local.sources')} ·{' '}
            {sources.length} {t('ui.providers-schedule.sources-count-suffix')}
          </>
        }
      >
        <SourceList sources={sources} onPick={setPick} />
      </Disclosure>
      <SourcePreview source={pick} onClose={() => setPick(null)} />
    </>
  );
};

const handoffStatusDesc = (status?: Task['status']): string => {
  switch (status) {
    case 'queued':
      return t('ui.providers-schedule.task-handoff-queued');
    case 'done':
    case 'awaiting_accept':
      return t('ui.providers-schedule.task-handoff-done');
    case 'failed':
    case 'expired':
      return t('ui.providers-schedule.task-handoff-failed');
    case 'cancelled':
      return t('ui.providers-schedule.task-handoff-cancelled');
    default:
      return t('ui.providers-schedule.task-handoff-running');
  }
};

const noopSubscribe = () => () => undefined;

function useHasVisibleTaskResult(taskId: string): boolean {
  const ctx = useContext(AiChatStoreContext);
  const store = ctx?.store;
  return useSyncExternalStore(
    store ? store.subscribe : noopSubscribe,
    () => {
      if (!store) return false;
      const prefix = `delegate-${taskId}-`;
      return store
        .get()
        .messages.some(
          (m) => !m.hidden && (m.handoffResultTaskId === taskId || m.id.startsWith(prefix)),
        );
    },
    () => false,
  );
}

/** 对话里由「转后台」或 `/bg` 产生的任务状态摘要卡：实时跟进任务看板状态并可一键直达 */
const HandoffTaskCard: React.FC<{ taskId: string }> = ({ taskId }) => {
  const [task, setTask] = useState<Task | null>(null);
  const [summary, setSummary] = useState<string>('');
  const hasVisibleResult = useHasVisibleTaskResult(taskId);

  useEffect(() => {
    if (!tasksAvailable()) return;
    let alive = true;
    const load = () => {
      void tasksApi
        .get(taskId)
        .then((next) => {
          if (!alive || !next) return;
          if (next.task) setTask(next.task);
          const attempts = next.attempts ?? [];
          let latestSummary = '';
          for (let i = attempts.length - 1; i >= 0; i--) {
            const rawSum = attempts[i]?.result?.summary;
            if (rawSum) {
              const cleaned = plainSummary(rawSum);
              if (cleaned) {
                latestSummary = cleaned;
                break;
              }
            }
          }
          setSummary(latestSummary);
        })
        .catch(() => undefined);
    };
    load();
    const off = tasksApi.onChange(() => {
      load();
    });
    return () => {
      alive = false;
      off();
    };
  }, [taskId]);

  const status = task?.status ?? 'running';
  const showFallbackSummary =
    (status === 'done' || status === 'awaiting_accept') && Boolean(summary) && !hasVisibleResult;
  return (
    <div className={styles.handoffCard} data-testid="handoff-task-card" data-status={status}>
      <div className={styles.handoffCardHead}>
        <div className={styles.handoffCardMain}>
          <span className={styles.handoffCardTitle}>
            {t('ui.providers-schedule.task-handoff-card-title')}
          </span>
          <span className={styles.handoffCardDesc}>{handoffStatusDesc(task?.status)}</span>
        </div>
        <button
          type="button"
          className={styles.handoffCardBtn}
          onClick={() => requestOpenTask(taskId)}
          data-testid="handoff-open-task"
        >
          {t('ui.providers-schedule.task-view-in-board')}
        </button>
      </div>
      {showFallbackSummary && (
        <div className={styles.handoffCardSummary} data-testid="handoff-task-summary">
          <Markdown text={summary} settled />
        </div>
      )}
    </div>
  );
};

/** Nomi 消息直接工具改动（无 delegateChanges 时外显图片产物与单行变更摘要条） */
const NomiTurnArtifacts: React.FC<{ message: ConvMessage }> = ({ message }) => {
  const resource = useResourceContext();
  const entries = aggregateTurnChanges(message);
  if (!entries.length) return null;
  const timeline = buildTimeline(
    message.trace?.length
      ? reduceTrace(message.trace)
      : entriesFromLegacyTools(message.legacyTools ?? []),
  );
  if (hasRunning(timeline)) return null;
  const cwd = resource?.scope.cwd;
  const roots = resource?.scope.fallbackCwds
    ? [cwd ?? '', ...resource.scope.fallbackCwds].filter(Boolean)
    : undefined;
  return (
    <>
      <TurnImageArtifacts entries={entries} cwd={cwd} roots={roots} messageText={message.text} />
      <TurnEditSummaryCard
        messageId={message.id}
        entries={entries}
        cwd={cwd}
        roots={roots}
        sourceLabel={message.id.slice(0, 16)}
      />
    </>
  );
};

export const nomiSlots: ConvSlots = {
  before: (m) => {
    const raw = rawOf(m);
    if (!raw) return null;
    return (
      <>
        {m.role === 'user' && raw.delegateTo && (
          <span className={styles.kbTag} data-testid="message-delegate-to">
            {t('ui.session-workspace.to', t(ENDPOINT_NAME[raw.delegateTo]))}
          </span>
        )}
        {!!raw.images?.length && <UserImages images={raw.images} />}
      </>
    );
  },
  body: (m) => {
    const raw = rawOf(m);
    return m.role === 'assistant' && raw?.sources?.length ? <CitedBody message={raw} /> : null;
  },
  after: (m) => {
    const raw = rawOf(m);
    if (m.role !== 'assistant' || !raw) return null;
    if (raw.handoffTaskId) return <HandoffTaskCard taskId={raw.handoffTaskId} />;
    // 委派结果：子任务改的文件（+/− 与每个文件的 Diff），和子任务面板里同一张卡片
    if (raw.delegateChanges?.files.length)
      return <DelegateChangesCard messageId={m.id} changes={raw.delegateChanges} />;
    return (
      <>
        <NomiTurnArtifacts message={m} />
        {raw.kb && !raw.sources?.length ? (
          <span className={styles.kbTag}>{t('ui.foundation.knowledge-base')}</span>
        ) : null}
      </>
    );
  },
};
