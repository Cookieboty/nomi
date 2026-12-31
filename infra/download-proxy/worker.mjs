/**
 * Cloudflare Worker: Nomi official download & plugin marketplace proxy.
 *
 * Strictly whitelists Nomi's five official repositories under nomi-agents/*:
 *   - /github/nomi-agents/<repo>/releases/latest/download/<file>
 *   - /github/nomi-agents/<repo>/releases/download/<tag>/<file>
 *   - /raw/nomi-agents/<repo>/<ref>/<path...>
 *   - /codeload/nomi-agents/<repo>/zip/<ref>
 *
 * Supports optional R2 bucket override (env.DOWNLOAD_BUCKET) with automatic
 * streaming fallback to GitHub origin.
 */

const ALLOWED_REPOS = new Set([
  'nomi-agents/nomi',
  'nomi-agents/nomi-characters',
  'nomi-agents/nomi-themes',
  'nomi-agents/nomi-workbench',
  'nomi-agents/nomi-plugins',
]);

const FORWARD_REQUEST_HEADERS = [
  'range',
  'if-range',
  'if-none-match',
  'if-modified-since',
  'accept',
  'accept-encoding',
];

const FORWARD_RESPONSE_HEADERS = [
  'content-type',
  'content-length',
  'content-range',
  'accept-ranges',
  'etag',
  'last-modified',
  'content-disposition',
  'content-encoding',
];

const COMMIT_SHA_RE = /^[0-9a-f]{40}$/i;
const SHORT_TTL_SECONDS = 60;
const IMMUTABLE_TTL_SECONDS = 604800; // 7 days

function safeDecode(value) {
  try {
    return decodeURIComponent(value);
  } catch {
    return null;
  }
}

function hasUnsafeSegment(decodedPath) {
  if (!decodedPath || decodedPath.includes('\\') || decodedPath.includes('\0')) {
    return true;
  }
  for (let i = 0; i < decodedPath.length; i += 1) {
    const code = decodedPath.charCodeAt(i);
    if (code < 0x20 || code === 0x7f) {
      return true;
    }
  }
  const segs = decodedPath.split('/');
  for (const seg of segs) {
    if (seg === '..' || seg === '.') {
      return true;
    }
  }
  return false;
}

/**
 * Resolves an incoming Worker pathname into a whitelisted GitHub upstream spec.
 * Returns null for any non-whitelisted, malformed, or unsafe path.
 */
export function resolveUpstream(pathname) {
  if (typeof pathname !== 'string' || !pathname.startsWith('/')) {
    return null;
  }
  const decoded = safeDecode(pathname);
  if (decoded === null || hasUnsafeSegment(decoded)) {
    return null;
  }
  if (pathname.includes('//') || decoded.includes('//')) {
    return null;
  }

  const parts = pathname.slice(1).split('/');
  if (parts.length < 5) {
    return null;
  }
  const [route, owner, repo, ...restParts] = parts;
  if (!route || !owner || !repo || restParts.some((p) => !p)) {
    return null;
  }
  const repoKey = `${owner.toLowerCase()}/${repo.toLowerCase()}`;
  if (!ALLOWED_REPOS.has(repoKey)) {
    return null;
  }
  const rest = restParts.join('/');
  const decRest = safeDecode(rest);
  if (decRest === null || hasUnsafeSegment(decRest)) {
    return null;
  }

  if (route === 'github') {
    if (
      restParts.length === 4 &&
      restParts[0] === 'releases' &&
      restParts[1] === 'latest' &&
      restParts[2] === 'download'
    ) {
      return {
        route,
        repo: repoKey,
        upstreamUrl: `https://github.com/${repoKey}/${rest}`,
        r2Key: `github/${repoKey}/${decRest}`,
        ttl: SHORT_TTL_SECONDS,
        immutable: false,
      };
    }
    if (restParts.length === 4 && restParts[0] === 'releases' && restParts[1] === 'download') {
      const tag = safeDecode(restParts[2]) ?? '';
      const file = safeDecode(restParts[3]) ?? '';
      const isMutable = tag === 'catalog' || file === 'latest-go.json';
      return {
        route,
        repo: repoKey,
        upstreamUrl: `https://github.com/${repoKey}/${rest}`,
        r2Key: `github/${repoKey}/${decRest}`,
        ttl: isMutable ? SHORT_TTL_SECONDS : IMMUTABLE_TTL_SECONDS,
        immutable: !isMutable,
      };
    }
    return null;
  }

  if (route === 'raw') {
    if (restParts.length < 2) {
      return null;
    }
    const ref = restParts[0];
    const isPinned = COMMIT_SHA_RE.test(ref);
    return {
      route,
      repo: repoKey,
      upstreamUrl: `https://raw.githubusercontent.com/${repoKey}/${rest}`,
      r2Key: `raw/${repoKey}/${decRest}`,
      ttl: isPinned ? IMMUTABLE_TTL_SECONDS : SHORT_TTL_SECONDS,
      immutable: isPinned,
    };
  }

  if (route === 'codeload') {
    if (restParts.length !== 2 || restParts[0] !== 'zip') {
      return null;
    }
    return {
      route,
      repo: repoKey,
      upstreamUrl: `https://codeload.github.com/${repoKey}/${rest}`,
      r2Key: `codeload/${repoKey}/${decRest}`,
      ttl: SHORT_TTL_SECONDS,
      immutable: false,
    };
  }

  return null;
}

