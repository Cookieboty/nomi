/**
 * 输入框上方待发列表的接线（App 用）：Nomi 主对话的待发列表（插入走托管 runtimeSteer / Nomi steer）、
 * 当前会话（Nomi / agent 标签）该显示哪份列表，以及撤回修改 / 删除 / 停止并立即发送。
 * 规则见 utils/pendingSends：底座不支持插入（capabilities.steer !== true）时一律排队、诚实标注。
 */
import { useCallback, useEffect, useMemo, useState } from 'react';

import { useChangesUi } from '../components/SessionWorkspace/ChangesUiContext';
import {
  useHarnessTabInFlight,
  useHarnessTabQueue,
  useHarnessTabSendFailure,
  useHarnessTabsCore,
} from '../contexts/HarnessTabsContext';
import {
  openPendingSends,
  pendingKey,
  type PendingSendStore,
  type PendingSource,
} from '../services/pendingSendsStore';
import type { ImageAttachment } from '../services/screenClient';
import { canSteer } from '../utils/cliCaps';
import { toImageAttachments, type PendingMode, type PendingSend } from '../utils/pendingSends';

import { useSendQueue, type QueueOpts, type SteerChannel } from './useSendQueue';

interface NomiActions {
  sendStreamMessage: (text: string, images?: ImageAttachment[]) => Promise<void>;
  askKnowledge: (text: string) => Promise<void>;
  steerStream: (text: string) => Promise<boolean>;
  nomiToolRunning: () => boolean;
  onNomiToolStart: (fn: () => void) => () => void;
  stopGeneration: () => void;
  /** 会话存储 + IPC（按会话回写待发列表） */
  pendingSource?: () => PendingSource;
}

/**
 * 当前会话待发列表的落盘（services/pendingSendsStore）：按组（nomi:<会话 id> / tab:<标签 id>）换一份。
 * 每次改都同步写 localStorage，Nomi 会话再写进它的元信息（同一份不写）；卸载时再写一次。
 * 切到别的组时旧的那份留着，别的会话 / 标签存下的不动。
 */
