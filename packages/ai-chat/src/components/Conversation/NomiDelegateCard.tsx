/**
 * 派给后台 Nomi（delegate_to_nomi）的子任务卡片：视觉与交互对齐 DelegateCard。
 * - 支持同步阻塞调用（output 尚未返回时按 tasks.list 的 executor.callId === call.id 关联）与异步/已完成状态；
 * - 运行中实时订阅 tasks.live 与 tasks.changed，展示最新步骤、耗时、停止、看板跳转与并列抽屉查看子会话；
 * - 结束后展示结构化汇报与改动文件列表。
 */
import { brand } from '@nomi-ai/types';
import { Icon, t, useLocale } from '@nomi-ai/ui';
import {
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconExternalLink as ExternalLink,
  IconListCheck as ListChecks,
  IconSquare as Square,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState } from 'react';

import { useSubagentPane } from '../../contexts/SubagentPaneContext';
import { refLabel, useGatewayState } from '../../services/nomiModel';
import {
  requestOpenTask,
  tasksApi,
  tasksAvailable,
  type Task,
  type TaskLiveEvent,
  type TaskTraceView,
} from '../../services/tasksClient';
import { describeCall, type ToolCall } from '../../utils/toolTrace';
import { AgentHoverCard } from '../AgentHoverCard';
import { EndpointIcon } from '../EndpointIcon';

import styles from './DelegateCard.module.css';
import {
  parseDelegateInputFallback,
  parseDelegateOutputFallback,
  plainSummary,
} from './delegateCardHelpers';
import { Markdown } from './Markdown';

type Phase = 'confirming' | 'running' | 'waiting' | 'done' | 'error' | 'cancelled';

const TASK_RUNNING_STATUSES = new Set(['running', 'queued']);

function phaseLabel(p: Phase): string {
  switch (p) {
    case 'confirming':
      return t('ui.session-workspace.waiting-for-you-to-approve-the-handoff');
    case 'running':
      return t('ui.knowledge-local.running');
    case 'waiting':
      return t('ui.session-workspace.needs-your-approval');
    case 'done':
      return t('ui.foundation.done');
    case 'error':
      return t('ui.chat-settings.error');
    case 'cancelled':
      return t('ui.chat-settings.stopped');
  }
}

function useElapsed(since: number | undefined, until: number | undefined): string | null {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (since === undefined || until !== undefined) return;
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [since, until]);
  if (since === undefined) return null;
  const s = Math.max(0, Math.floor(((until ?? now) - since) / 1000));
  return s >= 60
    ? t('ui.chat-settings.m-s', String(Math.floor(s / 60)), String(s % 60))
    : t('ui.mascot-theme.s', String(s));
}

function executorCallId(task: Task): string | undefined {
  const ex = task.executor as { kind?: string; callId?: unknown } | undefined;
  return ex?.kind === 'nomi' && typeof ex.callId === 'string' && ex.callId ? ex.callId : undefined;
}

// 模块级 in-flight 去重，避免并发多个运行的 delegate_to_nomi 卡片重复拉取 tasks.list
let pendingTaskList: Promise<Task[]> | null = null;
function fetchTaskListDeduped(): Promise<Task[]> {
  if (pendingTaskList) return pendingTaskList;
  const req = tasksApi
    .list()
    .then((res) => res?.tasks ?? [])
    .catch(() => [] as Task[])
    .finally(() => {
      if (pendingTaskList === req) pendingTaskList = null;
    });
  pendingTaskList = req;
  return req;
}

function stepFromLiveEvent(ev: TaskLiveEvent): string | null {
  if (ev.type === 'tool') {
    const toolName = ev.name || ev.tool;
    if (!toolName) return null;
    const d = describeCall({
      id: ev.id ?? 'live',
      name: toolName,
      status: ev.status === 'error' ? 'error' : ev.status === 'done' ? 'done' : 'running',
      input: ev.input,
      output: ev.error ?? ev.output,
    });
    const text = [d.verb, d.target].filter(Boolean).join(' ').trim();
    return text || toolName;
  }
  if (ev.type === 'reasoning') {
    return t('ui.usage-tools.model-is-reasoning');
  }
  return null;
}

