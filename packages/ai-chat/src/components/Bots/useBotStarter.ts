import { t } from '@nomi-ai/ui';
import { useState } from 'react';

import { BOT_STARTER_EXAMPLES } from './botDefaults';

export function useBotStarter(existingCount: number, initial?: { name: string; role: string }) {
  const [name, setName] = useState<string | undefined>(initial?.name);
  const [exampleId, setExampleId] = useState('custom');
  const [roles, setRoles] = useState<Record<string, string>>(
    initial ? { custom: initial.role } : {},
  );
  const example = BOT_STARTER_EXAMPLES.find((item) => item.id === exampleId);
  const roleText = roles[exampleId] ?? (example ? String(t(example.roleKey)) : '');
  const suggestedName = example
    ? String(t(example.nameKey))
    : roleText.trim()
      ? String(t('ui.bots.default-bot-name', existingCount + 1))
      : '';

  return {
    name: name ?? (example ? suggestedName : ''),
    botName: name?.trim() || suggestedName,
    placeholder: suggestedName || t('ui.models.provider-name-optional'),
    setName,
    exampleId,
    setExampleId,
    roleText,
    setRoleText: (text: string) => setRoles({ ...roles, [exampleId]: text }),
  };
}
