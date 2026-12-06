// @vitest-environment happy-dom
/**
 * 设置 → 隐私与权限 → 手机（docs/design/mobile-control-plane.md）：
 * 开关默认关（读到状态前也是关、不可点）、关着不能配对、开着才生成二维码 / 链接、
 * 链接按口令对待（过期即收起、不进错误消息）、设备列表与撤销（先确认）。
 * 假内核与 diagnosticsSettings.test.tsx 同一套：契约过程名 + 具名入参，事件走 `fake.emit`。
 */
import { ModalHostContext } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { MobileCpSettings } from '../src/components/SettingsView/MobileCpSettings';
import type { MobileCpState } from '../src/services/mobileCpClient';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
// 应用内确认框 → window.confirm：沿用各测试的 confirm mock（真实弹窗由 confirmDialog.test.tsx 覆盖）
vi.mock('../src/components/ConfirmDialog', () => import('./helpers/confirmViaWindow'));

const LINK = 'nomi-phone://pair#' + 'c2VjcmV0LXBhc3N3b3JkLXRva2VuLTEyMzQ1Ng';
const QR = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==';

const off: MobileCpState = {
  enabled: false,
  listening: true,
  address: '127.0.0.1:4711',
  lanAddresses: [],
  advertisedHost: '',
  pairingHost: '127.0.0.1',
  pairingReachability: 'loopback',
  pairingOpen: false,
  pairingSecs: 0,
  discoverable: true,
  devices: [],
  relay: { enabled: false, url: '', hasAccessSecret: false, workers: 0, online: 0, lastError: '' },
};

const on: MobileCpState = {
  ...off,
  enabled: true,
  address: '0.0.0.0:4711',
  lanAddresses: ['192.168.1.20'],
  pairingHost: '192.168.1.20',
  pairingReachability: 'lan',
};

const phone = {
  id: 'd1',
  name: 'Pixel 8',
  createdAt: Date.UTC(2026, 0, 2, 3, 4),
  lastSeenAt: 0,
};

interface Handlers {
  state: unknown;
  allow?: (allow: boolean) => unknown;
  pair?: () => unknown;
  cancel?: () => unknown;
  short?: () => unknown;
  cancelShort?: () => unknown;
  confirm?: (id: string) => unknown;
  reject?: (id: string) => unknown;
  revoke?: (id: string) => unknown;
  advertised?: (host: string) => unknown;
  discoverable?: (on: boolean) => unknown;
  relay?: (input: { enabled: boolean; url: string; accessSecret?: string }) => unknown;
}

function mount(h: Handlers) {
  const api = {
    state: vi.fn(async () => h.state),
    setAllowPhone: vi.fn(async ({ allow }: { allow: boolean }) => {
      const next = allow ? on : off;
      return h.allow ? h.allow(allow) : next;
    }),
    pairingLink: vi.fn(async () =>
      h.pair ? h.pair() : { url: LINK, expiresIn: 300, qrDataUrl: QR },
    ),
    cancelPairing: vi.fn(async () => (h.cancel ? h.cancel() : off)),
    shortCode: vi.fn(async () => (h.short ? h.short() : { code: '7K3M-9Q2P', expiresIn: 300 })),
    cancelShortCode: vi.fn(async () => (h.cancelShort ? h.cancelShort() : on)),
    confirmPair: vi.fn(async ({ id }: { id: string }) =>
      h.confirm
        ? h.confirm(id)
        : { ...on, shortCodeOpen: false, pendingPair: null, devices: [phone] },
    ),
    rejectPair: vi.fn(async ({ id }: { id: string }) =>
      h.reject ? h.reject(id) : { ...on, shortCodeOpen: false, pendingPair: null },
    ),
    revokeDevice: vi.fn(async ({ id }: { id: string }) =>
      h.revoke ? h.revoke(id) : { ...off, devices: [] },
    ),
    setAdvertisedHost: vi.fn(async ({ host }: { host: string }) =>
      h.advertised
        ? h.advertised(host)
        : {
            ...on,
            advertisedHost: host,
            pairingHost: host || '192.168.1.20',
            pairingReachability: host ? 'tunnel' : 'lan',
          },
    ),
    setDiscoverable: vi.fn(async ({ on: value }: { on: boolean }) =>
      h.discoverable ? h.discoverable(value) : { ...on, discoverable: value },
    ),
    setRelay: vi.fn(async (input: { enabled: boolean; url: string; accessSecret?: string }) =>
      h.relay
        ? h.relay(input)
        : {
            ...on,
            relay: {
              enabled: input.enabled,
              url: input.url,
              hasAccessSecret: !!input.accessSecret,
              workers: input.enabled ? 1 : 0,
              online: 0,
              lastError: '',
            },
          },
    ),
  };
  const fake = installFakeApi({
    'mobileCp.setRelay': api.setRelay,
    'mobileCp.state': api.state,
    'mobileCp.setAllowPhone': api.setAllowPhone,
    'mobileCp.setAdvertisedHost': api.setAdvertisedHost,
    'mobileCp.setDiscoverable': api.setDiscoverable,
    'mobileCp.pairingLink': api.pairingLink,
    'mobileCp.cancelPairing': api.cancelPairing,
    'mobileCp.shortCode': api.shortCode,
    'mobileCp.cancelShortCode': api.cancelShortCode,
    'mobileCp.confirmPair': api.confirmPair,
    'mobileCp.rejectPair': api.rejectPair,
    'mobileCp.revokeDevice': api.revokeDevice,
  });
  const r = render(<MobileCpSettings />);
  return { api, fake, r };
}

const switchOf = (r: ReturnType<typeof render>) => r.getByTestId('mobile-allow-switch');

const disclosureParts = (r: ReturnType<typeof render>, testId: string) => {
  const root = r.getByTestId(testId);
  const toggle = root.querySelector('button')!;
  const body = document.getElementById(toggle.getAttribute('aria-controls')!)!;
  return { root, toggle, body };
};

const openDisclosure = (r: ReturnType<typeof render>, testId: string) => {
  const { toggle, body } = disclosureParts(r, testId);
  if (toggle.getAttribute('aria-expanded') !== 'true') fireEvent.click(toggle);
  return { toggle, body };
};

/** window.confirm 的 mock：happy-dom 不一定带着它，照着 privacyTab.test.tsx 直接挂一个函数上去 */
const confirmMock = (answer: boolean): ReturnType<typeof vi.fn> =>
  ((window as unknown as { confirm: unknown }).confirm = vi.fn(() => answer));