function buildCacheControl(target) {
  if (target.immutable) {
    return `public, max-age=${target.ttl}, immutable`;
  }
  return `public, max-age=${target.ttl}, s-maxage=${target.ttl}`;
}

function baseCorsHeaders() {
  return {
    'Access-Control-Allow-Origin': '*',
    'Access-Control-Allow-Methods': 'GET, HEAD, OPTIONS',
    'Access-Control-Allow-Headers': 'Range, If-Range, If-None-Match, If-Modified-Since, Accept',
    'Access-Control-Expose-Headers':
      'Content-Length, Content-Range, Accept-Ranges, ETag, Last-Modified, X-Nomi-Proxy',
  };
}

function jsonResponse(payload, status = 200) {
  return new Response(JSON.stringify(payload), {
    status,
    headers: {
      'Content-Type': 'application/json; charset=utf-8',
      'Cache-Control': 'no-store',
      'X-Nomi-Proxy': 'cf-worker',
      ...baseCorsHeaders(),
    },
  });
}

function parseSingleByteRange(rangeHeader, totalSize) {
  if (!rangeHeader || !Number.isFinite(totalSize) || totalSize <= 0) {
    return null;
  }
  const match = /^bytes=(\d*)-(\d*)$/i.exec(rangeHeader.trim());
  if (!match) {
    return null;
  }
  const [, startStr, endStr] = match;
  if (!startStr && !endStr) {
    return null;
  }
  if (!startStr) {
    const suffix = Number.parseInt(endStr, 10);
    if (!Number.isFinite(suffix) || suffix <= 0) {
      return { invalid: true };
    }
    const len = Math.min(suffix, totalSize);
    return { offset: totalSize - len, length: len, start: totalSize - len, end: totalSize - 1 };
  }
  const start = Number.parseInt(startStr, 10);
  if (!Number.isFinite(start) || start < 0 || start >= totalSize) {
    return { invalid: true };
  }
  const end = endStr ? Math.min(Number.parseInt(endStr, 10), totalSize - 1) : totalSize - 1;
  if (!Number.isFinite(end) || end < start) {
    return { invalid: true };
  }
  return { offset: start, length: end - start + 1, start, end };
}

async function tryServeFromR2(request, env, target) {
  const bucket = env?.DOWNLOAD_BUCKET;
  if (!bucket || typeof bucket.get !== 'function' || typeof bucket.head !== 'function') {
    return null;
  }
  const isHead = request.method === 'HEAD';
  const rangeHeader = request.headers.get('range');
  const meta = await bucket.head(target.r2Key);
  if (!meta) {
    return null;
  }

  const headers = new Headers(baseCorsHeaders());
  if (typeof meta.writeHttpMetadata === 'function') {
    meta.writeHttpMetadata(headers);
  }
  if (meta.httpEtag) {
    headers.set('ETag', meta.httpEtag);
  }
  if (meta.uploaded instanceof Date) {
    headers.set('Last-Modified', meta.uploaded.toUTCString());
  }
  headers.set('Accept-Ranges', 'bytes');
  headers.set('Cache-Control', buildCacheControl(target));
  headers.set('X-Nomi-Proxy', 'cf-r2');

  const ifNoneMatch = request.headers.get('if-none-match');
  if (ifNoneMatch && meta.httpEtag && ifNoneMatch === meta.httpEtag) {
    return new Response(null, { status: 304, headers });
  }

  const totalSize = meta.size;
  if (rangeHeader) {
    const parsedRange = parseSingleByteRange(rangeHeader, totalSize);
    if (parsedRange?.invalid) {
      headers.set('Content-Range', `bytes */${totalSize}`);
      return new Response(null, { status: 416, headers });
    }
    if (parsedRange) {
      headers.set('Content-Range', `bytes ${parsedRange.start}-${parsedRange.end}/${totalSize}`);
      headers.set('Content-Length', String(parsedRange.length));
      if (isHead) {
        return new Response(null, { status: 206, headers });
      }
      const obj = await bucket.get(target.r2Key, {
        range: { offset: parsedRange.offset, length: parsedRange.length },
      });
      if (!obj) {
        return null;
      }
      return new Response(obj.body, { status: 206, headers });
    }
  }

  if (Number.isFinite(totalSize)) {
    headers.set('Content-Length', String(totalSize));
  }
  if (isHead) {
    return new Response(null, { status: 200, headers });
  }
  const obj = await bucket.get(target.r2Key);
  if (!obj) {
    return null;
  }
  return new Response(obj.body, { status: 200, headers });
}

