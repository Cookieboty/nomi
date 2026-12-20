import { useEffect, useRef, useState } from 'react';

import { harnessClient, type GitSummaryResult } from '../../services/harnessClient';
import { onWindowFocus } from '../../utils/focusRefresh';
import { parseGitStatus } from '../../utils/gitStatusParse';
import type { ChangesSummary } from '../../utils/sessionChanges';
import { workspaceKey } from '../../utils/workspacePath';

/** 一轮跑完 / 改了文件时接连触发：合并成一次读取 */
const DEBOUNCE_MS = 600;

/** git 的改动规模 → 文件数与增删行（工作区相对 HEAD；未跟踪的文件只计数） */
export function summarizeGit(r: GitSummaryResult): ChangesSummary | null {
  if (!r.ok) return null;
  return { files: parseGitStatus(r.status).length, added: r.added, removed: r.removed };
}

/** 同一目录同时只读一次：几个地方（主栏、顶栏、浮层）同时要时共用进行中的请求 */
const inflight = new Map<string, Promise<GitSummaryResult>>();
function readSummary(cwd: string): Promise<GitSummaryResult> {
  const key = workspaceKey(cwd);
  let p = inflight.get(key);
  if (!p) {
    p = harnessClient.gitSummary(cwd).finally(() => inflight.delete(key));
    inflight.set(key, p);
  }
  return p;
}

type Listener = {
  onPublish: (summary: ChangesSummary | null) => void;
  onInvalidate: () => void;
};

const listeners = new Map<string, Set<Listener>>();

function pathsOverlap(a: string, b: string): boolean {
  return a === b || a.startsWith(`${b}/`) || b.startsWith(`${a}/`);
}

function subscribeWorkspaceChanges(key: string, listener: Listener): () => void {
  let set = listeners.get(key);
  if (!set) {
    set = new Set();
    listeners.set(key, set);
  }
  set.add(listener);
  return () => {
    const cur = listeners.get(key);
    if (!cur) return;
    cur.delete(listener);
    if (cur.size === 0) listeners.delete(key);
  };
}

/** 由「变更」面板在 gitDiff 完成后推送最新合计，让顶栏徽标与详情即时同步 */
export function publishWorkspaceChanges(cwd: string, summary: ChangesSummary | null): void {
  const key = workspaceKey(cwd);
  const set = listeners.get(key);
  if (!set) return;
  for (const listener of set) listener.onPublish(summary);
}

/** 在提交 / 推送 / 放弃 / 暂存等 git 操作后失效进行中请求并触发重新读取 */
export function invalidateWorkspaceChanges(cwd?: string): void {
  if (!cwd) {
    inflight.clear();
    for (const set of listeners.values()) {
      for (const listener of set) listener.onInvalidate();
    }
    return;
  }
  const target = workspaceKey(cwd);
  for (const key of [...inflight.keys()]) {
    if (pathsOverlap(key, target)) inflight.delete(key);
  }
  for (const [key, set] of listeners) {
    if (!pathsOverlap(key, target)) continue;
    for (const listener of set) listener.onInvalidate();
  }
}

/**
 * 会话详情与顶栏徽标的「变更」：工作区的 git 改动（委派出去的 agent 改的也算）。
 * 只取文件数与增删行（harness.gitSummary，两条 git 命令），不取整份 diff。
 * 首次挂载或换目录时立即读取；同目录 refreshKey 变化时防抖重读；
 * 窗口重新拿到焦点或收到 git 操作失效通知时立即重读；
 * 不是 git 仓库或读不到时返回 null，调用方退回本会话的改动。
 */
export function useWorkspaceChanges(
  cwd: string | null,
  refreshKey: unknown,
): ChangesSummary | null {
  const cwdKey = cwd ? workspaceKey(cwd) : '';
  const [st, setSt] = useState<{ cwdKey: string; value: ChangesSummary | null } | null>(null);
  const lastCwdKeyRef = useRef('');
  const reqRef = useRef(0);

  useEffect(() => {
    if (!cwd) {
      lastCwdKeyRef.current = '';
      return;
    }
    let alive = true;
    let timer = 0;

    const fetchNow = () => {
      window.clearTimeout(timer);
      const id = ++reqRef.current;
      void readSummary(cwd)
        .then((r) => {
          if (alive && reqRef.current === id) setSt({ cwdKey, value: summarizeGit(r) });
        })
        .catch(() => {
          if (alive && reqRef.current === id) setSt({ cwdKey, value: null });
        });
    };

    const schedule = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(fetchNow, DEBOUNCE_MS);
    };

    if (lastCwdKeyRef.current !== cwdKey) {
      lastCwdKeyRef.current = cwdKey;
      fetchNow();
    } else {
      schedule();
    }

    const offFocus = onWindowFocus(fetchNow);
    const offSub = subscribeWorkspaceChanges(cwdKey, {
      onPublish: (summary) => {
        if (!alive) return;
        window.clearTimeout(timer);
        reqRef.current += 1;
        setSt({ cwdKey, value: summary });
      },
      onInvalidate: () => {
        if (!alive) return;
        fetchNow();
      },
    });

    return () => {
      alive = false;
      window.clearTimeout(timer);
      offFocus();
      offSub();
    };
  }, [cwd, cwdKey, refreshKey]);

  return cwd && st?.cwdKey === cwdKey ? st.value : null;
}
