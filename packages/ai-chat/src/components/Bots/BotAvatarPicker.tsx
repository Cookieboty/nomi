import { brand } from '@nomi-ai/types';
import { Button, Icon, t, useLocale } from '@nomi-ai/ui';
import { IconPencil, IconRefresh, IconUpload } from '@tabler/icons-react';
import React, { useEffect, useRef, useState } from 'react';

import { BotAvatar } from './BotAvatar';
import styles from './BotAvatarPicker.module.css';
import {
  BRAND_AVATAR_PRESETS,
  CARTOON_AVATAR_PRESETS,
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
  const rootRef = useRef<HTMLDivElement | null>(null);
  const fileRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setOpen(false);
      }
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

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
    <div ref={rootRef} className={styles.root}>
      <button
        type="button"
        className={styles.trigger}
        aria-label={t('ui.bots.create-change-avatar')}
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        data-testid="bot-avatar-picker-trigger"
      >
        <BotAvatar seed={seed} icon={value} size={size} />
        <span className={styles.editBadge} aria-hidden="true">
          <Icon icon={IconPencil} size={11} />
        </span>
      </button>

      {open && (
        <div
          className={`${styles.popover} cd-motion-pop`}
          role="dialog"
          aria-label={t('ui.bots.avatar-picker-title')}
          data-testid="bot-avatar-picker-popover"
        >
          <div className={styles.popHeader}>
            <span>{t('ui.bots.avatar-picker-title')}</span>
          </div>

          <div>
            <div className={styles.groupLabel}>
              {t('ui.bots.avatar-group-brand', brand.appName)}
            </div>
            <div className={styles.grid}>
              {BRAND_AVATAR_PRESETS.map((preset) => (
                <button
                  key={preset.id}
                  type="button"
                  aria-label={preset.id}
                  className={`${styles.presetBtn} ${value === preset.id ? styles.presetBtnActive : ''}`}
                  onClick={() => {
                    onChange(preset.id);
                    setUploadErr('');
                  }}
                  data-testid={`avatar-preset-${preset.id}`}
                >
                  <BotAvatar seed={seed} icon={preset.id} size="sm" />
                </button>
              ))}
            </div>
          </div>

          <div>
            <div className={styles.groupLabel}>{t('ui.bots.avatar-group-cartoon')}</div>
            <div className={styles.cartoonGrid}>
              {CARTOON_AVATAR_PRESETS.map((preset) => (
                <button
                  key={preset.id}
                  type="button"
                  aria-label={preset.id}
                  className={`${styles.presetBtn} ${value === preset.id ? styles.presetBtnActive : ''}`}
                  onClick={() => {
                    onChange(preset.id);
                    setUploadErr('');
                  }}
                  data-testid={`avatar-preset-${preset.id}`}
                >
                  <BotAvatar seed={seed} icon={preset.id} size="md" />
                </button>
              ))}
            </div>
          </div>

          {uploadErr && (
            <div className={styles.errorText} role="alert">
              {uploadErr}
            </div>
          )}

          <div className={styles.actions}>
            <input
              ref={fileRef}
              type="file"
              accept="image/*"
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
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                onChange(undefined);
                setUploadErr('');
              }}
            >
              <Icon icon={IconRefresh} size={13} />
              {t('ui.providers-schedule.restore-defaults')}
            </Button>
          </div>
          <div className={styles.hint}>{t('ui.bots.avatar-upload-hint')}</div>
        </div>
      )}
    </div>
  );
};
