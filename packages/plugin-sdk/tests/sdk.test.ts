import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

import { afterEach, describe, expect, it } from 'vitest';

import { defaultPluginIdForDir, parseCliArgs } from '../src/cli';
import { connectNomiHost, defineStudioPlugin, PluginBridgeRpcError } from '../src/client';
import {
  computeTrustTier,
  initPluginTemplate,
  packPluginDir,
  validateManifest,
  validatePluginDir,
} from '../src/index';
import { collectDirectoryEntries } from '../src/zip';

const tmpDirs: string[] = [];

afterEach(() => {
  while (tmpDirs.length > 0) {
    const dir = tmpDirs.pop()!;
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe('@nomi-ai/plugin-sdk', () => {
  it('initializes, validates, and packs a valid .nomiplugin archive', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nomi-sdk-test-'));
    tmpDirs.push(dir);

    initPluginTemplate(dir, 'acme.starter');
    const report = validatePluginDir(dir);
    expect(report.valid).toBe(true);
    expect(report.tier).toBe('sandboxed');

    const packed = packPluginDir(dir);
    expect(fs.existsSync(packed.outPath)).toBe(true);
    expect(packed.sha256).toHaveLength(64);
    const header = fs.readFileSync(packed.outPath).subarray(0, 4);
    // Standard ZIP local file header magic PK\x03\x04
    expect(Array.from(header)).toEqual([0x50, 0x4b, 0x03, 0x04]);
  });

  it('rejects missing files or path traversal in manifest', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nomi-sdk-bad-'));
    tmpDirs.push(dir);

    fs.writeFileSync(
      path.join(dir, 'manifest.json'),
      JSON.stringify({
        schemaVersion: 1,
        id: 'bad.plugin',
        version: '1.0.0',
        name: { en: 'Bad' },
        contributes: { styles: ['../escape.css'] },
      }),
    );

    const report = validatePluginDir(dir);
    expect(report.valid).toBe(false);
    expect(report.issues.some((i) => i.message.includes('unsafe relative path'))).toBe(true);
  });
});

describe('nomi-plugin CLI arguments', () => {
  it('parses --id in both forms and keeps positionals', () => {
    expect(parseCliArgs(['init', 'demo.pack', '--id', 'acme.demo'])).toMatchObject({
      positionals: ['init', 'demo.pack'],
      id: 'acme.demo',
      idFlagSeen: true,
    });
    expect(parseCliArgs(['init', '--id=acme.demo', 'demo.pack'])).toMatchObject({
      positionals: ['init', 'demo.pack'],
      id: 'acme.demo',
      idFlagSeen: true,
    });
    expect(parseCliArgs(['init', 'demo.pack', '--id'])).toMatchObject({
      id: undefined,
      idFlagSeen: true,
    });
    expect(parseCliArgs(['pack', 'demo.pack', '--wat']).unknownFlags).toEqual(['--wat']);
  });

  it('derives the default plugin id from the directory name when valid', () => {
    expect(defaultPluginIdForDir('demo.safe.pack')).toBe('demo.safe.pack');
    expect(defaultPluginIdForDir('/tmp/My-Plugin')).toBe('my-plugin');
    expect(defaultPluginIdForDir('/tmp/a')).toBe('studio.starter');
    expect(defaultPluginIdForDir('/tmp/插件')).toBe('studio.starter');
  });
});

describe('Manifest v1.1 validation and browser bridge client', () => {
  it('validates studios, commands, bots, connectors, and bridge:* trust tier', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nomi-sdk-studio-'));
    tmpDirs.push(dir);
    fs.mkdirSync(path.join(dir, 'ui'), { recursive: true });
    fs.mkdirSync(path.join(dir, 'bots'), { recursive: true });
    fs.writeFileSync(path.join(dir, 'ui', 'canvas.html'), '<!doctype html>');
    fs.writeFileSync(path.join(dir, 'bots', 'triage.yaml'), 'id: triage\n');

    const report = validateManifest(
      {
        schemaVersion: 1,
        id: 'acme.studio-canvas',
        version: '1.0.0',
        bridgeApiVersion: '1.0',
        name: { en: 'Studio Canvas', zh: '画布工坊' },
        permissions: ['bridge:studio.read', 'bridge:kv'],
        contributes: {
          bots: ['bots/triage.yaml'],
          studios: [
            {
              studioType: 'ui-canvas',
              id: 'canvas',
              title: { en: 'Canvas', zh: '画布' },
              entry: 'ui/canvas.html',
              fileExtensions: ['.canvas.json'],
              capabilities: ['multiPage', 'pinComment'],
            },
          ],
          commands: [{ id: 'open-canvas', title: { en: 'Open Canvas', zh: '打开画布' } }],
        },
      },
      dir,
    );
    expect(report.valid).toBe(true);
    expect(report.tier).toBe('sandboxed');

    const bad = validateManifest({
      schemaVersion: 1,
      id: 'acme.bad-studio',
      version: '1.0.0',
      name: { en: 'Bad Studio' },
      contributes: {
        studios: [
          {
            studioType: 'ui-canvas',
            id: 'main',
            title: { en: 'Main' },
            entry: '../outside.html',
            fileExtensions: ['no-dot'],
            capabilities: ['rootShell' as never],
          },
        ],
      },
    });
    expect(bad.valid).toBe(false);
    expect(bad.issues.length).toBeGreaterThanOrEqual(3);
  });

  it('matches Go manifest id and trust tier rules on shared fixture', () => {
    const fixturePath = path.resolve(__dirname, 'fixtures/manifest-cases.json');
    const fixture = JSON.parse(fs.readFileSync(fixturePath, 'utf8')) as {
      idCases: Array<{ id: string; valid: boolean }>;
      tierCases: Array<{
        name: string;
        manifest: Parameters<typeof computeTrustTier>[0];
        tier: string;
      }>;
    };
    for (const tc of fixture.idCases) {
      const report = validateManifest({
        schemaVersion: 1,
        id: tc.id,
        version: '1.0.0',
        name: { en: 'Test' },
      });
      expect(report.valid).toBe(tc.valid);
    }
    for (const tc of fixture.tierCases) {
      expect(computeTrustTier(tc.manifest)).toBe(tc.tier);
    }
  });

  it('excludes dotfiles and .nomipluginignore entries when collecting zip files', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nomi-sdk-ignore-'));
    tmpDirs.push(dir);
    initPluginTemplate(dir, 'acme.clean');
    fs.writeFileSync(path.join(dir, '.env'), 'SECRET=123');
    fs.writeFileSync(path.join(dir, '.DS_Store'), 'junk');
    fs.mkdirSync(path.join(dir, 'scratch'), { recursive: true });
    fs.writeFileSync(path.join(dir, 'scratch', 'notes.txt'), 'skip');
    fs.writeFileSync(path.join(dir, 'debug.log'), 'skip');
    fs.writeFileSync(path.join(dir, '.nomipluginignore'), '# ignore\nscratch/\n*.log\n');

    const names = collectDirectoryEntries(dir).map((e) => e.name);
    expect(names).not.toContain('.env');
    expect(names).not.toContain('.DS_Store');
    expect(names).not.toContain('.nomipluginignore');
    expect(names).not.toContain('scratch/notes.txt');
    expect(names).not.toContain('debug.log');
    expect(names).toContain('manifest.json');
  });

  it('connects over MessageChannel handshake, performs RPCs, handles errors, and receives events', async () => {
    const listeners = new Set<(ev: MessageEvent) => void>();
    const targetWindow = {
      addEventListener: (_: 'message', fn: (ev: MessageEvent) => void) => {
        listeners.add(fn);
      },
      removeEventListener: (_: 'message', fn: (ev: MessageEvent) => void) => {
        listeners.delete(fn);
      },
    };

    const clientPromise = connectNomiHost({
      targetWindow,
      handshakeTimeoutMs: 2000,
      callTimeoutMs: 2000,
    });
    const channel = new MessageChannel();

    channel.port1.onmessage = (ev) => {
      const msg = ev.data as {
        id: string;
        nonce: string;
        method: string;
        params?: Record<string, unknown>;
      };
      if (msg.nonce !== 'nonce-123') return;
      if (msg.method === 'host.ready') {
        channel.port1.postMessage({ jsonrpc: '2.0', id: msg.id, result: { ok: true } });
      } else if (msg.method === 'host.saveViewState') {
        channel.port1.postMessage({ jsonrpc: '2.0', id: msg.id, result: true });
      } else if (msg.method === 'host.ping') {
        channel.port1.postMessage({
          jsonrpc: '2.0',
          id: msg.id,
          result: { ok: true, pluginId: 'acme.canvas', mountId: 'mnt-1', bridgeApiVersion: '1.0' },
        });
      } else if (msg.method === 'kv.get') {
        channel.port1.postMessage({
          jsonrpc: '2.0',
          id: msg.id,
          error: { code: 'PERMISSION_DENIED', message: 'missing bridge:kv' },
        });
      }
    };

    const fakeEvent = {
      data: {
        type: 'nomi:bridge-handshake',
        apiVersion: '1.0',
        mountId: 'mnt-1',
        nonce: 'nonce-123',
        init: {
          slot: 'studio',
          id: 'canvas',
          pluginId: 'acme.canvas',
          locale: 'zh-CN',
          themeVars: { '--cd-color-accent': '#ff6600' },
          settings: { grid: true },
          viewState: { zoom: 2 },
        },
      },
      ports: [channel.port2],
    } as unknown as MessageEvent;

    for (const fn of [...listeners]) fn(fakeEvent);

    const client = await clientPromise;
    expect(listeners.size).toBe(0);
    expect(client.mountId).toBe('mnt-1');
    expect(client.init.viewState).toEqual({ zoom: 2 });
    await client.saveViewState({ zoom: 3 });

    const ping = await client.ping();
    expect(ping).toMatchObject({ ok: true, pluginId: 'acme.canvas', bridgeApiVersion: '1.0' });

    await expect(client.kv.get('zoom')).rejects.toBeInstanceOf(PluginBridgeRpcError);

    const seenPatches: unknown[] = [];
    client.on('studio.docChanged', (payload) => seenPatches.push(payload));
    channel.port1.postMessage({
      jsonrpc: '2.0',
      event: 'studio.docChanged',
      nonce: 'nonce-123',
      payload: { docId: 'doc_1', headRevision: 2 },
    });
    await new Promise((r) => setTimeout(r, 20));
    expect(seenPatches).toEqual([{ docId: 'doc_1', headRevision: 2 }]);

    client.dispose();
    channel.port1.close();
  });

  it('defineStudioPlugin routes lifecycle events', async () => {
    const listeners = new Set<(ev: MessageEvent) => void>();
    const targetWindow = {
      addEventListener: (_: 'message', fn: (ev: MessageEvent) => void) => listeners.add(fn),
      removeEventListener: (_: 'message', fn: (ev: MessageEvent) => void) => listeners.delete(fn),
    };

    const patches: unknown[] = [];
    const vis: boolean[] = [];
    const studioPromise = defineStudioPlugin(
      {
        onVisibilityChange: (v) => vis.push(v),
        onDocPatch: (p) => patches.push(p),
      },
      { targetWindow, handshakeTimeoutMs: 2000 },
    );
    const channel = new MessageChannel();
    channel.port1.onmessage = (ev) => {
      const msg = ev.data as { id: string };
      channel.port1.postMessage({ jsonrpc: '2.0', id: msg.id, result: { ok: true } });
    };
    const fakeEvent = {
      data: {
        type: 'nomi:bridge-handshake',
        apiVersion: '1.0',
        mountId: 'mnt-2',
        nonce: 'n-2',
        init: {
          slot: 'studio',
          id: 'slides',
          pluginId: 'acme.slides',
          locale: 'en-US',
          themeVars: {},
          settings: {},
        },
      },
      ports: [channel.port2],
    } as unknown as MessageEvent;
    for (const fn of [...listeners]) fn(fakeEvent);

    const client = await studioPromise;
    channel.port1.postMessage({
      jsonrpc: '2.0',
      event: 'visibility.changed',
      nonce: 'n-2',
      payload: { visible: false },
    });
    channel.port1.postMessage({
      jsonrpc: '2.0',
      event: 'studio.docChanged',
      nonce: 'n-2',
      payload: { docId: 'ppt-1' },
    });
    await new Promise((r) => setTimeout(r, 20));
    expect(vis).toEqual([false]);
    expect(patches).toEqual([{ docId: 'ppt-1' }]);
    client.dispose();
    channel.port1.close();
  });

  it('sends dedicated secrets and independent setDefaultModel RPC methods', async () => {
    const listeners = new Set<(ev: MessageEvent) => void>();
    const targetWindow = {
      addEventListener: (_: 'message', fn: (ev: MessageEvent) => void) => listeners.add(fn),
      removeEventListener: (_: 'message', fn: (ev: MessageEvent) => void) => listeners.delete(fn),
    };
    const seenMethods: Array<{ method: string; params?: Record<string, unknown> }> = [];
    const clientPromise = connectNomiHost({ targetWindow, handshakeTimeoutMs: 2000 });
    const channel = new MessageChannel();
    channel.port1.onmessage = (ev) => {
      const msg = ev.data as { id: string; method: string; params?: Record<string, unknown> };
      seenMethods.push({ method: msg.method, params: msg.params });
      channel.port1.postMessage({
        jsonrpc: '2.0',
        id: msg.id,
        result: { ok: true, captured: true, deleted: true, assigned: true },
      });
    };
    for (const fn of [...listeners]) {
      fn({
        data: {
          type: 'nomi:bridge-handshake',
          apiVersion: '1.0',
          mountId: 'mnt-sec',
          nonce: 'n-sec',
          init: {
            slot: 'workbench.page',
            id: 'main',
            pluginId: 'vendor.test',
            locale: 'zh',
            themeVars: {},
            settings: {},
          },
        },
        ports: [channel.port2],
      } as unknown as MessageEvent);
    }

    const client = await clientPromise;
    await client.secrets.captureFromEndpoint({
      method: 'POST',
      url: 'https://routerone.ai/api/keys/k1/reveal',
      authSlot: 'session',
      jsonPath: 'plaintext',
      targetSlot: 'ro_key_k1',
      boundHost: 'gateway.routerone.ai',
    });
    await client.secrets.deleteSlot('ro_key_k1');
    await client.providers.setDefaultModel({
      managedKey: 'routerone-team',
      modelId: 'openai/gpt-4o',
    });

    expect(seenMethods.some((m) => m.method === 'secrets.captureFromEndpoint')).toBe(true);
    expect(
      seenMethods.some((m) => m.method === 'secrets.deleteSlot' && m.params?.slot === 'ro_key_k1'),
    ).toBe(true);
    expect(
      seenMethods.some(
        (m) =>
          m.method === 'providers.setDefaultModel' &&
          m.params?.managedKey === 'routerone-team' &&
          m.params?.modelId === 'openai/gpt-4o',
      ),
    ).toBe(true);

    client.dispose();
    channel.port1.close();
  });
});
