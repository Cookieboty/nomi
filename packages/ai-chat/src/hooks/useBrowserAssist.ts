import { useEffect, useSyncExternalStore } from 'react';

import { useSubagentPane } from '../contexts/SubagentPaneContext';
import {
  getBrowserAssistSnapshot,
  subscribeBrowserAssist,
  syncWindowsNow,
  watchBrowserAssist,
} from '../services/browserWindow';

export function useBrowserAssist() {
  const pane = useSubagentPane();
  const openAssistedBrowser = pane?.openBrowser;
  const closeAssistedBrowser = pane?.closeTab;
  const focusAssistedBrowser = pane?.activate;
  useEffect(() => {
    const off = watchBrowserAssist((event) => {
      if (event.action === 'open' && event.url && openAssistedBrowser) {
        // Background runs own a native WebView without mounting a sidebar tab.
        // The tab is revealed only when the agent explicitly needs the user.
        if (!event.background) {
          openAssistedBrowser(event.url, { id: event.id, title: event.actor });
        }
      } else if (event.action === 'handoff' && event.url && openAssistedBrowser) {
        openAssistedBrowser(event.url, { id: event.id, title: event.actor });
      } else if (event.action === 'focus') {
        focusAssistedBrowser?.('browser:' + event.id);
      } else if (event.action === 'close') {
        closeAssistedBrowser?.('browser:' + event.id);
      }
    });
    // Ask the host to replay durable handoffs after a chat reconnect.
    syncWindowsNow();
    return off;
  }, [openAssistedBrowser, closeAssistedBrowser, focusAssistedBrowser]);
}

export function useBrowserAssistStates() {
  return useSyncExternalStore(
    subscribeBrowserAssist,
    getBrowserAssistSnapshot,
    getBrowserAssistSnapshot,
  );
}