function stepFromTraceView(view: TaskTraceView | null): string | null {
  if (!view) return null;
  const liveTools = view.live?.tools ?? [];
  if (liveTools.length > 0) {
    const lastTool = liveTools[liveTools.length - 1]!;
    const d = describeCall({
      id: lastTool.id,
      name: lastTool.name,
      status: 'running',
      input: lastTool.input,
    });
    const text = [d.verb, d.target].filter(Boolean).join(' ').trim();
    if (text) return text;
  }
  for (let i = view.lines.length - 1; i >= 0; i--) {
    const line = view.lines[i]!;
    if (line.tool) {
      const d = describeCall({
        id: line.id ?? `line-${i}`,
        name: line.tool,
        status: line.error ? 'error' : 'done',
        input: line.input,
        output: line.error ?? line.output,
      });
      const text = [d.verb, d.target].filter(Boolean).join(' ').trim();
      if (text) return text;
    }
    if (line.thinking?.trim()) {
      return t('ui.usage-tools.model-is-reasoning');
    }
  }
  if (view.live?.reasoning?.trim()) {
    return t('ui.usage-tools.model-is-reasoning');
  }
  return null;
}

function derivePhase(
  call: ToolCall,
  parsed: ReturnType<typeof parseDelegateOutputFallback>,
  task: Task | null,
): Phase {
  if (task) {
    if (task.status === 'waiting_user' || task.status === 'needs_reconcile') return 'waiting';
    if (TASK_RUNNING_STATUSES.has(task.status)) return 'running';
    if (task.status === 'cancelled') return 'cancelled';
    if (task.status === 'failed' || task.status === 'expired') return 'error';
    if (task.status === 'done' || task.status === 'awaiting_accept') return 'done';
  }
  if (parsed.result) {
    if (parsed.result.status === 'running') return 'running';
    if (parsed.result.status === 'done') return 'done';
    if (parsed.result.status === 'cancelled') return 'cancelled';
    if (parsed.result.status === 'error') return 'error';
  }
  if (call.status === 'running') return 'running';
  if (parsed.error || call.status === 'error') return 'error';
  return 'done';
}

