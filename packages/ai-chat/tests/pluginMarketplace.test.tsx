// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ExtensionsPanel } from '../src/components/ExtensionsPanel';
import { PluginMarketplaceTab } from '../src/components/ExtensionsPanel/PluginMarketplaceTab';
import { ProviderForm } from '../src/components/ModelsPage/ProviderForm';
import { SettingsView, type SettingsSection } from '../src/components/SettingsView';
import { AiChatContextProvider } from '../src/contexts/AiChatContext';
import type { PluginCatalogState } from '../src/services/extClient';
import type { ProviderPreset } from '../src/services/providerClient';

import type { ApiMockState } from './helpers/knowledgeApi';

const mock = vi.hoisted(() => ({ transport: true }) as ApiMockState);
vi.mock('../src/services/api', async () =>
  (await import('./helpers/knowledgeApi')).createApiMock(mock),
);

afterEach(() => {
  cleanup();
  mock.invoke = undefined;
});

const SAMPLE_CATALOG: PluginCatalogState = {
  catalogUrl: 'https://github.com/nomi-agents/nomi-plugins/releases/download/catalog/catalog.json',
  items: [
    {
      id: 'openrouter',
      kind: 'model-provider',
      tier: 'verified',
      source: 'marketplace',
      name: 'OpenRouter',
      description: 'Unified gateway for 300+ models.',
      version: '1.0.0',
      author: 'Nomi Community',
      license: 'MIT',
      repo: 'nomi-agents/nomi-plugins',
      commit: '0123456789abcdef0123456789abcdef01234567',
      iconSvg: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/></svg>',
      iconMono: true,
      keywords: ['aggregator', 'relay'],
      installed: false,
      enabled: false,
      updateAvailable: false,
    },
    {
      id: 'siliconflow',
      kind: 'model-provider',
      tier: 'verified',
      source: 'marketplace',
      name: 'SiliconFlow',
      description: 'High-speed open-weight inference cloud.',
      version: '1.0.0',
      author: 'Nomi Community',
      license: 'MIT',
      installed: true,
      enabled: true,
      installedVersion: '1.0.0',
      updateAvailable: false,
    },
  ],
};

