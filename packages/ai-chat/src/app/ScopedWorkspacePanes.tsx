import React, { useCallback, useEffect, useMemo, useRef } from 'react';

import { useHarnessTabs } from '../contexts/HarnessTabsContext';
import { useSessionPanes } from '../contexts/SessionPanesContext';
import { WorkspacePanesProvider } from '../contexts/WorkspacePanesProvider';
import { cliTranscriptKey } from '../services/transcriptView';

import {
  FocusedSessionProvider,
  SharedWorkspaceScopeProvider,
  useActiveSessionInfo,
  useSharedWorkspaceScope,
  type FocusedSessionInfo,
} from './SessionPanesHost';
import { paneTabInfo, tabOfSessionKey } from './useSessionPanes';

const DROP_PREVIEW_BUCKET_EVENT = 'nomi:drop-preview-bucket';

export const ScopedWorkspacePanes: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const panes = useSessionPanes();
  const allTabs = useHarnessTabs();
  const focusedPaneKey = panes?.focusedKey ?? null;
  const tabList = allTabs.state?.tabs;
  const prevTabScopesRef = useRef<Map<string, string> | null>(null);
  useEffect(() => {
    if (!tabList) return;
    const next = new Map<string, string>();
    const activeKeys = new Set<string>();
    for (const tab of tabList) {
      const scopeKey = cliTranscriptKey({
        id: tab.id,
        backend: tab.backend,
        cliSessionId: tab.cliSessionId ?? null,
      });
      next.set(tab.id, scopeKey);
      activeKeys.add(scopeKey);
    }
    const prev = prevTabScopesRef.current;
    prevTabScopesRef.current = next;
    if (!prev) return;
    for (const [id, scopeKey] of prev) {
      if (!next.has(id)) {
        window.dispatchEvent(new CustomEvent(DROP_PREVIEW_BUCKET_EVENT, { detail: `tab:${id}` }));
        if (scopeKey !== `tab:${id}` && !activeKeys.has(scopeKey)) {
          window.dispatchEvent(new CustomEvent(DROP_PREVIEW_BUCKET_EVENT, { detail: scopeKey }));
        }
      }
    }
  }, [tabList]);
  const focusedTab = useMemo(
    () => tabOfSessionKey(tabList, focusedPaneKey) ?? null,
    [tabList, focusedPaneKey],
  );
  const { sessionKey, nomiSessionId, activeCliTab } = useActiveSessionInfo({
    focusedPaneKey,
    ...(panes ? { focusedTab } : {}),
  });
  const paneTabOf = useCallback(
    (key: string | null) => {
      if (!key || !tabList) return undefined;
      return paneTabInfo(tabOfSessionKey(tabList, key));
    },
    [tabList],
  );
  const focusedSession = useMemo<FocusedSessionInfo>(
    () => ({
      focusedPaneKey,
      focusedTab,
      sessionKey,
      nomiSessionId,
      activeCliTab,
      paneTabOf,
    }),
    [focusedPaneKey, focusedTab, sessionKey, nomiSessionId, activeCliTab, paneTabOf],
  );
  return (
    <FocusedSessionProvider value={focusedSession}>
      <SharedWorkspaceScopeProvider sessionKey={sessionKey}>
        <ScopedWorkspaceInner sessionKey={sessionKey}>{children}</ScopedWorkspaceInner>
      </SharedWorkspaceScopeProvider>
    </FocusedSessionProvider>
  );
};

const ScopedWorkspaceInner: React.FC<{
  sessionKey: string | null;
  children: React.ReactNode;
}> = ({ sessionKey, children }) => {
  const shared = useSharedWorkspaceScope();
  return (
    <WorkspacePanesProvider scope={shared?.workspaceScope ?? sessionKey}>
      {children}
    </WorkspacePanesProvider>
  );
};
