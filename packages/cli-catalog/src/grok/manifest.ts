/** Grok Build 插件清单（纯数据；渲染进程也能 import） */
import type { CliManifest, HarnessPermissionMode } from '../manifest';
import { CLAUDE_MODE } from '../shared/permissions';

/** Grok 1.0.77+ ACP 真实只有 4 档：plan / default（逐项确认）/ auto（_meta.autoMode）/ bypass（_meta.yoloMode）；
 * 官方文档明确指出 Grok 没有 Claude 的 acceptEdits，不要对外暴露「接受编辑」。 */
export const GROK_MODES: readonly HarnessPermissionMode[] = ['plan', 'manual', 'auto', 'bypass'];

/** ACP session/set_mode 的 mode id */
export const grokModeId = (mode: HarnessPermissionMode): string =>
  mode === 'manual' ? 'default' : mode === 'auto' ? 'auto' : CLAUDE_MODE[mode];

/** 无头模式的启动参数：只有完全放开才是 --yolo */
export const grokModeArgs = (mode: HarnessPermissionMode): string[] =>
  mode === 'bypass'
    ? ['--yolo']
    : ['--permission-mode', mode === 'auto' ? 'auto' : CLAUDE_MODE[mode]];

export const manifest: CliManifest = {
  id: 'grok',
  apiVersion: 1,
  displayName: 'Grok',
  icon: 'grok',
  binary: {
    names: ['grok'],
    versionArgs: ['--version'],
    versionPattern: '(\\d+\\.\\d+\\.\\d+(?:-[0-9A-Za-z.-]+)?)',
    install: { npm: '@xai-official/grok', url: 'https://docs.x.ai/build/cli' },
  },
  // 长驻会话：grok agent stdio（ACP）；退路：grok -p（streaming-json）
  transport: 'acp',
  fallbackTransport: 'exec',
  ingress: 'responses',
  capabilities: {
    officialAccount: true,
    thirdParty: true,
    images: 'native',
    permissionModes: GROK_MODES.map((mode) => ({
      mode,
      args: grokModeArgs(mode),
      modeId: grokModeId(mode),
    })),
    subagents: false,
    slashCommands: true,
    resume: true,
    history: true,
    fork: false,
    usageQuota: true,
    progressMonitor: true,
    terminalCommand: true,
    steer: true,
  },
  // 占位模型名 nomi：第三方换模型只改绑定；官方仍按 ACP set_model 原地切
  modelSwitch: 'gateway',
  clientSpec: { client: 'grok', placeholderModel: 'nomi' },
  branding: { modelBrand: 'xai' },
  configPath: '~/.grok/config.toml',
  host: {
    minNode: 18,
    selfUpdate: 'always',
    vendor: 'xai',
    acpArgs: ['agent', 'stdio'],
    planFollowUp: true,
    nomiCommand: true,
    homeEnv: 'GROK_HOME',
    homeDirs: ['.grok'],
  },
};
