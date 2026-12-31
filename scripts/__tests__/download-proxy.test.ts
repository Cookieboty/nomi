import { pathToFileURL } from 'node:url';

import { repoPath } from '@nomi-ai/repo-paths';
import { afterEach, describe, expect, it, vi } from 'vitest';

type UpstreamSpec = {
  route: string;
  repo: string;
  upstreamUrl: string;
  r2Key: string;
  ttl: number;
  immutable: boolean;
};

type WorkerModule = {
  resolveUpstream: (pathname: string) => UpstreamSpec | null;
  default: {
    fetch: (request: Request, env?: Record<string, unknown>) => Promise<Response>;
  };
};

async function loadWorker(): Promise<WorkerModule> {
  const fileUrl = pathToFileURL(repoPath('infra/download-proxy/worker.mjs')).href;
  return (await import(fileUrl)) as WorkerModule;
}

describe('download-proxy worker', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('resolves whitelisted official repositories with proper cache policies', async () => {
    const { resolveUpstream } = await loadWorker();

    expect(
      resolveUpstream('/github/nomi-agents/nomi/releases/latest/download/latest-go.json'),
    ).toEqual({
      route: 'github',
      repo: 'nomi-agents/nomi',
      upstreamUrl: 'https://github.com/nomi-agents/nomi/releases/latest/download/latest-go.json',
      r2Key: 'github/nomi-agents/nomi/releases/latest/download/latest-go.json',
      ttl: 60,
      immutable: false,
    });

    expect(
      resolveUpstream('/github/nomi-agents/nomi/releases/download/v2.6.16/Nomi-2.6.16-arm64.dmg'),
    ).toMatchObject({
      upstreamUrl:
        'https://github.com/nomi-agents/nomi/releases/download/v2.6.16/Nomi-2.6.16-arm64.dmg',
      ttl: 604800,
      immutable: true,
    });

    expect(
      resolveUpstream('/github/nomi-agents/nomi-characters/releases/download/catalog/catalog.json'),
    ).toMatchObject({ ttl: 60, immutable: false });

    expect(
      resolveUpstream('/github/nomi-agents/nomi-themes/releases/download/v1.0.0/theme.nomiplugin'),
    ).toMatchObject({ ttl: 604800, immutable: true });

    expect(
      resolveUpstream(
        '/github/nomi-agents/nomi-workbench/releases/download/catalog/nomi.studio.canvas-preview.webp',
      ),
    ).toMatchObject({ ttl: 60, immutable: false });

    const sha = '0123456789abcdef0123456789abcdef01234567';
    expect(
      resolveUpstream(`/raw/nomi-agents/nomi-plugins/${sha}/plugins/demo/nomi-plugin.json`),
    ).toEqual({
      route: 'raw',
      repo: 'nomi-agents/nomi-plugins',
      upstreamUrl: `https://raw.githubusercontent.com/nomi-agents/nomi-plugins/${sha}/plugins/demo/nomi-plugin.json`,
      r2Key: `raw/nomi-agents/nomi-plugins/${sha}/plugins/demo/nomi-plugin.json`,
      ttl: 604800,
      immutable: true,
    });

    expect(resolveUpstream('/raw/nomi-agents/nomi-plugins/main/catalog.json')).toMatchObject({
      ttl: 60,
      immutable: false,
    });

    expect(resolveUpstream('/codeload/nomi-agents/nomi-workbench/zip/main')).toEqual({
      route: 'codeload',
      repo: 'nomi-agents/nomi-workbench',
      upstreamUrl: 'https://codeload.github.com/nomi-agents/nomi-workbench/zip/main',
      r2Key: 'codeload/nomi-agents/nomi-workbench/zip/main',
      ttl: 60,
      immutable: false,
    });
  });

  it('rejects non-whitelisted repos, web paths, and traversal attempts', async () => {
    const { resolveUpstream } = await loadWorker();

    const rejected = [
      '/github/nomi-agents/other/releases/latest/download/a.zip',
      '/github/ggml-org/llama.cpp/releases/download/b11565/llama.tar.gz',
      '/github/nomi-agents/nomi/releases/tag/v2.6.16',
      '/github/nomi-agents/nomi/releases/download/v2.6.16/../secret',
      '/github/nomi-agents/nomi/releases/download/v2.6.16/%2e%2e/secret',
      '/raw/acme/demo/main/nomi-plugin.json',
      '/raw/nomi-agents/nomi-plugins/main/a\\b.json',
      '/codeload/nomi-agents/nomi/tar.gz/main',
      '/github/nomi-agents/nomi/releases/download/v2.6.16//dup.dmg',
    ];
    for (const p of rejected) {
      expect(resolveUpstream(p), p).toBeNull();
    }
  });

  it('serves /health, rejects disallowed methods, and handles CORS preflight', async () => {
    const worker = (await loadWorker()).default;

    const health = await worker.fetch(new Request('https://download.withnomi.app/health'));
    expect(health.status).toBe(200);
    expect(await health.json()).toEqual({ ok: true, service: 'nomi-download-proxy' });
    expect(health.headers.get('cache-control')).toBe('no-store');

    const post = await worker.fetch(
      new Request('https://download.withnomi.app/health', { method: 'POST' }),
    );
    expect(post.status).toBe(405);

    const opt = await worker.fetch(
      new Request('https://download.withnomi.app/health', { method: 'OPTIONS' }),
    );
    expect(opt.status).toBe(204);
    expect(opt.headers.get('access-control-allow-origin')).toBe('*');

    const missing = await worker.fetch(
      new Request('https://download.withnomi.app/github/evil/repo/releases/latest/download/x.zip'),
    );
    expect(missing.status).toBe(404);
  });

  it('forwards Range/If-None-Match headers, streams body, and maps upstream failures to 502', async () => {
    const worker = (await loadWorker()).default;

    const fetchMock = vi.fn(async (_url: string, init?: RequestInit) => {
      const hdrs = new Headers(init?.headers);
      expect(hdrs.get('range')).toBe('bytes=0-3');
      expect(hdrs.get('if-none-match')).toBe('"abc"');
      expect(init?.redirect).toBe('follow');
      return new Response('Nomi', {
        status: 206,
        headers: {
          'Content-Type': 'application/octet-stream',
          'Content-Range': 'bytes 0-3/10',
          'Content-Length': '4',
          'Accept-Ranges': 'bytes',
          ETag: '"abc"',
        },
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    const resp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/Nomi-2.6.16.dmg',
        {
          headers: { Range: 'bytes=0-3', 'If-None-Match': '"abc"' },
        },
      ),
    );
    expect(resp.status).toBe(206);
    expect(resp.headers.get('x-nomi-proxy')).toBe('cf-worker');
    expect(resp.headers.get('content-range')).toBe('bytes 0-3/10');
    expect(resp.headers.get('cache-control')).toBe('public, max-age=604800, immutable');
    expect(await resp.text()).toBe('Nomi');

    // Upstream 5xx maps cleanly to 502
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response('down', { status: 503 })),
    );
    const errResp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json',
      ),
    );
    expect(errResp.status).toBe(502);
    expect(await errResp.json()).toEqual({ ok: false, error: 'upstream_error', status: 503 });
  });

  it('serves from R2 when bound and falls back to GitHub on miss', async () => {
    const worker = (await loadWorker()).default;
    const data = new TextEncoder().encode('0123456789');

    const bucket = {
      head: vi.fn(async (key: string) =>
        key.endsWith('hit.dmg')
          ? {
              size: data.byteLength,
              httpEtag: '"r2-etag"',
              uploaded: new Date('2026-12-31T00:00:00Z'),
              writeHttpMetadata(h: Headers) {
                h.set('content-type', 'application/octet-stream');
              },
            }
          : null,
      ),
      get: vi.fn(async (_key: string, opts?: { range?: { offset: number; length: number } }) => {
        if (opts?.range) {
          const slice = data.slice(opts.range.offset, opts.range.offset + opts.range.length);
          return { body: slice };
        }
        return { body: data };
      }),
    };

    const r2Resp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/hit.dmg',
        { headers: { Range: 'bytes=2-5' } },
      ),
      { DOWNLOAD_BUCKET: bucket },
    );
    expect(r2Resp.status).toBe(206);
    expect(r2Resp.headers.get('x-nomi-proxy')).toBe('cf-r2');
    expect(r2Resp.headers.get('content-range')).toBe('bytes 2-5/10');
    expect(await r2Resp.text()).toBe('2345');

    const fallbackFetch = vi.fn(async () => new Response('from-github', { status: 200 }));
    vi.stubGlobal('fetch', fallbackFetch);
    const missResp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/miss.dmg',
      ),
      { DOWNLOAD_BUCKET: bucket },
    );
    expect(missResp.status).toBe(200);
    expect(missResp.headers.get('x-nomi-proxy')).toBe('cf-worker');
    expect(await missResp.text()).toBe('from-github');
    expect(fallbackFetch).toHaveBeenCalledTimes(1);
  });
});
