import { Button, Icon, t } from '@nomi-ai/ui';
import { IconFileText, IconPuzzle } from '@tabler/icons-react';
import React from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import { DocumentPreview } from '../AssetLibrary/DocumentPreview';

import styles from './PluginStudioTab.module.css';

export const DocumentTab: React.FC<{
  hidden?: boolean;
  docId?: string;
  version?: number;
  fromVersion?: number;
  onBack?: () => void;
}> = ({ hidden = false, docId, version, fromVersion, onBack }) => {
  const library = useLibrary();

  if (docId) {
    return (
      <section className={styles.root} hidden={hidden} data-testid="artifacts-tab">
        <DocumentPreview
          key={JSON.stringify([docId, version, fromVersion])}
          docId={docId}
          version={version}
          fromVersion={fromVersion}
          onBack={() => {
            onBack?.();
          }}
        />
      </section>
    );
  }

  return (
    <section className={styles.root} hidden={hidden} data-testid="artifacts-tab">
      <div className={styles.fallback}>
        <Icon icon={IconFileText} size={28} className={styles.fallbackIcon} />
        <div className={styles.fallbackTitle}>{t('ui.session-workspace.artifacts-tab')}</div>
        <p className={styles.fallbackText}>{t('ui.session-workspace.artifacts-empty')}</p>
        {library && (
          <Button size="sm" variant="primary" onClick={library.openLibrary}>
            <Icon icon={IconPuzzle} size={14} />
            {t('ui.media.artifact-open')}
          </Button>
        )}
      </div>
    </section>
  );
};
