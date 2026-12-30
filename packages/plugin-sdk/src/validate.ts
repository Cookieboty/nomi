import fs from 'node:fs';
import path from 'node:path';

import type { PluginManifest, PluginTrustTier, ValidationIssue, ValidationReport } from './types';

const ID_RE = /^[a-z0-9][a-z0-9._-]{1,63}$/;
const PERMISSION_RE = /^[a-z0-9][a-zA-Z0-9:*._-]{1,95}$/;
const STUDIO_CAPABILITIES = new Set([
  'multiPage',
  'pinComment',
  'revisions',
  'handoffIn',
  'handoffOut',
  'export',
]);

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
      p === 'hooks:read-tool-output' ||
      p.startsWith('network:') ||
      p.startsWith('bridge:')
    ) {
      return 'sandboxed';
    }
  }
  const c = m.contributes;
  if (
    c?.styles?.length ||
    c?.uiSlots?.length ||
    c?.mcpServers?.length ||
    c?.bots?.length ||
    c?.connectors?.length ||
    c?.studios?.length ||
    c?.tools?.length
  ) {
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
    'bots',
    'connectors',
    'studioTemplates',
    'workflows',
    'providers',
  ] as const) {
    for (const rel of c[key] ?? []) {
      checkFile(key, rel);
    }
  }
  for (const a of c.agents ?? []) {
    if (!['custom', 'acp', 'http', 'role'].includes(a.type)) {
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
    if (!u.slot?.trim() || !u.id?.trim()) {
      issues.push({ level: 'error', message: 'UI slot contribution requires slot and id' });
    }
    const hasTitle =
      typeof u.title === 'string'
        ? u.title.trim().length > 0
        : Object.values(u.title ?? {}).some((v) => String(v ?? '').trim().length > 0);
    const hasTitlesMap = Object.values(u.titles ?? {}).some((v) => v.trim().length > 0);
    if (!hasTitle && !hasTitlesMap) {
      issues.push({ level: 'error', message: `UI slot "${u.id}" requires a non-empty title` });
    }
    const entry = u.entry?.trim();
    const popoverEntry = u.popoverEntry?.trim();
    const modalEntry = u.modalEntry?.trim();
    if (!entry && !popoverEntry && !modalEntry) {
      issues.push({
        level: 'error',
        message: `UI slot "${u.id}" requires at least one of entry, popoverEntry, or modalEntry`,
      });
    }
    if (entry) checkFile(`uiSlots[${u.id}].entry`, entry);
    if (popoverEntry) checkFile(`uiSlots[${u.id}].popoverEntry`, popoverEntry);
    if (modalEntry) checkFile(`uiSlots[${u.id}].modalEntry`, modalEntry);
    if (u.icon?.trim()) {
      const iconPath = u.icon.trim();
      if (!iconPath.toLowerCase().endsWith('.svg')) {
        issues.push({ level: 'error', message: `UI slot "${u.id}" icon must be an .svg file` });
      }
      checkFile(`uiSlots[${u.id}].icon`, iconPath);
    }
    if (u.defaultSize) {
      const { width, height } = u.defaultSize;
      if (
        (width !== undefined && (width < 0 || width > 4096)) ||
        (height !== undefined && (height < 0 || height > 4096))
      ) {
        issues.push({
          level: 'error',
          message: `UI slot "${u.id}" defaultSize out of range (0..4096)`,
        });
      }
    }
  }
  for (const s of c.studios ?? []) {
    if (!ID_RE.test((s.studioType ?? '').trim()) || !ID_RE.test((s.id ?? '').trim())) {
      issues.push({
        level: 'error',
        message: `Studio contribution requires valid studioType and id`,
      });
    }
    const studioTitles = Object.values(s.title ?? {}).filter((v) => v.trim().length > 0);
    if (studioTitles.length === 0) {
      issues.push({
        level: 'error',
        message: `Studio "${s.id}" title must contain at least one locale entry`,
      });
    }
    checkFile(`studios[${s.id}].entry`, s.entry);
    if (s.icon) {
      checkFile(`studios[${s.id}].icon`, s.icon);
    }
    for (const ext of s.fileExtensions ?? []) {
      const e = ext.trim();
      if (e.length < 2 || e.length > 16 || !e.startsWith('.') || /[/\\ \t\0]/.test(e)) {
        issues.push({
          level: 'error',
          message: `Studio "${s.id}" invalid fileExtension "${ext}"`,
        });
      }
    }
    for (const cap of s.capabilities ?? []) {
      if (!STUDIO_CAPABILITIES.has(cap)) {
        issues.push({
          level: 'error',
          message: `Studio "${s.id}" unsupported capability "${cap}"`,
        });
      }
    }
  }
  for (const cmd of c.commands ?? []) {
    if (!ID_RE.test((cmd.id ?? '').trim())) {
      issues.push({ level: 'error', message: `Command invalid id "${cmd.id}"` });
    }
    const cmdTitles = Object.values(cmd.title ?? {}).filter((v) => v.trim().length > 0);
    if (cmdTitles.length === 0) {
      issues.push({
        level: 'error',
        message: `Command "${cmd.id}" title must contain at least one locale entry`,
      });
    }
    if (cmd.entry) {
      checkFile(`commands[${cmd.id}].entry`, cmd.entry);
    }
  }
  const toolNameRe = /^[a-z][a-z0-9_]{1,47}$/;
  for (const t of c.tools ?? []) {
    if (!toolNameRe.test((t.name ?? '').trim())) {
      issues.push({ level: 'error', message: `Tool invalid name "${t.name}"` });
    }
    if (!t.description?.trim()) {
      issues.push({ level: 'error', message: `Tool "${t.name}" missing description` });
    }
    if (!['declarative-http', 'wasm'].includes(t.runtime)) {
      issues.push({ level: 'error', message: `Unsupported tool runtime "${t.runtime}"` });
    }
    checkFile(`tools[${t.name}].entry`, t.entry);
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
