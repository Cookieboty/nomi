/** dsh（DeepSeek）插件清单（纯数据；渲染进程也能 import） */
import type { CliManifest, HarnessPermissionMode } from '../manifest';

/** 无头模式没有可回写的审批事件 → 无「逐项确认」；没有自动审批 → 无「自动」 */
export const DSH_MODES: readonly HarnessPermissionMode[] = ['plan', 'acceptEdits', 'bypass'];

export const manifest: CliManifest = {
  id: 'dsh',
  apiVersion: 1,
  displayName: 'dsh',
  fullName: 'DeepSeek Harness',
  icon: 'dsh',
  binary: {
    names: ['dsh'],
    versionArgs: ['--version'],
    versionPattern: '(\\d+\\.\\d+\\.\\d+(?:-[0-9A-Za-z.-]+)?)',
    install: { npm: '@deepseek-ai/dsh' },
  },
  // 长驻会话：dsh --profile acp；退路：dsh --profile headless --json
  transport: 'acp',
  fallbackTransport: 'exec',
  ingress: 'responses',
  capabilities: {
    officialAccount: false,
    thirdParty: true,
    images: 'native',
    // 档位经环境变量 DSH_PERMISSION_MODE 设置
    permissionModes: DSH_MODES.map((mode) => ({ mode })),
    subagents: true,
    slashCommands: false,
    resume: true,
    history: true,
    fork: false,
    usageQuota: false,
    progressMonitor: true,
    terminalCommand: false,
  },
  // 模型在 ACP 下通过 session/set_config_option 切换；exec 退路通过 --patch 重启
  modelSwitch: 'inplace',
  clientSpec: { client: 'dsh' },
  branding: { modelBrand: 'deepseek' },
  host: {
    minNode: 24,
    vendor: 'deepseek',
    acpArgs: ['--profile', 'acp'],
    planFollowUp: true,
    nomiCommand: true,
    homeEnv: 'DSH_HOME',
    homeDirs: ['.dsh'],
  },
};