afterEach(() => {
  cleanup();
  resetFakeApi();
  vi.restoreAllMocks();
});

describe('MobileCpSettings：开关', () => {
  it('默认关：读到状态前也是关且不可点；读到关闭状态后说明只在本机监听、配对不可用', async () => {
    const { r } = mount({ state: off });
    const sw = switchOf(r);
    // 还没有状态：永远是关，绝不会先显示成开
    expect(sw.getAttribute('aria-checked')).toBe('false');
    expect(sw.hasAttribute('disabled')).toBe(true);
    await waitFor(() => expect(sw.hasAttribute('disabled')).toBe(false));
    expect(sw.getAttribute('aria-checked')).toBe('false');
    expect(r.getByTestId('mobile-off-hint').textContent).toContain('本机');
    // 关着：配对按钮禁用，不会显示弹窗或二维码
    expect(r.getByTestId('mobile-pair-open').hasAttribute('disabled')).toBe(true);
    expect(r.queryByTestId('mobile-pair-modal')).toBeNull();
    expect(r.queryByTestId('mobile-pairing-qr')).toBeNull();
    expect(r.getByTestId('mobile-devices').textContent).toBe('还没有配对的手机。');
    expect(r.queryByText(/诺米|Nomi/)).toBeNull();
  });

  it('读不到状态时保持关，不默认打开，并提示具体错误', async () => {
    installFakeApi({
      'mobileCp.state': () => {
        throw new Error('boom');
      },
    });
    const r = render(<MobileCpSettings />);
    const msg = await r.findByTestId('mobile-message');
    expect(msg.textContent).toContain('boom');
    const sw = switchOf(r);
    expect(sw.getAttribute('aria-checked')).toBe('false');
    expect(sw.hasAttribute('disabled')).toBe(true);
  });

  it('打开前先确认（会绑局域网、必须认证）；取消就不发请求', async () => {
    const confirm = confirmMock(false);
    const { api, r } = mount({ state: off });
    const sw = switchOf(r);
    await waitFor(() => expect(sw.hasAttribute('disabled')).toBe(false));
    fireEvent.click(sw);
    await waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(String(confirm.mock.calls[0]![0])).toMatch(/认证/);
    expect(api.setAllowPhone).not.toHaveBeenCalled();
    expect(sw.getAttribute('aria-checked')).toBe('false');
  });

  it('确认后打开：开关转开，配对可用', async () => {
    confirmMock(true);
    const { api, r } = mount({ state: off });
    const sw = switchOf(r);
    await waitFor(() => expect(sw.hasAttribute('disabled')).toBe(false));
    fireEvent.click(sw);
    await waitFor(() => expect(sw.getAttribute('aria-checked')).toBe('true'));
    expect(api.setAllowPhone).toHaveBeenCalledWith({ allow: true });
    expect(r.queryByTestId('mobile-off-hint')).toBeNull();
    expect(r.queryByTestId('mobile-address')).toBeNull();
    expect(r.getByTestId('mobile-route-lan').textContent).toBe('同一 Wi-Fi：可用');
    expect(r.queryByTestId('mobile-relay-configured-badge')).toBeNull();
    expect(r.queryByTestId('mobile-tunnel-configured-badge')).toBeNull();
    expect(r.getByTestId('mobile-pair-open').hasAttribute('disabled')).toBe(false);
  });
});

describe('MobileCpSettings：配对', () => {
  it('关着时没有配对链接：点配对按钮什么也不发，也不打开弹窗', async () => {
    const { api, r } = mount({ state: off });
    await waitFor(() => expect(switchOf(r).hasAttribute('disabled')).toBe(false));
    fireEvent.click(r.getByTestId('mobile-pair-open'));
    await new Promise((res) => setTimeout(res, 10));
    expect(api.pairingLink).not.toHaveBeenCalled();
    expect(r.queryByTestId('mobile-pair-modal')).toBeNull();
    expect(r.queryByTestId('mobile-pairing')).toBeNull();
  });

  it('开着时点「绑定新手机」弹出真正模态框（即便外层 ModalHostContext 为 inline），自动生成二维码与链接；复制走剪贴板', async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    const pairingLink = vi.fn(async () => ({ url: LINK, expiresIn: 300, qrDataUrl: QR }));
    installFakeApi({
      'mobileCp.state': async () => on,
      'mobileCp.pairingLink': pairingLink,
    });
    const r = render(
      <ModalHostContext.Provider value={{ mode: 'inline', hideTitle: true }}>
        <MobileCpSettings />
      </ModalHostContext.Provider>,
    );
    const openBtn = await r.findByTestId('mobile-pair-open');
    await waitFor(() => expect(openBtn.hasAttribute('disabled')).toBe(false));
    fireEvent.click(openBtn);
    const modal = await r.findByTestId('mobile-pair-modal');
    expect(modal.getAttribute('role')).toBe('dialog');
    expect(modal.getAttribute('aria-modal')).toBe('true');
    const img = await r.findByTestId('mobile-pairing-qr');
    expect(img.getAttribute('src')).toBe(QR);
    const link = r.getByTestId('mobile-pairing-link');
    expect(link.textContent).toBe(LINK); // 展示整条，方便手动选中复制
    expect(r.getByTestId('mobile-pairing-left').textContent).toMatch(/\d+/);
    expect(pairingLink).toHaveBeenCalledTimes(1);
    fireEvent.click(r.getByTestId('mobile-copy-link'));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(LINK));
    expect(r.getByTestId('mobile-copy-link').textContent).toBe('已复制');
  });

  it('配对失败在弹窗内显示原因，不显示链接', async () => {
    const { r } = mount({
      state: on,
      pair: () => {
        throw new Error('手机控制面没在监听');
      },
    });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    const msg = await r.findByTestId('mobile-pair-error');
    expect(msg.textContent).toContain('手机控制面没在监听');
    expect(msg.textContent).not.toContain('nomi-phone://');
    expect(r.queryByTestId('mobile-pairing')).toBeNull();
  });

  it('本地倒计时到 0：丢掉二维码与链接，只在弹窗内提示已过期', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const { r } = mount({ state: on, pair: () => ({ url: LINK, expiresIn: 2, qrDataUrl: QR }) });
      fireEvent.click(await r.findByTestId('mobile-pair-open'));
      expect(await r.findByTestId('mobile-pairing-qr')).toBeTruthy();
      fireEvent.click(r.getByTestId('mobile-regen'));
      await waitFor(() => expect(r.getByTestId('mobile-pairing-left').textContent).toContain('2'));
      await vi.advanceTimersByTimeAsync(2100);
      await waitFor(() => expect(r.queryByTestId('mobile-pairing')).toBeNull());
      expect(r.queryByTestId('mobile-pairing')).toBeNull();
      expect(r.queryByTestId('mobile-pairing-qr')).toBeNull();
      expect(r.getByTestId('mobile-pairing-expired').textContent).toContain('已过期');
      expect(r.container.textContent).not.toContain(LINK);
    } finally {
      vi.useRealTimers();
    }
  });

  it('关闭弹窗：调 cancelPairing 并关闭弹窗', async () => {
    const { api, r } = mount({ state: { ...on, pairingOpen: true, pairingSecs: 120 } });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    const modal = await r.findByTestId('mobile-pair-modal');
    fireEvent.click(within(modal).getByRole('button', { name: '关闭' }));
    // 契约过程没有入参：client 就是不带参数地调一次
    await waitFor(() => expect(api.cancelPairing).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(r.queryByTestId('mobile-pair-modal')).toBeNull());
    expect(r.queryByTestId('mobile-pairing')).toBeNull();
  });

  it('按 Esc 关闭弹窗：同样作废口令并关闭弹窗', async () => {
    const { api, r } = mount({ state: on });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    await r.findByTestId('mobile-pairing-qr');
    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => expect(api.cancelPairing).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(r.queryByTestId('mobile-pair-modal')).toBeNull());
  });

  it('开关被关（事件）：弹窗关闭、手里的链接立即丢掉', async () => {
    const { fake, r } = mount({ state: on });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    expect(await r.findByTestId('mobile-pairing-qr')).toBeTruthy();
    await fake.emit('mobileCp.changed', off);
    await waitFor(() => expect(r.queryByTestId('mobile-pair-modal')).toBeNull());
    expect(r.queryByTestId('mobile-pairing')).toBeNull();
    expect(switchOf(r).getAttribute('aria-checked')).toBe('false');
    expect(r.getByTestId('mobile-pair-open').hasAttribute('disabled')).toBe(true);
  });
});

