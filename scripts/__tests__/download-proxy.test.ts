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
    fetch: (
      request: Request,
      env?: Record<string, unknown>,
      ctx?: { waitUntil: (promise: Promise<unknown>) => void },
    ) => Promise<Response>;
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

  it('writes through immutable and mutable objects to R2 on cache miss', async () => {
    const worker = (await loadWorker()).default;
    const stored = new Map<
      string,
      { body: Uint8Array; customMetadata?: Record<string, string>; httpMetadata?: unknown }
    >();
    const pending: Promise<unknown>[] = [];
    const ctx = {
      waitUntil(p: Promise<unknown>) {
        pending.push(p);
      },
    };
    const bucket = {
      head: vi.fn(async () => null),
      get: vi.fn(async () => null),
      put: vi.fn(
        async (
          key: string,
          value: ArrayBuffer | Uint8Array | ReadableStream<Uint8Array>,
          opts?: { customMetadata?: Record<string, string>; httpMetadata?: unknown },
        ) => {
          let bytes: Uint8Array;
          if (value instanceof ArrayBuffer) {
            bytes = new Uint8Array(value);
          } else if (value instanceof Uint8Array) {
            bytes = value;
          } else {
            bytes = new Uint8Array(await new Response(value).arrayBuffer());
          }
          stored.set(key, {
            body: bytes,
            customMetadata: opts?.customMetadata,
            httpMetadata: opts?.httpMetadata,
          });
        },
      ),
    };

    const immutableBody = new TextEncoder().encode('dmg-payload');
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(immutableBody, {
            status: 200,
            headers: {
              'Content-Type': 'application/octet-stream',
              'Content-Length': String(immutableBody.byteLength),
            },
          }),
      ),
    );
    const immResp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/Nomi.dmg',
      ),
      { DOWNLOAD_BUCKET: bucket },
      ctx,
    );
    expect(await immResp.text()).toBe('dmg-payload');
    await Promise.all(pending.splice(0));
    const immEntry = stored.get('github/nomi-agents/nomi/releases/download/v2.6.16/Nomi.dmg');
    expect(new TextDecoder().decode(immEntry?.body)).toBe('dmg-payload');
    expect(immEntry?.customMetadata?.cachedAt).toBeUndefined();
    expect(immEntry?.customMetadata?.source).toBe('write-through');

    // Mutable metadata gets cachedAt so it refreshes after TTL.
    const metaBody = JSON.stringify({ version: '2.6.16' });
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(metaBody, {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
      ),
    );
    const mutResp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json',
      ),
      { DOWNLOAD_BUCKET: bucket },
      ctx,
    );
    expect(await mutResp.text()).toBe(metaBody);
    await Promise.all(pending.splice(0));
    const mutEntry = stored.get('github/nomi-agents/nomi/releases/latest/download/latest-go.json');
    expect(new TextDecoder().decode(mutEntry?.body)).toBe(metaBody);
    expect(Number(mutEntry?.customMetadata?.cachedAt)).toBeGreaterThan(0);

    // Range requests must never trigger write-through.
    bucket.put.mockClear();
    await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/Range.dmg',
        { headers: { Range: 'bytes=0-3' } },
      ),
      { DOWNLOAD_BUCKET: bucket },
      ctx,
    );
    await Promise.all(pending.splice(0));
    expect(bucket.put).not.toHaveBeenCalled();

    // Non-200 responses must never trigger write-through.
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response('missing', { status: 404 })),
    );
    await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/404.dmg',
      ),
      { DOWNLOAD_BUCKET: bucket },
      ctx,
    );
    await Promise.all(pending.splice(0));
    expect(bucket.put).not.toHaveBeenCalled();
  });

  it('refreshes expired mutable R2 objects, falls back to stale on 5xx, and keeps CI objects authoritative', async () => {
    const worker = (await loadWorker()).default;
    const staleBytes = new TextEncoder().encode('{"version":"old"}');
    const ciBytes = new TextEncoder().encode('{"version":"ci"}');

    const staleBucket = {
      head: vi.fn(async () => ({
        size: staleBytes.byteLength,
        httpEtag: '"stale-etag"',
        customMetadata: { source: 'write-through', cachedAt: String(Date.now() - 120_000) },
        writeHttpMetadata(h: Headers) {
          h.set('content-type', 'application/json');
        },
      })),
      get: vi.fn(async () => ({ body: staleBytes })),
    };

    // Expired mutable object refreshes when upstream is healthy.
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response('{"version":"new"}', { status: 200 })),
    );
    const freshResp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json',
      ),
      { DOWNLOAD_BUCKET: staleBucket },
    );
    expect(freshResp.status).toBe(200);
    expect(freshResp.headers.get('x-nomi-proxy')).toBe('cf-worker');
    expect(await freshResp.text()).toBe('{"version":"new"}');

    // Expired mutable object falls back to stale R2 copy on upstream 503.
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response('down', { status: 503 })),
    );
    const staleResp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json',
      ),
      { DOWNLOAD_BUCKET: staleBucket },
    );
    expect(staleResp.status).toBe(200);
    expect(staleResp.headers.get('x-nomi-proxy')).toBe('cf-r2-stale');
    expect(staleResp.headers.get('cache-control')).toBe('no-store');
    expect(await staleResp.text()).toBe('{"version":"old"}');

    // Authoritative CI object (no cachedAt) always serves directly from R2 without upstream fetch.
    const ciBucket = {
      head: vi.fn(async () => ({
        size: ciBytes.byteLength,
        httpEtag: '"ci-etag"',
        customMetadata: { origin: 'ci-release' },
      })),
      get: vi.fn(async () => ({ body: ciBytes })),
    };
    const fetchSpy = vi.fn(async () => new Response('should-not-hit', { status: 200 }));
    vi.stubGlobal('fetch', fetchSpy);
    const ciResp = await worker.fetch(
      new Request(
        'https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json',
      ),
      { DOWNLOAD_BUCKET: ciBucket },
    );
    expect(ciResp.status).toBe(200);
    expect(ciResp.headers.get('x-nomi-proxy')).toBe('cf-r2');
    expect(await ciResp.text()).toBe('{"version":"ci"}');
    expect(fetchSpy).not.toHaveBeenCalled();
  });
});
