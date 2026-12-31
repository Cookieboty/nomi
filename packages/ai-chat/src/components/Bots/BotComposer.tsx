import { Button, Icon, Select, t, Tooltip } from '@nomi-ai/ui';
import {
  IconAdjustmentsHorizontal,
  IconArrowUp,
  IconCornerDownRight,
  IconListTree,
  IconPlayerPlay,
  IconPlus,
  IconSparkles,
  IconSquare,
  IconX,
} from '@tabler/icons-react';
import React, { useRef } from 'react';

import type { FileAttachment } from '../../services/fileAttachments';
import { DesktopConfirmDock } from '../DesktopConfirmDock';

import styles from './BotChatPanel.module.css';
import { BotQueuedDock } from './BotQueuedDock';
import { BotRecovery } from './BotRecovery';
import type { BotRun, BotSpec } from './DagEditor/types';

export interface BotComposerRoute {
  routing: boolean;
  mode: string;
  selected?: { id: string; name: string };
  tasks: Array<{ id: string; name: string }>;
}

interface BotComposerProps {
  bot: BotSpec;
  route: BotComposerRoute;
  input: string;
  sending: boolean;
  busy: boolean;
  isEmpty: boolean;
  hasExamplePreview: boolean;
  hasActiveRun: boolean;
  canSteer?: boolean;
  singleActiveRunId?: string;
  queuedRuns?: BotRun[];
  canStopAndSend?: boolean;
  buffered: boolean;
  sendFailed: string | null;
  attachments: FileAttachment[];
  attachmentError: string;
  dragOver: boolean;
  composerDropTargetId: string;
  quickMode: 'select' | 'run' | null;
  detailsOpen: boolean;
  dirty: boolean;
  inputRef: React.RefObject<HTMLTextAreaElement | null>;
  composerRef: React.RefObject<HTMLDivElement | null>;
  confirmSetChatHost?: (el: HTMLDivElement | null) => void;
  confirmHosted?: boolean;
  onInputChange: (val: string) => void;
  onKeyDown: (e: React.KeyboardEvent<HTMLTextAreaElement>) => void;
  onTakeFiles: (files: File[]) => boolean;
  onRemoveAttachment: (id: string) => void;
  onSelectMode: (mode: string) => void;
  onRunQuick: (id?: string) => void;
  onShowExample: () => void;
  onAddWorkflow?: () => void;
  onQuickModeChange: (mode: 'select' | 'run' | null) => void;
  onSend: () => void;
  onInsert?: () => void;
  onQueue?: () => void;
  onWithdrawQueued?: (run: BotRun, text: string) => void;
  onCancelQueued?: (runId: string) => void;
  onStopAndSend?: () => void;
  onCancelActiveRun?: (runId: string) => void;
  onOpenConnectors?: () => void;
  onOpenSettings?: () => void;
  onSwitchToDag: () => void;
  onToggleDetails?: () => void;
}