describe('MobileCpSettings：短码配对', () => {
  it('显示短码：切到配对码模式后调 shortCode，短码只出现在展示区', async () => {
    const { api, r } = mount({ state: on });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    fireEvent.click(await r.findByTestId('mobile-short-code-button'));
    await waitFor(() => expect(api.shortCode).toHaveBeenCalledTimes(1));
    expect(r.getByTestId('mobile-short-code-value').textContent).toBe('7K3M-9Q2P');
    expect(r.queryByText('7K3M-9Q2P', { selector: '[data-testid="mobile-message"]' })).toBeNull();
  });

  it('短码模式下关闭弹窗：调 cancelShortCode 并关闭弹窗', async () => {
    const { api, r } = mount({
      state: on,
      cancelShort: () => ({ ...on, shortCodeOpen: false }),
    });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    fireEvent.click(await r.findByTestId('mobile-short-code-button'));
    await r.findByTestId('mobile-short-code');
    const modal = r.getByTestId('mobile-pair-modal');
    fireEvent.click(within(modal).getByRole('button', { name: '关闭' }));
    await waitFor(() => expect(api.cancelShortCode).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(r.queryByTestId('mobile-pair-modal')).toBeNull());
  });

  it('绑定方式一次只显示一种：在二维码和配对码之间切换不重复生成也不取消另一方', async () => {
    const { api, r } = mount({ state: on });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    await waitFor(() => expect(r.getAllByTestId('mobile-pair-button')).toHaveLength(1));

    await r.findByTestId('mobile-pairing-qr');
    expect(r.queryByTestId('mobile-short-code')).toBeNull();
    expect(r.getAllByTestId('mobile-pair-button')).toHaveLength(1);

    fireEvent.click(r.getByTestId('mobile-short-code-button'));
    await waitFor(() => expect(api.shortCode).toHaveBeenCalledTimes(1));
    await r.findByTestId('mobile-short-code-value');
    expect(r.queryByTestId('mobile-pairing-qr')).toBeNull();

    fireEvent.click(r.getByTestId('mobile-pair-button'));
    await r.findByTestId('mobile-pairing-qr');
    expect(r.queryByTestId('mobile-short-code')).toBeNull();
    expect(api.pairingLink).toHaveBeenCalledTimes(1);
    expect(api.cancelShortCode).not.toHaveBeenCalled();
  });

  it('有待确认请求时关闭弹窗：不取消短码并在主卡片保留待确认卡片', async () => {
    const { api, fake, r } = mount({ state: on });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    fireEvent.click(await r.findByTestId('mobile-short-code-button'));
    await r.findByTestId('mobile-short-code');

    await fake.emit('mobileCp.changed', {
      ...on,
      shortCodeOpen: true,
      pendingPair: { id: 'p1', name: 'Pixel 9' },
    });
    expect(await r.findByTestId('mobile-pending-name')).toBeTruthy();

    const modal = r.getByTestId('mobile-pair-modal');
    fireEvent.click(within(modal).getByRole('button', { name: '关闭' }));
    await waitFor(() => expect(r.queryByTestId('mobile-pair-modal')).toBeNull());
    expect(api.cancelShortCode).not.toHaveBeenCalled();
    expect(r.getByTestId('mobile-pending-name').textContent).toBe('Pixel 9');
  });

  it('待确认设备：确认后才调 confirmPair', async () => {
    const pendingOn = { ...on, shortCodeOpen: true, pendingPair: { id: 'p1', name: 'Pixel 9' } };
    const { api, r } = mount({ state: pendingOn });
    expect((await r.findByTestId('mobile-pending-name')).textContent).toBe('Pixel 9');
    fireEvent.click(r.getByTestId('mobile-pending-confirm'));
    await waitFor(() => expect(api.confirmPair).toHaveBeenCalledWith({ id: 'p1' }));
  });

  it('待确认设备：拒绝调 rejectPair', async () => {
    const pendingOn = { ...on, shortCodeOpen: true, pendingPair: { id: 'p1', name: 'Pixel 9' } };
    const { api, r } = mount({ state: pendingOn });
    fireEvent.click(await r.findByTestId('mobile-pending-reject'));
    await waitFor(() => expect(api.rejectPair).toHaveBeenCalledWith({ id: 'p1' }));
  });
});

