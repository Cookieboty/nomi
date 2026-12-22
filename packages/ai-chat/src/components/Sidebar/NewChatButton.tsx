import { Icon } from '@nomi-ai/ui';
import React, { useCallback, useState } from 'react';

import { useNewChatMenuPrefs } from '../../hooks/useNewChatMenuPrefs';
import { useDelegatePresets, type RunnerPreset } from '../../services/delegateClient';
import { useGatewayState } from '../../services/nomiModel';
import { CONVERSATION_BACKENDS, type ConversationBackend } from '../../types/chat';
import { NewChatMenu } from '../NewChatMenu';

import { AnchoredPopover } from './AnchoredPopover';
import { SIDEBAR_ICONS } from './icons';
import styles from './index.module.css';

interface NewChatButtonProps {
  label: string;
  onClick: () => void;
  /** 有下拉菜单（开发模式「全部」视图）时才带 aria-haspopup / aria-expanded */
  hasMenu: boolean;
  menuOpen: boolean;
  menuP: { value: boolean | null; closing: boolean };
  menuRef: React.RefObject<HTMLSpanElement | null>;
  newBtnRef: React.RefObject<HTMLButtonElement | null>;
  newPopRef: React.RefObject<HTMLDivElement | null>;
  bins: Record<string, string | null>;
  project: React.ComponentProps<typeof NewChatMenu>['project'];
  onPick: (backend: ConversationBackend) => void;
  onPickPreset?: (preset: RunnerPreset) => void;
  /** 菜单里的「导入会话」：交给侧栏统一处理（CLI 归档要接同端点标签） */
  onImportArchive?: (projectId?: string | null) => void;
}

/** 对话分区的「新建会话」和后端选择菜单 */
export const NewChatButton: React.FC<NewChatButtonProps> = ({
  label,
  onClick,
  hasMenu,
  menuOpen,
  menuP,
  menuRef,
  newBtnRef,
  newPopRef,
  bins,
  project,
  onPick,
  onPickPreset,
  onImportArchive,
}) => {
  const [buttonElement, setButtonElement] = useState<HTMLButtonElement | null>(null);
  const setButtonRef = useCallback(
    (node: HTMLButtonElement | null) => {
      newBtnRef.current = node;
      setButtonElement(node);
    },
    [newBtnRef],
  );
  const presets = useDelegatePresets(!!menuP.value);
  const gateway = useGatewayState();
  const menuPrefs = useNewChatMenuPrefs();
  return (
    <span className={styles.newWrap} ref={menuRef}>
      <button
        ref={setButtonRef}
        type="button"
        className={styles.headBtn}
        onClick={onClick}
        aria-label={label}
        aria-haspopup={hasMenu ? 'menu' : undefined}
        aria-expanded={hasMenu ? menuOpen : undefined}
        data-testid="new-chat"
      >
        <Icon icon={SIDEBAR_ICONS.newChat} size={16} />
      </button>
      {menuP.value && (
        <AnchoredPopover anchor={buttonElement} popRef={newPopRef}>
          <NewChatMenu
            closing={menuP.closing}
            className={styles.newMenu}
            backends={CONVERSATION_BACKENDS}
            bins={bins}
            strictBins
            project={project}
            onPick={onPick}
            presets={presets}
            gateway={gateway}
            onPickPreset={onPickPreset}
            onImportArchive={onImportArchive}
            customization={menuPrefs}
          />
        </AnchoredPopover>
      )}
    </span>
  );
};
