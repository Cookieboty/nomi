import { Badge, Button, EmptyState, Icon, Switch, Tabs, t, useLocale } from '@nomi-ai/ui';
import {
  IconArrowLeft,
  IconGitFork,
  IconLayoutGrid,
  IconMessageCircle,
  IconPlayerPlay,
  IconPlus,
  IconRobot,
  IconSearch,
} from '@tabler/icons-react';
import React, { useMemo, useState } from 'react';

import { BotAvatar } from './BotAvatar';
import { readBotPreview } from './botDefaults';
import styles from './Bots.module.css';
import { BotsGlobalViews } from './BotsGlobalViews';
import type { BotsDataController } from './useBotsData';

export type HubTab = 'bots' | 'inbox' | 'blackboards' | 'connectors';
type BotStatusFilter = 'all' | 'enabled' | 'disabled';

interface BotsHubViewProps {
  hubTab: HubTab;
  onSelectHubTab: (tab: HubTab) => void;
  data: BotsDataController;
  effectiveBoardId: string;
  selectedBoardId: string;
  hasController: boolean;
  busy: boolean;
  onSelectBoardId: (id: string) => void;
  onBack?: () => void;
  onCreateBlankBot: () => void;
  onOpenTemplates: () => void;
  onOpenBotChat: (botId: string) => void;
  onOpenBotStudio: (botId: string) => void;
  onTestRunBot: (botId: string) => void;
  onToggleBotEnabled: (botId: string, enabled: boolean) => void;
  onInstantiateTemplate: (templateId: string) => Promise<void>;
}