describe('MobileCpSettings：设备', () => {
  it('列出已配对的手机（名字与日期）；撤销先确认，确认后才调 API', async () => {
    const confirm = confirmMock(false);
    const { api, r } = mount({ state: { ...off, devices: [phone] } });
    // 等状态到、行渲染出来再断言（`mobile-devices` 在空列表时就存在，不能拿它当「已加载」的信号）
    const revoke = (await r.findByTestId('mobile-revoke')) as HTMLElement;
    const list = r.getByTestId('mobile-devices');
    expect(list.textContent).toContain('Pixel 8');
    expect(list.textContent).toContain('还没连接过');
    expect(revoke.getAttribute('aria-label')).toBe('撤销「Pixel 8」');
    fireEvent.click(revoke);
    await waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(String(confirm.mock.calls[0]![0])).toContain('Pixel 8');
    expect(api.revokeDevice).not.toHaveBeenCalled();
    confirm.mockReturnValue(true);
    fireEvent.click(revoke);
    await waitFor(() => expect(api.revokeDevice).toHaveBeenCalledWith({ id: 'd1' }));
    await waitFor(() =>
      expect(r.getByTestId('mobile-devices').textContent).toBe('还没有配对的手机。'),
    );
  });
});

describe('MobileCpSettings：对外公布的地址', () => {
  it('开关关着时不显示地址输入框', async () => {
    const { r } = mount({ state: off });
    await waitFor(() => expect(switchOf(r).hasAttribute('disabled')).toBe(false));
    expect(r.queryByTestId('mobile-advertised-input')).toBeNull();
    expect(r.queryByTestId('mobile-advertised-save')).toBeNull();
    expect(r.queryByTestId('mobile-reachability')).toBeNull();
  });

  it('开着时显示：当前地址与可达路径、说明（不要 ngrok / 改地址作废未用的链接）', async () => {
    const { r } = mount({ state: on });
    const input = (await r.findByTestId('mobile-advertised-input')) as HTMLInputElement;
    expect(input.value).toBe(''); // 没填 = 用局域网 IP
    expect(
      (r.getByTestId('mobile-advertised-save') as HTMLButtonElement).hasAttribute('disabled'),
    ).toBe(false);
    const reach = r.getByTestId('mobile-reachability');
    expect(reach.textContent).toContain('192.168.1.20');
    expect(reach.querySelector('[data-reachability="lan"]')?.textContent).toBe('局域网');
    const hint = r.getByTestId('mobile-advertised-hint').textContent ?? '';
    expect(hint).toContain('ngrok');
    expect(hint).toContain('作废');
    expect(hint).toContain('认证');
  });

  it('保存：调 setAdvertisedHost，主机名去掉首尾空白；结果里的地址与可达路径跟着变', async () => {
    const { api, r } = mount({ state: on });
    const input = (await r.findByTestId('mobile-advertised-input')) as HTMLInputElement;
    fireEvent.change(input, { target: { value: '  nomi.tail1234.ts.net  ' } });
    fireEvent.click(r.getByTestId('mobile-advertised-save'));
    await waitFor(() =>
      expect(api.setAdvertisedHost).toHaveBeenCalledWith({ host: 'nomi.tail1234.ts.net' }),
    );
    await waitFor(() =>
      expect(
        r.getByTestId('mobile-reachability').querySelector('[data-reachability="tunnel"]'),
      ).not.toBeNull(),
    );
    expect(r.getByTestId('mobile-reachability').textContent).toContain('nomi.tail1234.ts.net');
    expect(
      r.getByTestId('mobile-reachability').querySelector('[data-reachability="tunnel"]')
        ?.textContent,
    ).toBe('自建通道');
    // 保存自建通道后折叠区自动收起，摘要地址仍在；再次展开可见输入框为内核返回值
    await waitFor(() =>
      expect(
        disclosureParts(r, 'mobile-tunnel-disclosure').toggle.getAttribute('aria-expanded'),
      ).toBe('false'),
    );
    expect(disclosureParts(r, 'mobile-tunnel-disclosure').body.hidden).toBe(true);
    expect(r.getByTestId('mobile-message').textContent).toContain('已保存');
    openDisclosure(r, 'mobile-tunnel-disclosure');
    expect((r.getByTestId('mobile-advertised-input') as HTMLInputElement).value).toBe(
      'nomi.tail1234.ts.net',
    );
  });

  it('清空后保存：发空字符串（= 回到局域网 IP）', async () => {
    const { api, r } = mount({
      state: { ...on, advertisedHost: 'nomi.tail1234.ts.net', pairingReachability: 'tunnel' },
    });
    await r.findByTestId('mobile-tunnel-disclosure');
    openDisclosure(r, 'mobile-tunnel-disclosure');
    const input = r.getByTestId('mobile-advertised-input') as HTMLInputElement;
    expect(input.value).toBe('nomi.tail1234.ts.net');
    fireEvent.change(input, { target: { value: '   ' } });
    fireEvent.click(r.getByTestId('mobile-advertised-save'));
    await waitFor(() => expect(api.setAdvertisedHost).toHaveBeenCalledWith({ host: '' }));
  });

  it('未修改已有地址直接点保存：保持原值，不误发空字符串清空', async () => {
    const { api, r } = mount({
      state: { ...on, advertisedHost: 'nomi.tail1234.ts.net', pairingReachability: 'tunnel' },
    });
    await r.findByTestId('mobile-tunnel-disclosure');
    openDisclosure(r, 'mobile-tunnel-disclosure');
    const input = r.getByTestId('mobile-advertised-input') as HTMLInputElement;
    expect(input.value).toBe('nomi.tail1234.ts.net');
    fireEvent.click(r.getByTestId('mobile-advertised-save'));
    await waitFor(() =>
      expect(api.setAdvertisedHost).toHaveBeenCalledWith({ host: 'nomi.tail1234.ts.net' }),
    );
  });

  it('失败：原因显示在输入框下面，草稿保留；改一下就收掉错误', async () => {
    const { r } = mount({
      state: on,
      advertised: () => {
        throw new Error('只能填主机名或 IP，不要带协议和端口');
      },
    });
    const input = (await r.findByTestId('mobile-advertised-input')) as HTMLInputElement;
    fireEvent.change(input, { target: { value: 'https://x.example:8443' } });
    fireEvent.click(r.getByTestId('mobile-advertised-save'));
    const err = await r.findByTestId('mobile-advertised-error');
    expect(err.textContent).toContain('不要带协议和端口');
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(input.value).toBe('https://x.example:8443');
    fireEvent.change(input, { target: { value: 'x.example' } });
    expect(r.queryByTestId('mobile-advertised-error')).toBeNull();
  });

  it('改了地址：手里那条还没用掉的配对链接收起来（作废，不留在屏幕上）', async () => {
    const { r } = mount({ state: on });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    expect(await r.findByTestId('mobile-pairing-qr')).toBeTruthy();
    fireEvent.click(r.getByTestId('mobile-advertised-save'));
    await waitFor(() => expect(r.queryByTestId('mobile-pairing')).toBeNull());
    expect(r.container.textContent).not.toContain(LINK);
  });

  it('开着和关着都不再展示监听地址与休眠缓存冗长提示', async () => {
    const { fake, r } = mount({ state: on });
    await r.findByTestId('mobile-route-status');
    expect(r.queryByTestId('mobile-keep-awake')).toBeNull();
    expect(r.queryByTestId('mobile-address')).toBeNull();
    await fake.emit('mobileCp.changed', off);
    await waitFor(() => expect(switchOf(r).getAttribute('aria-checked')).toBe('false'));
    expect(r.queryByTestId('mobile-keep-awake')).toBeNull();
    expect(r.queryByTestId('mobile-address')).toBeNull();
  });
});

