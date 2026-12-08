import { useCallback, useSyncExternalStore } from 'react';

import {
  getAgentOrder,
  getNewChatBackends,
  getNewChatHideUninstalled,
  resetNewChatMenuPrefs,
  setNewChatBackends as persistBackends,
  setNewChatHideUninstalled as persistHideUninstalled,
  subscribeConversationListView,
  subscribeNewChatMenuPrefs,
} from '../services/chatPrefs';
import type { ConversationBackend } from '../types/chat';

export interface NewChatMenuPrefs {
  hideUninstalled: boolean;
  onHideUninstalledChange: (hide: boolean) => void;
  customBackends: readonly ConversationBackend[] | null;
  onCustomBackendsChange: (backends: readonly ConversationBackend[] | null) => void;
  onReset: () => void;
  sidebarAgentOrder: readonly ConversationBackend[] | null;
}

/** 读取并订阅新建对话菜单的显示偏好（隐藏未安装 CLI、自定义显示项与排序） */
export function useNewChatMenuPrefs(): NewChatMenuPrefs {
  const hideUninstalled = useSyncExternalStore(
    subscribeNewChatMenuPrefs,
    getNewChatHideUninstalled,
    () => true,
  );
  const customBackends = useSyncExternalStore(
    subscribeNewChatMenuPrefs,
    getNewChatBackends,
    () => null,
  );
  const sidebarAgentOrder = useSyncExternalStore(
    subscribeConversationListView,
    getAgentOrder,
    () => null,
  );

  const onHideUninstalledChange = useCallback((hide: boolean) => persistHideUninstalled(hide), []);
  const onCustomBackendsChange = useCallback(
    (backends: readonly ConversationBackend[] | null) => persistBackends(backends),
    [],
  );
  const onReset = useCallback(() => resetNewChatMenuPrefs(), []);

  return {
    hideUninstalled,
    onHideUninstalledChange,
    customBackends,
    onCustomBackendsChange,
    onReset,
    sidebarAgentOrder,
  };
}
