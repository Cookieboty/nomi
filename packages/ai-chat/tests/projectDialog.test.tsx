// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ProjectDialog } from '../src/components/ProjectDialog';
import type { Project } from '../src/services/projects';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/components/ConfirmDialog', () => ({
  confirmDialog: vi.fn(async () => true),
  promptDialog: vi.fn(async () => null),
}));

afterEach(() => {
  cleanup();
  resetFakeApi();
});

const sampleProject: Project = {
  id: 'p1',
  name: 'nomi',
  color: 'blue',
  primary: '/work/nomi',
  folders: ['/work/extra'],
  createdAt: 1,
  updatedAt: 1,
};

describe('ProjectDialog (#537 multi-folder, #538 rules/skills, #539 color)', () => {
  it('keeps primary folder single-select, picks multiple additional folders, and saves project color', async () => {
    const pickDir = vi.fn(() => '/work/alpha');
    const pickDirs = vi.fn(() => ['/work/beta', '/work/gamma', '/work/alpha', '/work/beta']);
    const create = vi.fn((input: Record<string, unknown>) => ({
      id: 'p_new',
      ...input,
      createdAt: 1,
      updatedAt: 1,
    }));
    installFakeApi({
      'harness.recentCwds': () => [],
      'harness.pickDir': pickDir,
      'harness.pickDirs': pickDirs,
      'project.create': (input) => create(input as Record<string, unknown>),
    });

    const onClose = vi.fn();
    const r = render(<ProjectDialog onClose={onClose} />);

    // 空列表选主文件夹：只能单选 pickDir，不能走 pickDirs
    fireEvent.click(r.getByTestId('project-add-folder'));
    await waitFor(() => expect(r.getAllByTestId('project-folder')).toHaveLength(1));
    expect(pickDir).toHaveBeenCalledTimes(1);
    expect(pickDirs).not.toHaveBeenCalled();

    // 无最近目录：已有主文件夹后添加附加文件夹直接走多选 pickDirs，不再弹只有「选择文件夹…」的菜单
    fireEvent.click(r.getByTestId('project-add-folder'));
    await waitFor(() => expect(r.getAllByTestId('project-folder')).toHaveLength(3));
    expect(r.queryByTestId('project-add-menu')).toBeNull();
    expect(pickDir).toHaveBeenCalledTimes(1);
    expect(pickDirs).toHaveBeenCalledTimes(1);

    fireEvent.click(r.getByTestId('project-color-purple'));
    fireEvent.click(r.getByTestId('project-submit'));

    await waitFor(() =>
      expect(create).toHaveBeenCalledWith({
        name: 'alpha',
        color: 'purple',
        primary: '/work/alpha',
        folders: ['/work/beta', '/work/gamma'],
      }),
    );
    expect(onClose).toHaveBeenCalled();
  });

  it('does not fall back to single pickDir when multi pickDirs is cancelled', async () => {
    const pickDir = vi.fn(() => '/work/alpha');
    const pickDirs = vi.fn(() => []);
    installFakeApi({
      'harness.recentCwds': () => [],
      'harness.pickDir': pickDir,
      'harness.pickDirs': pickDirs,
    });

    const r = render(<ProjectDialog project={sampleProject} onClose={() => undefined} />);
    fireEvent.click(r.getByTestId('project-add-folder'));

    await waitFor(() => expect(pickDirs).toHaveBeenCalledTimes(1));
    expect(r.queryByTestId('project-add-menu')).toBeNull();
    expect(pickDir).not.toHaveBeenCalled();
    expect(r.getAllByTestId('project-folder')).toHaveLength(2);
  });

  it('shows recent folders dropdown only when available recent dirs exist, then falls back to picker once exhausted', async () => {
    const pickDir = vi.fn(() => '/work/alpha');
    const pickDirs = vi.fn(() => ['/work/beta']);
    installFakeApi({
      'harness.recentCwds': () => ['/work/recent-a'],
      'harness.pickDir': pickDir,
      'harness.pickDirs': pickDirs,
    });

    const r = render(<ProjectDialog onClose={() => undefined} />);
    const toggle = await r.findByTestId('project-add-recent-toggle');
    fireEvent.click(toggle);

    const recentBtn = await r.findByTestId('project-add-recent');
    expect(r.getByTestId('project-add-browse')).toBeTruthy();
    fireEvent.click(recentBtn);

    await waitFor(() => expect(r.getAllByTestId('project-folder')).toHaveLength(1));
    expect(pickDir).not.toHaveBeenCalled();

    // 唯一的最近目录已加入列表：再点「添加文件夹」无可用最近目录，直接打开多选系统选择器
    fireEvent.click(r.getByTestId('project-add-folder'));
    await waitFor(() => expect(pickDirs).toHaveBeenCalledTimes(1));
    expect(r.queryByTestId('project-add-menu')).toBeNull();
    await waitFor(() => expect(r.getAllByTestId('project-folder')).toHaveLength(2));
  });

  it('clears project color and manages rules & skills tabs in edit mode', async () => {
    const update = vi.fn((input: Record<string, unknown>) => ({
      ...sampleProject,
      ...input,
    }));
    const ruleWrite = vi.fn(() => ({ ok: true }));
    const ruleDelete = vi.fn(() => ({ ok: true }));
    const skillSave = vi.fn((input: Record<string, unknown>) => ({
      scopeDir: input.scopeDir,
      meta: input.meta,
    }));
    const skillDelete = vi.fn(() => ({ ok: true }));

    let rules = [
      { path: 'AGENTS.md', exists: true, size: 12 },
      { path: 'CLAUDE.md', exists: false, size: 0 },
    ];
    let skills = [
      {
        scopeDir: '.agents/skills',
        name: 'lint-check',
        description: 'Run lint',
        path: '.agents/skills/lint-check/SKILL.md',
        fileCount: 0,
      },
    ];

    installFakeApi({
      'project.update': (input) => update(input as Record<string, unknown>),
      'project.rulesList': () => rules,
      'project.ruleRead': (input) => {
        const { path } = input as { path: string };
        return path === 'AGENTS.md'
          ? { path, exists: true, content: '# Existing rules' }
          : { path, exists: false, content: '' };
      },
      'project.ruleWrite': (input) => {
        rules = rules.map((f) => (f.path === 'AGENTS.md' ? { ...f, exists: true } : f));
        return ruleWrite(input as Record<string, unknown>);
      },
      'project.ruleDelete': (input) => {
        rules = rules.map((f) => (f.path === 'AGENTS.md' ? { ...f, exists: false } : f));
        return ruleDelete(input as Record<string, unknown>);
      },
      'project.skillsList': () => skills,
      'project.skillRead': (input) => {
        const arg = input as { scopeDir: string; name: string };
        const found = skills.find((s) => s.scopeDir === arg.scopeDir && s.name === arg.name);
        return {
          scopeDir: arg.scopeDir,
          meta: { name: found?.name ?? arg.name, description: found?.description ?? '' },
          body: arg.name === 'deploy-check' ? 'Run steps' : 'pnpm lint',
          files: [],
        };
      },
      'project.skillSave': (input) => {
        const arg = input as { scopeDir: string; meta: { name: string; description: string } };
        skills = [
          ...skills,
          {
            scopeDir: arg.scopeDir,
            name: arg.meta.name,
            description: arg.meta.description,
            path: `${arg.scopeDir}/${arg.meta.name}/SKILL.md`,
            fileCount: 0,
          },
        ];
        return skillSave(arg);
      },
      'project.skillDelete': (input) => {
        const arg = input as { name: string };
        skills = skills.filter((s) => s.name !== arg.name);
        return skillDelete(arg);
      },
    });

    const r = render(<ProjectDialog project={sampleProject} onClose={() => undefined} />);

    // Clear color in Basic tab
    fireEvent.click(r.getByTestId('project-color-none'));
    fireEvent.click(r.getByTestId('project-submit'));
    await waitFor(() =>
      expect(update).toHaveBeenCalledWith(expect.objectContaining({ id: 'p1', color: '' })),
    );

    // Switch to Rules tab
    fireEvent.click(r.getByTestId('project-tab-rules'));
    const editor = (await r.findByTestId('project-rule-editor')) as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe('# Existing rules'));
    fireEvent.change(editor, { target: { value: '# Updated rules' } });
    fireEvent.click(r.getByTestId('project-rule-save'));
    await waitFor(() =>
      expect(ruleWrite).toHaveBeenCalledWith({
        projectId: 'p1',
        path: 'AGENTS.md',
        content: '# Updated rules',
      }),
    );
    fireEvent.click(r.getByTestId('project-rule-delete'));
    await waitFor(() =>
      expect(ruleDelete).toHaveBeenCalledWith({ projectId: 'p1', path: 'AGENTS.md' }),
    );

    // Switch to Skills tab
    fireEvent.click(r.getByTestId('project-tab-skills'));
    await waitFor(() =>
      expect((r.getByTestId('project-skill-name') as HTMLInputElement).value).toBe('lint-check'),
    );
    fireEvent.click(r.getByTestId('project-skill-new'));
    fireEvent.change(r.getByTestId('project-skill-scope'), {
      target: { value: '.claude/skills' },
    });
    fireEvent.change(r.getByTestId('project-skill-name'), { target: { value: 'deploy-check' } });
    fireEvent.change(r.getByTestId('project-skill-desc'), { target: { value: 'Check deploy' } });
    fireEvent.change(r.getByTestId('project-skill-body'), { target: { value: 'Run steps' } });
    fireEvent.click(r.getByTestId('project-skill-save'));
    await waitFor(() =>
      expect(skillSave).toHaveBeenCalledWith(
        expect.objectContaining({
          projectId: 'p1',
          scopeDir: '.claude/skills',
          meta: { name: 'deploy-check', description: 'Check deploy', version: undefined },
          body: 'Run steps',
        }),
      ),
    );
    await waitFor(() =>
      expect((r.getByTestId('project-skill-name') as HTMLInputElement).value).toBe('deploy-check'),
    );
    fireEvent.click(r.getByTestId('project-skill-delete'));
    await waitFor(() =>
      expect(skillDelete).toHaveBeenCalledWith({
        projectId: 'p1',
        scopeDir: '.claude/skills',
        name: 'deploy-check',
      }),
    );
  });

  it('uses opened disk folder name rather than frontmatter name for save and delete', async () => {
    const skillSave = vi.fn((input: Record<string, unknown>) => ({
      scopeDir: input.scopeDir,
      meta: input.meta,
    }));
    const skillDelete = vi.fn(() => ({ ok: true }));

    let skills = [
      {
        scopeDir: '.agents/skills',
        name: 'disk-folder',
        description: 'Actual folder skill',
        path: '.agents/skills/disk-folder/SKILL.md',
        fileCount: 0,
      },
    ];

    installFakeApi({
      'project.rulesList': () => [],
      'project.skillsList': () => skills,
      'project.skillRead': (input) => {
        const arg = input as { scopeDir: string; name: string };
        return {
          scopeDir: arg.scopeDir,
          // Deliberately mismatch declared meta.name vs disk folder name
          meta: { name: 'declared-other', description: 'Actual folder skill' },
          body: 'Initial body',
          files: [],
        };
      },
      'project.skillSave': (input) => {
        const arg = input as { scopeDir: string; meta: { name: string } };
        return skillSave(arg);
      },
      'project.skillDelete': (input) => {
        const arg = input as { name: string };
        skills = skills.filter((s) => s.name !== arg.name);
        return skillDelete(arg);
      },
    });

    const r = render(<ProjectDialog project={sampleProject} onClose={() => undefined} />);
    fireEvent.click(r.getByTestId('project-tab-skills'));

    const item = await r.findByTestId('project-skill-item-disk-folder');
    await waitFor(() => expect(item.getAttribute('data-active')).toBe('true'));

    fireEvent.change(r.getByTestId('project-skill-body'), { target: { value: 'Edited body' } });
    fireEvent.click(r.getByTestId('project-skill-save'));
    await waitFor(() =>
      expect(skillSave).toHaveBeenCalledWith(
        expect.objectContaining({
          projectId: 'p1',
          scopeDir: '.agents/skills',
          originalName: 'disk-folder',
        }),
      ),
    );

    // Re-open mismatched skill and delete immediately: must target disk folder, not frontmatter name
    const diskItem = await r.findByTestId('project-skill-item-disk-folder');
    fireEvent.click(diskItem);
    await waitFor(() => expect(diskItem.getAttribute('data-active')).toBe('true'));
    fireEvent.click(r.getByTestId('project-skill-delete'));
    await waitFor(() =>
      expect(skillDelete).toHaveBeenCalledWith({
        projectId: 'p1',
        scopeDir: '.agents/skills',
        name: 'disk-folder',
      }),
    );
  });

  it('renders on the top modal layer with elevated AddFolderMenu and Select dropdowns', async () => {
    installFakeApi({
      'harness.recentCwds': () => ['/work/recent-a'],
      'project.sshConfigHosts': () => [],
    });

    const r = render(<ProjectDialog onClose={() => undefined} />);
    const overlay = r.getByTestId('project-dialog-overlay');
    expect(overlay.classList.contains('cd-modal-overlay--top')).toBe(true);

    // 打开最近目录菜单：必须标记 data-nested-popover="true"
    fireEvent.click(await r.findByTestId('project-add-recent-toggle'));
    const addMenu = await waitFor(() => r.getByTestId('project-add-menu'));
    expect(addMenu.getAttribute('data-nested-popover')).toBe('true');

    // 切到远程 Tab 打开认证方式 Select：弹出菜单必须带 cd-dropdown__menu--top-layer
    fireEvent.click(r.getByTestId('project-kind-ssh'));
    const authSelect = await waitFor(() => r.getByTestId('project-ssh-auth'));
    const authTrigger = authSelect.closest('.cd-dropdown')?.querySelector('button');
    expect(authTrigger).toBeTruthy();
    fireEvent.click(authTrigger!);
    await waitFor(() => {
      const dropdownMenu = document.querySelector('.cd-dropdown__menu');
      expect(dropdownMenu?.classList.contains('cd-dropdown__menu--top-layer')).toBe(true);
    });
  });
});