describe('MobileCpSettings：在局域网里被发现（mDNS）', () => {
  it('开关关着、开着都不再显示单独的发现开关', async () => {
    const offMount = mount({ state: off });
    await waitFor(() => expect(switchOf(offMount.r).hasAttribute('disabled')).toBe(false));
    expect(offMount.r.queryByTestId('mobile-discoverable-switch')).toBeNull();
    cleanup();
    resetFakeApi();
    const onMount = mount({ state: on });
    await waitFor(() => expect(switchOf(onMount.r).hasAttribute('disabled')).toBe(false));
    expect(onMount.r.queryByTestId('mobile-discoverable-switch')).toBeNull();
  });

  it('打开允许手机连接时，若内核 discoverable=false 会自动调 setDiscoverable(true)', async () => {
    const confirm = confirmMock(true);
    const { api, r } = mount({
      state: off,
      allow: (allow) => (allow ? { ...on, discoverable: false } : off),
    });
    await waitFor(() => expect(switchOf(r).hasAttribute('disabled')).toBe(false));
    fireEvent.click(switchOf(r));
    await waitFor(() => expect(api.setDiscoverable).toHaveBeenCalledWith({ on: true }));
    expect(confirm).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(switchOf(r).getAttribute('aria-checked')).toBe('true'));
  });

  it('setDiscoverable 失败也不影响开关打开、不弹错误', async () => {
    confirmMock(true);
    const { api, r } = mount({
      state: off,
      allow: (allow) => (allow ? { ...on, discoverable: false } : off),
      discoverable: () => {
        throw new Error('组播起不来');
      },
    });
    await waitFor(() => expect(switchOf(r).hasAttribute('disabled')).toBe(false));
    fireEvent.click(switchOf(r));
    await waitFor(() => expect(api.setDiscoverable).toHaveBeenCalledWith({ on: true }));
    await waitFor(() => expect(switchOf(r).getAttribute('aria-checked')).toBe('true'));
    expect(r.queryByTestId('mobile-message')?.textContent ?? '').not.toContain('组播起不来');
  });

  it('已绑定列表与绑定新手机按钮在同一张卡片里', async () => {
    const { r } = mount({ state: { ...on, devices: [phone] } });
    const card = await r.findByTestId('mobile-phones');
    expect(within(card).getByTestId('mobile-devices')).toBeTruthy();
    expect(within(card).getByTestId('mobile-pair-open')).toBeTruthy();
    expect(r.queryByText('已绑定的手机')).toBeNull();
  });
});

