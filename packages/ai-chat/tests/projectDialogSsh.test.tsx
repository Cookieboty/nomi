// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { NewChatContext } from '../src/components/EndpointControls';
import { NewChatMenu } from '../src/components/NewChatMenu';
import { ProjectDialog } from '../src/components/ProjectDialog';
import { HarnessTabsProvider } from '../src/contexts/HarnessTabsContext';
import { setChatMode } from '../src/services/chatPrefs';
import type { HarnessTabMeta, HarnessTabsState } from '../src/services/harnessClient';
import {
  __resetProjectsForTest,
  __setProjectsForTest,
  type Project,
} from '../src/services/projects';
import { CONVERSATION_BACKENDS, type ConversationBackend } from '../src/types/chat';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/components/ConfirmDialog', () => ({
  confirmDialog: vi.fn(async () => true),
  promptDialog: vi.fn(async () => null),
}));
vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({
    state: { messages: [], ipcClient: undefined },
    actions: { newConversation: async () => undefined },
  }),
}));

beforeEach(() => setChatMode('dev'));
afterEach(() => {
  cleanup();
  resetFakeApi();
  __resetProjectsForTest();
  localStorage.clear();
});

const SAMPLE_CLI: ConversationBackend = CONVERSATION_BACKENDS.find((b) => b !== 'nomi')!;

const localProject: Project = {
  id: 'p_local_1',
  name: 'nomi-local',
  primary: '/work/nomi-local',
  folders: [],
  createdAt: 1,
  updatedAt: 1,
};

const existingSshProject: Project = {
  id: 'p_ssh_1',
  name: 'prod-api',
  kind: 'ssh',
  ssh: {
    host: 'prod.internal',
    port: 2222,
    user: 'ubuntu',
    authKind: 'password',
    hasPassword: true,
  },
  primary: 'ssh://ubuntu@prod.internal:2222/srv/app',
  folders: [],
  createdAt: 1,
  updatedAt: 1,
};

const secondSshProject: Project = {
  id: 'p_ssh_2',
  name: 'prod-worker',
  kind: 'ssh',
  ssh: {
    host: 'prod.internal',
    port: 2222,
    user: 'ubuntu',
    authKind: 'password',
    hasPassword: true,
  },
  primary: 'ssh://ubuntu@prod.internal:2222/srv/worker',
  folders: [],
  createdAt: 2,
  updatedAt: 2,
};

