/**
 * 用户菜单里的「CLI 模式」开关（原右上角胶囊，2.6 收进这里）：
 * - Agents 模式（关）：只有 Nomi，底座可以自由切换；Nomi 派出的 agent 也在这里看；
 * - CLI 模式（开）：CLI 的图形界面（原来的工作台：左侧端点、独立 CLI 会话、本机历史）。
 * 整行就是一个 switch，点一下就地切换；只在本机装了 agent 时出现。
 * 后台独立 CLI 会话在跑或等授权时，数量显示在轨道左侧，免得错过；等授权时换成提醒色。
 * 点了不收起菜单（data-keep-open），方便来回对照两种模式。
 */
import { brand } from '@nomi-ai/types';
import { t } from '@nomi-ai/ui';
import React, { useMemo } from 'react';

import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { useChatMode } from '../../hooks/useChatMode';
import { standaloneActivity } from '../../services/uiModeRouting';

import styles from './ModeSwitchRow.module.css';

export const ModeSwitchRow: React.FC = () => {
  const { hasAgents, uiMode, setUiMode } = useChatMode();
  const tabs = useHarnessTabs();
  const list = tabs.state?.tabs;
  const { standalone, busy, attention } = useMemo(() => standaloneActivity(list), [list]);

  if (!hasAgents) return null;
  const on = uiMode === 'cli';
  // 沿用原来的「切换到 X 模式」文案：读屏听到的是点下去会发生什么
  const ariaLabel = on
    ? t('ui.foundation.mode-switch-to-agents-aria', brand.appName)
    : busy > 0
      ? t('ui.foundation.mode-switch-to-cli-busy', String(busy))
      : t('ui.foundation.mode-switch-to-cli-aria');
  // 有在跑的 / 等授权的才提醒；数字沿用原来的「在跑 / 排队的个数，否则独立会话总数」
  const count = busy > 0 || attention ? (busy > 0 ? busy : standalone) : 0;

  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={ariaLabel}
      data-testid="mode-switch"
      data-mode={uiMode}
      data-keep-open="true"
      className={styles.row}
      onClick={() => setUiMode(on ? 'agents' : 'cli')}
    >
      <span className={styles.text}>
        <span className={styles.title}>{t('ui.foundation.mode-switch-to-cli')}</span>
        <span className={styles.desc}>{t('ui.foundation.mode-switch-row-desc')}</span>
      </span>
      <span className={styles.meta}>
        {count > 0 && (
          <span
            className={styles.count}
            data-attention={attention || undefined}
            data-testid="mode-switch-count"
          >
            {t('ui.foundation.mode-switch-row-count', String(count))}
          </span>
        )}
        <span className={styles.track} aria-hidden="true">
          <span className={styles.thumb} />
        </span>
      </span>
    </button>
  );
};
