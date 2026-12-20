import { Icon, t } from '@nomi-ai/ui';
import { IconPlus } from '@tabler/icons-react';
import React, { useState } from 'react';

import { BotAvatar } from '../Bots/BotAvatar';
import type { SidebarBotItem } from '../Bots/botDefaults';

import sidebar from './index.module.css';
import { SectionHeader } from './SectionHeader';
import styles from './SidebarBots.module.css';

export function SidebarBots({
  items,
  activeId,
  onOpenChat,
  onCreate,
}: {
  items: readonly SidebarBotItem[];
  activeId?: string | null;
  onOpenChat?: (id: string) => void;
  onCreate: () => void;
}) {
  const [expanded, setExpanded] = useState(true);
  const enabledBots = items.filter((bot) => bot.enabled);
  const empty = enabledBots.length === 0;
  const createLabel = t('ui.bots.sidebar-new-bot');

  return (
    <section
      className={styles.section}
      aria-label={t('ui.bots.quick-nav-bots')}
      data-testid="sidebar-bots-section"
    >
      <SectionHeader
        label={t('ui.bots.quick-nav-bots')}
        open={expanded}
        onToggle={() => setExpanded(!expanded)}
        testId="sidebar-bots-toggle"
        showActions
        actions={
          (!expanded || !empty) && (
            <button
              type="button"
              className={sidebar.headBtn}
              aria-label={createLabel}
              onClick={onCreate}
              data-testid="sidebar-quick-bots-new"
            >
              <Icon icon={IconPlus} size={16} />
            </button>
          )
        }
      />
      {expanded && (
        <div className={styles.botsGroup} data-testid="sidebar-bots-list">
          {enabledBots.map((bot) => (
            <button
              key={bot.id}
              type="button"
              className={styles.botRow}
              aria-current={activeId === bot.id ? 'page' : undefined}
              data-running={bot.running || undefined}
              onClick={() => onOpenChat?.(bot.id)}
              data-testid={`sidebar-bot-item-${bot.id}`}
            >
              <BotAvatar
                seed={bot.id}
                icon={bot.icon}
                size="xs"
                badge={bot.running ? 'running' : bot.pendingCount > 0 ? 'pending' : 'none'}
              />
              <span className={styles.botRowName} title={bot.name}>
                {bot.name}
              </span>
              {bot.running && (
                <span
                  className={styles.liveBadge}
                  role="status"
                  aria-label={t('ui.chat-settings.in-progress')}
                  data-testid={`sidebar-bot-running-${bot.id}`}
                >
                  <span className={styles.liveSpinner} aria-hidden="true" />
                </span>
              )}
              {bot.pendingCount > 0 && <span className={styles.badge}>{bot.pendingCount}</span>}
            </button>
          ))}
          {empty && (
            <button
              type="button"
              className={styles.emptyAction}
              onClick={onCreate}
              data-testid="sidebar-quick-bots-new"
            >
              <Icon icon={IconPlus} size={16} />
              <span>{createLabel}</span>
            </button>
          )}
        </div>
      )}
    </section>
  );
}