describe('ProjectDialog SSH remote projects', () => {
  it('switches to remote tab with block segmented control, imports ssh config from header, tests connection, browses inline, and creates project', async () => {
    const sshTest = vi.fn(() => ({
      ok: true,
      platform: 'Linux',
      homeDir: '/home/deploy',
    }));
    const sshListDir = vi.fn((input: { path?: string }) => {
      if (input.path === '/home/deploy') {
        return {
          ok: true,
          path: '/home/deploy',
          parent: '/home',
          entries: [
            { name: 'repo', path: '/home/deploy/repo', isDir: true },
            { name: 'README.md', path: '/home/deploy/README.md', isDir: false },
          ],
        };
      }
      return {
        ok: true,
        path: '/home/deploy/repo',
        parent: '/home/deploy',
        entries: [],
      };
    });
    const create = vi.fn((input: Record<string, unknown>) => ({
      id: 'p_ssh_new',
      ...input,
      folders: (input.folders as string[] | undefined) ?? [],
      createdAt: 1,
      updatedAt: 1,
    }));

    installFakeApi({
      'harness.recentCwds': () => [],
      'project.sshConfigHosts': () => [
        {
          alias: 'staging',
          hostName: 'staging.internal',
          user: 'dev',
          port: 2200,
          identityFile: '~/.ssh/id_staging',
        },
      ],
      'project.sshTest': (input) => sshTest(input),
      'project.sshListDir': (input) => sshListDir(input as { path?: string }),
      'project.create': (input) => create(input as Record<string, unknown>),
    });

    const onClose = vi.fn();
    const r = render(<ProjectDialog onClose={onClose} />);

    // 分段控件使用 block 等分宽度
    expect(r.getByTestId('project-kind-tabs').className).toContain('cd-tabs--block');

    // 切到「远程」标签
    fireEvent.click(r.getByTestId('project-kind-ssh'));
    const cfgSelect = (await r.findByTestId('project-ssh-config-select')) as HTMLSelectElement;

    // 从卡片头部选择 ~/.ssh/config 主机
    fireEvent.change(cfgSelect, { target: { value: 'staging' } });
    expect((r.getByTestId('project-ssh-host') as HTMLInputElement).value).toBe('staging.internal');
    expect((r.getByTestId('project-ssh-user') as HTMLInputElement).value).toBe('dev');
    expect((r.getByTestId('project-ssh-port') as HTMLInputElement).value).toBe('2200');

    // 粘贴 user@host:port 自动解析覆盖
    fireEvent.change(r.getByTestId('project-ssh-host'), {
      target: { value: 'deploy@example.com:2222' },
    });
    expect((r.getByTestId('project-ssh-host') as HTMLInputElement).value).toBe('example.com');
    expect((r.getByTestId('project-ssh-user') as HTMLInputElement).value).toBe('deploy');
    expect((r.getByTestId('project-ssh-port') as HTMLInputElement).value).toBe('2222');

    // 测试连接
    fireEvent.click(r.getByTestId('project-ssh-test'));
    await waitFor(() => expect(sshTest).toHaveBeenCalledTimes(1));
    const status = await r.findByTestId('project-ssh-test-status');
    expect(status.textContent).toContain('/home/deploy');

    // 远程目录浏览器直接嵌入 project-folders 容器内
    fireEvent.click(r.getByTestId('project-ssh-browse-open'));
    const browser = await r.findByTestId('project-ssh-browser');
    expect(r.getByTestId('project-folders').contains(browser)).toBe(true);
    const entry = await r.findByTestId('project-ssh-browser-entry');
    expect(entry.textContent).toContain('repo');
    fireEvent.click(entry);
    await waitFor(() => expect(sshListDir).toHaveBeenCalledTimes(2));

    // 选择当前远程目录
    fireEvent.click(r.getByTestId('project-ssh-browser-select'));
    await waitFor(() => expect(r.getAllByTestId('project-folder')).toHaveLength(1));

    // 提交创建远程 SSH 项目
    fireEvent.click(r.getByTestId('project-submit'));
    await waitFor(() =>
      expect(create).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'repo',
          kind: 'ssh',
          primary: '/home/deploy/repo',
          folders: [],
          ssh: expect.objectContaining({
            host: 'example.com',
            port: 2222,
            user: 'deploy',
            authKind: 'config',
          }),
        }),
      ),
    );
    expect(onClose).toHaveBeenCalled();
  });

  it('focuses host input when browsing with empty host and toggles manual path entry cleanly', async () => {
    installFakeApi({
      'harness.recentCwds': () => [],
      'project.sshConfigHosts': () => [],
    });

    const r = render(<ProjectDialog initialKind="ssh" onClose={() => undefined} />);
    const hostInput = r.getByTestId('project-ssh-host') as HTMLInputElement;

    // 空主机点击「添加远程目录」提示错误并聚焦主机输入框
    fireEvent.click(r.getByTestId('project-ssh-browse-open'));
    expect((await r.findByTestId('project-error')).textContent).toBeTruthy();
    expect(document.activeElement).toBe(hostInput);

    // 默认折叠手动输入路径，点击后展开并可添加
    expect(r.queryByTestId('project-ssh-manual-path')).toBeNull();
    fireEvent.click(r.getByTestId('project-ssh-manual-toggle'));
    const manualInput = await r.findByTestId('project-ssh-manual-path');
    fireEvent.change(manualInput, { target: { value: '/srv/custom' } });
    fireEvent.click(r.getByTestId('project-ssh-add-manual'));
    await waitFor(() => expect(r.getAllByTestId('project-folder')).toHaveLength(1));
  });

  it('supports initialSsh prefill and edits existing SSH project without password re-entry', async () => {
    const update = vi.fn((input: Record<string, unknown>) => ({
      ...existingSshProject,
      ...input,
    }));
    installFakeApi({
      'harness.recentCwds': () => [],
      'project.sshConfigHosts': () => [],
      'project.update': (input) => update(input as Record<string, unknown>),
    });

    const prefill = render(
      <ProjectDialog
        initialKind="ssh"
        initialSsh={{ host: 'box.dev', user: 'alice', port: 2202, configAlias: 'box' }}
        onClose={() => undefined}
      />,
    );
    expect((prefill.getByTestId('project-ssh-host') as HTMLInputElement).value).toBe('box.dev');
    expect((prefill.getByTestId('project-ssh-user') as HTMLInputElement).value).toBe('alice');
    expect((prefill.getByTestId('project-ssh-port') as HTMLInputElement).value).toBe('2202');
    prefill.unmount();

    const onClose = vi.fn();
    const r = render(<ProjectDialog project={existingSshProject} onClose={onClose} />);
    const pwdInput = r.getByTestId('project-ssh-password') as HTMLInputElement;
    expect(pwdInput.value).toBe('');

    fireEvent.change(r.getByTestId('project-name'), { target: { value: 'prod-api-renamed' } });
    fireEvent.click(r.getByTestId('project-submit'));

    await waitFor(() =>
      expect(update).toHaveBeenCalledWith(
        expect.objectContaining({
          id: 'p_ssh_1',
          name: 'prod-api-renamed',
          kind: 'ssh',
          primary: 'ssh://ubuntu@prod.internal:2222/srv/app',
          ssh: expect.objectContaining({
            host: 'prod.internal',
            port: 2222,
            user: 'ubuntu',
            authKind: 'password',
          }),
        }),
      ),
    );
    const payload = update.mock.calls[0]?.[0] as { ssh?: { password?: string } };
    expect(payload.ssh?.password).toBeUndefined();
    expect(onClose).toHaveBeenCalled();
  });
});