export const BotsHubView: React.FC<BotsHubViewProps> = ({
  hubTab,
  onSelectHubTab,
  data,
  effectiveBoardId,
  selectedBoardId,
  hasController,
  busy,
  onSelectBoardId,
  onBack,
  onCreateBlankBot,
  onOpenTemplates,
  onOpenBotChat,
  onOpenBotStudio,
  onTestRunBot,
  onToggleBotEnabled,
  onInstantiateTemplate,
}) => {
  useLocale();
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState<BotStatusFilter>('all');

  const pendingByBot = useMemo(() => {
    const map = new Map<string, number>();
    for (const item of data.inbox) {
      map.set(item.botId, (map.get(item.botId) ?? 0) + 1);
    }
    return map;
  }, [data.inbox]);

  const dlqByBot = useMemo(() => {
    const map = new Map<string, number>();
    for (const item of data.dlq) {
      map.set(item.botId, (map.get(item.botId) ?? 0) + 1);
    }
    return map;
  }, [data.dlq]);

  const counts = useMemo(() => {
    let enabled = 0;
    let disabled = 0;
    for (const b of data.bots) {
      if (b.enabled) enabled++;
      else disabled++;
    }
    return { all: data.bots.length, enabled, disabled };
  }, [data.bots]);

  const visibleBots = useMemo(() => {
    const q = query.trim().toLowerCase();
    return data.bots.filter((b) => {
      if (statusFilter === 'enabled' && !b.enabled) return false;
      if (statusFilter === 'disabled' && b.enabled) return false;
      if (!q) return true;
      return (
        b.name.toLowerCase().includes(q) ||
        (b.description ?? '').toLowerCase().includes(q) ||
        b.triggers.some((tr) => tr.kind.toLowerCase().includes(q))
      );
    });
  }, [data.bots, query, statusFilter]);

  return (
    <div className={styles.hubPage} data-testid="bots-hub">
      <header className={styles.hubHead}>
        <div className={styles.headIcon} aria-hidden="true">
          <Icon icon={IconRobot} size={20} />
        </div>
        <div className={styles.headText}>
          <h1 className={styles.headTitle}>{t('ui.bots.nav-title')}</h1>
          <span className={styles.headSubtitle}>{t('ui.bots.hub-subtitle')}</span>
        </div>
        <span className={styles.headSpacer} />
        {onBack && (
          <Button size="sm" variant="ghost" onClick={onBack}>
            <Icon icon={IconArrowLeft} size={14} />
            {t('ui.bots.back-to-chat')}
          </Button>
        )}
        <Button size="sm" variant="secondary" onClick={onOpenTemplates}>
          <Icon icon={IconLayoutGrid} size={14} />
          {t('ui.bots.open-templates')}
        </Button>
        <Button
          size="sm"
          variant="primary"
          disabled={busy}
          onClick={onCreateBlankBot}
          data-testid="bots-hub-create"
        >
          <Icon icon={IconPlus} size={14} />
          {t('ui.bots.new-bot')}
        </Button>
      </header>

      <div className={styles.hubTabsRow}>
        <Tabs
          variant="underline"
          aria-label={t('ui.bots.nav-title')}
          value={hubTab}
          onChange={(v) => onSelectHubTab(v as HubTab)}
          items={[
            {
              value: 'bots',
              label: `${t('ui.bots.hub-tab-bots')} (${data.bots.length})`,
              testId: 'bots-hub-tab-bots',
            },
            {
              value: 'inbox',
              label: (
                <span className={styles.row}>
                  <span>{t('ui.bots.global-inbox')}</span>
                  {data.inbox.length > 0 && <Badge tone="danger">{data.inbox.length}</Badge>}
                </span>
              ),
              testId: 'bots-hub-tab-inbox',
            },
            {
              value: 'blackboards',
              label: `${t('ui.bots.global-blackboards')} (${data.boards.length})`,
              testId: 'bots-hub-tab-blackboards',
            },
            {
              value: 'connectors',
              label: `${t('ui.bots.global-connectors')} (${data.connectors.length})`,
              testId: 'bots-hub-tab-connectors',
            },
          ]}
        />
      </div>

      {hubTab !== 'bots' ? (
        <div className={styles.hubBody}>
          <BotsGlobalViews
            globalView={hubTab}
            data={data}
            effectiveBoardId={effectiveBoardId}
            selectedBoardId={selectedBoardId}
            hasController={hasController}
            onSelectBoardId={onSelectBoardId}
          />
        </div>
      ) : (
        <div className={styles.hubBody}>
          {data.bots.length === 0 ? (
            <>
              <EmptyState
                icon={IconRobot}
                title={t('ui.bots.empty-bots')}
                description={t('ui.bots.welcome-desc')}
                action={
                  <div className={styles.row}>
                    <Button size="sm" variant="primary" disabled={busy} onClick={onCreateBlankBot}>
                      <Icon icon={IconPlus} size={14} />
                      {t('ui.bots.new-bot')}
                    </Button>
                    <Button size="sm" variant="secondary" onClick={onOpenTemplates}>
                      {t('ui.bots.open-templates')}
                    </Button>
                  </div>
                }
              />
              {data.templates.length > 0 && (
                <div className={styles.tplMiniGrid}>
                  {data.templates.slice(0, 3).map((tpl) => (
                    <div key={tpl.id} className={styles.card}>
                      <div className={styles.rowBetween}>
                        <strong>{tpl.name}</strong>
                        <Badge tone="neutral">{tpl.source}</Badge>
                      </div>
                      <div className={styles.muted}>{tpl.description}</div>
                      <div className={styles.rowBetween}>
                        <span className={styles.muted}>
                          {t('ui.bots.template-bots-count', tpl.bots.length)}
                        </span>
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={busy}
                          onClick={() => void onInstantiateTemplate(tpl.id)}
                        >
                          {t('ui.bots.template-instantiate')}
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </>
          ) : (
            <>
              <div className={styles.hubToolbar}>
                <div className={styles.search}>
                  <Icon icon={IconSearch} size={14} />
                  <input
                    type="search"
                    className={styles.searchInput}
                    aria-label={t('ui.bots.search-bots')}
                    placeholder={t('ui.bots.search-bots')}
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                  />
                </div>
                <div className={styles.chips} role="group" aria-label={t('ui.bots.hub-tab-bots')}>
                  {(
                    [
                      ['all', t('ui.providers-schedule.all'), counts.all],
                      ['enabled', t('ui.foundation.enabled'), counts.enabled],
                      ['disabled', t('ui.bots.filter-disabled'), counts.disabled],
                    ] as const
                  ).map(([key, label, cnt]) => (
                    <button
                      key={key}
                      type="button"
                      className={styles.chip}
                      aria-pressed={statusFilter === key}
                      onClick={() => setStatusFilter(key)}
                    >
                      <span>{label}</span>
                      <span className={styles.chipCount}>{cnt}</span>
                    </button>
                  ))}
                </div>
              </div>

              <div className={styles.botGrid}>
                {visibleBots.map((bot) => {
                  const bid = bot.id ?? bot.name;
                  const pending = pendingByBot.get(bid) ?? 0;
                  const dlqCount = dlqByBot.get(bid) ?? 0;
                  const preview = bot.id ? readBotPreview(bot.id) : '';
                  const triggerKind = bot.triggers[0]?.kind ?? 'manual';

                  return (
                    <div key={bid} className={styles.botCard} data-testid={`bot-card-${bid}`}>
                      <div className={styles.botCardTop}>
                        <div className={styles.botCardIdentity}>
                          <BotAvatar
                            seed={bid}
                            icon={bot.icon}
                            size="md"
                            badge={pending > 0 ? 'pending' : !bot.enabled ? 'disabled' : 'none'}
                          />
                          <div className={styles.botCardTitleCol}>
                            <span className={styles.botCardTitle}>{bot.name}</span>
                            <span className={styles.muted}>
                              {t('ui.bots.nodes-count', bot.playbook.nodes.length)} ·{' '}
                              {bot.schedulePolicy.mode}
                            </span>
                          </div>
                        </div>
                        {bot.id && (
                          <Switch
                            checked={bot.enabled}
                            aria-label={`${t('ui.bots.bot-enabled')} ${bot.name}`}
                            onChange={(checked) => onToggleBotEnabled(bot.id!, checked)}
                          />
                        )}
                      </div>

                      <div className={styles.botCardDesc}>
                        {bot.description || preview || t('ui.bots.chat-preview-empty')}
                      </div>

                      <div className={styles.botCardMeta}>
                        <Badge tone="neutral">{triggerKind}</Badge>
                        {pending > 0 && (
                          <Badge tone="warning">
                            {t('ui.bots.hitl-review')} ({pending})
                          </Badge>
                        )}
                        {dlqCount > 0 && (
                          <Badge tone="danger">
                            {t('ui.bots.tab-dlq')} ({dlqCount})
                          </Badge>
                        )}
                      </div>

                      {bot.id && (
                        <div className={styles.botCardFooter}>
                          <div className={styles.row}>
                            <Button
                              size="sm"
                              variant="primary"
                              onClick={() => onOpenBotChat(bot.id!)}
                              data-testid={`bot-card-chat-${bot.id}`}
                            >
                              <Icon icon={IconMessageCircle} size={14} />
                              {t('ui.bots.open-chat')}
                            </Button>
                            <Button
                              size="sm"
                              variant="secondary"
                              onClick={() => onOpenBotStudio(bot.id!)}
                              data-testid={`bot-card-studio-${bot.id}`}
                            >
                              <Icon icon={IconGitFork} size={14} />
                              {t('ui.bots.open-studio')}
                            </Button>
                          </div>
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={busy}
                            aria-label={`${t('ui.bots.test-run')} ${bot.name}`}
                            onClick={() => onTestRunBot(bot.id!)}
                          >
                            <Icon icon={IconPlayerPlay} size={14} />
                          </Button>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </>
          )}
        </div>
      )}
    </div>
  );
};
