// @vitest-environment happy-dom
/**
 * 远程电脑切换与静态连接串 UI 测试：
 * 1. switchActiveHost 切换远程主机时不迁移 localStorage，离线时回退空只读快照；
 * 2. UserMenu footer 形态展示当前远程主机名与状态点，菜单底部可切换回本机；
 * 3. RemoteHostBanner 在线/离线状态与「切回本机」动作；
 * 4. RemoteConnectModal 导入与生成 nomi-link://v1 固定连接串并支持立即切换。
 */
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { RemoteConnectModal } from '../src/components/RemoteHost/RemoteConnectModal';
import { RemoteHostBanner } from '../src/components/RemoteHost/RemoteHostBanner';
import { UserMenu } from '../src/components/UserMenu';
import { resetActiveCliAccountsMemo } from '../src/hooks/useActiveCliAccounts';
import { resetTodayUsageMemo } from '../src/hooks/useTodayUsage';
import { resetToolQuotaMemo } from '../src/hooks/useToolQuota';
import { resetComputerNameCache } from '../src/services/computerName';
import {
  __resetHostMountForTest,
  getHostMountState,
  switchActiveHost,
} from '../src/services/hostSwitch';
import {
  __resetRemotePeersForTest,
  __setRemotePeersStateForTest,
  type RemotePeersState,
  type RemotePeerView,
} from '../src/services/remotePeersClient';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const GPU_PEER: RemotePeerView = {
  id: 'lnk-gpu123456789',
  name: 'gpu-box',
  hostname: 'gpu-node-01',
  status: 'online',
  path: 'relay',
  staticLink: true,
};

function makeState(overrides: Partial<RemotePeersState> = {}): RemotePeersState {
  return {
    activeHostId: 'local',
    epoch: 1,
    relayConfigured: true,
    relayUrl: 'wss://relay.example.com',
    peers: [GPU_PEER],
    ...overrides,
  };
}

