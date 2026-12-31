import { useEffect, useRef, useSyncExternalStore } from 'react';

import { useSubagentPane } from '../contexts/SubagentPaneContext';
import {
  getBrowserAssistSnapshot,
  subscribeBrowserAssist,
  syncWindowsNow,
  watchBrowserAssist,
  type AssistEvent,
} from '../services/browserWindow';

export interface UseBrowserAssistOptions {
  enabled?: boolean;
  filter?: (event: AssistEvent) => boolean;
}

export function useBrowserAssist(options?: UseBrowserAssistOptions) {
  const enabled = options?.enabled ?? true;
  const filterRef = useRef(options?.filter);
  const pane = useSubagentPane();
  const handlersRef = useRef({
    open: pane?.openBrowser,
    close: pane?.closeTabAllScopes ?? pane?.closeTab,
    focus: pane?.activate,
  });
  useEffect(() => {
    filterRef.current = options?.filter;
  }, [options?.filter]);
  useEffect(() => {
    handlersRef.current = {
      open: pane?.openBrowser,
      close: pane?.closeTabAllScopes ?? pane?.closeTab,
      focus: pane?.activate,
    };
  }, [pane?.openBrowser, pane?.closeTabAllScopes, pane?.closeTab, pane?.activate]);
  const handledRef = useRef<Set<string>>(new Set());
  useEffect(() => {
    if (!enabled) return;
    const handle = (event: AssistEvent) => {
      const filter = filterRef.current;
      if (filter && event.action !== 'close' && !filter(event)) return;
      const { open, close, focus } = handlersRef.current;
      const handledKey = `${event.id}:${event.action}:${event.request ?? ''}`;
      if (event.action === 'open' && event.url && open) {
        // Background runs own a native WebView without mounting a sidebar tab.
        // The tab is revealed only when the agent explicitly needs the user.
        if (!event.background && !handledRef.current.has(handledKey)) {
          handledRef.current.add(handledKey);
          open(event.url, { id: event.id, title: event.actor });
        }
      } else if (event.action === 'handoff' && event.url && open) {
        if (!handledRef.current.has(handledKey)) {
          handledRef.current.add(handledKey);
          open(event.url, { id: event.id, title: event.actor });
        }
      } else if (event.action === 'focus') {
        focus?.('browser:' + event.id);
      } else if (event.action === 'close') {
        for (const k of [...handledRef.current]) {
          if (k.startsWith(`${event.id}:`)) handledRef.current.delete(k);
        }
        close?.('browser:' + event.id);
      }
    };
    const off = watchBrowserAssist(handle);
    // Ask the host to replay durable handoffs after a chat reconnect.
    syncWindowsNow();
    return off;
  }, [enabled]);
}

export function useBrowserAssistStates() {
  return useSyncExternalStore(
    subscribeBrowserAssist,
    getBrowserAssistSnapshot,
    getBrowserAssistSnapshot,
  );
}
