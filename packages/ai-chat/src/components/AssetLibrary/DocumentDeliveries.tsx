import { Button, Icon, t } from '@nomi-ai/ui';
import { IconFileText } from '@tabler/icons-react';
import React from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import { useSubagentPane } from '../../contexts/SubagentPaneContext';
import type { StudioDocIndexEntry } from '../../services/studio';
import type { ConvMessage } from '../../types/conversation';

import styles from './Documents.module.css';

export const DocumentDeliveries = React.memo(function DocumentDeliveries({
  sessionId,
  docs,
  messages,
}: {
  sessionId: string;
  docs: StudioDocIndexEntry[];
  messages: readonly ConvMessage[];
}) {
  const pane = useSubagentPane();
  const library = useLibrary();
  const ids = new Set(messages.map((m) => m.id));
  return (
    <>
      {docs.map((doc) => {
        const events = doc.deliveries?.filter(
          (d) => d.sessionId === sessionId && ids.has(d.messageId),
        );
        if (!events?.length) return null;
        const changes = events.filter((d) => d.action !== 'reference');
        const event = changes[changes.length - 1] ?? events[0]!;
        const fromVersion = changes[0]?.fromVersion;
        const reference = event.action === 'reference';
        const latest = event.version === doc.contentVersion;
        return (
          <div key={doc.id} className={styles.delivery} data-testid="document-delivery">
            <Icon icon={IconFileText} size={18} />
            <span className={styles.title} title={doc.title}>
              {doc.title}
            </span>
            <span className={styles.meta}>
              {reference ? t('ui.media.artifact-reference') : null}{' '}
              {fromVersion ? 'v' + fromVersion + ' → ' : ''}v{event.version}
            </span>
            {pane && (
              <Button
                size="sm"
                onClick={() =>
                  pane.openArtifacts({ docId: doc.id, version: event.version, fromVersion })
                }
              >
                {t(
                  fromVersion
                    ? 'ui.media.artifact-changes'
                    : 'ui.session-workspace.artifacts-inspect',
                )}
              </Button>
            )}
            {library?.enabled && library.sessionId === sessionId && latest && (
              <Button size="sm" variant="ghost" onClick={() => library.attach(doc, 'edit')}>
                {t('ui.chat-settings.keep-editing')}
              </Button>
            )}
          </div>
        );
      })}
    </>
  );
});