describe('PluginMarketplaceTab & ProviderForm integration', () => {
  it('lists plugins, filters by query, installs, toggles, and imports local directory', async () => {
    const calls: Array<[string, unknown]> = [];
    const onPluginChanged = vi.fn();
    let catalog = structuredClone(SAMPLE_CATALOG);

    mock.invoke = vi.fn(async (name, input) => {
      calls.push([name, input]);
      if (name === 'ext.pluginCatalog') return catalog;
      if (name === 'ext.pluginInstall') {
        const { id } = input as { id: string };
        catalog = {
          ...catalog,
          items: catalog.items.map((it) =>
            it.id === id
              ? { ...it, installed: true, enabled: true, installedVersion: it.version }
              : it,
          ),
        };
        return catalog.items.find((it) => it.id === id);
      }
      if (name === 'ext.pluginToggle') {
        const { id, enabled } = input as { id: string; enabled: boolean };
        catalog = {
          ...catalog,
          items: catalog.items.map((it) => (it.id === id ? { ...it, enabled } : it)),
        };
        return true;
      }
      if (name === 'ext.pluginImportLocal') {
        return {
          ...catalog.items[0]!,
          id: 'my-local-provider',
          name: 'My Local Relay',
          tier: 'local',
          source: 'local',
          installed: true,
          enabled: true,
        };
      }
      return true;
    });

    const { getByTestId, queryByTestId } = render(
      <PluginMarketplaceTab onPluginChanged={onPluginChanged} />,
    );

    await waitFor(() => expect(getByTestId('plugin-card-openrouter')).toBeTruthy());
    expect(getByTestId('plugin-card-siliconflow')).toBeTruthy();

    fireEvent.change(getByTestId('plugin-search'), { target: { value: 'router' } });
    expect(getByTestId('plugin-card-openrouter')).toBeTruthy();
    expect(queryByTestId('plugin-card-siliconflow')).toBeNull();

    fireEvent.change(getByTestId('plugin-search'), { target: { value: '' } });
    fireEvent.click(getByTestId('plugin-install-openrouter'));
    await waitFor(() => expect(calls).toContainEqual(['ext.pluginInstall', { id: 'openrouter' }]));
    expect(onPluginChanged).toHaveBeenCalled();

    fireEvent.click(getByTestId('plugin-toggle-siliconflow'));
    await waitFor(() =>
      expect(calls).toContainEqual(['ext.pluginToggle', { id: 'siliconflow', enabled: false }]),
    );

    fireEvent.click(getByTestId('plugin-import-local'));
    await waitFor(() => expect(calls).toContainEqual(['ext.pluginImportLocal', undefined]));
  });

  it('keeps ExtensionsPanel focused on local MCP/skills and exposes Plugin Marketplace as a standalone Settings section with configure action', async () => {
    mock.invoke = vi.fn(async (name) => {
      if (name === 'ext.mcpList') return { servers: [], env: [], presets: [], ready: true };
      if (name === 'ext.skills') return [];
      if (name === 'ext.pluginCatalog') return SAMPLE_CATALOG;
      if (name === 'providers.presets') return [];
      return true;
    });

    const ext = render(<ExtensionsPanel isVisible onClose={() => undefined} />);
    await waitFor(() => expect(ext.getByTestId('ext-panel')).toBeTruthy());
    expect(ext.queryByTestId('ext-tab-plugins')).toBeNull();
    cleanup();

    const Harness = () => {
      const [section, setSection] = React.useState<SettingsSection>('marketplace');
      return (
        <AiChatContextProvider>
          <SettingsView section={section} onSection={setSection} onClose={() => undefined} />
        </AiChatContextProvider>
      );
    };

    const settings = render(<Harness />);
    await waitFor(() => expect(settings.getByTestId('plugin-marketplace')).toBeTruthy());
    expect(settings.queryByTestId('plugin-configure-openrouter')).toBeNull();
    fireEvent.click(settings.getByTestId('plugin-configure-siliconflow'));
    await waitFor(() =>
      expect(settings.getByTestId('settings-nav-ai').getAttribute('aria-current')).toBe('page'),
    );
  });

  it('hides empty sponsored section, shows installed plugin presets, renders sponsored badge, and opens marketplace modal', async () => {
    const basePresets: ProviderPreset[] = [
      {
        id: 'deepseek',
        name: 'DeepSeek',
        category: 'vendor',
        protocol: 'openai-chat',
        baseURL: 'https://api.deepseek.com/v1',
        defaultModel: 'deepseek-chat',
        models: ['deepseek-chat'],
        requiresApiKey: true,
      },
      {
        id: 'openrouter',
        name: 'OpenRouter',
        category: 'platform',
        tier: 'plugin',
        pluginId: 'openrouter',
        protocol: 'openai-chat',
        baseURL: 'https://openrouter.ai/api/v1',
        defaultModel: 'anthropic/claude-sonnet-4',
        models: ['anthropic/claude-sonnet-4'],
        requiresApiKey: true,
        iconSvg: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/></svg>',
        iconMono: true,
      },
    ];

    let includeSponsored = false;
    mock.invoke = vi.fn(async (name) => {
      if (name === 'providers.presets') {
        return includeSponsored
          ? [
              ...basePresets,
              {
                id: 'acme-cloud',
                name: 'Acme Cloud',
                category: 'platform',
                tier: 'sponsored',
                sponsored: true,
                sponsorBadge: 'Partner',
                protocol: 'openai-chat',
                baseURL: 'https://api.acme.example/v1',
                defaultModel: 'acme-1',
                models: ['acme-1'],
                requiresApiKey: true,
              },
            ]
          : basePresets;
      }
      if (name === 'ext.pluginCatalog') return SAMPLE_CATALOG;
      return true;
    });

    const first = render(<ProviderForm idPrefix="models" onSaved={() => undefined} />);
    await waitFor(() => expect(first.getByTestId('models-preset-openrouter')).toBeTruthy());
    expect(first.queryByText('Partner')).toBeNull();
    expect(first.getByTestId('models-preset-custom')).toBeTruthy();

    fireEvent.click(first.getByTestId('models-open-marketplace'));
    await waitFor(() => expect(first.getByTestId('plugin-marketplace')).toBeTruthy());

    cleanup();
    includeSponsored = true;
    const second = render(<ProviderForm idPrefix="models" onSaved={() => undefined} />);
    await waitFor(() => expect(second.getByTestId('models-preset-acme-cloud')).toBeTruthy());
    expect(second.getByText('Partner')).toBeTruthy();
  });
});
