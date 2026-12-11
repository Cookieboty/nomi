/**
 * 空会话主对话输入框下方的内容：
 * - 还没有可用模型（none / unassigned）：常驻显示「添加模型 / 选择模型」引导卡；
 * - 模型就绪或状态还没读到：什么都不显示。
 *
 * 这里原来还有一排示例问题卡片（打招呼 / 写代码 / 整理待办…），已整排下线：
 * 空会话已经够干净，示例问题点了只是一句客套话，占地方又不像用户自己要说的话。
 * 引导卡默认可见、按钮可用键盘 Tab 聚焦 / 触屏点按，不依赖鼠标悬停。
 */
import { Button, Icon, t } from '@nomi-ai/ui';
import { IconArrowUpRight, IconSparkles } from '@tabler/icons-react';
import React from 'react';

import { useManagedRuntime } from '../../contexts/ManagedRuntimeContext';
import { useNomiModelStatus, type NomiModelStatus } from '../../hooks/useNomiModelStatus';

import styles from './ModelSetupCard.module.css';

export const ModelSetupCard: React.FC<{
  status: 'none' | 'unassigned';
  onOpenModels: () => void;
}> = ({ status, onOpenModels }) => {
  const none = status === 'none';
  const title = t(
    none ? 'ui.foundation.welcome-connect-model' : 'ui.foundation.welcome-select-model',
  );
  return (
    <section
      className={styles.card}
      aria-label={title}
      data-testid="welcome-needs-model"
      data-status={status}
    >
      <Icon icon={IconSparkles} size={18} className={styles.icon} />
      <div className={styles.copy}>
        <span className={styles.title}>{title}</span>
        <span className={styles.description}>
          {t(
            none
              ? 'ui.foundation.nomi-has-no-model-yet-add-one-to-start'
              : 'ui.foundation.pick-one-of-your-models-for-nomi-chat',
          )}
        </span>
      </div>
      <Button variant="ghost" size="sm" onClick={onOpenModels} data-testid="welcome-add-model">
        {t(none ? 'ui.foundation.getting-started-add-a-model' : 'ui.models.choose-a-model')}
        <Icon icon={IconArrowUpRight} size={14} />
      </Button>
    </section>
  );
};

export const WelcomeActions: React.FC<{
  onOpenModels: () => void;
  /** 显式指定状态（测试用）；不传则读网关状态 */
  status?: NomiModelStatus | null;
}> = ({ onOpenModels, status: injected }) => {
  const fromGateway = useNomiModelStatus();
  const managed = useManagedRuntime();
  // CLI 底座自己管模型（在标签里选），没有「Nomi 还没配模型」这回事
  if (managed?.isCliBackend) return null;
  const status = injected !== undefined ? injected : fromGateway;
  if (status === 'none' || status === 'unassigned')
    return <ModelSetupCard status={status} onOpenModels={onOpenModels} />;
  return null;
};
