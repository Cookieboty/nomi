import { t as tr, Icon } from '@nomi-ai/ui';
import {
  IconArrowUp as ArrowUp,
  IconCornerDownRight as CornerDownRight,
  IconBook2 as BookOpen,
  IconLayoutBoard as LayoutBoard,
  IconPhoto as Photo,
  IconPlaylistAdd as ListPlus,
  IconSquare as Square,
  IconX as X,
} from '@tabler/icons-react';
import React from 'react';

import {
  getNextDelegateMeta,
  isPresetPin,
  type NextDelegateMeta,
  type NextDelegatePin,
} from '../../services/delegateClient';
import { deliveryTargetLabelKey, type DeliveryTarget } from '../../services/deliveryTarget';
import type { HarnessTabMeta } from '../../services/harnessClient';
import type { ConvMessage } from '../../types/conversation';
import { ENDPOINT_NAME } from '../../utils/endpointBadge';
import { EndpointControls } from '../EndpointControls';
import { ContextUsageBar } from '../SessionWorkspace/ContextUsageBar';
import { VoiceButtons, type ChatVoice } from '../VoiceInput';

import styles from './index.module.css';
import { PlusMenu } from './PlusMenu';
import type { SlashCommandItem } from './slashCommands';
import { SwarmComposerChip } from './SwarmComposerChip';

interface ComposerBarProps {
  commands: SlashCommandItem[];
  menuOpen: boolean;
  onMenuOpenChange: (open: boolean) => void;
  fileInputRef: React.RefObject<HTMLInputElement | null>;
  fileInputId: string;
  onFiles: (files: File[]) => boolean;
  onDelegate: (target: NextDelegatePin | null, meta?: NextDelegateMeta) => void;
  kbMode: boolean;
  kbAvailable: boolean;
  toggleKb: () => void;
  deliveryTarget?: DeliveryTarget | null;
  onClearDeliveryTarget?: () => void;
  nextDelegate: NextDelegatePin | null;
  onClearDelegate: () => void;
  showTopologyToggle?: boolean;
  swarmActive?: boolean;
  onSelectSwarm?: (enabled: boolean) => void;
  joinable?: boolean;
  joinableRolePrompt?: string;
  onToggleJoinable?: () => void;
  onEditJoinableRole?: () => void;
  compact: boolean;
  modelControl?: React.ReactNode;
  endpointTab?: HarnessTabMeta | null;
  cv: ChatVoice;
  disabled: boolean;
  contextMessages?: readonly ConvMessage[];
  contextModel?: string | null;
  canStop: boolean;
  stopFn?: () => void;
  onSend: () => void;
  sendDisabled: boolean;
  queueActive: boolean;
  busy: boolean;
  /** 运行中能不能插入（capabilities.steer）：不能时发送键只做「排队」，不说「插入」 */
  canSteer?: boolean;
  /** 显式的「插入本轮」动作（与「排队」并排，图标与可访问名一致） */
  onInsert?: () => void;
  /** 运行中发送键的「排队」动作（列表按钮，与 Ctrl/⌘+Enter 同义；不传时退回 onSend） */
  onQueue?: () => void;
  /** 运行中发送键能否真的进队列（CLI 标签没有待发列表时不进：直接派发） */
  queueUpCanQueue?: boolean;
}