describe('远程主机切换与 UI', () => {
  beforeEach(() => {
    window.localStorage.clear();
    resetComputerNameCache();
    resetActiveCliAccountsMemo();
    resetTodayUsageMemo();
    resetToolQuotaMemo();
    __resetHostMountForTest();
    __resetRemotePeersForTest();
  });

  afterEach(() => {
    cleanup();
    resetFakeApi();
    resetComputerNameCache();
    __resetHostMountForTest();
    __resetRemotePeersForTest();
  });

  it('switchActiveHost 切换远程时不迁移 localStorage 且离线时启用只读回退', async () => {
    window.localStorage.setItem(
      'nomi:conversations',
      JSON.stringify([{ id: 'local-only-conv', title: 'Local Secret', messages: [] }]),
    );
    const fake = installFakeApi((name) => {
      if (name === 'remotePeers.setActiveHost') {
        return {
          activeHostId: GPU_PEER.id,
          epoch: 2,
          state: makeState({ activeHostId: GPU_PEER.id, epoch: 2 }),
        };
      }
      if (name === 'conversations.state') {
        throw new Error('remote offline');
      }
      return null;
    });

    const ok = await switchActiveHost(GPU_PEER.id);
    expect(ok).toBe(true);
    expect(fake.inputs('remotePeers.setActiveHost')).toEqual([{ peerId: GPU_PEER.id }]);
    expect(fake.inputs('conversations.import')).toHaveLength(0);
    expect(fake.inputs('conversations.save')).toHaveLength(0);

    const mount = getHostMountState();
    expect(mount.hostId).toBe(GPU_PEER.id);
    expect(mount.epoch).toBe(2);
    expect(mount.mountKey).toBe(`${GPU_PEER.id}:2`);
    expect(mount.offlineFallback).toBe(true);
  });

  it('UserMenu footer 显示远程主机名与状态点，菜单内可切回本机', async () => {
    __setRemotePeersStateForTest(makeState({ activeHostId: GPU_PEER.id, epoch: 2 }));
    const fake = installFakeApi((name) => {
      if (name === 'mobileCp.state') return { hostname: 'my-laptop.local' };
      if (name === 'remotePeers.state') return makeState({ activeHostId: GPU_PEER.id, epoch: 2 });
      if (name === 'remotePeers.setActiveHost') {
        return {
          activeHostId: 'local',
          epoch: 3,
          state: makeState({ activeHostId: 'local', epoch: 3 }),
        };
      }
      if (name === 'conversations.state') {
        return { activeId: '', conversations: [], version: 1 };
      }
      return null;
    });

    const r = render(<UserMenu variant="footer" placement="top" />);
    await waitFor(() => expect(r.getByTestId('user-menu-toggle').textContent).toContain('gpu-box'));
    expect(r.getByTestId('user-menu-host-dot').getAttribute('data-status')).toBe('online');

    fireEvent.click(r.getByTestId('user-menu-toggle'));
    await waitFor(() => expect(r.getByTestId('user-menu-hosts')).toBeTruthy());
    expect(r.getByTestId(`user-menu-host-${GPU_PEER.id}`)).toBeTruthy();
    expect(r.getByTestId('user-menu-host-connect')).toBeTruthy();

    fireEvent.click(r.getByTestId('user-menu-host-local'));
    await waitFor(() =>
      expect(fake.inputs('remotePeers.setActiveHost')).toEqual([{ peerId: 'local' }]),
    );
  });

  it('RemoteHostBanner 本机隐藏，在线显示中继标签，离线支持切回本机', async () => {
    __setRemotePeersStateForTest(makeState({ activeHostId: 'local' }));
    const r = render(<RemoteHostBanner />);
    expect(r.queryByTestId('remote-host-banner')).toBeNull();

    __setRemotePeersStateForTest(makeState({ activeHostId: GPU_PEER.id, peers: [GPU_PEER] }));
    r.rerender(<RemoteHostBanner />);
    await waitFor(() => expect(r.getByTestId('remote-host-banner')).toBeTruthy());
    expect(r.getByTestId('remote-host-banner').textContent).toContain('gpu-box');
    expect(r.getByTestId('remote-host-banner').textContent).toContain('经中继 · 端到端加密');
    expect(r.queryByTestId('remote-host-retry')).toBeNull();

    const offlinePeer: RemotePeerView = { ...GPU_PEER, status: 'disconnected', path: '' };
    const fake = installFakeApi((name) => {
      if (name === 'remotePeers.setActiveHost') {
        return {
          activeHostId: 'local',
          epoch: 4,
          state: makeState({ activeHostId: 'local', epoch: 4 }),
        };
      }
      if (name === 'conversations.state') {
        return { activeId: '', conversations: [], version: 1 };
      }
      return null;
    });
    __setRemotePeersStateForTest(makeState({ activeHostId: GPU_PEER.id, peers: [offlinePeer] }));
    r.rerender(<RemoteHostBanner />);
    await waitFor(() => expect(r.getByTestId('remote-host-retry')).toBeTruthy());

    fireEvent.click(r.getByTestId('remote-host-back-local'));
    await waitFor(() =>
      expect(fake.inputs('remotePeers.setActiveHost')).toEqual([{ peerId: 'local' }]),
    );
  });

  it('RemoteConnectModal 支持导入与生成固定连接串', async () => {
    const sampleLink = 'nomi-link://v1#eyJ2IjoxLCJrIjoiYWJjIn0';
    __setRemotePeersStateForTest(makeState({ activeHostId: 'local' }));
    const fake = installFakeApi((name) => {
      if (name === 'remotePeers.state') return makeState({ activeHostId: 'local' });
      if (name === 'remotePeers.importStaticLink') return GPU_PEER;
      if (name === 'remotePeers.createStaticLink') {
        return { peer: GPU_PEER, link: sampleLink };
      }
      if (name === 'remotePeers.setActiveHost') {
        return {
          activeHostId: GPU_PEER.id,
          epoch: 5,
          state: makeState({ activeHostId: GPU_PEER.id, epoch: 5 }),
        };
      }
      if (name === 'conversations.state') {
        return { activeId: '', conversations: [], version: 1 };
      }
      return null;
    });

    const onClose = vi.fn();
    const r = render(<RemoteConnectModal open onClose={onClose} />);

    // 导入模式
    fireEvent.change(r.getByTestId('remote-link-input'), { target: { value: sampleLink } });
    fireEvent.change(r.getByTestId('remote-name-input'), { target: { value: 'gpu-box' } });
    fireEvent.click(r.getByTestId('remote-import-submit'));
    await waitFor(() => expect(r.getByTestId('remote-connect-success')).toBeTruthy());
    expect(fake.inputs('remotePeers.importStaticLink')).toEqual([
      { link: sampleLink, name: 'gpu-box' },
    ]);

    // 切换到生成模式
    fireEvent.click(r.getByTestId('remote-link-mode-create'));
    fireEvent.click(r.getByTestId('remote-create-submit'));
    await waitFor(() => expect(r.getByTestId('remote-created-link')).toBeTruthy());
    expect(r.getByTestId('remote-created-link').textContent).toBe(sampleLink);
    expect(r.getByTestId('remote-created-cmd').textContent).toContain('nomi-daemon link import');

    fireEvent.click(r.getByTestId('remote-switch-now'));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(fake.inputs('remotePeers.setActiveHost')).toEqual([{ peerId: GPU_PEER.id }]);
  });
});
