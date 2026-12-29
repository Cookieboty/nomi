import { Icon, t } from '@nomi-ai/ui';
import {
  IconAdjustmentsHorizontal,
  IconHistory,
  IconPlayerStop,
  IconPlus,
} from '@tabler/icons-react';
import React, { useState } from 'react';

import { BotAvatar } from '../Bots/BotAvatar';
import { deriveSidebarBotAvatarState } from '../Bots/botAvatarExpression';
import type { SidebarBotItem } from '../Bots/botDefaults';
import { BotActionPopoverMenu } from '../Bots/BotTitleMenu';

import sidebar from './index.module.css';
import { SectionHeader } from './SectionHeader';
import styles from './SidebarBots.module.css';

function resolveBotSubtitle(bot: SidebarBotItem): {
  text: string;
  tone?: 'running' | 'pending';
} {
  if (bot.queuedOnly) return { text: String(t('ui.mascot-theme.queued')), tone: 'running' };
  if (bot.running) {
    return { text: String(t('ui.bots.chat-running')), tone: 'running' };
  }
  if (bot.pendingCount > 0) {
    return { text: String(t('ui.bots.run-status-waiting')), tone: 'pending' };
  }
  const preview = bot.preview?.trim();
  if (preview) {
    return { text: preview };
  }
  const description = bot.description?.trim();
  if (description) {
    return { text: description };
  }
  return { text: String(t('ui.bots.chat-preview-empty')) };
}

