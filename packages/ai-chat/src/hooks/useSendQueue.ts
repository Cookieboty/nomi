/**
 * Nomi 主对话的待发列表（agent 标签的在 HarnessTabsContext 里按标签维护），规则见 utils/pendingSends：
 * - 插入（steer，仅 canSteer 时）：确认后立即交给这一轮（短防抖，给用户一个撤回窗口），后端自带缓冲
 *   （Nomi 原生收件箱 / Claude WriteUser 队列 / Codex turn/steer）会在下一个检查点接管；工具开始仍会
 *   顺手再试一次（不是唯一的投递时机）。交不出去改为排队。
 * - 排队（queue）：空闲后按顺序自动发送；这一轮结束时还没交出去的插入消息也照此发出；
 * - 队列里已有待发项时，新消息不越队当插入（和 harnessPendingQueue 一致），按先后排；
 * - 自动发送失败：那一条留在队首、给出可见原因与「重试」，不自动重试也不循环（见 pendingDockFailure）；
 * - flush（PendingDock 的「停止并立即发送」）：停止这一轮，把整个列表合成一条马上发出。
 * 列表同时存进会话（services/pendingSendsStore）：应用在这一轮中途重启（如更新）后恢复，不悄悄丢；
 * 交出去 / 删除 / 撤回 / 合成之后同步改存下的那份。
 */
import { t as tr } from '@nomi-ai/ui';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import {
  mergeRestoredPending,
  type PendingSendStore,
  type StoredPendingSend,
} from '../services/pendingSendsStore';
import {
  mergePending,
  mergePendingBatches,
  newPendingId,
  requeue,
  takeSteer,
  type PendingImage,
  type PendingMode,
  type PendingSend,
} from '../utils/pendingSends';

/** Nomi 单轮最多带 6 张图（与 Go 侧 aisdk/provider.go maxImages 一致） */
const NOMI_FLUSH_MAX_IMAGES = 6;

/**
 * 确认插入后多久真正投递：给用户一个撤回 / 删掉的窗口；后端自带缓冲，不必等工具开始
 * （Claude Code 内部队列、Codex turn/steer、Nomi 原生收件箱都会在下一个检查点接管）。
 */
export const STEER_DELIVER_DELAY_MS = 400;

/** 入队时冻结的发送意图：之后切换模式不改变已排队消息的去向 */
export interface QueueOpts {
  /** 知识库问答：出队时走 askKnowledge 而不是普通对话 */
  kb?: boolean;
  /** Enter = 插入（支持时），Ctrl+Enter / 发送按钮 = 排队 */
  mode?: PendingMode;
  /** 随消息排队的图片附件 */
  images?: readonly PendingImage[];
  /** 仅带图入队（用户未填写正文） */
  imageOnly?: boolean;
}

/** 插入这一轮的通道（没有 = 只能排队） */
export interface SteerChannel {
  /** 交给进行中的这一轮；false = 交不出去 */
  deliver: (text: string) => Promise<boolean>;
  /** 现在有没结束的工具调用 */
  toolRunning: () => boolean;
  /** 工具开始时通知；返回取消函数（额外的投递时机，不是唯一时机） */
  onToolStart: (fn: () => void) => () => void;
  /** 停止这一轮 */
  stop: () => void;
}

/** 自动发送失败的那一条（留在队首，等用户「重试」或手动再发；不自动重试） */
export interface SendFailure {
  id: string;
  text: string;
  message: string;
}

/** 把存的（启动前的 / 内核里已有的）和当前列表合并，去掉重复 */
export function mergeStored(
  items: readonly PendingSend[],
  stored: readonly StoredPendingSend[],
): PendingSend[] {
  return mergeRestoredPending(items, stored).items;
}

/** 写存下的待发列表的原因（见 pendingSendsStore） */
export type PersistWhy = 'read' | 'update' | 'deliver' | 'unload';