function useNomiPendingStore(source: (() => PendingSource) | undefined, key: string | undefined) {
  const make = (): PendingSendStore | undefined => {
    const id = key?.startsWith('nomi:') ? key.slice(5) : '';
    return key ? openPendingSends(source?.() ?? {}, key, id || undefined) : undefined;
  };
  const [store, setStore] = useState<PendingSendStore | undefined>(make);
  useEffect(() => {
    queueMicrotask(() => setStore(make()));
    // source 只是取最新的 IPC（currentConversationId 不是响应式的）
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  // 卸载前（Suspense 拿下 / 换到别的组）：存下的那份再写一次（这次交付写的「这一轮收到了」别丢）
  useEffect(
    () => () => {
      void store?.persist('unload').catch(() => undefined);
    },
    [store],
  );
  return store;
}

export function useComposerPending(
  actions: NomiActions,
  busyHere: boolean,
  resetKey?: string,
  /** 待发列表存在哪个 Nomi 会话里 + 读 / 写它的来源（换会话时换） */
  pendingTarget?: {
    convoId: string | undefined;
    source: NomiActions['pendingSource'];
    /** 当前 Nomi 会话的托管底座（hidden = 不归托管管）；hosted = 托管对话，以 capabilities.steer 为准 */
    managed?: { hidden?: boolean; hosted?: boolean; canSteer?: boolean };
  },
) {
  const tabs = useHarnessTabsCore();
  const { fillComposer } = useChangesUi();
  const cli = tabs.isCliTab && tabs.activeTab ? tabs.activeTab.id : null;
  const cliQueue = useHarnessTabQueue(cli);
  const cliFail = useHarnessTabSendFailure(cli);
  const cliInFlight = useHarnessTabInFlight(cli);
  // Nomi 主对话能不能插入：托管底座看 capabilities.steer（Claude / Codex 等），
  // Nomi 原生对话本身支持；能力未知 / 明确不支持时一律按排队处理，不假标「插入」。
  const nomiSteerable =
    !cli && (pendingTarget?.managed?.hosted ? pendingTarget.managed.canSteer === true : true);
  // 非 CLI 标签始终挂上 stop/steer 通道：useSendQueue 内部已按 canSteer (nomiSteerable) 控制是否允许插入，
  // 不可插入的底座（如 dsh / 无 steer 扩展的 ACP）仍需要 steer.stop 来执行 PendingDock「停止并立即发送」
  const steer = useMemo<SteerChannel | undefined>(
    () =>
      !cli
        ? {
            deliver: actions.steerStream,
            toolRunning: actions.nomiToolRunning,
            onToolStart: actions.onNomiToolStart,
            stop: actions.stopGeneration,
          }
        : undefined,
    [
      cli,
      actions.steerStream,
      actions.nomiToolRunning,
      actions.onNomiToolStart,
      actions.stopGeneration,
    ],
  );
  // Nomi 待发持久化组只绑定 Nomi 会话，绝不传入 tab:<cli>
  const nomiStoreKey =
    !cli && pendingTarget?.convoId ? pendingKey('nomi', pendingTarget.convoId) : undefined;
  const pendingStore = useNomiPendingStore(pendingTarget?.source, nomiStoreKey);
  const cliTabReady = Boolean(cli && tabs.activeTabId === cli);
  // CLI 标签的待发列表由 HarnessTabsContext 维护；在 provider 的 layout effect 提交后再恢复
  useEffect(() => {
    if (cli && cliTabReady) tabs.restorePending(pendingKey('tab', cli));
  }, [cli, cliTabReady, tabs]);
  // 只有当前会话在回复时才进列表：别的会话在回复不影响这里直接发送
  const nomiQueue = useSendQueue(
    busyHere,
    // 入队时冻结的意图：带图走流式图文发送，知识库问答排的队仍走带引用的问答
    (text: string, opts?: QueueOpts) =>
      opts?.images?.length
        ? actions.sendStreamMessage(text, toImageAttachments(opts.images))
        : opts?.kb
          ? actions.askKnowledge(text)
          : actions.sendStreamMessage(text),
    cli ? undefined : resetKey,
    steer,
    pendingStore,
    nomiSteerable,
  );
  const items: readonly PendingSend[] | undefined = cli ? cliQueue : nomiQueue.items;
  const { removePending, sendPendingTextOnly } = tabs;
  const { remove: removeNomi, sendTextOnly: sendNomiTextOnly } = nomiQueue;
  const onRemove = useCallback(
    (id: string) => (cli ? removePending(id) : removeNomi(id)),
    [cli, removePending, removeNomi],
  );
  const onWithdraw = useCallback(
    (item: PendingSend) => {
      onRemove(item.id);
      fillComposer(
        item.imageOnly ? '' : item.text,
        item.images?.length ? toImageAttachments(item.images) : undefined,
      );
    },
    [onRemove, fillComposer],
  );
  const onSendTextOnly = useCallback(
    (id: string) => {
      if (cli) sendPendingTextOnly(cli, id);
      else sendNomiTextOnly(id);
    },
    [cli, sendPendingTextOnly, sendNomiTextOnly],
  );
  // 输入框的运行中发送：Enter 插入（底座支持时）/ Ctrl+Enter 或发送按钮排队 /
  // PendingDock「停止并立即发送」（agent 标签与 Nomi 各走各的列表）
  const { send: tabSend, cancel: tabCancel, flushPending } = tabs;
  const { enqueue, flush, setMode, retryFailed: retryNomiFailed } = nomiQueue;
  const cliTab = tabs.activeTab;
  const count = items?.length ?? 0;
  const hasMissing = Boolean(items?.some((i) => i.attachmentsMissing));
  const cliBusy = !!cli && (cliTab?.status === 'running' || cliTab?.status === 'queued');
  // 当前会话能不能「插入」（输入框占位、发送按钮、PendingDock 标签都按这个走）：
  // agent 标签看内置插件清单的 capabilities.steer（与 harnessPendingQueue 同一判定），Nomi 对话看托管底座
  const steerable = cli ? canSteer(cliTab?.backend) : nomiSteerable;
  const canFlush = (cli ? cliBusy : busyHere) && !hasMissing;
  const onFlush = useCallback(() => {
    if (cli) void flushPending();
    else flush();
  }, [cli, flushPending, flush]);
  const queueProps = useMemo(
    () =>
      cli
        ? {
            onQueue: (
              text: string,
              o?: { mode?: PendingMode; images?: ImageAttachment[]; imageOnly?: boolean },
            ): void => void tabSend(text, o?.images, o?.mode, undefined, o?.imageOnly),
            onStop: (): void => void tabCancel(),
            pending: count,
            onFlush: (): void => void flushPending(),
            steerable,
          }
        : { onQueue: enqueue, pending: count, onFlush: flush, steerable },
    [cli, tabSend, tabCancel, flushPending, enqueue, flush, count, steerable],
  );
  // 自动发送失败的可见提示与「重试」（agent 标签与 Nomi 主对话同一套保底：留队首、不自动重试）
  const failure = cli ? cliFail?.message : nomiQueue.failure?.message;
  const failedText = cli ? cliFail?.item.text : nomiQueue.failure?.text;
  const failedId = cli ? cliFail?.item.id : nomiQueue.failure?.id;
  const onRetry = useCallback(() => {
    if (cli) tabs.retryFailedSend(cli);
    else retryNomiFailed();
  }, [cli, tabs, retryNomiFailed]);
  // PendingDock 单条切换「插入 ↔ 排队」：agent 标签的队列归 HarnessTabsContext，这里只给 Nomi 生效
  const onToggleMode = cli ? undefined : setMode;
  const inFlightId = cli ? cliInFlight : undefined;
  return {
    nomiQueue,
    items,
    onRemove,
    onWithdraw,
    onSendTextOnly,
    onFlush,
    canFlush,
    queueProps,
    failure,
    failedText,
    failedId,
    onRetry,
    onToggleMode,
    steerable,
    inFlightId,
  };
}
