import type { ConversationBackend } from '../../types/chat';

export function isBackendMissing(
  b: ConversationBackend,
  bins: Record<string, string | null | undefined>,
  strictBins?: boolean,
): boolean {
  return b !== 'nomi' && (strictBins ? !bins[b] : bins[b] === null);
}

export interface ResolveNewChatBackendsOptions {
  backends: readonly ConversationBackend[];
  bins: Record<string, string | null | undefined>;
  strictBins?: boolean;
  hideUninstalled?: boolean;
  customBackends?: readonly ConversationBackend[] | null;
  sidebarAgentOrder?: readonly ConversationBackend[] | null;
}

export interface ResolvedNewChatBackends {
  visible: ConversationBackend[];
  hiddenUninstalledCount: number;
  configurableClis: ConversationBackend[];
  selectedClis: ConversationBackend[];
}

/**
 * 解析新建对话菜单当前应显示的后端列表，以及可配置 CLI 列表：
 * - Nomi 若存在始终置顶且保留，不被误隐藏导致菜单为空；
 * - customBackends 为 null/undefined 时自动模式：优先遵循侧边栏 agentOrder 顺序；
 * - hideUninstalled 为 true 时过滤掉未安装的 CLI，并统计隐藏个数。
 */
export function resolveNewChatBackends({
  backends,
  bins,
  strictBins,
  hideUninstalled = false,
  customBackends,
  sidebarAgentOrder,
}: ResolveNewChatBackendsOptions): ResolvedNewChatBackends {
  const hasNomi = backends.includes('nomi');
  const allClis = backends.filter((b) => b !== 'nomi');
  const cliSet = new Set(allClis);

  let autoOrderedClis: ConversationBackend[];
  if (sidebarAgentOrder && sidebarAgentOrder.length > 0) {
    const front = sidebarAgentOrder.filter((b) => b !== 'nomi' && cliSet.has(b));
    const frontSet = new Set(front);
    autoOrderedClis = [...front, ...allClis.filter((b) => !frontSet.has(b))];
  } else {
    autoOrderedClis = [...allClis];
  }

  let selectedClis: ConversationBackend[];
  if (customBackends !== null && customBackends !== undefined) {
    const seen = new Set<ConversationBackend>();
    selectedClis = [];
    for (const b of customBackends) {
      if (b !== 'nomi' && cliSet.has(b) && !seen.has(b)) {
        seen.add(b);
        selectedClis.push(b);
      }
    }
  } else {
    selectedClis = autoOrderedClis;
  }

  const selectedSet = new Set(selectedClis);
  const configurableClis = [...selectedClis, ...autoOrderedClis.filter((b) => !selectedSet.has(b))];

  let hiddenUninstalledCount = 0;
  const visibleClis: ConversationBackend[] = [];
  for (const b of selectedClis) {
    if (isBackendMissing(b, bins, strictBins)) {
      if (hideUninstalled) {
        hiddenUninstalledCount++;
        continue;
      }
    }
    visibleClis.push(b);
  }

  const visible = hasNomi ? (['nomi', ...visibleClis] as ConversationBackend[]) : visibleClis;
  return {
    visible,
    hiddenUninstalledCount,
    configurableClis,
    selectedClis,
  };
}
