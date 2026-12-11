import { Button, Icon, Input, SettingRow, SettingsGroup, t } from '@nomi-ai/ui';
import { IconPackageExport } from '@tabler/icons-react';
import React, { useState } from 'react';

import { exportPluginBundle } from '../../../services/plugins';
import type { WorkbenchState } from '../../../services/workbench';

interface PluginExportGroupProps {
  wb: WorkbenchState;
  onError: (msg: string) => void;
  formatError: (err: unknown) => string;
}

export const PluginExportGroup: React.FC<PluginExportGroupProps> = ({
  wb,
  onError,
  formatError,
}) => {
  const [exportId, setExportId] = useState('studio.my-workbench');
  const [exportName, setExportName] = useState(() =>
    t('ui.chat-settings.plugin-export-default-name'),
  );
  const [exportAuthor, setExportAuthor] = useState('');
  const [exportSuccess, setExportSuccess] = useState('');

  const handleExport = async () => {
    onError('');
    setExportSuccess('');
    try {
      const saved = await exportPluginBundle({
        id: exportId.trim(),
        version: '1.0.0',
        name: { zh: exportName.trim(), en: exportName.trim() },
        ...(exportAuthor.trim() ? { author: exportAuthor.trim() } : {}),
        includeCssSnippetIds: wb.cssSnippets.map((s) => s.id),
        includeBackground: wb.background.enabled,
        includeLayoutPresetIds: [wb.layout.activePresetId],
      });
      if (saved) setExportSuccess(saved);
    } catch (e) {
      onError(formatError(e));
    }
  };

  return (
    <SettingsGroup title={t('ui.chat-settings.plugin-export-bundle')}>
      <SettingRow title={t('ui.chat-settings.plugin-export-id')}>
        <Input
          size="sm"
          value={exportId}
          aria-label={t('ui.chat-settings.plugin-export-id')}
          onChange={(e) => setExportId(e.target.value)}
        />
      </SettingRow>
      <SettingRow title={t('ui.chat-settings.plugin-export-name')}>
        <Input
          size="sm"
          value={exportName}
          aria-label={t('ui.chat-settings.plugin-export-name')}
          onChange={(e) => setExportName(e.target.value)}
        />
      </SettingRow>
      <SettingRow title={t('ui.chat-settings.plugin-export-author')}>
        <Input
          size="sm"
          value={exportAuthor}
          aria-label={t('ui.chat-settings.plugin-export-author')}
          onChange={(e) => setExportAuthor(e.target.value)}
        />
      </SettingRow>
      <SettingRow
        title={t('ui.chat-settings.plugin-export-action')}
        description={exportSuccess || t('ui.chat-settings.plugin-export-desc')}
      >
        <Button size="sm" variant="primary" onClick={() => void handleExport()}>
          <Icon icon={IconPackageExport} size={14} />
          {t('ui.chat-settings.plugin-export-button')}
        </Button>
      </SettingRow>
    </SettingsGroup>
  );
};
