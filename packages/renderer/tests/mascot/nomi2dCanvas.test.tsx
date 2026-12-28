// @vitest-environment happy-dom
/**
 * 桌面角色窗口 → avatar-runtime 的适配（Nomi2DCanvas）：
 * - 零内置角色态下不挂载 AvatarStage；
 * - 插件 / 覆盖包就绪后把当前角色（模式、资源、Rive 画板、命中区）交给 AvatarStage；
 * - Rive 插件包携带 staticUrl 时，在默认 svg 模式下直接使用静态立绘；
 * - 收到 character.packChanged 时热切换角色。
 */
import type { AvatarRuntimeOptions } from '@nomi-ai/avatar-runtime';
import { act, cleanup, configure, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { avatarEvents } from '../../src/avatar/events';
import { Nomi2DCanvas } from '../../src/components/Mascot/Nomi2DCanvas';
import { resetCharacterPackOverlayForTest } from '../../src/mascot/characterConfig';

import { installMascotHost, packSnapshot, publishMascotEvent, resetMascotHost } from './mascotHost';

vi.mock('../../src/services/api', async () => (await import('./mascotHost')).mascotApiModule());

configure({ asyncUtilTimeout: 5000 });

const h = vi.hoisted(() => ({ last: null as AvatarRuntimeOptions | null }));

vi.mock('@nomi-ai/avatar-runtime', async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  AvatarStage: (props: AvatarRuntimeOptions) => {
    h.last = props;
    return <div data-testid="avatar-stage" data-mode={props.character.mode} />;
  },
}));

const url = (path: string | null | undefined): string => {
  const p = h.last;
  if (!p || !path) return '';
  return /^(?:[a-z][a-z0-9+.-]*:|\.{0,2}\/)/i.test(path) ? path : p.resolveAsset(path);
};

afterEach(() => {
  cleanup();
  h.last = null;
  resetCharacterPackOverlayForTest();
  resetMascotHost();
});

beforeEach(() => {
  resetCharacterPackOverlayForTest();
});

describe('Nomi2DCanvas → AvatarStage (Zero-Character Core)', () => {
  it('without a transport and without a bundled pack: renders nothing', async () => {
    render(<Nomi2DCanvas manifestPath="./character/sprite/manifest.json" />);
    await act(async () => undefined);
    expect(screen.queryByTestId('avatar-stage')).toBeNull();
    expect(h.last).toBeNull();
  });

  it('with transport source=none: renders nothing until a character plugin is activated', async () => {
    installMascotHost({
      'mascot.getRenderer': () => 'svg',
      'character.getActivePack': () => packSnapshot({ source: 'none' }),
    });
    render(<Nomi2DCanvas manifestPath="./character/sprite/manifest.json" />);
    await act(async () => undefined);
    expect(screen.queryByTestId('avatar-stage')).toBeNull();

    // Hot-swap via character.packChanged when user installs a character plugin
    await act(() =>
      publishMascotEvent(
        'character.packChanged',
        packSnapshot({
          source: 'plugin',
          id: 'my-char',
          pluginId: 'com.example.my-char',
          mode: 'static',
          staticUrl: 'character-pack://pack/static/character.webp',
        }),
      ),
    );
    const el = await screen.findByTestId('avatar-stage');
    expect(el.getAttribute('data-mode')).toBe('static');
    expect(h.last!.character.id).toBe('my-char');
    expect(url(h.last!.character.assets.static)).toBe(
      'character-pack://pack/static/character.webp',
    );
    expect(h.last!.events).toBe(avatarEvents);
    expect(h.last!.windowHost).not.toBeNull();
  });

  it('waits for the overlay, then passes the overlay static image and hitboxes', async () => {
    let resolveActive!: (v: unknown) => void;
    const pending = new Promise((r) => {
      resolveActive = r;
    });
    installMascotHost({
      'character.getActivePack': async () =>
        packSnapshot((await pending) as Record<string, unknown>),
    });

    render(<Nomi2DCanvas manifestPath="./character/sprite/manifest.json" />);
    expect(screen.queryByTestId('avatar-stage')).toBeNull();

    await act(async () => {
      resolveActive({
        source: 'userData',
        id: 'static-demo',
        mode: 'static',
        staticUrl: 'character-pack://pack/static/character.webp',
        hitboxes: { regions: { head: { top: 0, bottom: 0.4, left: 0.2, right: 0.8 } } },
      });
      await pending;
    });

    const el = await screen.findByTestId('avatar-stage');
    expect(el.getAttribute('data-mode')).toBe('static');
    const p = h.last!;
    expect(p.character.id).toBe('static-demo');
    expect(url(p.character.assets.static)).toBe('character-pack://pack/static/character.webp');
    expect(p.character.layout).toEqual({
      hitboxes: { head: { top: 0, bottom: 0.4, left: 0.2, right: 0.8 } },
    });
  });

  it('plugin rive pack with staticUrl uses static mode on svg renderer, then switches to rive', async () => {
    const riv = 'character-pack://pack/rive/character.riv';
    const staticSvg = 'character-pack://pack/static/character.svg';
    installMascotHost({
      'mascot.getRenderer': () => 'svg',
      'character.getActivePack': () =>
        packSnapshot({
          source: 'plugin',
          id: 'alt-rive',
          pluginId: 'com.example.alt-rive',
          mode: 'rive',
          riveUrl: riv,
          staticUrl: staticSvg,
          rive: { artboard: 'Alt', stateMachine: 'AltSM' },
        }),
    });
    render(<Nomi2DCanvas manifestPath="./character/sprite/manifest.json" />);
    await screen.findByTestId('avatar-stage');
    expect(h.last!.character.mode).toBe('static');
    expect(url(h.last!.character.assets.static)).toBe(staticSvg);

    await act(() => publishMascotEvent('mascot.rendererChanged', 'rive'));
    await waitFor(() => expect(h.last!.character.mode).toBe('rive'));
    expect(url(h.last!.character.assets.rive)).toBe(riv);
    expect(h.last!.character.rive).toEqual({ artboard: 'Alt', stateMachine: 'AltSM' });
  });

  it('overlay: passes its declared expressions with its mapping', async () => {
    const mapping = { emotions: { neutral: 'neutral', sad: 'tears' }, gestures: { wave: 'w2' } };
    installMascotHost({
      'character.getActivePack': () =>
        packSnapshot({
          source: 'userData',
          id: 'tears-pack',
          mode: 'static',
          staticUrl: 'character-pack://pack/static/character.webp',
          mapping,
          expressions: ['neutral', 'tears'],
        }),
    });
    render(<Nomi2DCanvas manifestPath="./character/sprite/manifest.json" />);
    await screen.findByTestId('avatar-stage');
    expect(h.last!.character.mapping).toEqual(mapping);
    expect(h.last!.character.capabilities).toEqual({ expressions: ['neutral', 'tears'] });
  });
});
