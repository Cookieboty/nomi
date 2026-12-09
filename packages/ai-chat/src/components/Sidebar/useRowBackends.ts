/**
 * 侧栏每一行的 agent 底座（项目树每行标题左侧常驻的图标用）。
 *
 * 跟「当前会话」无关：每行都画自己那一行的底座。CLI 标签会话本来就是那个底座，直接用会话自己的
 * backend；Nomi 对话的会话元信息里 backend 恒为 'nomi'，真正的底座在托管运行时里（接管成
 * Claude Code / Codex… 或改回 Nomi 自己的 API）。
 *
 * 内核在 `conversations.state` 的 meta 里已经把持久化的 `runtimeBackend` 投影好：
 * - 元信息已带 `runtimeBackend` 的托管会话直接使用该底座，启动时不发任何 `runtimeState` IPC；
 * - 仅对缺省 `runtimeBackend` 的托管会话按需补查 `runtimeState`；
 * - 始终订阅 `conversations.runtimeChanged` 实时反映运行期切换与接管。
 */
import { useEffect, useMemo, useRef, useState } from 'react';

import { api, hasTransport } from '../../services/api';
import { CONVERSATIONS_CHANGED_EVENT } from '../../services/conversationStore';
import type { ConversationBackend } from '../../types/chat';
import { isConversationBackend } from '../../types/chat';

type Store = { isManaged?: (id: string) => boolean } | undefined;

/** 运行时底座的字符串 → 端点：'api' 是 Nomi 自己的模型，其余按内置 agent 认，认不出就当 Nomi */
export function runtimeBackendToEndpoint(backend: string | undefined): ConversationBackend {
  if (!backend || backend === 'api') return 'nomi';
  return isConversationBackend(backend) ? backend : 'nomi';
}

/** 每行至少要带会话 id、元信息底座，以及可选的托管投影底座 */
type RowMeta = { id: string; backend: ConversationBackend; runtimeBackend?: string };

type RuntimeOverride = {
  endpoint: ConversationBackend;
  metaRuntimeBackend: string | undefined;
};

/**
 * 侧栏整个列表的「行 → 实际底座」映射：优先使用内核投影的 `runtimeBackend`，
 * 仅在缺省时补查一次，运行期通过 `conversations.runtimeChanged` 增量刷新。
 */
export function useRowBackends(
  items: readonly RowMeta[],
  store: Store,
): ReadonlyMap<string, ConversationBackend> {
  const [runtime, setRuntime] = useState<Readonly<Record<string, RuntimeOverride>>>({});
  const [rev, setRev] = useState(0);
  const metaRuntimeRef = useRef<Map<string, string | undefined>>(new Map());
  const managedRows = useMemo(
    () => items.filter((x) => x.backend === 'nomi' && (store?.isManaged?.(x.id) ?? false)),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- rev 触发重新读取 store.isManaged 状态
    [items, store, rev],
  );
  useEffect(() => {
    const next = new Map<string, string | undefined>();
    for (const x of managedRows) next.set(x.id, x.runtimeBackend);
    metaRuntimeRef.current = next;
  }, [managedRows]);

  // 任何会话列表或托管状态变更都递增 rev，并在事件回调内清理已被权威快照接管的临时覆盖（消除 A->B->A ABA 残留）
  useEffect(() => {
    const bump = () => {
      setRev((n) => n + 1);
      setRuntime((prev) => {
        let changed = false;
        const next: Record<string, RuntimeOverride> = {};
        for (const [id, ov] of Object.entries(prev)) {
          if (metaRuntimeRef.current.get(id) === undefined) {
            next[id] = ov;
          } else {
            changed = true;
          }
        }
        return changed ? next : prev;
      });
    };
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, bump);
    return () => window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, bump);
  }, []);

  const managedIds = useMemo(() => managedRows.map((x) => x.id), [managedRows]);
  const managedKey = managedIds.join('\u0000');

  // 仅元信息尚未投影 runtimeBackend 的托管会话才需要向后端补查 runtimeState
  const fallbackIds = useMemo(
    () => managedRows.filter((x) => x.runtimeBackend === undefined).map((x) => x.id),
    [managedRows],
  );
  const fallbackKey = fallbackIds.join('\u0000');

  useEffect(() => {
    if (!hasTransport()) return;
    let alive = true;
    const managedSet = new Set(managedIds);
    const put = (id: string, backend: string) => {
      const endpoint = runtimeBackendToEndpoint(backend);
      const metaRuntimeBackend = metaRuntimeRef.current.get(id);
      setRuntime((prev) => {
        const old = prev[id];
        if (old && old.endpoint === endpoint && old.metaRuntimeBackend === metaRuntimeBackend) {
          return prev;
        }
        return { ...prev, [id]: { endpoint, metaRuntimeBackend } };
      });
    };
    if (fallbackKey && typeof api.conversations?.runtimeState === 'function') {
      for (const id of fallbackIds) {
        if (store?.isManaged && !store.isManaged(id)) continue;
        void Promise.resolve(api.conversations.runtimeState({ id })).then(
          (st) => {
            if (alive && st) put(id, st.backend);
          },
          () => {
            if (alive) put(id, 'api');
          },
        );
      }
    }
    const off =
      typeof api.on === 'function'
        ? api.on('conversations.runtimeChanged', (state) => {
            if (!managedSet.has(state.id) && !(store?.isManaged?.(state.id) ?? false)) return;
            put(state.id, state.backend);
          })
        : () => undefined;
    return () => {
      alive = false;
      off();
    };
  }, [managedIds, managedKey, fallbackIds, fallbackKey, store, rev]);

  return useMemo(() => {
    const m = new Map<string, ConversationBackend>();
    for (const x of items) {
      if (x.backend !== 'nomi') {
        m.set(x.id, x.backend);
        continue;
      }
      const managed = store?.isManaged?.(x.id) ?? false;
      if (!managed) {
        m.set(x.id, 'nomi');
        continue;
      }
      const rt = runtime[x.id];
      if (rt && rt.metaRuntimeBackend === x.runtimeBackend) {
        m.set(x.id, rt.endpoint);
      } else if (x.runtimeBackend !== undefined) {
        m.set(x.id, runtimeBackendToEndpoint(x.runtimeBackend));
      } else {
        m.set(x.id, rt?.endpoint ?? 'nomi');
      }
    }
    return m;
    // items 变了或运行时结果变了才重建；行组件只拿自己那条字符串，不受 map 引用影响
    // eslint-disable-next-line react-hooks/exhaustive-deps -- rev 同步 store.isManaged 状态变化
  }, [items, runtime, store, rev]);
}
