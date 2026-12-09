/**
 * 全局「运行环境与代理」弹窗：收口 Node.js / npm 检测、自动批准策略与终端代理开关，
 * 从 Agents 主列表页右上角工具按钮打开，不占据各 Agent 卡片位置。
 */
import { Modal, ModalHostContext, t } from '@nomi-ai/ui';
import React from 'react';

import { AutoApproveSetting } from './AutoApproveSetting';
import styles from './index.module.css';
import { RuntimeEnvironment, useCliEnvironment } from './RuntimeEnvironment';
import { ShellProxySetting } from './ShellProxySetting';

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
          <ShellProxySetting />
        </div>
      </Modal>
    </ModalHostContext.Provider>
  );
};
