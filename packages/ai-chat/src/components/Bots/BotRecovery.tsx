import { Button, t } from '@nomi-ai/ui';
import React from 'react';

import { OPEN_MODELS_EVENT } from '../Onboarding/client';

import styles from './Bots.module.css';

export function recoveryFor(message: string) {
  if (
    /capability|not granted|ungranted|permission denied|safe output policy|action denied|forbidden|权限不足|无权限|拒绝访问/i.test(
      message,
    )
  )
    return 'permission';
  if (/connector|connectionId|github (?:token|repo)|imap|smtp|webhook|连接器/i.test(message))
    return 'connector';
  if (
    /no (?:.* )?(?:model|provider)|(?:model|provider|llm).{0,50}(?:not configured|not found|missing|unavailable|not selected)|model_not|api[_ -]?key|模型.{0,12}(?:未配置|不可用|不存在)|(?:没有|未配置|未设置|未选择).{0,10}(?:模型|供应商)/i.test(
      message,
    )
  )
    return 'model';
  if (/bot .*disabled|bot is disabled|bot.*(?:停用|未启用)/i.test(message)) return 'disabled';
  if (/aborted by user|context canceled|user_denied|用户已停止|用户中止/i.test(message))
    return 'stopped';
  if (/handoff_timeout|browser_|浏览器|网页|网页验证/i.test(message)) return 'browser';
  if (/timed? ?out|deadline exceeded|超时/i.test(message)) return 'timeout';
  if (/validation|invalid (?:config|schema|parameters)|校验失败|配置无效/i.test(message))
    return 'validation';
  if (/node .*failed|unknown node|unsupported node|节点.{0,12}失败/i.test(message)) return 'node';
  return null;
}

interface Props {
  message: string;
  onOpenConnectors?: () => void;
  onOpenSettings?: () => void;
  onSwitchToDag?: () => void;
}
export function BotRecovery({ message, onOpenConnectors, onOpenSettings, onSwitchToDag }: Props) {
  const kind = recoveryFor(message);
  if (!kind || kind === 'stopped') return null;
  const [label, action] = (
    {
      timeout: [t('ui.bots.bot-settings'), onOpenSettings],
      browser: [t('ui.bots.bot-settings'), onOpenSettings],
      validation: [t('ui.bots.check-access'), onSwitchToDag ?? onOpenSettings],
      node: [t('ui.bots.check-access'), onSwitchToDag ?? onOpenSettings],
      model: [
        t('ui.mascot-theme.onb-model-connect'),
        () => window.dispatchEvent(new Event(OPEN_MODELS_EVENT)),
      ],
      connector: [t('ui.bots.trigger-go-connectors'), onOpenConnectors],
      permission: [t('ui.bots.check-access'), onSwitchToDag ?? onOpenSettings],
      disabled: [t('ui.bots.bot-settings'), onOpenSettings],
    } as const
  )[kind];
  return action ? (
    <Button size="sm" variant="secondary" onClick={action}>
      {label}
    </Button>
  ) : null;
}

export function BotFailure({ message, ...actions }: Props) {
  const kind = recoveryFor(message);
  if (!kind) return <>{message}</>;
  const labels = {
    timeout: 'ui.bots.fix-timeout',
    browser: 'ui.bots.fix-browser',
    validation: 'ui.bots.fix-validation',
    node: 'ui.bots.fix-node',
    stopped: 'ui.bots.fix-stopped',
    model: 'ui.bots.fix-model',
    connector: 'ui.bots.fix-connector',
    permission: 'ui.bots.fix-permission',
    disabled: 'ui.bots.chat-paused',
  };
  return (
    <div className={styles.modalStack}>
      <div className={styles.row}>
        {t(labels[kind]!)}
        <BotRecovery message={message} {...actions} />
      </div>
      <details>
        <summary>{t('ui.chat-settings.view-details')}</summary>
        {message}
      </details>
    </div>
  );
}
