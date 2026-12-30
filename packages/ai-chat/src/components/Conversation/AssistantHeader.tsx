import { brand } from '@nomi-ai/types';
import { Tooltip, useLocale } from '@nomi-ai/ui';
import React from 'react';

import { ENDPOINT_NAME, type EndpointKey } from '../../utils/endpointBadge';
import { EndpointIcon } from '../EndpointIcon';

import styles from './AssistantHeader.module.css';

export function resolveSenderLabel(label?: string, backend?: EndpointKey): string {
  if (label && label.trim()) return label.trim();
  if (backend && backend !== 'other' && ENDPOINT_NAME[backend]) {
    return ENDPOINT_NAME[backend];
  }
  return brand.appName;
}

/** AI 回复顶部统一的身份图标：仅展示彩色品牌/Agent 图标，悬停与读屏保留名称 */
export const AssistantIdentity: React.FC<{
  backend: EndpointKey;
  label?: string;
}> = ({ backend, label }) => {
  useLocale();
  const sender = resolveSenderLabel(label, backend);
  return (
    <Tooltip content={sender} placement="bottom-start" className={styles.identityTip}>
      <span
        className={styles.headerRow}
        data-testid="conv-agent-label"
        role="img"
        aria-label={sender}
      >
        <span className={styles.icon} aria-hidden="true">
          <EndpointIcon backend={backend} size={16} decorative />
        </span>
      </span>
    </Tooltip>
  );
};