export const BotComposer: React.FC<BotComposerProps> = ({
  bot,
  route,
  input,
  sending,
  busy,
  isEmpty,
  hasExamplePreview,
  hasActiveRun,
  canSteer = false,
  singleActiveRunId,
  queuedRuns = [],
  canStopAndSend = false,
  buffered,
  sendFailed,
  attachments,
  attachmentError,
  dragOver,
  composerDropTargetId,
  quickMode,
  detailsOpen,
  dirty,
  inputRef,
  composerRef,
  confirmSetChatHost,
  confirmHosted,
  onInputChange,
  onKeyDown,
  onTakeFiles,
  onRemoveAttachment,
  onSelectMode,
  onRunQuick,
  onShowExample,
  onAddWorkflow,
  onQuickModeChange,
  onSend,
  onInsert,
  onQueue,
  onWithdrawQueued,
  onCancelQueued,
  onStopAndSend,
  onCancelActiveRun,
  onOpenConnectors,
  onOpenSettings,
  onSwitchToDag,
  onToggleDetails,
}) => {
  const fileInputRef = useRef<HTMLInputElement>(null);
  const canSubmit = Boolean(input.trim() || attachments.length);
  const showStop = Boolean(singleActiveRunId && onCancelActiveRun && !canSubmit && bot.enabled);

  return (
    <div className={styles.composerWrap}>
      <div ref={confirmSetChatHost} className={styles.confirmDockSlot}>
        {!confirmHosted && <DesktopConfirmDock />}
      </div>
      {queuedRuns.length > 0 && onWithdrawQueued && onCancelQueued && onStopAndSend && (
        <BotQueuedDock
          runs={queuedRuns}
          canStopAndSend={canStopAndSend}
          onWithdraw={onWithdrawQueued}
          onCancel={onCancelQueued}
          onStopAndSend={onStopAndSend}
        />
      )}
      {!bot.enabled ? (
        <div className={styles.composerStatus} role="status">
          {t('ui.bots.chat-paused')}
          {onOpenSettings && (
            <Button size="sm" variant="secondary" onClick={onOpenSettings}>
              {t('ui.bots.bot-settings')}
            </Button>
          )}
        </div>
      ) : sendFailed !== null ? (
        <div className={styles.composerStatus} role="alert">
          {t('ui.bots.chat-send-failed')}
          <BotRecovery
            message={sendFailed}
            onOpenConnectors={onOpenConnectors}
            onOpenSettings={onOpenSettings}
            onSwitchToDag={onSwitchToDag}
          />
        </div>
      ) : buffered ? (
        <div className={styles.composerStatus} role="status">
          {t('ui.bots.chat-buffered')}
        </div>
      ) : null}
      {quickMode && bot.enabled && route.routing && (
        <div
          className={styles.quickPicker}
          onKeyDownCapture={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229 || (e.key === 'Enter' && e.repeat))
              e.stopPropagation();
          }}
          onBlur={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget)) onQuickModeChange(null);
          }}
        >
          <Select
            inline
            searchable
            inlineMaxHeight={220}
            data-testid="quick-workflows"
            aria-label={t(quickMode === 'select' ? 'ui.bots.route-label' : 'ui.bots.quick-run')}
            value={quickMode === 'select' ? (route.selected?.id ?? '') : ''}
            options={route.tasks.map((w) => ({
              value: w.id,
              label: quickMode === 'select' ? w.name : t('ui.bots.route-run', w.name),
            }))}
            onChange={(e) => {
              if (sending || busy) return;
              if (quickMode === 'select') onSelectMode(e.target.value);
              else onRunQuick(e.target.value);
            }}
            onOpenChange={(open) => {
              if (!open) {
                onQuickModeChange(null);
                inputRef.current?.focus();
              }
            }}
          />
        </div>
      )}
      <div
        ref={composerRef}
        className={styles.composerBox}
        data-file-drop-target=""
        data-nomi-composer-drop-target={composerDropTargetId}
        data-drop-active={dragOver ? 'true' : undefined}
        data-active={hasActiveRun ? 'true' : undefined}
      >
        <input
          ref={fileInputRef}
          type="file"
          multiple
          hidden
          onChange={(e) => {
            const list = e.target.files ? Array.from(e.target.files) : [];
            if (list.length) onTakeFiles(list);
            e.target.value = '';
          }}
        />
        {attachments.length > 0 && (
          <div className={styles.attachmentRow} data-testid="bot-chat-attachments">
            {attachments.map((file) => (
              <span className={styles.attachmentChip} key={file.id}>
                <span className={styles.attachmentName}>{file.name}</span>
                <button
                  type="button"
                  className={styles.attachmentRemove}
                  aria-label={t('ui.knowledge-local.remove-file', file.name)}
                  onClick={() => onRemoveAttachment(file.id)}
                >
                  <Icon icon={IconX} size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
        {attachmentError && (
          <div className={styles.attachmentError} role="status">
            {attachmentError}
          </div>
        )}
        <textarea
          ref={inputRef}
          aria-keyshortcuts={
            route.routing
              ? 'Control+Enter Meta+Enter Control+Shift+Enter Meta+Shift+Enter'
              : canSteer
                ? 'Enter Control+Enter Meta+Enter'
                : undefined
          }
          className={styles.composerInput}
          aria-label={t('ui.bots.chat-placeholder', bot.name)}
          placeholder={
            canSteer
              ? t('ui.usage-tools.running-enter-inserts-ctrl-enter-queues')
              : route.selected
                ? t('ui.bots.chat-workflow-prompt')
                : t('ui.bots.chat-placeholder', bot.name)
          }
          rows={1}
          value={input}
          onChange={(e) => onInputChange(e.target.value)}
          onKeyDown={onKeyDown}
          onPaste={(event) => {
            const files = Array.from(event.clipboardData.files);
            if (files.length && onTakeFiles(files)) event.preventDefault();
          }}
          data-testid="bot-chat-input"
        />
        <div className={styles.composerToolbar}>
          <div className={styles.composerLeft}>
            <Tooltip content={t('ui.knowledge-local.add-images-or-files')} placement="top">
              <button
                type="button"
                className={styles.composerIconBtn}
                disabled={!bot.enabled || sending}
                aria-label={t('ui.knowledge-local.add-images-or-files')}
                onClick={() => fileInputRef.current?.click()}
              >
                <Icon icon={IconPlus} size={16} />
              </button>
            </Tooltip>
            {bot.enabled && route.routing && (
              <Select
                size="sm"
                variant="chip"
                className={styles.modeSelect}
                aria-label={t('ui.bots.route-label')}
                value={route.mode}
                disabled={sending || busy}
                onChange={(e) => onSelectMode(e.target.value)}
                options={[
                  { value: 'auto', label: t('ui.bots.route-auto') },
                  { value: 'chat', label: t('ui.bots.route-chat') },
                  ...route.tasks.map((w) => ({ value: w.id, label: w.name })),
                ]}
              />
            )}
            {bot.enabled && route.routing && (
              <button
                type="button"
                className={styles.composerChip}
                aria-keyshortcuts="Control+Shift+Enter Meta+Shift+Enter"
                disabled={sending || busy}
                onClick={() => onRunQuick()}
                data-testid="bot-quick-run"
              >
                <Icon icon={IconPlayerPlay} size={13} />
                <span>{t('ui.bots.quick-run')}</span>
              </button>
            )}
            {bot.enabled &&
              route.routing &&
              !isEmpty &&
              !hasExamplePreview &&
              route.mode !== 'chat' && (
                <button
                  type="button"
                  className={styles.composerChip}
                  disabled={sending || busy}
                  onClick={onShowExample}
                >
                  <Icon icon={IconSparkles} size={13} />
                  <span>{t('ui.bots.chat-show-example')}</span>
                </button>
              )}
            {bot.enabled && onAddWorkflow && (
              <button
                type="button"
                className={styles.composerChip}
                disabled={sending || busy}
                onClick={onAddWorkflow}
              >
                <Icon icon={IconPlus} size={13} />
                <span>{t('ui.bots.route-add')}</span>
              </button>
            )}
          </div>
          <div className={styles.composerRight}>
            {(onToggleDetails || onOpenSettings) && (
              <Tooltip content={t('ui.bots.bot-settings')} placement="top">
                <button
                  type="button"
                  className={styles.composerIconBtn}
                  aria-label={t('ui.bots.bot-settings')}
                  aria-expanded={detailsOpen}
                  data-active={detailsOpen || undefined}
                  data-testid="bot-details-toggle"
                  onClick={onToggleDetails ?? onOpenSettings}
                >
                  <Icon icon={IconAdjustmentsHorizontal} size={16} />
                  {dirty && <span className={styles.composerDirtyDot} aria-hidden="true" />}
                </button>
              </Tooltip>
            )}
            {showStop ? (
              <Tooltip content={t('ui.bots.cancel-run')} placement="top">
                <button
                  type="button"
                  className={styles.sendBtn}
                  aria-label={t('ui.bots.cancel-run')}
                  onClick={() => onCancelActiveRun?.(singleActiveRunId!)}
                  data-testid="bot-composer-stop"
                >
                  <Icon icon={IconSquare} size={14} />
                </button>
              </Tooltip>
            ) : canSteer && canSubmit ? (
              <>
                <Tooltip content={t('ui.usage-tools.queue')} placement="top">
                  <button
                    type="button"
                    className={styles.composerIconBtn}
                    aria-label={t('ui.usage-tools.queue')}
                    disabled={!bot.enabled || busy}
                    onClick={onQueue ?? onSend}
                    data-testid="bot-chat-queue"
                  >
                    <Icon icon={IconListTree} size={16} />
                  </button>
                </Tooltip>
                <Tooltip content={t('ui.usage-tools.insert-into-this-run')} placement="top">
                  <button
                    type="button"
                    className={styles.sendBtn}
                    aria-label={t('ui.usage-tools.insert-into-this-run')}
                    disabled={!bot.enabled || busy}
                    onClick={onInsert ?? onSend}
                    data-testid="bot-chat-insert"
                  >
                    <Icon icon={IconCornerDownRight} size={16} />
                  </button>
                </Tooltip>
                {singleActiveRunId && onCancelActiveRun && (
                  <Tooltip content={t('ui.bots.cancel-run')} placement="top">
                    <button
                      type="button"
                      className={styles.composerIconBtn}
                      aria-label={t('ui.bots.cancel-run')}
                      onClick={() => onCancelActiveRun(singleActiveRunId)}
                      data-testid="bot-composer-stop"
                    >
                      <Icon icon={IconSquare} size={14} />
                    </button>
                  </Tooltip>
                )}
              </>
            ) : (
              <Tooltip
                content={
                  route.selected
                    ? t('ui.bots.route-run', route.selected.name)
                    : t('ui.knowledge-local.send')
                }
                placement="top"
              >
                <button
                  type="button"
                  className={styles.sendBtn}
                  aria-label={
                    route.selected
                      ? t('ui.bots.route-run', route.selected.name)
                      : t('ui.knowledge-local.send')
                  }
                  disabled={!bot.enabled || !canSubmit || busy}
                  onClick={onSend}
                  data-testid="bot-chat-send"
                >
                  <Icon icon={route.selected ? IconPlayerPlay : IconArrowUp} size={16} />
                </button>
              </Tooltip>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
