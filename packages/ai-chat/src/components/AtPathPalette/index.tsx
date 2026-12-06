/**
 * Workspace path & peer chat picker for composer `@` mentions.
 * Keyboard (↑↓ Enter Tab Esc) is handled by MessageInput and search input; supports inline search, scope filtering, and aligned workspace folder badges.
 */
import { t } from '@nomi-ai/ui';
import {
  IconBinaryTree2 as SwarmIcon,
  IconFileText as FileIcon,
  IconFolder as FolderIcon,
  IconMessageCircle as ChatIcon,
  IconSearch as SearchIcon,
  IconX as ClearIcon,
} from '@tabler/icons-react';
import React, { useEffect, useRef } from 'react';

import type { AtPathOption, AtPathScope } from '../../slash/atPathComplete';

import styles from './index.module.css';
import {
  AT_PATH_EMPTY_KEY,
  AT_PATH_KIND_DIR_KEY,
  AT_PATH_KIND_FILE_KEY,
  AT_PATH_KIND_NOMI_KEY,
  AT_PATH_MENU_KEY,
  AT_PEER_CLEAR_SEARCH_KEY,
  AT_PEER_JOINABLE_KEY,
  AT_PEER_NO_FOLDER_KEY,
  AT_PEER_SCOPE_ALL_KEY,
  AT_PEER_SCOPE_CHATS_KEY,
  AT_PEER_SCOPE_SAME_DIR_KEY,
  AT_PEER_SEARCH_PLACEHOLDER_KEY,
} from './keys';

export interface AtPathPaletteProps {
  options: readonly AtPathOption[];
  active: number;
  onPick: (o: AtPathOption) => void;
  onHover: (i: number) => void;
  searchQuery?: string;
  onSearchChange?: (q: string) => void;
  scope?: AtPathScope;
  onScopeChange?: (s: AtPathScope) => void;
  hasPeers?: boolean;
  hasSameDirPeers?: boolean;
  hasFiles?: boolean;
  onSearchKeyDown?: (e: React.KeyboardEvent<HTMLInputElement>) => void;
}

function visiblePath(option: AtPathOption): string {
  if (option.kind === 'nomi') return option.display ?? option.label;
  const p = (option.display ?? option.path).replace(/\\/g, '/');
  if (option.kind === 'dir' && !p.endsWith('/')) return `${p}/`;
  return p;
}

