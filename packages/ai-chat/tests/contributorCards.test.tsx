// @vitest-environment happy-dom
import * as cardsRender from '@nomi-ai/contributor-cards/render';
import type { CardEdition } from '@nomi-ai/contributor-cards/render';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { AboutSection } from '../src/components/SettingsView/AboutSection';
import { ContributorCardsModal } from '../src/components/SettingsView/ContributorCardsModal';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

vi.mock('@nomi-ai/contributor-cards/render', async () => {
  const actual = await vi.importActual('@nomi-ai/contributor-cards/render');
  return {
    ...actual,
    loadAvatarDataUrl: vi.fn(async () => null),
    rasterizeSvgToPng: vi.fn(async () => new Blob(['png'], { type: 'image/png' })),
  };
});

const edition: CardEdition = {
  repo: 'Cookieboty/nomi-ai',
  editionYear: 2026,
  generatedAt: '2026-12-05T00:00:00.000Z',
  permissions: 'resolved',
  cards: [
    {
      id: 2,
      login: 'ada',
      displayName: 'Ada',
      avatarUrl: null,
      role: 'Contributor',
      rarity: 'ink',
      rarityLabel: '墨迹 · Ink',
      mergedPrs: 1,
      commits: 3,
      prReviews: 0,
      closedIssues: 5,
      firstContribution: '2025-11-01T00:00:00.000Z',
      sinceLabel: 'Since Nov 2025',
      serial: 'NOMI-2026-#0002',
    },
    {
      id: 1,
      login: 'cookieboty',
      displayName: 'CookieBoty',
      avatarUrl: null,
      role: 'Maintainer',
      rarity: 'core',
      rarityLabel: '核心 · Core',
      mergedPrs: 10,
      commits: 20,
      prReviews: 1,
      closedIssues: 2,
      firstContribution: '2025-05-01T00:00:00.000Z',
      sinceLabel: 'Since May 2025',
      serial: 'NOMI-2026-#0001',
    },
    {
      id: 99,
      login: 'cursoragent',
      displayName: 'Cursor Agent',
      avatarUrl: null,
      role: 'Contributor',
      rarity: 'ink',
      rarityLabel: '墨迹 · Ink',
      mergedPrs: 5,
      commits: 10,
      prReviews: 0,
      closedIssues: 0,
      firstContribution: '2026-01-01T00:00:00.000Z',
      sinceLabel: 'Since Jan 2026',
      serial: 'NOMI-2026-#0003',
    },
  ],
};

const origClipboardItem = Object.getOwnPropertyDescriptor(globalThis, 'ClipboardItem');
const origClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');

afterEach(() => {
  cleanup();
  resetFakeApi();
  localStorage.clear();
  if (origClipboardItem) Object.defineProperty(globalThis, 'ClipboardItem', origClipboardItem);
  else delete (globalThis as Record<string, unknown>).ClipboardItem;
  if (origClipboard) Object.defineProperty(navigator, 'clipboard', origClipboard);
  else delete (navigator as unknown as Record<string, unknown>).clipboard;
  vi.restoreAllMocks();
});