describe('3-column NewChatContext bar', () => {
  const makeState = (projectId: string, cwd: string): HarnessTabsState => {
    const cliTab: HarnessTabMeta = {
      id: 'cx',
      title: 'X',
      backend: SAMPLE_CLI,
      cwd,
      projectId,
      cliSessionId: null,
      status: 'idle',
      unread: 0,
      createdAt: 0,
      updatedAt: 0,
    };
    return {
      tabs: [
        {
          id: 'main',
          title: 'Main',
          backend: 'nomi',
          cwd: '/docs',
          cliSessionId: null,
          status: 'idle',
          unread: 0,
          createdAt: 0,
          updatedAt: 0,
        },
        cliTab,
      ],
      activeTabId: 'cx',
      running: 0,
      queued: 0,
    };
  };

  it('switches between local and SSH environments, scopes project picker, and opens remote ProjectDialog', async () => {
    __setProjectsForTest([localProject, existingSshProject, secondSshProject]);
    let current = makeState(localProject.id, localProject.primary);
    const invoke = vi.fn(async (ch: string, input?: Record<string, unknown>) => {
      if (ch === 'harness.tabs') return current;
      if (ch === 'harness.state') return { backend: 'nomi', cwd: '/w', bins: {} };
      if (ch === 'providers.state')
        return { providers: [], envProviders: [], routes: {}, roles: [], encryption: 'none' };
      if (ch === 'harness.gitBranch') return { branch: 'release/2.6.12', gitRoot: input?.cwd };
      if (ch === 'harness.gitRepos') return [];
      if (ch === 'harness.tabMessages') return [];
      if (ch === 'harness.recentCwds') return [];
      if (ch === 'project.sshConfigHosts') return [];
      if (ch === 'harness.tabProject') {
        const nextId = input?.projectId as string;
        current = makeState(
          nextId,
          nextId === localProject.id ? localProject.primary : existingSshProject.primary,
        );
        return {};
      }
      return {};
    });
    installFakeApi(invoke);

    const r = render(
      <HarnessTabsProvider>
        <NewChatContext />
      </HarnessTabsProvider>,
    );

    // 初始三栏：此计算机 | nomi-local | release/2.6.12
    await waitFor(() => expect(r.getByTestId('new-chat-env-name').textContent).toBe('此计算机'));
    expect(r.getByTestId('cli-project-name').textContent).toBe('nomi-local');
    await waitFor(() =>
      expect(r.getByTestId('new-chat-branch-button').textContent).toBe('release/2.6.12'),
    );

    // 第 2 栏只显示本地项目
    fireEvent.click(r.getByTestId('cli-project-button'));
    const localItems = await r.findAllByTestId('project-picker-item');
    expect(localItems).toHaveLength(1);
    expect(localItems[0]!.textContent).toContain('nomi-local');
    fireEvent.keyDown(window, { key: 'Escape' });

    // 第 1 栏切换到远程主机
    fireEvent.click(r.getByTestId('new-chat-env-button'));
    const sshHost = await r.findByTestId('env-picker-ssh-host');
    expect(sshHost.textContent).toContain('ubuntu@prod.internal:2222');
    fireEvent.click(sshHost);

    await waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('harness.tabProject', {
        id: 'cx',
        projectId: 'p_ssh_1',
        carry: false,
      }),
    );

    // 直接渲染远程项目态验证 3 栏显示与项目过滤
    r.unmount();
    current = makeState(existingSshProject.id, existingSshProject.primary);
    const r2 = render(
      <HarnessTabsProvider>
        <NewChatContext />
      </HarnessTabsProvider>,
    );
    await waitFor(() =>
      expect(r2.getByTestId('new-chat-env-name').textContent).toBe('ubuntu@prod.internal:2222'),
    );
    expect(r2.getByTestId('cli-project-name').textContent).toBe('prod-api');
    await waitFor(() =>
      expect(r2.getByTestId('new-chat-branch-button').textContent).toBe('release/2.6.12'),
    );

    fireEvent.click(r2.getByTestId('cli-project-button'));
    const sshItems = await r2.findAllByTestId('project-picker-item');
    expect(sshItems).toHaveLength(2);
    fireEvent.keyDown(window, { key: 'Escape' });

    // 从环境菜单点击「新建远程项目…」直接打开远程创建弹窗
    fireEvent.click(r2.getByTestId('new-chat-env-button'));
    fireEvent.click(await r2.findByTestId('new-chat-env-new-ssh'));
    expect(await r2.findByTestId('project-ssh-card')).toBeTruthy();
  });
});

