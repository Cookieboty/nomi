import { Badge, Button, Icon, t } from '@nomi-ai/ui';
import {
  IconArrowLeft,
  IconDeviceFloppy,
  IconInfoSquareRounded,
  IconPlayerPlay,
} from '@tabler/icons-react';
import React from 'react';

import type { BotTab } from './botDefaults';
import styles from './Bots.module.css';
import type { BotSpec } from './DagEditor/types';

export type { BotTab };

interface BotHeaderBarProps {
  draftBot: BotSpec;
  displayedEnabled: boolean;
  dirty: boolean;
  botTab: BotTab;
  detailsOpen: boolean;
  busy: boolean;
  running?: boolean;
  onToggleDetails: () => void;
  onBackToChat: () => void;
  onSave: () => void;
  onTestRun: () => void;
}

const SUBVIEW_TITLE_KEY: Record<Exclude<BotTab, 'chat'>, string> = {
  dag: 'ui.bots.tab-dag',
  runs: 'ui.bots.tab-runs',
  ledger: 'ui.bots.tab-ledger',
  dlq: 'ui.bots.tab-dlq',
};

export const BotHeaderBar: React.FC<BotHeaderBarProps> = ({
  draftBot,
  displayedEnabled,
  dirty,
  botTab,
  detailsOpen,
  busy,
  onToggleDetails,
  onBackToChat,
  onSave,
  onTestRun,
}) => {
  // 方案三：对话态不渲染二级顶栏，Bot 名称与快捷入口统一上移至窗口顶栏及输入框工具按钮
  if (botTab === 'chat') return null;

  return (
    <header className={styles.chatTopbar} data-subview="true">
      <div className={styles.chatTopLeft}>
        <Button size="sm" variant="ghost" onClick={onBackToChat} data-testid="bot-back-to-chat">
          <Icon icon={IconArrowLeft} size={15} />
          {t('ui.bots.back-to-bot-chat')}
        </Button>
        <span className={styles.chatHeaderSep} aria-hidden="true" />
        <span className={styles.chatHeaderTitle}>{t(SUBVIEW_TITLE_KEY[botTab])}</span>
        <span className={styles.chatHeaderSubName} title={draftBot.name}>
          {draftBot.name}
        </span>
        {dirty && <Badge tone="warning">{t('ui.session-workspace.unsaved')}</Badge>}
      </div>

      <div className={styles.chatTopRight}>
        {botTab === 'dag' && (
          <>
            {draftBot.id && (
              <Button
                size="sm"
                variant="secondary"
                disabled={busy || !displayedEnabled}
                onClick={onTestRun}
              >
                <Icon icon={IconPlayerPlay} size={14} />
                {t('ui.bots.test-run')}
              </Button>
            )}
            <Button
              size="sm"
              variant={dirty ? 'primary' : 'secondary'}
              disabled={busy}
              onClick={onSave}
            >
              <Icon icon={IconDeviceFloppy} size={14} />
              {t('ui.bots.save-bot')}
            </Button>
          </>
        )}

        <button
          type="button"
          className={styles.detailsToggleBtn}
          aria-label={t('ui.bots.bot-settings')}
          aria-expanded={detailsOpen}
          data-active={detailsOpen || undefined}
          data-testid="bot-details-toggle"
          onClick={onToggleDetails}
        >
          <Icon icon={IconInfoSquareRounded} size={16} />
          <span>{t('ui.bots.bot-settings')}</span>
          {dirty && <span className={styles.detailsDirtyDot} aria-hidden="true" />}
        </button>
      </div>
    </header>
  );
};
