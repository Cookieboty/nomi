import type { TriggerSpec } from './DagEditor/types';

export function dailyTime(tr: TriggerSpec) {
  if (tr.kind !== 'schedule' || tr.config?.everyMinutes || tr.config?.intervalMs) return null;
  const cron = String(tr.config?.cron ?? '');
  if (!cron) return '09:00';
  const parts = cron.trim().split(/\s+/);
  if (
    parts.length !== 5 ||
    parts.slice(2).join(' ') !== '* * *' ||
    !/^([0-5]?[0-9])$/.test(parts[0]!) ||
    !/^([01]?[0-9]|2[0-3])$/.test(parts[1]!)
  )
    return null;
  return parts[1]!.padStart(2, '0') + ':' + parts[0]!.padStart(2, '0');
}

export function withDailyTime(tr: TriggerSpec, time: string) {
  const [hour, minute] = time.split(':');
  return { ...tr, config: { ...tr.config, cron: Number(minute) + ' ' + Number(hour) + ' * * *' } };
}
