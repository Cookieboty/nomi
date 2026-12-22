/**
 * 设置 → 隐私与权限：
 * 「隐私与数据」= 数据只在本机的说明 + 管理 / 导出 / 清除的快捷入口（第一个标签）；
 * 「外发保护」= 发给第三方供应商之前对密钥的处理（docs/development/security.md，数据流向而不是数据存放）；
 * 「桌面权限」= 文件夹授权、工具权限、云端与仅本地开关与操作记录（桌面能力面板）；
 * 「数据导出」= 把本机数据打成 zip。
 */
import { Button, Icon, Notice, SettingRow, SettingsGroup, Switch, t } from '@nomi-ai/ui';
import {
  IconChartBar as BarChart2,
  IconDatabase as Database,
  IconDownload as Download,
  IconFolderLock as FolderLock,
  IconShieldCheck as ShieldCheck,
  IconSparkles as Sparkles,
  IconTerminal2 as Terminal,
  IconTrash as Trash2,
} from '@tabler/icons-react';
import React, { useState, useSyncExternalStore } from 'react';

import {
  selectIpcClient,
  selectMessageCount,
  selectViewConvoId,
  useAiChatActions,
  useAiChatSelector,
} from '../../contexts/aiChatStore';
import {
  getAiSuggestions,
  setAiSuggestions,
  subscribeAiSuggestions,
  getSmartTitle,
  setSmartTitle,
  subscribeSmartTitle,
} from '../../services/chatPrefs';
import { confirmDialog } from '../ConfirmDialog';
import { LocalPanel } from '../lazyPanels';

import { DiagnosticsSettings } from './DiagnosticsSettings';
import styles from './index.module.css';
import { PrivacyModeSettings } from './PrivacyModeSettings';
import { SectionPage } from './SectionPage';
import { SECTION_TABS, type PrivacyTab, type SettingsSection, type SettingsTab } from './sections';

const noop = () => undefined;

/** 新对话用模型起标题：会把第一条消息再发给当前聊天模型一次（报告 2.1.1：要能关） */
const SmartTitleRow: React.FC = () => {
  const on = useSyncExternalStore(subscribeSmartTitle, getSmartTitle, getSmartTitle);
  return (
    <SettingRow
      title={
        <span className={styles.rowTitleLine}>
          <span className={styles.rowIconTile} data-tone="accent" aria-hidden="true">
            <Icon icon={Sparkles} size={14} />
          </span>
          <span>{t('ui.chat-settings.smart-chat-titles')}</span>
        </span>
      }
      description={t('ui.chat-settings.smart-chat-titles-desc')}
    >
      <Switch
        checked={on}
        onChange={setSmartTitle}
        aria-label={t('ui.chat-settings.smart-chat-titles')}
        data-testid="smart-title-switch"
      />
    </SettingRow>
  );
};

const AiSuggestionsRow: React.FC = () => {
  const on = useSyncExternalStore(subscribeAiSuggestions, getAiSuggestions, getAiSuggestions);
  return (
    <SettingRow
      title={
        <span className={styles.rowTitleLine}>
          <span className={styles.rowIconTile} data-tone="accent" aria-hidden="true">
            <Icon icon={Sparkles} size={14} />
          </span>
          <span>{t('ui.chat-settings.ai-tab-suggestions')}</span>
        </span>
      }
      description={t('ui.chat-settings.ai-tab-suggestions-desc')}
    >
      <Switch
        checked={on}
        onChange={setAiSuggestions}
        aria-label={t('ui.chat-settings.ai-tab-suggestions')}
        data-testid="ai-tab-suggestions-switch"
      />
    </SettingRow>
  );
};

