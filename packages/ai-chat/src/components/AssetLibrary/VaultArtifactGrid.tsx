import { Badge, Button, Icon, t } from '@nomi-ai/ui';
import {
  IconFileText as FileText,
  IconLayoutBoard as LayoutBoard,
  IconMessagePlus as MessagePlus,
  IconPhoto as Photo,
  IconPresentation as Presentation,
  IconStack2 as Stack2,
  IconTable as TableIcon,
  IconTrash as Trash,
  IconWorld as World,
} from '@tabler/icons-react';
import React from 'react';

import { hostAssetUrl } from '../../services/api';
import {
  artifactKindLabelKey,
  type ArtifactEntry,
  type ArtifactKind,
} from '../../services/artifacts';
import type { StudioDocIndexEntry } from '../../services/studio';
import { formatDateTime } from '../UsagePanel/format';

import { CATEGORY_LABEL } from './categories';
import { SourceBadge, type AssetItem } from './ImageViewer';
import styles from './index.module.css';

export function vaultKindIcon(kind: ArtifactKind) {
  switch (kind) {
    case 'canvas':
      return LayoutBoard;
    case 'slides':
      return Presentation;
    case 'doc':
      return FileText;
    case 'web':
      return World;
    case 'sheet':
      return TableIcon;
    case 'image':
      return Photo;
    default:
      return Stack2;
  }
}

export const VaultArtifactGrid: React.FC<{
  entries: readonly ArtifactEntry[];
  canReferenceDoc?: (doc: StudioDocIndexEntry) => boolean;
  onOpenDoc: (doc: StudioDocIndexEntry) => void;
  onReferenceDoc?: (doc: StudioDocIndexEntry) => void;
  onDeleteDoc?: (doc: StudioDocIndexEntry) => void;
  onOpenImage: (image: AssetItem) => void;
}> = ({ entries, canReferenceDoc, onOpenDoc, onReferenceDoc, onDeleteDoc, onOpenImage }) => (
  <div className={styles.vaultGrid} data-testid="vault-artifact-grid">
    {entries.map((entry) => {
      if (entry.source === 'image') {
        const img = entry.image;
        const size = img.width && img.height ? `${img.width} × ${img.height}` : (img.aspect ?? '');
        const label = img.prompt ?? img.file;
        return (
          <article key={entry.id} className={styles.vaultCard}>
            <button
              type="button"
              className={styles.vaultCardMain}
              aria-label={label}
              data-testid={`asset-${img.file}`}
              onClick={() => onOpenImage(img)}
            >
              <span className={styles.imgPreviewFrame}>
                <img
                  src={hostAssetUrl(img.url)}
                  alt=""
                  loading="lazy"
                  referrerPolicy="no-referrer"
                />
                {img.category && (
                  <span className={styles.catChip}>{t(CATEGORY_LABEL[img.category])}</span>
                )}
                <span className={styles.overlay}>
                  <span className={styles.overlayMeta}>
                    <SourceBadge source={img.source} />
                    <span className={styles.res}>{size}</span>
                  </span>
                </span>
              </span>
              <div className={styles.vaultCardBody}>
                <div className={styles.vaultCardTitleRow}>
                  <span className={styles.vaultCardTitle} title={label}>
                    {label}
                  </span>
                </div>
                <div className={styles.vaultCardMeta}>
                  <Badge tone="neutral">{t(artifactKindLabelKey('image'))}</Badge>
                  {img.createdAt > 0 && <span>{formatDateTime(img.createdAt)}</span>}
                </div>
              </div>
            </button>
          </article>
        );
      }

      const doc = entry.doc;
      const IconComp = vaultKindIcon(entry.kind);
      const version = doc.contentVersion ?? doc.headRevision;
      const allowRef =
        doc.studioType === 'markdown' &&
        !!onReferenceDoc &&
        (!canReferenceDoc || canReferenceDoc(doc));
      return (
        <article key={entry.id} className={styles.vaultCard}>
          <button
            type="button"
            className={styles.vaultCardMain}
            data-testid={`vault-studio-${doc.id}`}
            onClick={() => onOpenDoc(doc)}
          >
            <div className={styles.docPreviewBand} data-kind={entry.kind}>
              <span className={styles.docPreviewIcon} aria-hidden>
                <Icon icon={IconComp} size={22} />
              </span>
              <span className={styles.docPreviewBadges}>
                <Badge tone="neutral">{t(artifactKindLabelKey(entry.kind))}</Badge>
                <Badge tone="accent">v{version}</Badge>
              </span>
            </div>
            <div className={styles.vaultCardBody}>
              <div className={styles.vaultCardTitleRow}>
                <span className={styles.vaultCardTitle} title={doc.title}>
                  {doc.title}
                </span>
              </div>
              <div className={styles.vaultCardMeta}>
                {doc.studioType !== 'markdown' && (
                  <span>{t('ui.session-workspace.artifacts-items-count', doc.itemCount)}</span>
                )}
                {doc.changedCount > 0 && (
                  <Badge tone="accent">
                    {t('ui.session-workspace.artifacts-changed-count', doc.changedCount)}
                  </Badge>
                )}
                {doc.openComments > 0 && (
                  <Badge tone="warning">
                    {t('ui.session-workspace.artifacts-comments-count', doc.openComments)}
                  </Badge>
                )}
                {doc.updatedAt > 0 && <span>{formatDateTime(doc.updatedAt)}</span>}
              </div>
            </div>
          </button>
          {(allowRef || onDeleteDoc) && (
            <div className={styles.vaultCardFoot}>
              {allowRef && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => onReferenceDoc(doc)}
                  data-testid={`vault-ref-${doc.id}`}
                >
                  <Icon icon={MessagePlus} size={13} />
                  {t('ui.media.artifact-reference')}
                </Button>
              )}
              {onDeleteDoc && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => onDeleteDoc(doc)}
                  data-testid={`vault-delete-${doc.id}`}
                >
                  <Icon icon={Trash} size={13} />
                  {t('ui.foundation.delete')}
                </Button>
              )}
            </div>
          )}
        </article>
      );
    })}
  </div>
);
