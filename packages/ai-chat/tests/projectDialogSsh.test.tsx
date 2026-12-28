// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { NewChatMenu } from '../src/components/NewChatMenu';
import { ProjectDialog } from '../src/components/ProjectDialog';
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

afterEach(() => {
  cleanup();
  resetFakeApi();
  __resetProjectsForTest();
});

const SAMPLE_CLI: ConversationBackend = CONVERSATION_BACKENDS.find((b) => b !== 'nomi')!;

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

describe('ProjectDialog SSH remote projects', () => {
  it('switches to remote tab, applies ssh config host, parses pasted host spec, tests connection, browses, and creates project', async () => {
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

    // 切到「远程」标签
    fireEvent.click(r.getByTestId('project-kind-ssh'));
    const cfgSelect = (await r.findByTestId('project-ssh-config-select')) as HTMLSelectElement;

    // 选择 ~/.ssh/config 里的主机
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

    // 打开远程目录浏览器并进入子目录
    fireEvent.click(r.getByTestId('project-ssh-browse-open'));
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

  it('edits an existing SSH project without requiring password re-entry', async () => {
    const update = vi.fn((input: Record<string, unknown>) => ({
      ...existingSshProject,
      ...input,
    }));
    installFakeApi({
      'harness.recentCwds': () => [],
      'project.sshConfigHosts': () => [],
      'project.update': (input) => update(input as Record<string, unknown>),
    });

    const onClose = vi.fn();
    const r = render(<ProjectDialog project={existingSshProject} onClose={onClose} />);

    // 编辑已有密码项目时，密码输入框为空但仍可直接保存（不覆盖 keyring 中的密码）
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