export default {
  async fetch(request, env) {
    const method = request.method.toUpperCase();
    if (method === 'OPTIONS') {
      return new Response(null, { status: 204, headers: baseCorsHeaders() });
    }
    if (method !== 'GET' && method !== 'HEAD') {
      return new Response('Method Not Allowed', {
        status: 405,
        headers: {
          Allow: 'GET, HEAD, OPTIONS',
          'Cache-Control': 'no-store',
          'X-Nomi-Proxy': 'cf-worker',
        },
      });
    }

    let url;
    try {
      url = new URL(request.url);
    } catch {
      return new Response('Bad Request', { status: 400 });
    }

    if (url.pathname === '/health') {
      return jsonResponse({ ok: true, service: 'nomi-download-proxy' });
    }

    const target = resolveUpstream(url.pathname);
    if (!target) {
      return new Response('Not Found', {
        status: 404,
        headers: {
          'Cache-Control': 'no-store',
          'X-Nomi-Proxy': 'cf-worker',
        },
      });
    }

    try {
      const r2Response = await tryServeFromR2(request, env, target);
      if (r2Response) {
        return r2Response;
      }
    } catch (err) {
      console.warn(
        JSON.stringify({
          event: 'r2_fallback',
          key: target.r2Key,
          error: err instanceof Error ? err.message : String(err),
        }),
      );
    }

    const upstreamHeaders = new Headers();
    for (const name of FORWARD_REQUEST_HEADERS) {
      const val = request.headers.get(name);
      if (val) {
        upstreamHeaders.set(name, val);
      }
    }
    upstreamHeaders.set('User-Agent', 'nomi-download-proxy/1.0');

    const upstreamUrl = url.search ? `${target.upstreamUrl}${url.search}` : target.upstreamUrl;
    let upstream;
    try {
      upstream = await fetch(upstreamUrl, {
        method,
        headers: upstreamHeaders,
        redirect: 'follow',
        cf: {
          cacheEverything: true,
          cacheTtlByStatus: {
            '200-299': target.ttl,
            304: target.ttl,
            404: 15,
            '500-599': 0,
          },
        },
      });
    } catch (err) {
      console.error(
        JSON.stringify({
          event: 'upstream_fetch_failed',
          route: target.route,
          repo: target.repo,
          error: err instanceof Error ? err.message : String(err),
        }),
      );
      return jsonResponse({ ok: false, error: 'upstream_unavailable' }, 502);
    }

    if (upstream.status >= 500) {
      console.warn(
        JSON.stringify({
          event: 'upstream_5xx',
          route: target.route,
          repo: target.repo,
          status: upstream.status,
        }),
      );
      return jsonResponse({ ok: false, error: 'upstream_error', status: upstream.status }, 502);
    }

    const responseHeaders = new Headers(baseCorsHeaders());
    for (const name of FORWARD_RESPONSE_HEADERS) {
      const val = upstream.headers.get(name);
      if (val) {
        responseHeaders.set(name, val);
      }
    }
    responseHeaders.set(
      'Cache-Control',
      upstream.status < 400 ? buildCacheControl(target) : 'no-store',
    );
    responseHeaders.set('X-Nomi-Proxy', 'cf-worker');

    return new Response(method === 'HEAD' ? null : upstream.body, {
      status: upstream.status,
      statusText: upstream.statusText,
      headers: responseHeaders,
    });
  },
};