export function useSendQueue(
  busy: boolean,
  send: (text: string, opts?: QueueOpts) => void | Promise<void>,
  /** 变化时清空队列（如切换了会话）；同时用来找这个会话存下的待发列表 */
  resetKey?: string,
  steer?: SteerChannel,
  /** 存下的那份（没有 = 只在内存里） */
  store?: PendingSendStore,
  /** 这一轮能不能插入（后端 capabilities.steer；false / 缺省 = 一律排队，诚实标注） */
  canSteer = false,
) {
  const [queueState, setQueueState] = useState<{ key?: string; items: PendingSend[] }>(() => ({
    key: resetKey,
    items: mergeStored([], store?.read(resetKey) ?? []),
  }));
  const items = useMemo(
    () => (queueState.key === resetKey ? queueState.items : []),
    [queueState.items, queueState.key, resetKey],
  );
  const [failureState, setFailureState] = useState<{
    key?: string;
    failure?: SendFailure;
  }>({});
  const failure = failureState.key === resetKey ? failureState.failure : undefined;
  const itemsRef = useRef(queueState.items);
  const sendRef = useRef(send);
  const steerRef = useRef(steer);
  const canSteerRef = useRef(canSteer);
  /** 这个会话存下的那份（持久化只写它） */
  const keyRef = useRef(resetKey);
  const storeRef = useRef(store);
  /** 插入投递的防抖计时器（确认后短窗口内撤回就不用投递） */
  const steerTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  /**
   * 存下的那份变了（读回 / 交付 / 合成 / 卸下）：换一种写法再写一次（见 pendingSendsStore）。
   * 同步结果（测试 / 浏览器预览）就地吞掉；写失败也不挡发送（下一次改再写）
   */
  const persistNow = useCallback(async (why: PersistWhy = 'update'): Promise<void> => {
    try {
      await storeRef.current?.persist(why, itemsRef.current);
    } catch {
      /* 写失败不挡发送：下一次改再写 */
    }
  }, []);
  useEffect(() => {
    sendRef.current = send;
    steerRef.current = steer;
    canSteerRef.current = canSteer;
  }, [send, steer, canSteer]);
  /** 换成另一个会话 / 标签的组（第一次挂上也算）时读回：内核（或本地）里存下的那份并进当前列表 */
  const adoptStore = useCallback((next: PendingSendStore | undefined) => {
    storeRef.current = next;
    if (!next) return;
    const restored = mergeStored(itemsRef.current, next.read(keyRef.current));
    if (restored.length !== itemsRef.current.length) {
      itemsRef.current = restored;
      setQueueState({ key: keyRef.current, items: restored });
    }
    next.save(keyRef.current, itemsRef.current);
    void next.persist('read', itemsRef.current).catch(() => undefined);
  }, []);
  useEffect(() => {
    adoptStore(store);
  }, [adoptStore, store]);
  // 已存的那份和界面上的对不上（打开时读到的是当时记下的那份）：再写一次（不新建标记，只同步）
  useEffect(() => {
    if (store) void persistNow('update');
  }, [persistNow, store]);
  /** 队列代次：resetKey 每变一次（切换会话）加一。交付期间切走过（含 A→B→A），交不出去的消息不再回到队列（#254） */
  const queueGen = useRef(0);
  useEffect(() => {
    queueGen.current += 1;
    if (steerTimer.current !== undefined) {
      clearTimeout(steerTimer.current);
      steerTimer.current = undefined;
    }
  }, [resetKey]);
  /** 已派发但还没观察到进入忙碌态：防止状态更新前重复派发 */
  const inflight = useRef(false);
  /** 正在交付的插入消息（交付期间不重复交） */
  const delivering = useRef(false);
  const [tick, setTick] = useState(0);

  // 先把改过的列表记进 ref，再渲染：交付判断读最新值，不等渲染
  const commit = useCallback(
    (next: PendingSend[], save = true) => {
      itemsRef.current = next;
      setQueueState({ key: resetKey, items: next });
      if (save) storeRef.current?.save(keyRef.current, next);
    },
    [resetKey],
  );

  // 变化时清空当前界面上的队列。通过 queueState.key 派生空列表，避免在渲染阶段
  // 直接更新 state 或 ref。旧会话的数据仍留在持久化存储中，新的 store effect 会读回它。
  useEffect(() => {
    if (keyRef.current === resetKey) return;
    keyRef.current = resetKey;
    itemsRef.current = [];
  }, [resetKey]);

  /** 把列表里可插入的纯文本消息合成一条交给这一轮；交不出去的改为排队 */
  const deliver = useCallback(async () => {
    const ch = steerRef.current;
    if (!ch || !canSteerRef.current || delivering.current) return;
    const { steer: picked } = takeSteer(itemsRef.current);
    if (!picked.length) return;
    delivering.current = true;
    const owner = queueGen.current;
    const ids = new Set(picked.map((i) => i.id));
    commit(
      itemsRef.current.filter((i) => !ids.has(i.id)),
      false,
    );
    try {
      const ok = await ch.deliver(mergePending(picked));
      // 交不出去改为排队，但只在还是原来那个会话时：切走时队列本来就清空（resetKey），
      // 迟到的失败不能把原会话的消息放进新会话再自动发出去
      if (!ok && queueGen.current === owner) commit(requeue(itemsRef.current, picked), false);
    } finally {
      delivering.current = false;
      // 交出去了 / 交不出去改排队：存下的那份跟着改（和「这一轮收到了」那份一起存，见 pendingSendsStore）
      storeRef.current?.save(keyRef.current, itemsRef.current);
      void persistNow(queueGen.current === owner ? 'deliver' : 'update');
    }
  }, [commit, persistNow]);

  /** 排一次插入投递（短防抖：撤回 / 删掉后就不再投递） */
  const scheduleDeliver = useCallback(() => {
    if (steerTimer.current !== undefined) clearTimeout(steerTimer.current);
    steerTimer.current = setTimeout(() => {
      steerTimer.current = undefined;
      void deliver();
    }, STEER_DELIVER_DELAY_MS);
  }, [deliver]);

  // 卸下时清掉还没触发的投递（存下的那份里有它们，重启后按排队恢复）
  useEffect(
    () => () => {
      if (steerTimer.current !== undefined) clearTimeout(steerTimer.current);
      steerTimer.current = undefined;
    },
    [],
  );

  // 工具开始：顺手再投一次等着的插入消息（后端本身不用等工具开始，这只是额外的安全点）
  useEffect(() => {
    if (!steer || !canSteer) return;
    return steer.onToolStart(() => void deliver());
  }, [steer, canSteer, deliver]);

  useEffect(() => {
    if (busy) {
      inflight.current = false;
      return;
    }
    if (!items.length || inflight.current || delivering.current) return;
    // 重启后图片附件丢失的条目暂停自动发送：等用户重新附上、删除或明确选择「仅发文字」
    if (items[0]?.attachmentsMissing) return;
    // 自动发送失败的那条停在队首：等用户「重试」或手动再发，不自动重试、不循环
    if (failure && failure.id === items[0]?.id) return;
    inflight.current = true;
    const [next, ...rest] = items;
    const owner = queueGen.current;
    queueMicrotask(() => {
      if (queueGen.current !== owner) {
        inflight.current = false;
        return;
      }
      // 自动发出的：存下的那份去掉它，并记下「这一轮收到了」（见 pendingSendsStore.settle）；
      // 发送失败时整条放回队首并给出可见原因（对齐 harnessPendingQueue 的保底）
      commit(rest);
      void persistNow('deliver');
      const sendOpts: QueueOpts | undefined = next!.images?.length
        ? { images: next!.images }
        : next!.kb
          ? { kb: true }
          : undefined;
      const sendText =
        !next!.text.trim() && next!.images?.length
          ? tr('ui.knowledge-local.please-take-a-look-at-this-image')
          : next!.text;
      window.setTimeout(() => {
        void Promise.resolve()
          .then(() => sendRef.current(sendText, sendOpts))
          .then(
            () => undefined,
            (err: unknown) => {
              // 保持队首：失败的那条放回最前，给出原因（可见提示 + 重试）
              const back = itemsRef.current.some((i) => i.id === next!.id);
              if (!back) commit([next!, ...itemsRef.current], false);
              setFailureState({
                key: resetKey,
                failure: {
                  id: next!.id,
                  text: sendText,
                  message: err instanceof Error ? err.message : String(err),
                },
              });
              storeRef.current?.save(keyRef.current, itemsRef.current);
              void persistNow('update');
            },
          )
          .finally(() => {
            inflight.current = false;
            setTick((n) => n + 1);
          });
      }, 0);
    });
  }, [busy, items, tick, commit, persistNow, failure, resetKey]);

  const enqueue = useCallback(
    (text: string, opts?: QueueOpts) => {
      const hasImages = !!opts?.images?.length;
      // 队列里已有待发项 / 自动发送失败还没处理：新消息不越队当插入（按先后排）
      const waiting = itemsRef.current.length > 0 || inflight.current;
      const mode: PendingMode =
        hasImages || opts?.mode === 'queue' || !steerRef.current || !canSteerRef.current || waiting
          ? 'queue'
          : 'steer';
      const item: PendingSend = {
        id: newPendingId(),
        text,
        mode,
        ...(hasImages
          ? { images: [...opts.images!], ...(opts.imageOnly ? { imageOnly: true as const } : {}) }
          : opts?.kb
            ? { kb: true }
            : {}),
      };
      commit([...itemsRef.current, item]);
      void persistNow('update');
      // 支持插入的底座自带缓冲：确认后（短防抖）就投递，不等下一个工具开始；正好有工具在跑也尽快交出去
      if (mode === 'steer') scheduleDeliver();
    },
    [scheduleDeliver, commit, persistNow],
  );
  const remove = useCallback(
    (id: string) => {
      if (!itemsRef.current.some((i) => i.id === id)) return;
      if (failure?.id === id) setFailureState({});
      commit(itemsRef.current.filter((i) => i.id !== id));
      void persistNow('update');
    },
    [commit, persistNow, failure],
  );
  /** 单条切换「插入 ↔ 排队」（PendingDock）：只有底座支持插入时才切回插入；排在别的条目后面也不越队 */
  const setMode = useCallback(
    (id: string, mode: PendingMode) => {
      const cur = itemsRef.current;
      const idx = cur.findIndex((i) => i.id === id);
      if (idx < 0) return;
      const target = cur[idx]!;
      const nextMode: PendingMode =
        mode === 'steer' &&
        canSteerRef.current &&
        steerRef.current &&
        idx === 0 &&
        !target.images?.length &&
        !target.attachmentsMissing
          ? 'steer'
          : 'queue';
      if (target.mode === nextMode) return;
      const next = cur.map((i) => (i.id === id ? { ...i, mode: nextMode } : i));
      commit(next);
      void persistNow('update');
      if (nextMode === 'steer') scheduleDeliver();
    },
    [commit, persistNow, scheduleDeliver],
  );
  /** 重启后丢失图片的有文条目：用户确认「仅发文字」后清掉缺失标记，恢复队列自动发送 */
  const sendTextOnly = useCallback(
    (id: string) => {
      const cur = itemsRef.current;
      const target = cur.find((i) => i.id === id);
      if (!target || !target.attachmentsMissing || target.imageOnly || !target.text.trim()) return;
      const next = cur.map((i) => {
        if (i.id !== id) return i;
        const { attachmentsMissing: _m, images: _imgs, imageOnly: _io, ...clean } = i;
        return clean;
      });
      commit(next);
      void persistNow('update');
      setTick((n) => n + 1);
    },
    [commit, persistNow],
  );
  /** 自动发送失败后「重试」：撤掉失败提示，让队列自动发送再看一次队首（不循环：再失败仍停在队首） */
  const retryFailed = useCallback(() => {
    setFailureState({});
    setTick((n) => n + 1);
  }, []);
  /** PendingDock「停止并立即发送」：停止这一轮，整个列表合成并按图片上限分批，停下后马上发出 */
  const flush = useCallback(() => {
    const all = itemsRef.current;
    if (!all.length || all.some((i) => i.attachmentsMissing)) return false;
    if (steerTimer.current !== undefined) {
      clearTimeout(steerTimer.current);
      steerTimer.current = undefined;
    }
    setFailureState({});
    commit(mergePendingBatches(all, NOMI_FLUSH_MAX_IMAGES));
    void persistNow('update');
    steerRef.current?.stop();
    return true;
  }, [commit, persistNow]);
  // 卸下（关窗口 / 换会话前重建）：存下的那份按界面此刻的写（再写一次，读回或交付途中丢失的补上）
  // 之后再换这个组件时（新的一个）按组键读回
  const unload = useCallback(() => void persistNow('unload'), [persistNow]);
  useEffect(() => unload, [unload]);
  return {
    items,
    enqueue,
    remove,
    setMode,
    retryFailed,
    failure,
    sendTextOnly,
    flush,
    unload,
  };
}
