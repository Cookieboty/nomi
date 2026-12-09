import fs from 'node:fs';
import path from 'node:path';

import type { PluginManifest, PluginTrustTier, ValidationIssue, ValidationReport } from './types';

const ID_RE = /^[a-z0-9][a-z0-9._-]{1,63}$/;
const PERMISSION_RE = /^[a-z0-9][a-z0-9:._-]{1,95}$/;

export function isValidRelPath(rel: string): boolean {
  const p = rel.trim();
  if (!p) return false;
  if (p.includes('\0') || p.includes('\\') || p.includes('://')) return false;
  if (p.startsWith('/') || (p.length >= 2 && p[1] === ':')) return false;
  const normalized = path.posix.normalize(p);
  if (normalized === '.' || normalized === '..' || normalized.startsWith('../')) return false;
  return true;
}

export function computeTrustTier(m: PluginManifest): PluginTrustTier {
  for (const p of m.permissions ?? []) {
    if (
      p === 'cli:spawn' ||
      p === 'hooks:process' ||
      p === 'service:native' ||
      p.startsWith('fs:')
    ) {
      return 'native';
    }
  }
  for (const a of m.contributes?.agents ?? []) {
    if (a.type === 'acp') return 'native';
  }
  for (const h of m.contributes?.hooks ?? []) {
    if (h.runtime === 'process') return 'native';
  }
  for (const p of m.permissions ?? []) {
    if (
      p === 'ui:css' ||
      p === 'ui:slots' ||
      p === 'background:sandbox-html' ||
      p === 'hooks:wasm' ||
      p.startsWith('network:')
    ) {
      return 'sandboxed';
    }
  }
  const c = m.contributes;
  if (c?.styles?.length || c?.uiSlots?.length || c?.mcpServers?.length) {
    return 'sandboxed';
  }
  for (const h of c?.hooks ?? []) {
    if (h.runtime === 'wasm' || h.runtime === 'http') return 'sandboxed';
  }
  return 'safe';
}

export function validateManifest(manifest: PluginManifest, pluginDir?: string): ValidationReport {
  const issues: ValidationIssue[] = [];
  if (manifest.schemaVersion !== 1) {
    issues.push({
      level: 'error',
      message: `Unsupported schemaVersion: ${manifest.schemaVersion} (expected 1)`,
    });
  }
  if (!ID_RE.test(manifest.id ?? '')) {
    issues.push({
      level: 'error',
      message: `Invalid plugin id "${manifest.id}" (must match ${ID_RE.source})`,
    });
  }
  if (!manifest.version || manifest.version.length > 32) {
    issues.push({ level: 'error', message: `Invalid version "${manifest.version}"` });
  }
  const names = Object.values(manifest.name ?? {}).filter((v) => v.trim().length > 0);
  if (names.length === 0) {
    issues.push({
      level: 'error',
      message: 'manifest.name must contain at least one locale entry',
    });
  }
  for (const perm of manifest.permissions ?? []) {
    if (!PERMISSION_RE.test(perm)) {
      issues.push({ level: 'error', message: `Invalid permission format: "${perm}"` });
    }
  }

  const checkFile = (label: string, rel: string) => {
    if (!isValidRelPath(rel)) {
      issues.push({ level: 'error', message: `${label}: unsafe relative path "${rel}"` });
      return;
    }
    if (pluginDir) {
      const full = path.resolve(pluginDir, ...rel.split('/'));
      const root = path.resolve(pluginDir);
      if (!full.startsWith(root + path.sep)) {
        issues.push({ level: 'error', message: `${label}: escapes plugin directory` });
      } else if (!fs.existsSync(full)) {
        issues.push({ level: 'error', message: `${label}: missing file "${rel}"` });
      }
    }
  };

  const c = manifest.contributes ?? {};
  for (const key of [
    'themes',
    'styles',
    'backgrounds',
    'layouts',
    'characters',
    'skills',
    'mcpServers',
  ] as const) {
    for (const rel of c[key] ?? []) {
      checkFile(key, rel);
    }
  }
  for (const a of c.agents ?? []) {
    if (!['custom', 'acp', 'http'].includes(a.type)) {
      issues.push({ level: 'error', message: `Unsupported agent contrib type "${a.type}"` });
    }
    checkFile('agents', a.entry);
  }
  for (const h of c.hooks ?? []) {
    if (!h.event) {
      issues.push({ level: 'error', message: 'Hook contribution missing event name' });
    }
    if (!['declarative', 'wasm', 'process', 'http'].includes(h.runtime)) {
      issues.push({ level: 'error', message: `Unsupported hook runtime "${h.runtime}"` });
    }
    checkFile('hooks', h.entry);
  }
  for (const u of c.uiSlots ?? []) {
    if (!u.slot || !u.id) {
      issues.push({ level: 'error', message: 'UI slot contribution requires slot and id' });
    }
    checkFile('uiSlots', u.entry);
  }

  return {
    valid: issues.every((i) => i.level !== 'error'),
    tier: computeTrustTier(manifest),
    manifest,
    issues,
  };
}

export function validatePluginDir(pluginDir: string): ValidationReport {
  const manifestPath = path.join(pluginDir, 'manifest.json');
  if (!fs.existsSync(manifestPath)) {
    return {
      valid: false,
      tier: 'safe',
      issues: [{ level: 'error', message: 'Missing manifest.json in plugin directory' }],
    };
  }
  try {
    const raw = fs.readFileSync(manifestPath, 'utf8');
    const parsed = JSON.parse(raw) as PluginManifest;
    return validateManifest(parsed, pluginDir);
  } catch (err) {
    return {
      valid: false,
      tier: 'safe',
      issues: [{ level: 'error', message: `Failed to parse manifest.json: ${String(err)}` }],
    };
  }
}