export const AtPathPalette: React.FC<AtPathPaletteProps> = ({
  options,
  active,
  onPick,
  onHover,
  searchQuery = '',
  onSearchChange,
  scope = 'all',
  onScopeChange,
  hasPeers = false,
  hasSameDirPeers = false,
  hasFiles = false,
  onSearchKeyDown,
}) => {
  const activeRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    activeRef.current?.scrollIntoView?.({ block: 'nearest' });
  }, [active, options]);

  const showScopes = Boolean(onScopeChange && hasPeers && (hasSameDirPeers || hasFiles));
  const header = onSearchChange ? (
    <div className={styles.header}>
      <div className={styles.searchRow}>
        <span className={styles.iconSlot} aria-hidden="true">
          <SearchIcon size={14} />
        </span>
        <input
          type="text"
          className={styles.searchInput}
          data-testid="at-path-search"
          value={searchQuery}
          onChange={(e) => onSearchChange(e.target.value)}
          onKeyDown={onSearchKeyDown}
          placeholder={t(AT_PEER_SEARCH_PLACEHOLDER_KEY)}
          aria-label={t(AT_PEER_SEARCH_PLACEHOLDER_KEY)}
        />
        {searchQuery && (
          <button
            type="button"
            className={styles.clearBtn}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => onSearchChange('')}
            aria-label={t(AT_PEER_CLEAR_SEARCH_KEY)}
            data-testid="at-path-search-clear"
          >
            <ClearIcon size={12} />
          </button>
        )}
      </div>
      {showScopes && onScopeChange && (
        <div className={styles.scopes} role="tablist" aria-label={t(AT_PATH_MENU_KEY)}>
          <button
            type="button"
            role="tab"
            aria-selected={scope === 'all'}
            className={`${styles.scopeBtn} ${scope === 'all' ? styles.scopeOn : ''}`}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => onScopeChange('all')}
            data-testid="at-scope-all"
          >
            {t(AT_PEER_SCOPE_ALL_KEY)}
          </button>
          {hasSameDirPeers && (
            <button
              type="button"
              role="tab"
              aria-selected={scope === 'same_dir'}
              className={`${styles.scopeBtn} ${scope === 'same_dir' ? styles.scopeOn : ''}`}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onScopeChange('same_dir')}
              data-testid="at-scope-same-dir"
            >
              {t(AT_PEER_SCOPE_SAME_DIR_KEY)}
            </button>
          )}
          {hasFiles && (
            <button
              type="button"
              role="tab"
              aria-selected={scope === 'chats'}
              className={`${styles.scopeBtn} ${scope === 'chats' ? styles.scopeOn : ''}`}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onScopeChange('chats')}
              data-testid="at-scope-chats"
            >
              {t(AT_PEER_SCOPE_CHATS_KEY)}
            </button>
          )}
        </div>
      )}
    </div>
  ) : null;

  return (
    <div
      className={styles.menu}
      role="menu"
      data-testid="at-path-menu"
      aria-label={t(AT_PATH_MENU_KEY)}
    >
      {header}
      {!options.length ? (
        <div className={styles.empty} data-testid="at-path-empty">
          {t(AT_PATH_EMPTY_KEY)}
        </div>
      ) : (
        <div className={styles.list}>
          {options.map((o, i) => {
            const on = i === active;
            return (
              <button
                key={`${o.kind}:${o.path}`}
                ref={on ? activeRef : undefined}
                type="button"
                role="menuitem"
                className={`${styles.item} ${on ? styles.on : ''}`}
                data-testid="at-path-item"
                data-kind={o.kind}
                aria-current={on ? 'true' : undefined}
                onMouseDown={(e) => e.preventDefault()}
                onMouseMove={() => !on && onHover(i)}
                onClick={() => onPick(o)}
              >
                <span
                  className={`${styles.iconSlot} ${o.joinable ? styles.iconJoinable : ''}`}
                  aria-hidden="true"
                >
                  {o.kind === 'nomi' ? (
                    o.joinable ? (
                      <SwarmIcon size={14} />
                    ) : (
                      <ChatIcon size={14} />
                    )
                  ) : o.kind === 'dir' ? (
                    <FolderIcon size={14} />
                  ) : (
                    <FileIcon size={14} />
                  )}
                </span>
                {o.kind === 'nomi' ? (
                  <>
                    <span className={styles.chatMain}>
                      <span className={styles.chatName}>{visiblePath(o)}</span>
                      {o.rolePrompt && (
                        <span className={styles.roleHint} data-testid="at-peer-role-hint">
                          {o.rolePrompt}
                        </span>
                      )}
                    </span>
                    <span className={styles.metaRight}>
                      {o.joinable && (
                        <span className={styles.joinableTag}>{t(AT_PEER_JOINABLE_KEY)}</span>
                      )}
                      <span
                        className={`${styles.folderBadge} ${o.sameWorkspace ? styles.folderSame : styles.folderMuted}`}
                        data-testid="at-peer-folder"
                      >
                        {o.folderName ? (
                          <>
                            <FolderIcon
                              size={11}
                              className={styles.folderIcon}
                              aria-hidden="true"
                            />
                            <span
                              className={styles.folderText}
                              title={o.folderPath ?? o.folderName}
                            >
                              {o.folderName}
                            </span>
                          </>
                        ) : (
                          <span className={styles.folderText}>{t(AT_PEER_NO_FOLDER_KEY)}</span>
                        )}
                      </span>
                      <span className={styles.kind}>{t(AT_PATH_KIND_NOMI_KEY)}</span>
                    </span>
                  </>
                ) : (
                  <>
                    <span className={styles.name}>{visiblePath(o)}</span>
                    <span className={styles.metaRight}>
                      <span className={styles.kind}>
                        {o.kind === 'dir' ? t(AT_PATH_KIND_DIR_KEY) : t(AT_PATH_KIND_FILE_KEY)}
                      </span>
                    </span>
                  </>
                )}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
};