describe('MobileCpSettings：没有桥', () => {
  it('浏览器预览：不渲染', () => {
    const r = render(<MobileCpSettings />);
    expect(r.queryByTestId('mobile-allow-switch')).toBeNull();
  });

  describe('可选的自托管中继', () => {
    const relayOn = (extra: Partial<NonNullable<MobileCpState['relay']>> = {}): MobileCpState => ({
      ...on,
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 1,
        online: 1,
        lastError: '',
        ...extra,
      },
    });

    it('允许手机连接关着时不显示；开着时默认关、显示「已关闭」', async () => {
      const a = mount({ state: off });
      await waitFor(() => expect(switchOf(a.r).hasAttribute('disabled')).toBe(false));
      expect(a.r.queryByTestId('mobile-relay-switch')).toBeNull();
      cleanup();
      const { r } = mount({ state: on });
      const sw = await r.findByTestId('mobile-relay-switch');
      await waitFor(() => expect(sw.hasAttribute('disabled')).toBe(false));
      expect(sw.getAttribute('aria-checked')).toBe('false');
      expect(r.getByTestId('mobile-relay-status').textContent).toContain('中继未开启');
    });

    it('没有合法的 wss:// 地址不能打开：不调内核，显示原因', async () => {
      const { api, r } = mount({ state: on });
      const sw = await r.findByTestId('mobile-relay-switch');
      await waitFor(() => expect(sw.hasAttribute('disabled')).toBe(false));
      fireEvent.click(sw);
      await r.findByTestId('mobile-relay-error');
      for (const bad of [
        'https://relay.example.com',
        'ws://relay.example.com',
        'wss://u:p@r.example',
      ]) {
        fireEvent.change(r.getByTestId('mobile-relay-url'), { target: { value: bad } });
        fireEvent.click(sw);
        await r.findByTestId('mobile-relay-error');
      }
      expect(api.setRelay).not.toHaveBeenCalled();
      expect(sw.getAttribute('aria-checked')).toBe('false');
    });

    it('填好地址打开：调 setRelay，状态跟着内核走；口令只写不显示，保存后清空并收起', async () => {
      const { api, fake, r } = mount({ state: on });
      await r.findByTestId('mobile-relay-disclosure');
      openDisclosure(r, 'mobile-relay-disclosure');
      const sw = r.getByTestId('mobile-relay-switch');
      await waitFor(() => expect(sw.hasAttribute('disabled')).toBe(false));
      fireEvent.change(r.getByTestId('mobile-relay-url'), {
        target: { value: ' wss://relay.example.com ' },
      });
      fireEvent.click(sw);
      await waitFor(() =>
        expect(api.setRelay).toHaveBeenCalledWith({
          enabled: true,
          url: 'wss://relay.example.com',
        }),
      );
      await waitFor(() => expect(sw.getAttribute('aria-checked')).toBe('true'));
      expect(r.getByTestId('mobile-relay-status').textContent).toContain('正在连接中继');

      const secret = r.getByTestId('mobile-relay-secret') as HTMLInputElement;
      expect(secret.type).toBe('password');
      fireEvent.change(secret, { target: { value: 'op-secret' } });
      fireEvent.click(r.getByTestId('mobile-relay-save'));
      await waitFor(() =>
        expect(api.setRelay).toHaveBeenLastCalledWith({
          enabled: true,
          url: 'wss://relay.example.com',
          accessSecret: 'op-secret',
        }),
      );
      await waitFor(() => expect(secret.value).toBe(''));
      expect(r.container.textContent).not.toContain('op-secret');
      // 点击保存后中继折叠区自动收起
      await waitFor(() =>
        expect(
          disclosureParts(r, 'mobile-relay-disclosure').toggle.getAttribute('aria-expanded'),
        ).toBe('false'),
      );
      expect(disclosureParts(r, 'mobile-relay-disclosure').body.hidden).toBe(true);

      // 内核推来已连接（无待同步、无错误）：不再显示冗余的「在外面也能连上这台电脑」横幅
      await fake.emit('mobileCp.changed', relayOn({ hasAccessSecret: true }));
      await waitFor(() => expect(r.queryByTestId('mobile-relay-status')).toBeNull());
      expect(r.container.textContent).not.toContain('在外面也能连上这台电脑');

      // 遇到错误时提示具体原因，并自动展开便于排查
      await fake.emit('mobileCp.changed', relayOn({ online: 0, lastError: 'auth rejected' }));
      await waitFor(() =>
        expect(r.getByTestId('mobile-relay-status').textContent).toContain('访问口令'),
      );
      await fake.emit('mobileCp.changed', relayOn({ online: 0, lastError: 'timeout' }));
      await waitFor(() =>
        expect(r.getByTestId('mobile-relay-status').textContent).toContain('连不上中继服务器'),
      );
      await fake.emit('mobileCp.changed', relayOn({ online: 0, lastError: 'http 404' }));
      await waitFor(() =>
        expect(r.getByTestId('mobile-relay-status').textContent).toContain('不像是中继服务器'),
      );
      await fake.emit('mobileCp.changed', relayOn({ online: 0, lastError: 'mailbox capacity' }));
      await waitFor(() =>
        expect(r.getByTestId('mobile-relay-status').textContent).toContain('已满'),
      );
    });

    it('清除口令传空字符串；内核拒绝时原因显示在中继分组里', async () => {
      const { api, r } = mount({
        state: relayOn({ hasAccessSecret: true }),
        relay: (input) => {
          if (input.accessSecret === '') throw new Error('keychain unavailable');
          return relayOn();
        },
      });
      await r.findByTestId('mobile-relay-disclosure');
      openDisclosure(r, 'mobile-relay-disclosure');
      const clear = r.getByTestId('mobile-relay-secret-clear');
      await waitFor(() => expect(clear.hasAttribute('disabled')).toBe(false));
      fireEvent.click(clear);
      await waitFor(() =>
        expect(api.setRelay).toHaveBeenCalledWith({
          enabled: true,
          url: 'wss://relay.example.com',
          accessSecret: '',
        }),
      );
      expect((await r.findByTestId('mobile-relay-error')).textContent).toContain(
        'keychain unavailable',
      );
    });

    it('旧内核的状态没有 relay：按关处理', async () => {
      const { relay: _relay, ...legacy } = on;
      const { r } = mount({ state: legacy });
      const sw = await r.findByTestId('mobile-relay-switch');
      expect(sw.getAttribute('aria-checked')).toBe('false');
    });
  });
});

