import fs from 'node:fs';

import { repoPath } from '@nomi-ai/repo-paths';
import { describe, expect, it } from 'vitest';

import { buildSeedCatalog } from '../../scripts/plugins/build-catalog.mjs';
import { checkCatalogRepo } from '../../scripts/plugins/check.mjs';
import { validateCatalogEntry, validateManifest, validateSvg } from '../../scripts/plugins/lib.mjs';

const validManifest = () => ({
  manifestVersion: 1,
  id: 'acme-gateway',
  kind: 'model-provider',
  version: '1.0.0',
  name: 'Acme Gateway',
  description: 'Acme third-party model gateway.',
  author: 'Acme',
  license: 'MIT',
  homepage: 'https://acme.example.com',
  icon: { file: 'icon.svg', mono: true },
  provider: {
    protocol: 'openai-chat',
    baseURL: 'https://api.acme.example.com/v1',
    urls: { chat: 'https://api.acme.example.com/v1' },
    requiresApiKey: true,
    modelsEndpoint: true,
    hosts: ['api.acme.example.com'],
  },
});

describe('plugin-catalog & validation', () => {
  it('verifies all checked-in catalog entries and seed_catalog.json', async () => {
    const res = await checkCatalogRepo();
    expect(res.count).toBeGreaterThanOrEqual(5);

    const seed = await buildSeedCatalog();
    const ids = seed.plugins.map((p) => p.id).sort();
    expect(ids).toEqual(['amux', 'opencode-go', 'openrouter', 'routerone', 'siliconflow']);

    const seedFile = JSON.parse(
      fs.readFileSync(
        repoPath('apps/desktop-go/internal/core/intelligence/extensions/plugins/seed_catalog.json'),
        'utf8',
      ),
    );
    expect(seedFile).toEqual(seed);
  });

  it('requires a 40-char commit SHA for external plugin catalog PRs', () => {
    const base = {
      schemaVersion: 1,
      id: 'acme-gateway',
      kind: 'model-provider',
      tier: 'community',
      repo: 'acme/nomi-plugin',
      commit: 'main',
      version: '1.0.0',
      name: 'Acme',
      description: 'Desc',
      author: 'Acme',
      license: 'MIT',
      sha256: { 'nomi-plugin.json': 'a'.repeat(64) },
    };
    expect(validateCatalogEntry(base)).toContain(
      'commit must be a pinned 40-character lowercase hex SHA',
    );
    expect(
      validateCatalogEntry({ ...base, commit: '0123456789abcdef'.repeat(2) + '01234567' }),
    ).toEqual([]);
  });

  it('blocks reserved official provider IDs and official hosts', () => {
    const hijackId = validManifest();
    hijackId.id = 'openai';
    expect(validateManifest(hijackId).some((e) => e.includes('reserved'))).toBe(true);

    const hijackHost = validManifest();
    hijackHost.provider.urls.chat = 'https://api.anthropic.com/v1';
    hijackHost.provider.hosts = ['api.anthropic.com'];
    const errs = validateManifest(hijackHost);
    expect(errs.some((e) => e.includes('official built-in host'))).toBe(true);
  });

  it('blocks private network URLs and dangerous SVGs or session headers', () => {
    const priv = validManifest();
    priv.provider.urls.chat = 'http://192.168.1.10:8080/v1';
    priv.provider.baseURL = 'https://127.0.0.1/v1';
    const errs = validateManifest(priv);
    expect(errs.some((e) => e.includes('https://'))).toBe(true);
    expect(errs.some((e) => e.includes('local or private'))).toBe(true);

    const badHeader = validManifest();
    badHeader.provider.quirks = { sessionHeader: 'Authorization' };
    expect(validateManifest(badHeader).some((e) => e.includes('forbidden'))).toBe(true);

    expect(validateSvg('<svg><script>alert(1)</script></svg>')).toContain('forbidden');
    expect(validateSvg('<svg onload="alert(1)"></svg>')).toContain('forbidden');
    expect(validateSvg('<svg><image href="https://evil.com/x.png"/></svg>')).toContain('forbidden');
    expect(validateSvg('<svg viewBox="0 0 24 24"><path d="M0 0h24v24H0z"/></svg>')).toBeNull();
  });
});
