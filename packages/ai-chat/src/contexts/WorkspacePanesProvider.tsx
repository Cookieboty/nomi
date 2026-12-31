import React from 'react';

import { SessionDetailsProvider } from '../components/SessionDetails';
import { ChangesUiProvider } from '../components/SessionWorkspace';

import { SubagentOutboxProvider } from './SubagentOutboxContext';
import { SubagentPaneProvider } from './SubagentPaneContext';

/** 对话旁的查看区、子任务侧栏、会话详情各自的状态（互不影响） */
export const WorkspacePanesProvider: React.FC<{
  scope?: string | null;
  detached?: boolean;
  children: React.ReactNode;
}> = ({ scope, detached, children }) => (
  <ChangesUiProvider>
    <SubagentPaneProvider scope={scope} detached={detached}>
      <SubagentOutboxProvider>
        <SessionDetailsProvider>{children}</SessionDetailsProvider>
      </SubagentOutboxProvider>
    </SubagentPaneProvider>
  </ChangesUiProvider>
);
