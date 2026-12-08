import { createHash } from 'node:crypto';
import net from 'node:net';

export const DEFAULT_CATALOG_BASE_URL =
  'https://github.com/Cookieboty/nomi/releases/download/plugins';

export const RESERVED_PROVIDER_IDS = new Set([
  'custom',
  'openai',
  'anthropic',
  'gemini',
  'deepseek',
  'kimi',
  'zhipu',
  'zhipu-coding',
  'qwen',
  'qwen-coding',
  'doubao',
  'minimax',
  'xai',
  'ollama',
  'lmstudio',
  'amux',
  'routerone',
  'nomi',
  'nomi-gateway',
]);

export const PROTECTED_OFFICIAL_HOSTS = [
  'api.openai.com',
  'api.anthropic.com',
  'generativelanguage.googleapis.com',
  'api.deepseek.com',
  'api.moonshot.cn',
  'api.moonshot.ai',
  'open.bigmodel.cn',
  'dashscope.aliyuncs.com',
  'coding.dashscope.aliyuncs.com',
  'ark.cn-beijing.volces.com',
  'api.minimax.cn',
  'api.minimaxi.com',
  'api.minimax.io',
  'api.x.ai',
];

export const ALLOWED_LICENSES = new Set([
  'MIT',
  'MIT-0',
  'ISC',
  '0BSD',
  'BSD-2-Clause',
  'BSD-3-Clause',
  'Apache-2.0',
  'Unlicense',
  'CC0-1.0',
  'CC-BY-4.0',
]);

export const FORBIDDEN_SESSION_HEADERS = new Set([
  'authorization',
  'proxy-authorization',
  'x-api-key',
  'api-key',
  'x-goog-api-key',
  'host',
  'content-length',
  'transfer-encoding',
  'cookie',
  'set-cookie',
  'connection',
]);

export const PLUGIN_ID_RE = /^[a-z0-9][a-z0-9-]{1,47}$/;
export const SHA256_RE = /^[0-9a-f]{64}$/;
export const COMMIT_SHA_RE = /^[0-9a-f]{40}$/;
export const REPO_RE = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;
export const VALID_TIERS = new Set(['official', 'verified', 'community']);
export const VALID_PROTOCOLS = new Set(['openai-chat', 'openai-responses', 'anthropic']);
export const VALID_WIRES = new Set(['chat', 'responses', 'messages', 'gemini']);
export const HEADER_NAME_RE = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;

export function sha256Hex(buf) {
  return createHash('sha256').update(buf).digest('hex');
}

export function isPrivateOrLocalHostname(rawHost) {
  const host = rawHost.toLowerCase().replace(/^\[|\]$/g, '');
  if (
    !host ||
    host === 'localhost' ||
    host.endsWith('.localhost') ||
    host.endsWith('.local') ||
    host.endsWith('.internal')
  ) {
    return true;
  }
  const ipKind = net.isIP(host);
  if (ipKind === 4) {
    const parts = host.split('.').map(Number);
    if (parts[0] === 0 || parts[0] === 10 || parts[0] === 127) return true;
    if (parts[0] === 169 && parts[1] === 254) return true;
    if (parts[0] === 172 && parts[1] >= 16 && parts[1] <= 31) return true;
    if (parts[0] === 192 && parts[1] === 168) return true;
    if (parts[0] === 100 && parts[1] >= 64 && parts[1] <= 127) return true;
    return false;
  }
  if (ipKind === 6) {
    if (host === '::' || host === '::1') return true;
    if (host.startsWith('fe80:') || host.startsWith('fc') || host.startsWith('fd')) return true;
    if (host.startsWith('::ffff:')) return isPrivateOrLocalHostname(host.slice(7));
    return false;
  }
  if (!host.includes('.')) return true;
  return false;
}

export function hostMatchesOfficial(host) {
  const h = host.toLowerCase().replace(/^\[|\]$/g, '');
  return PROTECTED_OFFICIAL_HOSTS.some((official) => h === official || h.endsWith(`.${official}`));
}

export function validateHttpsUrl(raw, field) {
  if (typeof raw !== 'string' || !raw.trim()) {
    return `${field}: must be a non-empty https:// URL`;
  }
  let parsed;
  try {
    parsed = new URL(raw);
  } catch {
    return `${field}: invalid URL ${JSON.stringify(raw)}`;
  }
  if (parsed.protocol !== 'https:') {
    return `${field}: only https:// URLs are allowed`;
  }
  if (parsed.username || parsed.password) {
    return `${field}: credentials in URL are not allowed`;
  }
  if (isPrivateOrLocalHostname(parsed.hostname)) {
    return `${field}: local or private network hosts are not allowed (${parsed.hostname})`;
  }
  return null;
}