describe('NewChatMenu with remote SSH projects', () => {
  it('keeps CLIs enabled and visible when remoteProject is true despite null local bins', () => {
    const r = render(
      <NewChatMenu
        backends={['nomi', SAMPLE_CLI]}
        bins={{ [SAMPLE_CLI]: null }}
        strictBins
        remoteProject
        onPick={vi.fn()}
        customization={{
          hideUninstalled: true,
          customBackends: null,
          sidebarAgentOrder: null,
          onHideUninstalledChange: vi.fn(),
          onCustomBackendsChange: vi.fn(),
          onReset: vi.fn(),
        }}
      />,
    );

    const cliBtn = r.getByTestId(`new-chat-${SAMPLE_CLI}`) as HTMLButtonElement;
    expect(cliBtn.disabled).toBe(false);
    expect(r.queryByTestId('new-chat-hidden-count')).toBeNull();
  });

  it('infers remote mode from project.chosen pointing to an SSH project', () => {
    __setProjectsForTest([existingSshProject]);
    const r = render(
      <NewChatMenu
        backends={['nomi', SAMPLE_CLI]}
        bins={{ [SAMPLE_CLI]: null }}
        strictBins
        project={{ chosen: existingSshProject.id, set: vi.fn() }}
        onPick={vi.fn()}
      />,
    );

    const cliBtn = r.getByTestId(`new-chat-${SAMPLE_CLI}`) as HTMLButtonElement;
    expect(cliBtn.disabled).toBe(false);
  });
});