const NomiDelegateCardImpl: React.FC<{ call: ToolCall }> = ({ call }) => {
  useLocale();
  const gateway = useGatewayState();
  const subagentPane = useSubagentPane();
  const canOpenInPane = Boolean(subagentPane?.hasHost);
  const parsedInput = useMemo(() => parseDelegateInputFallback(call.input), [call.input]);
  const parsedOutput = useMemo(() => parseDelegateOutputFallback(call.output), [call.output]);
  const outputTaskId = parsedOutput.result?.taskId;

  const [resolvedTaskId, setResolvedTaskId] = useState<string | undefined>(undefined);
  const [task, setTask] = useState<Task | null>(null);
  const [traceStep, setTraceStep] = useState<string | null>(null);
  const [open, setOpen] = useState(true);
  const [stopping, setStopping] = useState(false);

  const taskId = outputTaskId ?? resolvedTaskId;
  const available = tasksAvailable();

  // Bot 同步阻塞调用 delegate_to_nomi 期间 call.output 尚未返回，经 tasks.list 按 executor.callId 关联
  useEffect(() => {
    if (outputTaskId || call.status !== 'running' || !available) return;
    let alive = true;
    const findTask = () => {
      void fetchTaskListDeduped().then((list) => {
        if (!alive) return;
        const matched = list.find((item) => executorCallId(item) === call.id);
        if (matched) {
          setResolvedTaskId(matched.id);
          setTask(matched);
        }
      });
    };
    findTask();
    const offChange = tasksApi.onChange(findTask);
    return () => {
      alive = false;
      offChange();
    };
  }, [available, call.id, call.status, outputTaskId]);

  // 有 taskId 后订阅任务状态与实时步骤
  useEffect(() => {
    if (!taskId || !available) return;
    let alive = true;
    let timer: number | undefined;
    const load = () => {
      void tasksApi
        .get(taskId)
        .then((rec) => {
          if (!alive || !rec) return;
          setTask(rec.task);
        })
        .catch(() => undefined);
      void tasksApi
        .trace(taskId)
        .then((view) => {
          if (!alive) return;
          const nextStep = stepFromTraceView(view);
          if (nextStep) setTraceStep(nextStep);
        })
        .catch(() => undefined);
    };
    const schedule = () => {
      if (timer !== undefined) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        load();
      }, 120);
    };
    load();
    const offChange = tasksApi.onChange(schedule);
    const offLive = tasksApi.onLive((payload) => {
      if (payload.id !== taskId) return;
      const nextStep = stepFromLiveEvent(payload.event);
      if (nextStep) setTraceStep(nextStep);
      if (
        payload.event.type === 'done' ||
        (payload.event.type === 'tool' && payload.event.status !== 'start')
      ) {
        schedule();
      }
    });
    return () => {
      alive = false;
      offChange();
      offLive();
      if (timer !== undefined) window.clearTimeout(timer);
    };
  }, [available, taskId]);

  const goal = (typeof parsedInput?.goal === 'string' ? parsedInput.goal : '') || task?.goal || '';
  const modelRaw =
    parsedOutput.result?.model ??
    (typeof parsedInput?.model === 'string' ? parsedInput.model : undefined) ??
    (task?.executor.kind === 'nomi' ? task.executor.model : undefined);
  const modelLabel = modelRaw ? refLabel(gateway, modelRaw) : null;
  const responseModel = parsedOutput.result?.responseModel;
  const usedLabel = modelLabel
    ? responseModel
      ? `${brand.appName} · ${modelLabel} → ${responseModel}`
      : `${brand.appName} · ${modelLabel}`
    : '';

  const phase = derivePhase(call, parsedOutput, task);
  const running = phase === 'running' || phase === 'waiting';
  const elapsedSince = call.startedAt ?? parsedOutput.result?.startedAt ?? task?.origin.createdAt;
  const elapsedUntil = running
    ? undefined
    : parsedOutput.result?.durationMs != null && elapsedSince != null
      ? elapsedSince + parsedOutput.result.durationMs
      : (call.endedAt ?? task?.endedAt ?? elapsedSince);
  const elapsed = useElapsed(elapsedSince, elapsedUntil);

  const result = parsedOutput.result;
  const summaryText =
    result?.report?.done ||
    result?.summary ||
    task?.lastError?.message ||
    parsedOutput.error?.message ||
    '';
  const changedFiles =
    (result?.report?.changedFiles?.length ? result.report.changedFiles : result?.changedFiles) ??
    [];
  const step = running ? traceStep : null;

  const openTranscript =
    taskId && canOpenInPane ? () => subagentPane!.openNomiTask(taskId) : undefined;
  const stop = () => {
    if (!taskId) return;
    setStopping(true);
    void tasksApi
      .cancel(taskId)
      .catch(() => undefined)
      .finally(() => setStopping(false));
  };

  const hasReportBody = Boolean(
    parsedOutput.error ||
    result?.status === 'cancelled' ||
    phase === 'cancelled' ||
    result?.error ||
    task?.lastError?.message ||
    result?.report?.done ||
    result?.report?.unfinished ||
    result?.report?.needsUser ||
    result?.summary ||
    changedFiles.length > 0,
  );

  return (
    <section
      className={styles.card}
      data-testid="nomi-delegate-card"
      data-phase={phase}
      aria-label={t('ui.session-workspace.subtask-for', brand.appName, goal)}
    >
      <div className={styles.head} data-no-selection-toolbar="">
        <button
          type="button"
          className={styles.toggle}
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
        >
          <Icon icon={open ? ChevronDown : ChevronRight} size={14} />
        </button>
        <EndpointIcon backend="nomi" size={16} decorative />
        <AgentHoverCard
          target={taskId ? { kind: 'nomi-task', taskId } : null}
          onOpen={openTranscript}
          fallback={{ lastUser: goal, lastOutput: step || summaryText }}
          className={styles.title}
        >
          <span className={styles.name}>{brand.appName}</span>
          <span className={styles.goal}>{goal}</span>
        </AgentHoverCard>
        <span className={styles.phase} data-phase={phase} aria-live="polite">
          {phaseLabel(phase)}
        </span>
        {elapsed && <span className={styles.muted}>{elapsed}</span>}
        {running && taskId && (
          <button
            type="button"
            className={styles.iconBtn}
            disabled={stopping}
            aria-label={t('ui.session-workspace.stop-this-subtask')}
            data-testid="nomi-delegate-stop"
            onClick={stop}
          >
            <Icon icon={Square} size={12} />
          </button>
        )}
        {taskId && (
          <button
            type="button"
            className={styles.iconBtn}
            aria-label={t('ui.providers-schedule.task-view-in-board')}
            data-testid="nomi-delegate-open-task"
            onClick={() => requestOpenTask(taskId)}
          >
            <Icon icon={ListChecks} size={13} />
          </button>
        )}
        {openTranscript && (
          <button
            type="button"
            className={styles.iconBtn}
            aria-label={t('ui.session-workspace.view-subtask')}
            data-testid="nomi-delegate-view"
            onClick={openTranscript}
          >
            <Icon icon={ExternalLink} size={13} />
          </button>
        )}
      </div>
      {usedLabel && (
        <div className={styles.metaLine} data-testid="nomi-delegate-used" title={usedLabel}>
          {usedLabel}
        </div>
      )}
      {step && (
        <div
          className={styles.step}
          data-testid="nomi-delegate-step"
          data-no-selection-toolbar=""
          title={step}
        >
          {t('ui.session-workspace.now', step)}
        </div>
      )}
      {open && !running && (
        <div className={styles.body}>
          {hasReportBody ? (
            <div className={styles.report} data-testid="nomi-delegate-report">
              {parsedOutput.error && !result && (
                <div className={styles.errorText}>{parsedOutput.error.message}</div>
              )}
              {(result?.status === 'cancelled' || phase === 'cancelled') && (
                <div className={styles.muted}>
                  {t('ui.session-workspace.you-stopped-this-subtask')}
                </div>
              )}
              {(result?.error || (phase === 'error' && task?.lastError?.message)) && (
                <div className={styles.errorText}>{result?.error || task?.lastError?.message}</div>
              )}
              {result?.report?.done ? (
                <div className={styles.reportBody}>
                  <Markdown text={plainSummary(result.report.done)} settled />
                </div>
              ) : result?.summary ? (
                <div className={styles.reportBody}>
                  <Markdown text={plainSummary(result.summary)} settled />
                </div>
              ) : null}
              {result?.report?.unfinished && (
                <div className={styles.reportRow}>
                  <span className={styles.reportLabel}>
                    {t('ui.session-workspace.not-finished')}
                  </span>
                  <span>{plainSummary(result.report.unfinished)}</span>
                </div>
              )}
              {result?.report?.needsUser && (
                <div className={styles.reportRow}>
                  <span className={styles.reportLabel}>
                    {t('ui.session-workspace.needs-your-decision')}
                  </span>
                  <span>{plainSummary(result.report.needsUser)}</span>
                </div>
              )}
              {changedFiles.length > 0 && (
                <div className={styles.reportRow}>
                  <span className={styles.reportLabel}>
                    {result?.filesVerified
                      ? t('ui.session-workspace.changed-files')
                      : t('ui.session-workspace.changed-files-not-checked-against-git')}
                  </span>
                  <ul className={styles.files} data-testid="nomi-delegate-files">
                    {changedFiles.slice(0, 8).map((f) => (
                      <li key={f}>
                        <code>{f}</code>
                      </li>
                    ))}
                    {changedFiles.length > 8 && (
                      <li className={styles.muted}>
                        {t('ui.session-workspace.in-total', String(changedFiles.length))}
                      </li>
                    )}
                  </ul>
                </div>
              )}
            </div>
          ) : (
            <div className={styles.emptyReport} data-testid="nomi-delegate-report-empty">
              <span>{t('ui.session-workspace.delegate-report-unavailable')}</span>
              {openTranscript && (
                <button type="button" className={styles.linkBtn} onClick={openTranscript}>
                  {t('ui.session-workspace.delegate-open-transcript')}
                </button>
              )}
            </div>
          )}
        </div>
      )}
    </section>
  );
};

export const NomiDelegateCard = React.memo(NomiDelegateCardImpl);
