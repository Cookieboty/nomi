/** Cursor Agent CLI（`cursor-agent` / `agent`）插件清单（纯数据；渲染进程也能 import） */
import type { CliManifest, HarnessPermissionMode } from '../manifest';

/**
 * Cursor Agent ACP 会话模式：plan / ask（逐项审批）/ agent（自动执行工具，保留高风险审批）。
 */
export const CURSOR_MODES: readonly HarnessPermissionMode[] = ['plan', 'manual', 'auto'];

export const cursorModeId = (mode: HarnessPermissionMode): string =>
  mode === 'plan' ? 'plan' : mode === 'auto' ? 'agent' : 'ask';

export const manifest: CliManifest = {
  id: 'cursor',
  apiVersion: 1,
  displayName: 'Cursor',
  fullName: 'Cursor Agent',
  icon: 'cursor',
  binary: {
    names: ['cursor-agent', 'agent'],
    versionArgs: ['--version'],
    versionPattern: '(\\d+\\.\\d+\\.\\d+(?:-[0-9A-Za-z.-]+)?)',
    install: {
      script: 'curl https://cursor.com/install -fsS | bash',
      windowsScript: "irm 'https://cursor.com/install?win32=true' | iex",
      url: 'https://cursor.com/docs/cli/overview',
    },
  },
  // ACP 常驻会话（cursor-agent acp / agent acp）；复用本机 Cursor 登录或 CURSOR_API_KEY
  transport: 'acp',
  ingress: 'chat',
  capabilities: {
    officialAccount: false,
    thirdParty: false,
    images: 'native',
    permissionModes: CURSOR_MODES.map((mode) => ({
      mode,
      modeId: cursorModeId(mode),
    })),
    subagents: false,
    slashCommands: true,
    resume: true,
    history: false,
    fork: false,
    usageQuota: false,
    progressMonitor: false,
    terminalCommand: true,
  },
  modelSwitch: 'inplace',
  clientSpec: { client: 'cursor' },
  configPath: '~/.cursor/cli-config.json',
  host: {
    selfUpdate: 'always',
    vendor: 'cursor',
    acpArgs: ['acp'],
    planFollowUp: false,
    homeEnv: 'CURSOR_CLI_HOME',
    homeDirs: ['.cursor'],
    execConfig: ['.cursor/cli-config.json', '.cursor/mcp.json'],
  },
};