const ClearCurrentChatRow: React.FC = () => {
  const { actions, store } = useAiChatActions();
  const messageCount = useAiChatSelector(selectMessageCount);
  const viewConvoId = useAiChatSelector(selectViewConvoId);
  const ipcClient = useAiChatSelector(selectIpcClient);
  const [clearing, setClearing] = useState(false);
  const [feedbackState, setFeedbackState] = useState<{
    convoId: string | undefined;
    tone: 'success' | 'info' | 'danger';
    text: string;
  } | null>(null);

  const feedback = feedbackState && feedbackState.convoId === viewConvoId ? feedbackState : null;

  const convoName = viewConvoId
    ? ipcClient?.conversationStore?.()?.get(viewConvoId)?.name?.trim()
    : '';

  const handleClear = async () => {
    if (clearing) return;
    const targetConvoId = viewConvoId;
    if (messageCount === 0) {
      setFeedbackState({
        convoId: targetConvoId,
        tone: 'info',
        text: t('ui.chat-settings.clear-current-chat-empty'),
      });
      return;
    }

    const message = convoName
      ? t('ui.chat-settings.clear-current-chat-confirm-named', convoName, String(messageCount))
      : t('ui.chat-settings.clear-current-chat-confirm-count', String(messageCount));

    const ok = await confirmDialog({
      title: t('ui.chat-settings.clear-current-conversation'),
      message,
      confirmLabel: t('ui.knowledge-local.clear'),
      danger: true,
    });
    if (!ok) return;

    setClearing(true);
    setFeedbackState(null);
    const beforeCount = messageCount;
    try {
      await actions.clearChatHistory();
      const err = store.get().error;
      if (err) {
        setFeedbackState({
          convoId: targetConvoId,
          tone: 'danger',
          text: t('ui.chat-settings.clear-current-chat-failed', err),
        });
      } else {
        setFeedbackState({
          convoId: targetConvoId,
          tone: 'success',
          text: t('ui.chat-settings.clear-current-chat-done', String(beforeCount)),
        });
      }
    } catch (error) {
      const msg = error instanceof Error ? error.message : String(error);
      setFeedbackState({
        convoId: targetConvoId,
        tone: 'danger',
        text: t('ui.chat-settings.clear-current-chat-failed', msg),
      });
    } finally {
      setClearing(false);
    }
  };

  return (
    <>
      <SettingRow
        title={
          <span className={styles.rowTitleLine}>
            <span className={styles.rowIconTile} data-tone="warning" aria-hidden="true">
              <Icon icon={Trash2} size={14} />
            </span>
            <span>{t('ui.chat-settings.clear-current-conversation')}</span>
          </span>
        }
        description={t('ui.knowledge-local.deletes-only-the-current-chat-s-messages-other')}
      >
        <Button
          size="sm"
          variant="danger"
          disabled={clearing}
          data-testid="privacy-clear-chat"
          onClick={() => void handleClear()}
        >
          {clearing ? t('ui.chat-settings.clearing') : t('ui.knowledge-local.clear')}
        </Button>
      </SettingRow>
      {feedback && (
        <Notice tone={feedback.tone} data-testid="privacy-clear-result">
          {feedback.text}
        </Notice>
      )}
    </>
  );
};