describe('贡献者卡', () => {
  it('关于页默认只渲染轻量入口，点击后懒加载弹窗', async () => {
    installFakeApi({
      'updates.get': () => ({ status: 'idle', currentVersion: '2.5.13', autoCheck: true }),
    });
    render(<AboutSection />);
    expect(screen.queryByTestId('contributor-cards-modal')).toBeNull();
    const openBtn = screen.getByTestId('about-open-contributor-cards');
    fireEvent.click(openBtn);
    expect(await screen.findByTestId('contributor-cards-modal')).toBeTruthy();
    expect(screen.getByTestId('contributor-cards').textContent).toContain(
      '每一份提交与反馈，都在推动项目向前',
    );
  });

  it('过滤编码代理，按用户名动态渲染科技卡面（含画像标签、Issues、条码），未知账号提示缺失', () => {
    render(<ContributorCardsModal open={true} onClose={() => {}} edition={edition} />);
    expect(screen.queryByText(/@cursoragent/)).toBeNull();

    fireEvent.change(screen.getByTestId('contributor-cards-login'), {
      target: { value: '@ada' },
    });
    fireEvent.click(screen.getByTestId('contributor-cards-view'));

    const preview = screen.getByTestId('contributor-cards-preview');
    expect(preview.tagName.toLowerCase()).toBe('svg');
    expect(preview.getAttribute('data-theme')).toBe('cyber');
    expect(preview.textContent).toContain('NOMI-2026-#0002');
    expect(preview.textContent).toContain('ISSUES');
    expect(preview.textContent).toContain('5');
    expect(preview.textContent).toContain('ISSUE HUNTER');
    expect(preview.textContent).toContain('SIG //');
    expect(preview.textContent).not.toContain('percentile');

    fireEvent.change(screen.getByTestId('contributor-cards-login'), {
      target: { value: 'nobody' },
    });
    fireEvent.click(screen.getByTestId('contributor-cards-view'));
    expect(screen.getByTestId('contributor-cards-missing').textContent).toContain('没有这个账号');
  });

  it('支持实时切换多套卡面风格并按快照顺序选人', () => {
    render(<ContributorCardsModal open={true} onClose={() => {}} edition={edition} />);
    const buttons = screen.getAllByRole('button', { name: /@/ });
    expect(buttons.map((button) => button.textContent)).toEqual([
      'AAda@ada · 墨迹 · Ink',
      'CCookieBoty@cookieboty · 核心 · Core',
    ]);
    fireEvent.click(buttons[1]!);
    let preview = screen.getByTestId('contributor-cards-preview');
    expect(preview.textContent).toContain('NOMI-2026-#0001');
    expect(preview.textContent).toContain('MAINTAINER');
    expect(preview.textContent).toContain('PROJECT ARCHITECT');

    fireEvent.click(screen.getByTestId('contributor-cards-theme-holo'));
    preview = screen.getByTestId('contributor-cards-preview');
    expect(preview.getAttribute('data-theme')).toBe('holo');
    expect(preview.textContent).toContain('PRISM HOLO');

    fireEvent.click(screen.getByTestId('contributor-cards-theme-terminal'));
    preview = screen.getByTestId('contributor-cards-preview');
    expect(preview.getAttribute('data-theme')).toBe('terminal');
    expect(preview.textContent).toContain('TERMINAL BLUEPRINT');

    fireEvent.click(screen.getByTestId('contributor-cards-theme-atelier'));
    preview = screen.getByTestId('contributor-cards-preview');
    expect(preview.getAttribute('data-theme')).toBe('atelier');
    expect(preview.textContent).toContain('WARM ATELIER');
  });

  it('按需下载 SVG/PNG，并在复制失败时说明可以改下 PNG', async () => {
    const create = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:card');
    vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
    render(<ContributorCardsModal open={true} onClose={() => {}} edition={edition} />);
    fireEvent.change(screen.getByTestId('contributor-cards-login'), { target: { value: 'ada' } });
    fireEvent.click(screen.getByTestId('contributor-cards-view'));

    fireEvent.click(screen.getByTestId('contributor-cards-svg'));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByTestId('contributor-cards-png'));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(2));

    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { write: vi.fn(async () => Promise.reject(new Error('no'))) },
    });
    fireEvent.click(screen.getByTestId('contributor-cards-copy'));
    expect(await screen.findByTestId('contributor-cards-notice')).toHaveProperty(
      'textContent',
      '没有复制成功，可以改用下载 PNG。',
    );
  });

  it('点击复制时在手势同步调用栈内直接发起剪贴板写入（ClipboardItem 接收 PNG Promise）', async () => {
    let resolveRasterize!: (blob: Blob) => void;
    vi.mocked(cardsRender.rasterizeSvgToPng).mockImplementationOnce(
      () =>
        new Promise<Blob>((resolve) => {
          resolveRasterize = resolve;
        }),
    );

    const createdItems: Array<Record<string, unknown>> = [];
    class FakeClipboardItem {
      constructor(readonly items: Record<string, unknown>) {
        createdItems.push(items);
      }
    }
    const write = vi.fn(async (items: FakeClipboardItem[]) => {
      await items[0]!.items['image/png'];
    });
    Object.defineProperty(globalThis, 'ClipboardItem', {
      configurable: true,
      value: FakeClipboardItem,
    });
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { write },
    });

    render(<ContributorCardsModal open={true} onClose={() => {}} edition={edition} />);
    fireEvent.change(screen.getByTestId('contributor-cards-login'), { target: { value: 'ada' } });
    fireEvent.click(screen.getByTestId('contributor-cards-view'));

    fireEvent.click(screen.getByTestId('contributor-cards-copy'));
    expect(write).toHaveBeenCalledTimes(1);
    expect(createdItems).toHaveLength(1);
    expect(createdItems[0]!['image/png']).toBeInstanceOf(Promise);

    await waitFor(() => expect(resolveRasterize).toBeTypeOf('function'));
    const pngBlob = new Blob(['png-bytes'], { type: 'image/png' });
    resolveRasterize(pngBlob);
    await expect(createdItems[0]!['image/png']).resolves.toBe(pngBlob);
    expect(await screen.findByTestId('contributor-cards-notice')).toHaveProperty(
      'textContent',
      '已复制分享图。',
    );
  });
});