export function validateSvg(svgText) {
  if (typeof svgText !== 'string' || !svgText.trim()) {
    return 'icon.svg: must be a non-empty SVG string';
  }
  if (Buffer.byteLength(svgText, 'utf8') > 16384) {
    return 'icon.svg: exceeds 16 KiB limit';
  }
  if (!/<svg[\s>]/i.test(svgText)) {
    return 'icon.svg: missing <svg> root element';
  }
  if (/<(?:script|foreignObject)\b/i.test(svgText)) {
    return 'icon.svg: <script> and <foreignObject> are forbidden';
  }
  if (/\bon[a-z]+\s*=/i.test(svgText)) {
    return 'icon.svg: inline event handlers (on*=) are forbidden';
  }
  if (/(?:javascript|data):/i.test(svgText)) {
    return 'icon.svg: javascript: and data: URIs are forbidden';
  }
  if (/https?:\/\/(?!www\.w3\.org(?:\/|"|'|$))/i.test(svgText)) {
    return 'icon.svg: remote http(s) references are forbidden';
  }
  return null;
}

export function validateManifest(manifest, { svgText } = {}) {
  const errors = [];
  if (!manifest || typeof manifest !== 'object' || Array.isArray(manifest)) {
    return ['nomi-plugin.json: must be a JSON object'];
  }
  if (manifest.manifestVersion !== 1) {
    errors.push('nomi-plugin.json: manifestVersion must be 1');
  }
  if (manifest.kind !== 'model-provider') {
    errors.push('nomi-plugin.json: kind must be "model-provider"');
  }
  if (typeof manifest.id !== 'string' || !PLUGIN_ID_RE.test(manifest.id)) {
    errors.push('nomi-plugin.json: id must match /^[a-z0-9][a-z0-9-]{1,47}$/');
  } else if (RESERVED_PROVIDER_IDS.has(manifest.id)) {
    errors.push(
      `nomi-plugin.json: id ${JSON.stringify(manifest.id)} is reserved by built-in providers`,
    );
  }
  for (const field of ['version', 'name', 'description', 'author', 'license']) {
    if (typeof manifest[field] !== 'string' || !manifest[field].trim()) {
      errors.push(`nomi-plugin.json: ${field} must be a non-empty string`);
    }
  }
  if (typeof manifest.license === 'string' && !ALLOWED_LICENSES.has(manifest.license)) {
    errors.push(
      `nomi-plugin.json: license ${JSON.stringify(manifest.license)} is not in allow-list`,
    );
  }
  if (manifest.homepage !== undefined) {
    const err = validateHttpsUrl(manifest.homepage, 'homepage');
    if (err) errors.push(err);
  }
  if (manifest.icon !== undefined) {
    if (!manifest.icon || typeof manifest.icon !== 'object') {
      errors.push('nomi-plugin.json: icon must be an object');
    } else if (
      typeof manifest.icon.file !== 'string' ||
      !/^[a-zA-Z0-9._-]+\.svg$/.test(manifest.icon.file)
    ) {
      errors.push('nomi-plugin.json: icon.file must be a relative .svg filename');
    }
  }
  if (svgText !== undefined) {
    const svgErr = validateSvg(svgText);
    if (svgErr) errors.push(svgErr);
  }

  const p = manifest.provider;
  if (!p || typeof p !== 'object' || Array.isArray(p)) {
    errors.push('nomi-plugin.json: provider object is required');
    return errors;
  }
  if (p.protocol !== undefined && !VALID_PROTOCOLS.has(p.protocol)) {
    errors.push(`provider.protocol: unsupported protocol ${JSON.stringify(p.protocol)}`);
  }
  if (p.baseURL !== undefined) {
    const err = validateHttpsUrl(p.baseURL, 'provider.baseURL');
    if (err) errors.push(err);
    else if (hostMatchesOfficial(new URL(p.baseURL).hostname)) {
      errors.push(`provider.baseURL: cannot target official built-in host`);
    }
  }
  if (
    !p.urls ||
    typeof p.urls !== 'object' ||
    Array.isArray(p.urls) ||
    Object.keys(p.urls).length === 0
  ) {
    errors.push('provider.urls: at least one wire URL is required');
  } else {
    for (const [wire, rawUrl] of Object.entries(p.urls)) {
      if (!VALID_WIRES.has(wire)) {
        errors.push(`provider.urls: unknown wire ${JSON.stringify(wire)}`);
        continue;
      }
      const err = validateHttpsUrl(rawUrl, `provider.urls.${wire}`);
      if (err) errors.push(err);
      else if (hostMatchesOfficial(new URL(rawUrl).hostname)) {
        errors.push(`provider.urls.${wire}: cannot target official built-in host`);
      }
    }
  }
  for (const optionalUrl of ['apiKeyUrl', 'docsUrl']) {
    if (p[optionalUrl] !== undefined) {
      const err = validateHttpsUrl(p[optionalUrl], `provider.${optionalUrl}`);
      if (err) errors.push(err);
    }
  }
  if (p.hosts !== undefined) {
    if (!Array.isArray(p.hosts)) {
      errors.push('provider.hosts: must be an array of strings');
    } else {
      for (const h of p.hosts) {
        if (typeof h !== 'string' || !h.trim() || isPrivateOrLocalHostname(h)) {
          errors.push(`provider.hosts: invalid host ${JSON.stringify(h)}`);
        } else if (hostMatchesOfficial(h)) {
          errors.push(`provider.hosts: cannot claim official built-in host ${JSON.stringify(h)}`);
        }
      }
    }
  }
  if (p.quirks !== undefined) {
    if (!p.quirks || typeof p.quirks !== 'object' || Array.isArray(p.quirks)) {
      errors.push('provider.quirks: must be an object');
    } else if (p.quirks.sessionHeader !== undefined) {
      const sh = p.quirks.sessionHeader;
      if (typeof sh !== 'string' || !HEADER_NAME_RE.test(sh)) {
        errors.push('provider.quirks.sessionHeader: invalid HTTP header name');
      } else if (FORBIDDEN_SESSION_HEADERS.has(sh.toLowerCase())) {
        errors.push(`provider.quirks.sessionHeader: header ${JSON.stringify(sh)} is forbidden`);
      }
    }
  }
  if (p.balance !== undefined) {
    const b = p.balance;
    if (!b || typeof b !== 'object' || Array.isArray(b)) {
      errors.push('provider.balance: must be an object');
    } else {
      const urlErr = validateHttpsUrl(b.url, 'provider.balance.url');
      if (urlErr) errors.push(urlErr);
      else if (hostMatchesOfficial(new URL(b.url).hostname)) {
        errors.push('provider.balance.url: cannot target official built-in host');
      }
      if (b.method !== undefined && b.method !== 'GET' && b.method !== 'POST') {
        errors.push(`provider.balance.method: unsupported ${JSON.stringify(b.method)}`);
      }
      if (
        b.auth !== undefined &&
        b.auth !== 'bearer' &&
        b.auth !== 'x-api-key' &&
        b.auth !== 'header'
      ) {
        errors.push(`provider.balance.auth: unsupported ${JSON.stringify(b.auth)}`);
      }
      if (b.auth === 'header') {
        if (typeof b.authHeader !== 'string' || !HEADER_NAME_RE.test(b.authHeader)) {
          errors.push('provider.balance.authHeader: valid header name is required');
        } else if (
          new Set([
            'host',
            'cookie',
            'set-cookie',
            'content-length',
            'transfer-encoding',
            'connection',
          ]).has(b.authHeader.toLowerCase())
        ) {
          errors.push(
            `provider.balance.authHeader: header ${JSON.stringify(b.authHeader)} is forbidden`,
          );
        }
      }
      if (b.headers !== undefined) {
        if (!b.headers || typeof b.headers !== 'object' || Array.isArray(b.headers)) {
          errors.push('provider.balance.headers: must be an object');
        } else {
          for (const k of Object.keys(b.headers)) {
            if (!HEADER_NAME_RE.test(k)) {
              errors.push(`provider.balance.headers: invalid header ${JSON.stringify(k)}`);
            } else if (FORBIDDEN_SESSION_HEADERS.has(k.toLowerCase())) {
              errors.push(`provider.balance.headers: header ${JSON.stringify(k)} is forbidden`);
            }
          }
        }
      }
      if (
        b.scale !== undefined &&
        (typeof b.scale !== 'number' || !Number.isFinite(b.scale) || b.scale <= 0)
      ) {
        errors.push('provider.balance.scale: must be a positive finite number');
      }
      const mode = b.mode ?? 'field';
      if (mode !== 'field' && mode !== 'subtract' && mode !== 'deepseek') {
        errors.push(`provider.balance.mode: unsupported ${JSON.stringify(b.mode)}`);
      } else if (mode === 'field' && (typeof b.valuePath !== 'string' || !b.valuePath.trim())) {
        errors.push('provider.balance.valuePath: required when mode=field');
      } else if (
        mode === 'subtract' &&
        (typeof b.totalPath !== 'string' ||
          !b.totalPath.trim() ||
          typeof b.usedPath !== 'string' ||
          !b.usedPath.trim())
      ) {
        errors.push('provider.balance.totalPath and usedPath: required when mode=subtract');
      }
    }
  }
  return errors;
}

export function validateCatalogEntry(entry) {
  const errors = [];
  if (!entry || typeof entry !== 'object' || Array.isArray(entry)) {
    return ['catalog entry must be a JSON object'];
  }
  if (entry.schemaVersion !== 1) errors.push('schemaVersion must be 1');
  if (typeof entry.id !== 'string' || !PLUGIN_ID_RE.test(entry.id)) {
    errors.push('id must match /^[a-z0-9][a-z0-9-]{1,47}$/');
  } else if (RESERVED_PROVIDER_IDS.has(entry.id)) {
    errors.push(`id ${JSON.stringify(entry.id)} is reserved`);
  }
  if (entry.kind !== 'model-provider') errors.push('kind must be "model-provider"');
  if (!VALID_TIERS.has(entry.tier)) errors.push('tier must be official, verified, or community');
  if (typeof entry.repo !== 'string' || !REPO_RE.test(entry.repo)) {
    errors.push('repo must be in "owner/repo" format');
  }

  const isBuiltinExample =
    entry.repo === 'Cookieboty/nomi' &&
    typeof entry.builtinExamplePath === 'string' &&
    entry.builtinExamplePath.startsWith('examples/plugins/');

  if (isBuiltinExample) {
    if (entry.commit !== undefined && entry.commit !== '' && !COMMIT_SHA_RE.test(entry.commit)) {
      errors.push('commit must be a 40-character lowercase hex SHA when provided');
    }
  } else if (typeof entry.commit !== 'string' || !COMMIT_SHA_RE.test(entry.commit)) {
    errors.push('commit must be a pinned 40-character lowercase hex SHA');
  }

  for (const field of ['version', 'name', 'description', 'author', 'license']) {
    if (typeof entry[field] !== 'string' || !entry[field].trim()) {
      errors.push(`${field} must be a non-empty string`);
    }
  }
  if (typeof entry.license === 'string' && !ALLOWED_LICENSES.has(entry.license)) {
    errors.push(`license ${JSON.stringify(entry.license)} is not in allow-list`);
  }
  if (entry.homepage !== undefined) {
    const err = validateHttpsUrl(entry.homepage, 'homepage');
    if (err) errors.push(err);
  }
  if (!entry.sha256 || typeof entry.sha256 !== 'object' || Array.isArray(entry.sha256)) {
    errors.push('sha256 map is required');
  } else {
    if (!SHA256_RE.test(entry.sha256['nomi-plugin.json'] ?? '')) {
      errors.push('sha256["nomi-plugin.json"] must be a 64-char hex digest');
    }
    for (const [file, digest] of Object.entries(entry.sha256)) {
      if (!SHA256_RE.test(digest)) {
        errors.push(`sha256[${JSON.stringify(file)}] must be a 64-char hex digest`);
      }
    }
  }
  return errors;
}

export function buildBundlePayload(entry, manifest, svgText, commitSha) {
  return {
    schemaVersion: 1,
    id: entry.id,
    kind: entry.kind,
    tier: entry.tier,
    repo: entry.repo,
    commit: commitSha || entry.commit || '',
    path: entry.path || '.',
    version: manifest.version,
    name: manifest.name,
    description: manifest.description,
    locales: manifest.locales ?? entry.locales ?? {},
    author: manifest.author,
    license: manifest.license,
    homepage: manifest.homepage ?? entry.homepage ?? '',
    iconSvg: svgText || '',
    iconMono: Boolean(manifest.icon?.mono ?? true),
    manifest,
  };
}
