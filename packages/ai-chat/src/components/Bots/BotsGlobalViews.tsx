import React from 'react';

import { BlackboardPanel } from './BlackboardPanel';
import styles from './Bots.module.css';
import { ConnectorsPanel } from './ConnectorsPanel';
import { InboxPanel } from './InboxPanel';
import type { BotsDataController } from './useBotsData';

interface BotsGlobalViewsProps {
  globalView: 'inbox' | 'blackboards' | 'connectors';
  data: BotsDataController;
  effectiveBoardId: string;
  selectedBoardId: string;
  hasController: boolean;
  onSelectBoardId: (id: string) => void;
}

export const BotsGlobalViews: React.FC<BotsGlobalViewsProps> = ({
  globalView,
  data,
  effectiveBoardId,
  selectedBoardId,
  hasController,
  onSelectBoardId,
}) => {
  if (globalView === 'inbox') {
    return (
      <div className={styles.content}>
        <InboxPanel items={data.inbox} onResolve={data.resolveInbox} />
      </div>
    );
  }

  if (globalView === 'blackboards') {
    return (
      <div className={styles.content}>
        <BlackboardPanel
          boards={data.boards}
          activeBoardId={effectiveBoardId}
          entries={data.boardEntries}
          leases={data.boardLeases}
          revisions={data.boardRevisions}
          onSelectBoard={(bid) => {
            onSelectBoardId(bid);
            if (hasController || bid === effectiveBoardId) void data.loadBoardScope(bid);
          }}
          onCreateBoard={data.createBoard}
          onUpdateBoard={data.updateBoard}
          onDeleteBoard={async (id) => {
            await data.deleteBoard(id);
            if (id === selectedBoardId || id === effectiveBoardId) onSelectBoardId('');
          }}
          onPutEntry={data.putBoardEntry}
          onDeleteEntry={data.deleteBoardEntry}
          onReleaseLease={data.releaseBoardLease}
        />
      </div>
    );
  }

  return (
    <div className={styles.content}>
      <ConnectorsPanel
        connectors={data.connectors}
        webhookStatus={data.webhookStatus}
        onCreate={data.createConnector}
        onUpdate={data.updateConnector}
        onDelete={data.deleteConnector}
        onTest={data.testConnector}
        onSetTunnelBaseUrl={data.setTunnelBaseUrl}
        onRotateWebhookSecret={data.rotateWebhookSecret}
      />
    </div>
  );
};
