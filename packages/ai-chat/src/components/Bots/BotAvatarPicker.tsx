import { cliFullName } from '@nomi-ai/cli-catalog';
import { brand } from '@nomi-ai/types';
import { Button, Icon, Modal, t, useLocale } from '@nomi-ai/ui';
import { IconPencil, IconRefresh, IconUpload } from '@tabler/icons-react';
import React, { useRef, useState } from 'react';

import { BotAvatar } from './BotAvatar';
import styles from './BotAvatarPicker.module.css';
import {
  BRAND_AVATAR_PRESETS,
  CARTOON_AVATAR_PRESETS,
  PET_AVATAR_PRESETS,
  processAvatarFile,
} from './botAvatarPresets';

interface BotAvatarPickerProps {
  value?: string;
  seed: string;
  size?: 'md' | 'xl';
  onChange: (nextIcon: string | undefined) => void;
}

export const BotAvatarPicker: React.FC<BotAvatarPickerProps> = ({
  value,
  seed,
  size = 'xl',
  onChange,
}) => {
  useLocale();
  const [open, setOpen] = useState(false);
  const [uploadErr, setUploadErr] = useState('');
  const [uploading, setUploading] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const choose = (icon?: string) => {
    onChange(icon);
    setUploadErr('');
    setOpen(false);
  };

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploading(true);
    setUploadErr('');
    try {
      const dataUrl = await processAvatarFile(file);
      onChange(dataUrl);
      setOpen(false);
    } catch (err) {
      setUploadErr(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  return (
    <div className={styles.root}>
      <button
        type="button"
        className={styles.trigger}
        aria-label={t('ui.bots.create-change-avatar')}
        aria-expanded={open}
        onClick={() => {
          setUploadErr('');
          setOpen(true);
        }}
        data-testid="bot-avatar-picker-trigger"
      >
        <BotAvatar seed={seed} icon={value} size={size} />
        <span className={styles.editBadge} aria-hidden="true">
          <Icon icon={IconPencil} size={11} />
        </span>
      </button>

      <Modal
        open={open}
        onClose={() => setOpen(false)}
        closeDisabled={uploading}
        title={t('ui.bots.avatar-picker-title')}
        data-testid="bot-avatar-picker-popover"
        footer={
          <div className={styles.actions}>
            <input
              ref={fileRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className={styles.hiddenInput}
              onChange={(e) => void handleFileChange(e)}
              data-testid="bot-avatar-file-input"
            />
            <Button
              size="sm"
              variant="secondary"
              disabled={uploading}
              onClick={() => fileRef.current?.click()}
            >
              <Icon icon={IconUpload} size={13} />
              {t('ui.bots.avatar-upload')}
            </Button>
            <Button size="sm" variant="ghost" disabled={uploading} onClick={() => choose()}>
              <Icon icon={IconRefresh} size={13} />
              {t('ui.providers-schedule.restore-defaults')}
            </Button>
          </div>
        }
      >
        <div className={styles.groups}>
          {(
            [
              {
                label: t('ui.bots.avatar-group-cartoon'),
                items: CARTOON_AVATAR_PRESETS,
                grid: styles.cartoonGrid,
                size: 'xl',
              },
              {
                label: t('ui.bots.avatar-group-pets'),
                items: PET_AVATAR_PRESETS,
                grid: styles.petGrid,
                size: 'xl',
              },
              {
                label: t('ui.bots.avatar-group-brand', brand.appName),
                items: BRAND_AVATAR_PRESETS,
                grid: styles.grid,
                size: 'sm',
              },
            ] as const
          ).map((group) => (
            <section key={group.label}>
              <div className={styles.groupLabel}>{group.label}</div>
              <div className={group.grid}>
                {group.items.map((preset) => {
                  const cli = 'cli' in preset ? cliFullName(preset.cli) : null;
                  const name =
                    cli ??
                    ('row' in preset
                      ? t('ui.bots.avatar-clay-names').split('|')[preset.row]
                      : group.label + ' ' + (Number(preset.id.split(':')[1]) + 1));
                  return (
                    <button
                      type="button"
                      key={preset.id}
                      aria-label={name}
                      aria-pressed={value === preset.id}
                      data-autofocus={value === preset.id || undefined}
                      disabled={uploading}
                      className={styles.presetBtn}
                      onClick={() => choose(preset.id)}
                      data-testid={'avatar-preset-' + preset.id}
                    >
                      <BotAvatar seed={preset.id} icon={preset.id} size={group.size} />
                      {cli && <span className={styles.petName}>{cli}</span>}
                    </button>
                  );
                })}
              </div>
            </section>
          ))}
          {uploadErr && (
            <div className={styles.errorText} role="alert">
              {uploadErr}
            </div>
          )}
          <div className={styles.hint}>{t('ui.bots.avatar-upload-hint')}</div>
        </div>
      </Modal>
    </div>
  );
};
