/**
 * 全局「运行环境与权限」弹窗：收口 Node.js / npm 检测与自动批准策略，
 * 从 Agents 主列表页右上角工具按钮打开，不占据各 Agent 卡片位置。
 */
import { Modal, ModalHostContext, t } from '@nomi-ai/ui';
import React from 'react';

import { AutoApproveSetting } from './AutoApproveSetting';
import styles from './index.module.css';
import { RuntimeEnvironment, useCliEnvironment } from './RuntimeEnvironment';

export const RuntimeEnvModal: React.FC<{
  open: boolean;
  onClose: () => void;
  env?: ReturnType<typeof useCliEnvironment>;
}> = ({ open, onClose, env: externalEnv }) => {
  const internalEnv = useCliEnvironment();
  const envState = externalEnv ?? internalEnv;

  return (
    <ModalHostContext.Provider value={null}>
      <Modal
        open={open}
        onClose={onClose}
        size="lg"
        title={t('ui.cli-monitor.runtime-environment')}
        data-testid="runtime-env-modal"
      >
        <div className={styles.envModalBody}>
          <RuntimeEnvironment {...envState} />
          <AutoApproveSetting />
        </div>
      </Modal>
    </ModalHostContext.Provider>
  );
};
