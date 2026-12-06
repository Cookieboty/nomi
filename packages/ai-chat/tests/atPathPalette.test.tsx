// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { AtPathPalette } from '../src/components/AtPathPalette';

afterEach(cleanup);

describe('AtPathPalette', () => {
  it('renders options and empty state', () => {
    const { rerender } = render(
      <AtPathPalette
        options={[
          { path: 'src/App.tsx', kind: 'file', label: 'App.tsx' },
          { path: 'src', kind: 'dir', label: 'src' },
        ]}
        active={0}
        onPick={vi.fn()}
        onHover={vi.fn()}
      />,
    );
    expect(screen.getByTestId('at-path-menu')).toBeTruthy();
    expect(screen.getByText('src/App.tsx')).toBeTruthy();
    expect(screen.getByText('src/')).toBeTruthy();
    expect(screen.getAllByTestId('at-path-item')).toHaveLength(2);
    rerender(<AtPathPalette options={[]} active={0} onPick={vi.fn()} onHover={vi.fn()} />);
    expect(screen.getByTestId('at-path-empty')).toBeTruthy();
  });

  it('renders peer folder badges, unbound fallback, search input, and scope tabs', () => {
    const onSearchChange = vi.fn();
    const onScopeChange = vi.fn();
    render(
      <AtPathPalette
        options={[
          {
            path: 'nomi:c1',
            kind: 'nomi',
            label: '新对话',
            folderName: 'nomi-ai',
            folderPath: '/work/nomi-ai',
            sameWorkspace: true,
            joinable: true,
          },
          {
            path: 'nomi:c2',
            kind: 'nomi',
            label: '新对话',
          },
        ]}
        active={0}
        onPick={vi.fn()}
        onHover={vi.fn()}
        searchQuery=""
        onSearchChange={onSearchChange}
        scope="all"
        onScopeChange={onScopeChange}
        hasPeers
        hasSameDirPeers
        hasFiles
      />,
    );
    const folders = screen.getAllByTestId('at-peer-folder');
    expect(folders[0]?.textContent).toContain('nomi-ai');
    expect(folders[1]?.textContent).toMatch(/未绑定目录|at-peer-no-folder/);

    fireEvent.change(screen.getByTestId('at-path-search'), { target: { value: 'nomi-ai' } });
    expect(onSearchChange).toHaveBeenCalledWith('nomi-ai');

    fireEvent.click(screen.getByTestId('at-scope-same-dir'));
    expect(onScopeChange).toHaveBeenCalledWith('same_dir');
  });
});