export function SidebarBots({
  items,
  activeId,
  onOpenChat,
  onOpenWorkflow,
  onOpenSettings,
  onOpenRuns,
  onStopRun,
  onCreate,
}: {
  items: readonly SidebarBotItem[];
  activeId?: string | null;
  onOpenChat?: (id: string) => void;
  onOpenWorkflow?: (id: string) => void;
  onOpenSettings?: (id: string) => void;
  onOpenRuns?: (id: string) => void;
  onStopRun?: (botId: string, runId?: string) => void;
  onCreate: () => void;
}) {
  const [expanded, setExpanded] = useState(true);
  const [ctxMenu, setCtxMenu] = useState<{
    bot: SidebarBotItem;
    x: number;
    y: number;
    canStop: boolean;
    activeRunId?: string;
  } | null>(null);
  const enabledBots = items.filter((bot) => bot.enabled);
  const empty = enabledBots.length === 0;
  const createLabel = t('ui.bots.sidebar-new-bot');
  const totalPending = enabledBots.reduce(
    (sum, bot) => sum + (bot.pendingCount > 0 ? bot.pendingCount : 0),
    0,
  );
  const runningCount = enabledBots.filter((bot) => bot.running).length;

  const headerMeta =
    enabledBots.length > 0 ? (
      <>
        <span className={styles.secCount} data-testid="sidebar-bots-count">
          {enabledBots.length}
        </span>
        {!expanded && totalPending > 0 && (
          <span
            className={styles.secPendingBadge}
            aria-label={t('ui.bots.run-status-waiting')}
            data-testid="sidebar-bots-collapsed-pending"
          >
            {totalPending}
          </span>
        )}
        {!expanded && totalPending === 0 && runningCount > 0 && (
          <span
            className={styles.secRunningDot}
            role="status"
            aria-label={t('ui.chat-settings.in-progress')}
            data-testid="sidebar-bots-collapsed-running"
          />
        )}
      </>
    ) : undefined;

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
        meta={headerMeta}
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
          {enabledBots.map((bot) => {
            const isActive = activeId === bot.id;
            const activeRunId = bot.running && bot.activeRunId ? bot.activeRunId : undefined;
            const canStop = Boolean((activeRunId || bot.multipleRuns) && onStopRun);
            const hasActions = Boolean(onOpenWorkflow || canStop);
            const subtitle = resolveBotSubtitle(bot);
            const fallbackAvatar =
              bot.mood === undefined || bot.expression === undefined
                ? deriveSidebarBotAvatarState({
                    botId: bot.id,
                    enabled: bot.enabled,
                    pendingCount: bot.pendingCount,
                    running: Boolean(bot.running),
                    preview: bot.preview,
                  })
                : null;
            const avatarMood = bot.mood ?? fallbackAvatar?.mood;
            const avatarExpression =
              bot.expression !== undefined ? bot.expression : fallbackAvatar?.expression;

            return (
              <div
                key={bot.id}
                className={styles.botItem}
                data-active={isActive || undefined}
                data-running={bot.running || undefined}
                data-has-actions={hasActions || undefined}
              >
                <button
                  type="button"
                  className={styles.botRow}
                  aria-current={isActive ? 'page' : undefined}
                  data-running={bot.running || undefined}
                  onClick={() => onOpenChat?.(bot.id)}
                  onContextMenu={(e) => {
                    if (!onOpenSettings && !onOpenWorkflow && !onOpenRuns && !canStop) return;
                    e.preventDefault();
                    setCtxMenu({ bot, x: e.clientX, y: e.clientY, canStop, activeRunId });
                  }}
                  data-testid={`sidebar-bot-item-${bot.id}`}
                >
                  <span className={styles.avatarWrap} aria-hidden="true">
                    <BotAvatar
                      seed={bot.id}
                      icon={bot.icon}
                      size="sm"
                      badge="none"
                      pointerFollow
                      pointerRangePx={220}
                      mood={avatarMood}
                      expression={avatarExpression}
                    />
                  </span>
                  <span className={styles.botContent}>
                    <span className={styles.botTop}>
                      <span className={styles.botRowName} title={bot.name}>
                        {bot.name}
                      </span>
                      {(bot.running || bot.pendingCount > 0) && (
                        <span className={styles.botStatus}>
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
                          {bot.pendingCount > 0 && (
                            <span
                              className={styles.badge}
                              data-testid={`sidebar-bot-pending-${bot.id}`}
                            >
                              {bot.pendingCount}
                            </span>
                          )}
                        </span>
                      )}
                    </span>
                    <span
                      className={styles.botRowSub}
                      data-tone={subtitle.tone}
                      title={subtitle.text}
                    >
                      {subtitle.text}
                    </span>
                  </span>
                </button>
                {hasActions && (
                  <div className={styles.rowActions} data-testid={`sidebar-bot-actions-${bot.id}`}>
                    {canStop && (
                      <button
                        type="button"
                        className={
                          bot.multipleRuns
                            ? styles.rowActionBtn
                            : `${styles.rowActionBtn} ${styles.rowActionDanger}`
                        }
                        aria-label={t(
                          bot.multipleRuns ? 'ui.bots.choose-run' : 'ui.bots.cancel-run',
                        )}
                        onClick={() => onStopRun?.(bot.id, activeRunId)}
                        data-testid={`sidebar-bot-stop-${bot.id}`}
                      >
                        <Icon icon={bot.multipleRuns ? IconHistory : IconPlayerStop} size={14} />
                      </button>
                    )}
                    {onOpenWorkflow && (
                      <button
                        type="button"
                        className={styles.rowActionBtn}
                        aria-label={t('ui.bots.open-studio')}
                        onClick={() => onOpenWorkflow(bot.id)}
                        data-testid={`sidebar-bot-workflow-${bot.id}`}
                      >
                        <Icon icon={IconAdjustmentsHorizontal} size={14} />
                      </button>
                    )}
                  </div>
                )}
              </div>
            );
          })}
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
      {ctxMenu && (
        <BotActionPopoverMenu
          x={ctxMenu.x}
          y={ctxMenu.y}
          testId="sidebar-bot-context-menu"
          onDismiss={() => setCtxMenu(null)}
          onOpenSettings={onOpenSettings ? () => onOpenSettings(ctxMenu.bot.id) : undefined}
          onOpenDag={onOpenWorkflow ? () => onOpenWorkflow(ctxMenu.bot.id) : undefined}
          onOpenRuns={onOpenRuns ? () => onOpenRuns(ctxMenu.bot.id) : undefined}
          onStopRun={
            ctxMenu.canStop && onStopRun
              ? () => onStopRun(ctxMenu.bot.id, ctxMenu.activeRunId)
              : undefined
          }
          stopLabel={ctxMenu.bot.multipleRuns ? t('ui.bots.choose-run') : t('ui.bots.cancel-run')}
        />
      )}
    </section>
  );
}
