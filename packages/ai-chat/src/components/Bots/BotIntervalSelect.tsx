import { Select, t } from '@nomi-ai/ui';
import React from 'react';

export function BotIntervalSelect({
  minutes,
  onChange,
}: {
  minutes: number;
  onChange: (minutes: number) => void;
}) {
  return (
    <Select
      size="sm"
      aria-label={t('ui.bots.create-interval')}
      value={String(minutes)}
      onChange={(e) => onChange(Number(e.target.value))}
      options={[
        { value: '15', label: t('ui.bots.create-quarter-hour') },
        { value: '60', label: t('ui.bots.create-hourly') },
        { value: '360', label: t('ui.chat-settings.every-h', 6) },
        { value: '1440', label: t('ui.chat-settings.every-h', 24) },
      ]}
    />
  );
}
