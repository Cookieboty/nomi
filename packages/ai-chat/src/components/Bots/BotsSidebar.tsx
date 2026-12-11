import { Badge, Button, t } from '@nomi-ai/ui';
import React from 'react';

import styles from './Bots.module.css';
import type { Blackboard, BotHITLInboxItem, BotSpec, ConnectorConfig } from './DagEditor/types';

export type GlobalView = 'bot' | 'inbox' | 'blackboards' | 'connectors';

interface BotsSidebarProps {
  globalView: GlobalView;
  effectiveBotId: string;
  busy: boolean;
  bots: BotSpec[];
  inbox: BotHITLInboxItem[];
  boards: Blackboard[];
  connectors: ConnectorConfig[];
  onBack?: () => void;
  onSelectGlobalView: (view: GlobalView) => void;
  onCreateBlankBot: () => void;
  onOpenTemplates: () => void;
  onSelectBot: (botId: string) => void;
}

export const BotsSidebar: React.FC<BotsSidebarProps> = ({
  globalView,
  effectiveBotId,
  busy,
  bots,
  inbox,
  boards,
  connectors,
  onBack,
  onSelectGlobalView,
  onCreateBlankBot,
  onOpenTemplates,
  onSelectBot,
}) => (
  <aside className={styles.aside}>
    <div className={styles.asideHeader}>
      <span className={styles.asideTitle}>{t('ui.bots.nav-title')}</span>
      {onBack && (
        <Button size="sm" variant="secondary" onClick={onBack}>
          {t('ui.bots.back-to-chat')}
        </Button>
      )}
    </div>

    <div className={styles.globalNav}>
      <button
        type="button"
        className={`${styles.navBtn} ${globalView === 'inbox' ? styles.navBtnActive : ''}`}
        onClick={() => onSelectGlobalView('inbox')}
      >
        <span>{t('ui.bots.global-inbox')}</span>
        {inbox.length > 0 && <Badge tone="danger">{inbox.length}</Badge>}
      </button>
      <button
        type="button"
        className={`${styles.navBtn} ${globalView === 'blackboards' ? styles.navBtnActive : ''}`}
        onClick={() => onSelectGlobalView('blackboards')}
      >
        <span>{t('ui.bots.global-blackboards')}</span>
        <Badge tone="neutral">{boards.length}</Badge>
      </button>
      <button
        type="button"
        className={`${styles.navBtn} ${globalView === 'connectors' ? styles.navBtnActive : ''}`}
        onClick={() => onSelectGlobalView('connectors')}
      >
        <span>{t('ui.bots.global-connectors')}</span>
        <Badge tone="neutral">{connectors.length}</Badge>
      </button>
    </div>

    <div className={styles.rowBetween}>
      <Button size="sm" variant="primary" disabled={busy} onClick={onCreateBlankBot}>
        + {t('ui.bots.new-bot')}
      </Button>
      <Button size="sm" variant="secondary" onClick={onOpenTemplates}>
        {t('ui.bots.open-templates')}
      </Button>
    </div>

    <div className={styles.botList}>
      {bots.length === 0 ? (
        <div className={styles.muted}>{t('ui.bots.empty-bots')}</div>
      ) : (
        bots.map((b) => (
          <button
            key={b.id || b.name}
            type="button"
            className={`${styles.botRow} ${globalView === 'bot' && b.id === effectiveBotId ? styles.botRowActive : ''}`}
            onClick={() => {
              if (b.id) onSelectBot(b.id);
            }}
          >
            <span className={styles.botName}>{b.name}</span>
            <Badge tone="neutral">{b.schedulePolicy.mode}</Badge>
          </button>
        ))
      )}
    </div>
  </aside>
);