describe('MobileCpSettings：新版外网访问、线路状态与经中继扫码提示', () => {
  it('开启后显示外网访问卡片（中继 + 自建通道折叠区），不再显示 Tabs 或互传文件区块', async () => {
    const { r } = mount({
      state: {
        ...on,
        advertisedHost: 'studio.ts.net',
        fileTransfer: {
          fromPhone: '/tmp/From Phone',
          toPhone: '/tmp/To Phone',
          maxBytes: 26_214_400,
        },
      },
    });
    const methods = await r.findByTestId('mobile-conn-methods');
    expect(r.queryByTestId('mobile-advanced')).toBeNull();
    expect(r.queryByTestId('mobile-files-from-phone')).toBeNull();
    expect(r.queryByTestId('mobile-files-to-phone')).toBeNull();
    expect(r.queryByTestId('mobile-conn-tab-lan')).toBeNull();
    expect(r.queryByTestId('mobile-conn-tab-tunnel')).toBeNull();
    expect(r.queryByTestId('mobile-conn-tab-relay')).toBeNull();
    expect(r.queryByText(/诺米|Nomi/)).toBeNull();

    // 验证页面层次顺序：我的手机卡片（含绑定按钮与设备列表）→ 外网访问
    const pairBtn = r.getByTestId('mobile-pair-open');
    const devices = r.getByTestId('mobile-devices');
    expect(
      devices.compareDocumentPosition(methods) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      pairBtn.compareDocumentPosition(methods) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    // 中继与自建通道均以 Disclosure 折叠区展示，默认收起（body 带 hidden），各自可独立展开/收起
    expect(r.queryByTestId('mobile-remote-toggle')).toBeNull();
    expect(r.queryByTestId('mobile-remote-summary')).toBeNull();

    const relayDisc = disclosureParts(r, 'mobile-relay-disclosure');
    expect(relayDisc.toggle.getAttribute('aria-expanded')).toBe('false');
    expect(relayDisc.body.hidden).toBe(true);
    fireEvent.click(relayDisc.toggle);
    expect(relayDisc.toggle.getAttribute('aria-expanded')).toBe('true');
    expect(relayDisc.body.hidden).toBe(false);

    const tunnelDisc = disclosureParts(r, 'mobile-tunnel-disclosure');
    expect(r.queryByTestId('mobile-relay-configured-badge')).toBeNull();
    const tunnelBadge = r.getByTestId('mobile-tunnel-configured-badge');
    expect(tunnelBadge.textContent).toBe('已配置');
    expect(tunnelBadge.getAttribute('data-tone')).toBe('success');
    expect(tunnelDisc.toggle.getAttribute('aria-expanded')).toBe('false');
    expect(tunnelDisc.body.hidden).toBe(true);
    fireEvent.click(tunnelDisc.toggle);
    expect(tunnelDisc.toggle.getAttribute('aria-expanded')).toBe('true');
    expect(tunnelDisc.body.hidden).toBe(false);
  });

  it('关闭手机连接时不显示外网访问卡片与线路状态', async () => {
    const { r } = mount({ state: off });
    await waitFor(() => expect(switchOf(r).hasAttribute('disabled')).toBe(false));
    expect(r.queryByTestId('mobile-conn-methods')).toBeNull();
    expect(r.queryByTestId('mobile-route-status')).toBeNull();
  });

  it('卡片 A 线路状态行反映局域网、中继与自建通道状态', async () => {
    const { fake, r } = mount({ state: on });
    await r.findByTestId('mobile-route-status');
    expect(r.getByTestId('mobile-route-lan').textContent).toBe('同一 Wi-Fi：可用');
    expect(r.getByTestId('mobile-route-remote').textContent).toBe('外网：未开启');
    expect(r.getByTestId('mobile-open-remote')).toBeTruthy();

    // 自建通道
    await fake.emit('mobileCp.changed', {
      ...on,
      advertisedHost: 'nomi.ts.net',
      pairingReachability: 'tunnel',
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-route-remote').textContent).toBe('外网：经自建通道'),
    );
    expect(r.queryByTestId('mobile-open-remote')).toBeNull();

    // 中继开启但尚未配对
    await fake.emit('mobileCp.changed', {
      ...on,
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 0,
        online: 0,
        lastError: '',
      },
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-route-remote').textContent).toContain('绑定手机后可用'),
    );
    expect(r.getByTestId('mobile-relay-status').textContent).toContain('绑定手机后');

    // 有旧设备但无中继密钥
    await fake.emit('mobileCp.changed', {
      ...on,
      devices: [phone],
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 0,
        online: 0,
        lastError: '',
      },
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-relay-status').textContent).toContain('旧版本里绑定'),
    );

    // 连接中 → 已连上 → 出错
    await fake.emit('mobileCp.changed', {
      ...on,
      devices: [{ ...phone, relayMailbox: 'abc' }],
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 1,
        online: 0,
        lastError: '',
      },
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-route-remote').textContent).toBe('外网：正在连接中继…'),
    );

    await fake.emit('mobileCp.changed', {
      ...on,
      devices: [{ ...phone, relayMailbox: 'abc' }],
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 1,
        online: 1,
        lastError: '',
      },
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-route-remote').textContent).toBe('外网：经中继可用'),
    );

    await fake.emit('mobileCp.changed', {
      ...on,
      devices: [{ ...phone, relayMailbox: 'abc' }],
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 1,
        online: 0,
        lastError: 'timeout',
      },
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-route-remote').textContent).toBe('外网：中继连不上'),
    );
  });

  it('二维码旁显示是否支持经中继跨网扫码；开启中继后自动刷新二维码', async () => {
    let viaRelay = false;
    const { api, fake, r } = mount({
      state: on,
      pair: () => ({ url: LINK, expiresIn: 300, qrDataUrl: QR, viaRelay }),
    });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    const reach = await r.findByTestId('mobile-pair-reach');
    expect(reach.textContent).toContain('同一个 Wi-Fi');
    expect(r.getByTestId('mobile-pair-open-remote')).toBeTruthy();

    // 在展示二维码期间开启中继：保存后自动再生成带中继信息的二维码
    viaRelay = true;
    fireEvent.change(r.getByTestId('mobile-relay-url'), {
      target: { value: 'wss://relay.example.com' },
    });
    fireEvent.click(r.getByTestId('mobile-relay-switch'));
    await waitFor(() => expect(api.pairingLink).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(r.getByTestId('mobile-pair-reach').textContent).toContain('正在连接中继'),
    );

    await fake.emit('mobileCp.changed', {
      ...on,
      pairingOpen: true,
      pairingSecs: 290,
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 0,
        online: 0,
        lastError: '',
        pairingOnline: true,
      },
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-pair-reach').textContent).toContain(
        '不在同一个网络也能扫码绑定（经中继）',
      ),
    );
  });

  it('已绑定手机在中继开启时展示外网可用 / 仅同一网络标签', async () => {
    const legacyPhone = phone;
    const relayPhone = { ...phone, id: 'd2', name: 'iPhone 16', relayMailbox: 'mbx123' };
    const { fake, r } = mount({
      state: {
        ...on,
        devices: [legacyPhone, relayPhone],
      },
    });
    await r.findByTestId('mobile-devices');
    expect(r.queryAllByTestId('mobile-device-remote-badge')).toHaveLength(0);

    await fake.emit('mobileCp.changed', {
      ...on,
      devices: [legacyPhone, relayPhone],
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 1,
        online: 1,
        lastError: '',
      },
    });
    await waitFor(() => expect(r.queryAllByTestId('mobile-device-remote-badge')).toHaveLength(2));
    const badges = r.getAllByTestId('mobile-device-remote-badge');
    expect(badges[0]!.textContent).toBe('仅同一网络 · 重新绑定后外网可用');
    expect(badges[1]!.textContent).toBe('外网可用');
  });

  it('首次开启（尚无已配对手机）自动打开弹窗并生成二维码；已有设备时打开开关不自动弹窗', async () => {
    confirmMock(true);
    const first = mount({ state: off });
    const sw1 = switchOf(first.r);
    await waitFor(() => expect(sw1.hasAttribute('disabled')).toBe(false));
    fireEvent.click(sw1);
    expect(await first.r.findByTestId('mobile-pair-modal')).toBeTruthy();
    const qr = await first.r.findByTestId('mobile-pairing-qr');
    expect(qr.getAttribute('src')).toBe(QR);
    expect(first.api.pairingLink).toHaveBeenCalledTimes(1);

    cleanup();
    resetFakeApi();
    confirmMock(true);
    const second = mount({
      state: { ...off, devices: [phone] },
      allow: (allow) => (allow ? { ...on, devices: [phone] } : { ...off, devices: [phone] }),
    });
    const sw2 = switchOf(second.r);
    await waitFor(() => expect(sw2.hasAttribute('disabled')).toBe(false));
    fireEvent.click(sw2);
    await waitFor(() => expect(sw2.getAttribute('aria-checked')).toBe('true'));
    expect(second.api.pairingLink).not.toHaveBeenCalled();
    expect(second.r.queryByTestId('mobile-pair-modal')).toBeNull();
    expect(second.r.queryByTestId('mobile-pairing')).toBeNull();
  });

  it('扫码绑定新设备成功（mobileCp.changed 推送新设备）时自动关闭弹窗并提示成功', async () => {
    const { fake, r } = mount({ state: on });
    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    expect(await r.findByTestId('mobile-pairing-qr')).toBeTruthy();

    await fake.emit('mobileCp.changed', { ...on, pairingOpen: false, devices: [phone] });
    await waitFor(() => expect(r.queryByTestId('mobile-pair-modal')).toBeNull());
    expect(r.queryByTestId('mobile-pairing')).toBeNull();
    const msg = await r.findByTestId('mobile-message');
    expect(msg.textContent).toContain('Pixel 8');
    expect(msg.textContent).toContain('绑定成功');
  });

  it('区分设备中继同步就绪态并支持点击二维码放大弹窗', async () => {
    const unsyncedPhone = {
      ...phone,
      id: 'd1',
      name: 'Old LAN Phone',
      relayMailbox: 'mbx1',
      relayReady: false,
    };
    const syncedPhone = {
      ...phone,
      id: 'd2',
      name: 'Synced Phone',
      relayMailbox: 'mbx2',
      relayReady: true,
    };
    const { fake, r } = mount({
      state: {
        ...on,
        devices: [unsyncedPhone],
        relay: {
          enabled: true,
          url: 'wss://relay.example.com',
          hasAccessSecret: false,
          workers: 1,
          online: 1,
          ready: 0,
          lastError: '',
        },
      },
    });
    const badges1 = await r.findAllByTestId('mobile-device-remote-badge');
    expect(badges1[0]!.textContent).toBe('待同步中继');
    expect((await r.findByTestId('mobile-relay-status')).textContent).toContain(
      '还有 1 台手机没拿到中继地址',
    );
    expect(r.getByTestId('mobile-route-remote').textContent).toBe('外网：待手机同步');

    await fake.emit('mobileCp.changed', {
      ...on,
      devices: [syncedPhone],
      relay: {
        enabled: true,
        url: 'wss://relay.example.com',
        hasAccessSecret: false,
        workers: 1,
        online: 1,
        ready: 1,
        lastError: '',
      },
    });
    await waitFor(() =>
      expect(r.getByTestId('mobile-device-remote-badge').textContent).toBe('外网可用'),
    );
    expect(r.getByTestId('mobile-route-remote').textContent).toBe('外网：经中继可用');

    fireEvent.click(await r.findByTestId('mobile-pair-open'));
    const zoomBtn = await r.findByTestId('mobile-pairing-qr-zoom');
    fireEvent.click(zoomBtn);
    expect(await r.findByTestId('mobile-pairing-qr-large')).toBeTruthy();
    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => expect(r.queryByTestId('mobile-pairing-qr-large')).toBeNull());
    expect(r.getByTestId('mobile-pair-modal')).toBeTruthy();
    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => expect(r.queryByTestId('mobile-pair-modal')).toBeNull());
  });

  it('已开启中继（无错误）时中继与自建通道 Disclosure 默认收起，点击各自标题可展开/收起，且不显示冗余已连接文案', async () => {
    const { r } = mount({
      state: {
        ...on,
        devices: [{ ...phone, relayMailbox: 'mbx1', relayReady: true }],
        relay: {
          enabled: true,
          url: 'wss://relay.example.com',
          hasAccessSecret: true,
          workers: 1,
          online: 1,
          ready: 1,
          lastError: '',
        },
      },
    });
    await r.findByTestId('mobile-relay-disclosure');
    expect(r.queryByTestId('mobile-relay-status')).toBeNull();
    expect(r.container.textContent).not.toContain('在外面也能连上这台电脑');
    const relayBadge = r.getByTestId('mobile-relay-configured-badge');
    expect(relayBadge.textContent).toBe('已配置');
    expect(relayBadge.getAttribute('data-tone')).toBe('success');
    expect(r.queryByTestId('mobile-tunnel-configured-badge')).toBeNull();

    const relayDisc = disclosureParts(r, 'mobile-relay-disclosure');
    const tunnelDisc = disclosureParts(r, 'mobile-tunnel-disclosure');
    expect(relayDisc.toggle.getAttribute('aria-expanded')).toBe('false');
    expect(relayDisc.body.hidden).toBe(true);
    expect(tunnelDisc.toggle.getAttribute('aria-expanded')).toBe('false');
    expect(tunnelDisc.body.hidden).toBe(true);

    fireEvent.click(relayDisc.toggle);
    expect(relayDisc.toggle.getAttribute('aria-expanded')).toBe('true');
    expect(relayDisc.body.hidden).toBe(false);
    expect(tunnelDisc.toggle.getAttribute('aria-expanded')).toBe('false');

    fireEvent.click(relayDisc.toggle);
    expect(relayDisc.toggle.getAttribute('aria-expanded')).toBe('false');
    expect(relayDisc.body.hidden).toBe(true);
  });

  it('中继存在连接错误时中继 Disclosure 默认保持展开便于排查', async () => {
    const { r } = mount({
      state: {
        ...on,
        devices: [{ ...phone, relayMailbox: 'mbx1', relayReady: true }],
        relay: {
          enabled: true,
          url: 'wss://relay.example.com',
          hasAccessSecret: false,
          workers: 1,
          online: 0,
          lastError: 'timeout',
        },
      },
    });
    await r.findByTestId('mobile-relay-disclosure');
    const relayBadge = r.getByTestId('mobile-relay-configured-badge');
    expect(relayBadge.textContent).toBe('已配置');
    expect(relayBadge.getAttribute('data-tone')).toBe('warning');
    const relayDisc = disclosureParts(r, 'mobile-relay-disclosure');
    expect(relayDisc.toggle.getAttribute('aria-expanded')).toBe('true');
    expect(relayDisc.body.hidden).toBe(false);
    expect(r.getByTestId('mobile-relay-status').textContent).toContain('连不上中继服务器');
  });
});