/** 输入框底部工具行：左边 ＋ / 知识库 / 委派 chip / 权限模式，右边模型、语音、上下文环、发送 / 停止 */
const ComposerBarImpl: React.FC<ComposerBarProps> = ({
  commands,
  menuOpen,
  onMenuOpenChange,
  fileInputRef,
  fileInputId,
  onFiles,
  onDelegate,
  kbMode,
  kbAvailable,
  toggleKb,
  deliveryTarget,
  onClearDeliveryTarget,
  nextDelegate,
  onClearDelegate,
  showTopologyToggle = false,
  swarmActive = false,
  onSelectSwarm,
  joinable = false,
  joinableRolePrompt,
  onToggleJoinable,
  onEditJoinableRole,
  compact,
  modelControl,
  endpointTab,
  cv,
  disabled,
  contextMessages,
  contextModel,
  canStop,
  stopFn,
  onSend,
  sendDisabled,
  queueActive,
  busy,
  canSteer = false,
  onInsert,
  onQueue,
  queueUpCanQueue = true,
}) => (
  <div className={styles.composerBar} data-testid="composer-bar">
    <div className={styles.composerLeft} data-zone="left">
      <PlusMenu
        open={menuOpen}
        onOpenChange={onMenuOpenChange}
        items={commands.filter((c) => c.menu)}
        fileInputRef={fileInputRef}
        fileInputId={fileInputId}
        onFiles={onFiles}
        onDelegate={onDelegate}
      />
      {kbMode && kbAvailable && (
        <button type="button" className={styles.chip} onClick={toggleKb} data-testid="kb-mode-chip">
          <Icon icon={BookOpen} size={14} />
          {tr('ui.foundation.knowledge-base')}
        </button>
      )}
      {deliveryTarget &&
        onClearDeliveryTarget &&
        (() => {
          const label = tr(deliveryTargetLabelKey(deliveryTarget));
          return (
            <button
              type="button"
              className={styles.chip}
              onClick={onClearDeliveryTarget}
              aria-label={tr('ui.media.deliver-cancel', label)}
              data-testid={`delivery-target-chip-${deliveryTarget}`}
            >
              <Icon icon={deliveryTarget === 'canvas' ? LayoutBoard : Photo} size={14} />
              <span className={styles.chipText}>{label}</span>
              <Icon icon={X} size={12} />
            </button>
          );
        })()}
      {nextDelegate &&
        (() => {
          const delegateLabel = isPresetPin(nextDelegate)
            ? (getNextDelegateMeta(nextDelegate)?.label ?? nextDelegate.slice('preset:'.length))
            : tr(ENDPOINT_NAME[nextDelegate]);
          return (
            <button
              type="button"
              className={styles.chip}
              onClick={onClearDelegate}
              aria-label={tr('ui.session-workspace.cancel-next-request-goes-to', delegateLabel)}
              data-testid="next-delegate-chip"
            >
              <span className={styles.chipText} title={delegateLabel}>
                {tr('ui.session-workspace.to', delegateLabel)}
              </span>
              <Icon icon={X} size={12} />
            </button>
          );
        })()}
      {/* Codex 式：左边是 +、权限模式与编排/蜂群双态开关，模型放到右边、挨着语音与发送 */}
      {!compact && !modelControl && (
        <div className={styles.modelStatus}>
          <EndpointControls part="mode" tab={endpointTab} />
          {showTopologyToggle && onSelectSwarm && (
            <SwarmComposerChip
              active={swarmActive}
              muted={!!nextDelegate}
              onSelectMode={onSelectSwarm}
              joinable={joinable}
              joinableRolePrompt={joinableRolePrompt}
              onToggleJoinable={onToggleJoinable}
              onEditJoinableRole={onEditJoinableRole}
            />
          )}
        </div>
      )}
    </div>
    <div className={styles.composerRight} data-zone="right">
      <div className={styles.modelStatus} data-testid="composer-model">
        {modelControl ?? <EndpointControls part="model" tab={endpointTab} />}
      </div>
      {compact && !modelControl && (
        <>
          <EndpointControls part="mode" tab={endpointTab} />
          {showTopologyToggle && onSelectSwarm && (
            <SwarmComposerChip
              active={swarmActive}
              muted={!!nextDelegate}
              onSelectMode={onSelectSwarm}
              joinable={joinable}
              joinableRolePrompt={joinableRolePrompt}
              onToggleJoinable={onToggleJoinable}
              onEditJoinableRole={onEditJoinableRole}
            />
          )}
        </>
      )}
      {!compact && <VoiceButtons cv={cv} disabled={disabled} />}
      {!compact ? (
        <ContextUsageBar messages={contextMessages ?? []} model={contextModel} tab={endpointTab} />
      ) : null}
      {canStop ? (
        <>
          {queueActive && canSteer && onInsert && (
            <button
              type="button"
              onClick={onInsert}
              disabled={sendDisabled}
              className={styles.sendButton}
              aria-label={tr('ui.usage-tools.insert-into-this-run')}
              data-testid="insert-button"
            >
              <Icon icon={CornerDownRight} size={18} />
            </button>
          )}
          <button
            type="button"
            onClick={stopFn}
            className={styles.sendButton}
            aria-label={tr('ui.usage-tools.stop-generating')}
            data-testid="stop-button"
          >
            <Icon icon={Square} size={16} />
          </button>
        </>
      ) : (
        <button
          onClick={queueActive && onQueue && queueUpCanQueue ? onQueue : onSend}
          disabled={sendDisabled}
          className={styles.sendButton}
          aria-label={queueActive ? tr('ui.usage-tools.queue') : tr('ui.knowledge-local.send')}
          data-testid={queueActive ? 'queue-button' : 'send-button'}
        >
          {queueActive ? (
            <Icon icon={ListPlus} size={18} />
          ) : busy ? (
            <div className={styles.loadingSpinner} />
          ) : (
            <Icon icon={ArrowUp} size={18} />
          )}
        </button>
      )}
    </div>
  </div>
);

export const ComposerBar = React.memo(ComposerBarImpl);
