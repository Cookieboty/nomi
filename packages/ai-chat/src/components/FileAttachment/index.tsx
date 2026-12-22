/**
 * 文件附件卡片：图标 + 文件名（悬停看完整路径），点开弹窗预览文本内容；输入框与已发送消息共用。
 */
import { Button, Icon, Modal, t } from '@nomi-ai/ui';
import { IconFile as FileIcon, IconFileText as FileText, IconX as X } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';

import { useResourceContext } from '../../contexts/ResourceContext';
import { api } from '../../services/api';
import type { FileAttachment } from '../../services/fileAttachments';

import styles from './index.module.css';

const FilePreview: React.FC<{
  file: FileAttachment;
  conversationId?: string;
  onClose: () => void;
}> = ({ file, conversationId: explicitConversationId, onClose }) => {
  const resource = useResourceContext();
  const [text, setText] = useState(file.text);
  const [error, setError] = useState('');
  const [conversationId, setConversationId] = useState<string | undefined>(explicitConversationId);
  const attachmentId = file.path.startsWith('attachment:') ? file.path.slice(11) : undefined;
  useEffect(() => {
    let disposed = false;
    const scope = resource?.scope.id;
    if (!attachmentId || (!explicitConversationId && !scope)) return;
    void (async () => {
      let id = explicitConversationId;
      if (!id && scope) {
        if (scope.startsWith('nomi:')) id = scope.slice(5);
        else if (scope.startsWith('cli:')) {
          const state = await api.conversations.state();
          id = state.conversations.find((m) => m.tabId === scope.slice(4))?.id as
            string | undefined;
        }
      }
      if (!id || disposed) return;
      setConversationId(id);
      if (file.text !== undefined) return;
      const r = await api.conversations.attachmentRead({ id, attachmentId });
      const bytes = Uint8Array.from(atob(r.data), (c) => c.charCodeAt(0));
      if (bytes.length <= 1024 * 1024) {
        const value = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
        if (!value.includes('\0') && !disposed) setText(value);
      }
    })().catch((e) => {
      if (!disposed) setError(String(e));
    });
    return () => {
      disposed = true;
    };
  }, [attachmentId, explicitConversationId, file.text, resource?.scope.id]);
  return createPortal(
    <Modal open onClose={onClose} title={file.name} size="lg" data-testid="file-preview">
      <div className={styles.previewBody}>
        {file.path && <div className={styles.previewPath}>{file.path}</div>}
        {text !== undefined ? (
          <pre className={styles.previewText}>{text}</pre>
        ) : (
          <div className={styles.previewNote}>
            {t('ui.knowledge-local.file-sent-as-path-no-preview')}
          </div>
        )}
        {conversationId && attachmentId && (
          <Button
            variant="secondary"
            onClick={() =>
              void api.conversations
                .attachmentSaveAs({ id: conversationId, attachmentId })
                .catch((e) => setError(String(e)))
            }
          >
            {t('ui.attachments.save-original')}
          </Button>
        )}
        {error && (
          <div role="status" className={styles.previewNote}>
            {error}
          </div>
        )}
      </div>
    </Modal>,
    document.body,
  );
};

export const FileChip: React.FC<{
  file: FileAttachment;
  conversationId?: string;
  onRemove?: () => void;
}> = ({ file, conversationId, onRemove }) => {
  const [open, setOpen] = useState(false);
  return (
    <div className={styles.chip} data-testid="file-chip">
      <button
        type="button"
        className={styles.chipOpen}
        aria-label={t('ui.knowledge-local.view-file', file.name)}
        onClick={() => setOpen(true)}
      >
        <Icon icon={file.text !== undefined ? FileText : FileIcon} size={14} />
        <span className={styles.chipName}>{file.name}</span>
      </button>
      {onRemove && (
        <button
          type="button"
          className={styles.chipRemove}
          aria-label={t('ui.knowledge-local.remove-file', file.name)}
          onClick={onRemove}
        >
          <Icon icon={X} size={12} />
        </button>
      )}
      {open && (
        <FilePreview file={file} conversationId={conversationId} onClose={() => setOpen(false)} />
      )}
    </div>
  );
};

export const FileChipRow: React.FC<{
  files: FileAttachment[];
  conversationId?: string;
  className?: string;
}> = ({ files, conversationId, className }) => (
  <div className={`${styles.row} ${className ?? ''}`} data-testid="message-files">
    {files.map((f) => (
      <FileChip key={f.id} file={f} conversationId={conversationId} />
    ))}
  </div>
);