export const PrivacySection: React.FC<{
  tab: PrivacyTab;
  onTab: (tab: PrivacyTab) => void;
  /** 跳到别的分区（可带标签） */
  go: (section: SettingsSection, tab?: SettingsTab) => void;
}> = ({ tab, onTab, go }) => (
  <SectionPage
    testId="settings-privacy-page"
    tabsLabel="ui.chat-settings.privacy-and-permissions-sections"
    tabs={SECTION_TABS.privacy}
    value={tab}
    onChange={onTab}
  >
    {tab === 'data' ? (
      <div className={styles.groups} data-testid="settings-privacy">
        <SettingsGroup
          title={t('ui.knowledge-local.your-data-stays-on-this-device')}
          description={t('ui.knowledge-local.nomi-doesn-t-sync-to-the-cloud-jump')}
        >
          <SettingRow
            title={
              <span className={styles.rowTitleLine}>
                <span className={styles.rowIconTile} aria-hidden="true">
                  <Icon icon={Database} size={14} />
                </span>
                <span>{t('ui.knowledge-local.chats-and-memory')}</span>
              </span>
            }
            description={t('ui.knowledge-local.chats-memories-and-the-knowledge-base-index-are')}
          >
            <Button size="sm" onClick={() => go('knowledge', 'memory')}>
              {t('ui.chat-settings.manage-memory')}
            </Button>
          </SettingRow>
          <SettingRow
            title={
              <span className={styles.rowTitleLine}>
                <span className={styles.rowIconTile} data-tone="success" aria-hidden="true">
                  <Icon icon={ShieldCheck} size={14} />
                </span>
                <span>{t('ui.chat-settings.outbound-protection')}</span>
              </span>
            }
            description={t(
              'ui.chat-settings.keys-in-chats-files-and-command-output-become-placeholders',
            )}
          >
            <Button size="sm" data-testid="privacy-go-outbound" onClick={() => onTab('outbound')}>
              {t('ui.mascot-theme.go-to-settings')}
            </Button>
          </SettingRow>
          <SmartTitleRow />
          <AiSuggestionsRow />
          <SettingRow
            title={
              <span className={styles.rowTitleLine}>
                <span className={styles.rowIconTile} aria-hidden="true">
                  <Icon icon={FolderLock} size={14} />
                </span>
                <span>{t('ui.knowledge-local.desktop-files')}</span>
              </span>
            }
            description={t('ui.knowledge-local.each-folder-must-be-authorized-every-action-is')}
          >
            <Button
              size="sm"
              data-testid="privacy-go-nomi-tools"
              onClick={() => go('nomi', 'tools')}
            >
              {t('ui.chat-settings.folder-grants-activity-log')}
            </Button>
          </SettingRow>
          <SettingRow
            title={
              <span className={styles.rowTitleLine}>
                <span className={styles.rowIconTile} aria-hidden="true">
                  <Icon icon={BarChart2} size={14} />
                </span>
                <span>{t('ui.usage-tools.usage-cost')}</span>
              </span>
            }
            description={t('ui.usage-tools.token-usage-and-cost-statistics-stay-on-this')}
          >
            <Button size="sm" data-testid="privacy-usage" onClick={() => go('usage')}>
              {t('ui.usage-tools.usage-privacy-settings')}
            </Button>
          </SettingRow>
          <SettingRow
            title={
              <span className={styles.rowTitleLine}>
                <span className={styles.rowIconTile} aria-hidden="true">
                  <Icon icon={Terminal} size={14} />
                </span>
                <span>{t('ui.providers-schedule.coding-agents')}</span>
              </span>
            }
            description={t('ui.chat-settings.coding-agent-progress-only-reads-local-logs-status')}
          />
        </SettingsGroup>
        <SettingsGroup title={t('ui.knowledge-local.export-clear')}>
          <SettingRow
            title={
              <span className={styles.rowTitleLine}>
                <span className={styles.rowIconTile} data-tone="accent" aria-hidden="true">
                  <Icon icon={Download} size={14} />
                </span>
                <span>{t('ui.chat-settings.export-local-data')}</span>
              </span>
            }
            description={t('ui.knowledge-local.pack-chats-memories-schedules-and-more-into-a')}
          >
            <Button size="sm" data-testid="privacy-export" onClick={() => onTab('export')}>
              {t('ui.knowledge-local.export')}
            </Button>
          </SettingRow>
          <ClearCurrentChatRow />
        </SettingsGroup>
        <DiagnosticsSettings />
      </div>
    ) : tab === 'outbound' ? (
      <div className={styles.groups} data-testid="settings-outbound">
        <PrivacyModeSettings />
      </div>
    ) : (
      <LocalPanel key="export" isVisible onClose={noop} tabs={['export']} />
    )}
  </SectionPage>
);
