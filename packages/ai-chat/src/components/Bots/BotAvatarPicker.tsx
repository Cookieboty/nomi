import { cliFullName } from '@nomi-ai/cli-catalog';
import { Button, Icon, Modal, Select, t, useLocale } from '@nomi-ai/ui';
import { IconDice5, IconPalette, IconPencil, IconRefresh, IconUpload } from '@tabler/icons-react';
import React, { useMemo, useRef, useState } from 'react';

import { BoopFaceAvatar } from './BoopFaceAvatar';
import { BotAvatar } from './BotAvatar';
import styles from './BotAvatarPicker.module.css';
import {
  BOOPFACE_AVATAR_PRESETS,
  BOOPFACE_HEAD_SHAPES,
  BOOPFACE_SKIN_SERIES,
  BOOPFACE_SKINS,
  defaultBoopAvatarForSeed,
  encodeBoopAvatar,
  parseBoopAvatar,
  PET_AVATAR_PRESETS,
  processAvatarFile,
  randomBoopAvatarId,
  type BoopAvatarConfig,
} from './botAvatarPresets';

interface BotAvatarPickerProps {
  value?: string;
  seed: string;
  size?: 'md' | 'xl';
  onChange: (nextIcon: string | undefined) => void;
}

function seriesIdForSkin(skin?: string): string {
  if (!skin) return BOOPFACE_SKIN_SERIES[0]?.id ?? 'glaze';
  return (
    BOOPFACE_SKINS[skin as keyof typeof BOOPFACE_SKINS]?.series ??
    BOOPFACE_SKIN_SERIES[0]?.id ??
    'glaze'
  );
}

function skinSwatchBackground(skinId: string): string {
  const base = BOOPFACE_SKINS[skinId as keyof typeof BOOPFACE_SKINS]?.base;
  if (!base || base.length === 0) return 'var(--cd-panel-surface-raised)';
  if (base.length === 1) return base[0]!;
  return `linear-gradient(135deg, ${base.join(', ')})`;
}

export const BotAvatarPicker: React.FC<BotAvatarPickerProps> = ({
  value,
  seed,
  size = 'xl',
  onChange,
}) => {
  const locale = useLocale();
  const isZh = locale.toLowerCase().startsWith('zh');
  const [open, setOpen] = useState(false);
  const [customizing, setCustomizing] = useState(false);
  const [draftBoop, setDraftBoop] = useState<BoopAvatarConfig>(
    () => parseBoopAvatar(value) ?? defaultBoopAvatarForSeed(seed),
  );
  const [seriesId, setSeriesId] = useState<string>(() =>
    seriesIdForSkin((parseBoopAvatar(value) ?? defaultBoopAvatarForSeed(seed)).skin),
  );
  const [uploadErr, setUploadErr] = useState('');
  const [uploading, setUploading] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  const shapeNames = t('ui.bots.avatar-boop-shape-names').split('|');
  const activeSeries = useMemo(
    () => BOOPFACE_SKIN_SERIES.find((s) => s.id === seriesId) ?? BOOPFACE_SKIN_SERIES[0]!,
    [seriesId],
  );
  const seriesOptions = useMemo(
    () =>
      BOOPFACE_SKIN_SERIES.map((s) => ({
        value: s.id,
        label: isZh ? s.title : s.titleEn,
      })),
    [isZh],
  );

  const choose = (icon?: string) => {
    onChange(icon);
    setUploadErr('');
    setCustomizing(false);
    setOpen(false);
  };

  const openModal = () => {
    const initial = parseBoopAvatar(value) ?? defaultBoopAvatarForSeed(seed);
    setDraftBoop(initial);
    setSeriesId(seriesIdForSkin(initial.skin));
    setCustomizing(false);
    setUploadErr('');
    setOpen(true);
  };

  const handleShuffle = () => {
    const id = randomBoopAvatarId();
    if (customizing) {
      const next = parseBoopAvatar(id) ?? defaultBoopAvatarForSeed(seed);
      setDraftBoop(next);
      setSeriesId(seriesIdForSkin(next.skin));
      return;
    }
    choose(id);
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
      setCustomizing(false);
      setOpen(false);
    } catch (err) {
      setUploadErr(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  const currentBoopId = encodeBoopAvatar(draftBoop);

  return (
    <div className={styles.root}>
      <button
        type="button"
        className={styles.trigger}
        aria-label={t('ui.bots.create-change-avatar')}
        aria-expanded={open}
        onClick={openModal}
        data-testid="bot-avatar-picker-trigger"
      >
        <BotAvatar seed={seed} icon={value} size={size} />
        <span className={styles.editBadge} aria-hidden="true">
          <Icon icon={IconPencil} size={11} />
        </span>
      </button>

      <Modal
        open={open}
        onClose={() => {
          setCustomizing(false);
          setOpen(false);
        }}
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
          <section>
            <div className={styles.groupHeader}>
              <div className={styles.groupLabel}>{t('ui.bots.avatar-group-boop')}</div>
              <div className={styles.groupActions}>
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={uploading}
                  onClick={handleShuffle}
                  data-testid="bot-avatar-boop-shuffle"
                >
                  <Icon icon={IconDice5} size={13} />
                  {t('ui.bots.avatar-boop-shuffle')}
                </Button>
                <Button
                  size="sm"
                  variant={customizing ? 'secondary' : 'ghost'}
                  disabled={uploading}
                  onClick={() => setCustomizing((prev) => !prev)}
                  data-testid="bot-avatar-boop-customize-toggle"
                >
                  <Icon icon={IconPalette} size={13} />
                  {customizing
                    ? t('ui.bots.avatar-boop-presets')
                    : t('ui.providers-schedule.custom')}
                </Button>
              </div>
            </div>

            {customizing ? (
              <div className={styles.customizer} data-testid="bot-avatar-boop-customizer">
                <div className={styles.customizerHero}>
                  <div className={styles.customizerPreview}>
                    <BoopFaceAvatar config={draftBoop} sizePx={84} interactive />
                  </div>
                  <div className={styles.customizerHeroMeta}>
                    <div className={styles.customizerTitle}>
                      {shapeNames[BOOPFACE_HEAD_SHAPES.indexOf(draftBoop.headShape)] ??
                        draftBoop.headShape}
                      {draftBoop.skin && BOOPFACE_SKINS[draftBoop.skin]
                        ? ` · ${
                            isZh
                              ? BOOPFACE_SKINS[draftBoop.skin].title
                              : BOOPFACE_SKINS[draftBoop.skin].titleEn
                          }`
                        : ''}
                    </div>
                  </div>
                  <Button
                    size="sm"
                    variant="primary"
                    disabled={uploading}
                    onClick={() => choose(currentBoopId)}
                    data-testid="bot-avatar-boop-apply"
                  >
                    {t('ui.bots.avatar-boop-apply')}
                  </Button>
                </div>

                <div className={styles.customizerControls}>
                  <div>
                    <div className={styles.subLabel}>{t('ui.bots.avatar-boop-head-shape')}</div>
                    <div className={styles.chipRow}>
                      {BOOPFACE_HEAD_SHAPES.map((shape, idx) => (
                        <button
                          key={shape}
                          type="button"
                          className={styles.chipBtn}
                          aria-pressed={draftBoop.headShape === shape}
                          onClick={() => setDraftBoop((prev) => ({ ...prev, headShape: shape }))}
                          data-testid={`boop-shape-${shape}`}
                        >
                          {shapeNames[idx] ?? shape}
                        </button>
                      ))}
                    </div>
                  </div>

                  <div>
                    <div className={styles.skinHeader}>
                      <div className={styles.subLabel}>{t('ui.bots.avatar-boop-skin-series')}</div>
                      <div className={styles.seriesSelectWrap}>
                        <Select
                          size="sm"
                          variant="ghost"
                          value={seriesId}
                          options={seriesOptions}
                          aria-label={t('ui.bots.avatar-boop-skin-series')}
                          onChange={(e) => setSeriesId(e.target.value)}
                        />
                      </div>
                    </div>
                    <div className={styles.skinGrid}>
                      {activeSeries.skins.map((skinId) => {
                        const info = BOOPFACE_SKINS[skinId];
                        const label = isZh ? info.title : info.titleEn;
                        return (
                          <button
                            key={skinId}
                            type="button"
                            className={styles.skinSwatchBtn}
                            aria-label={label}
                            aria-pressed={draftBoop.skin === skinId}
                            onClick={() =>
                              setDraftBoop((prev) => ({ ...prev, skin: skinId, color: undefined }))
                            }
                            data-testid={`boop-skin-${skinId}`}
                          >
                            <span
                              className={styles.skinSwatch}
                              style={{ background: skinSwatchBackground(skinId) }}
                            />
                          </button>
                        );
                      })}
                    </div>
                  </div>
                </div>
              </div>
            ) : (
              <div className={styles.boopGrid}>
                {BOOPFACE_AVATAR_PRESETS.map((preset, idx) => {
                  const name = t('ui.bots.avatar-boop-preset-label', idx + 1);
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
                      <BotAvatar seed={preset.id} icon={preset.id} size="xl" interactive={false} />
                    </button>
                  );
                })}
              </div>
            )}
          </section>

          {!customizing && (
            <section>
              <div className={styles.groupLabel}>{t('ui.bots.avatar-group-pets')}</div>
              <div className={styles.petGrid}>
                {PET_AVATAR_PRESETS.map((preset) => {
                  const cli = cliFullName(preset.cli);
                  return (
                    <button
                      type="button"
                      key={preset.id}
                      aria-label={cli}
                      aria-pressed={value === preset.id}
                      data-autofocus={value === preset.id || undefined}
                      disabled={uploading}
                      className={styles.presetBtn}
                      onClick={() => choose(preset.id)}
                      data-testid={'avatar-preset-' + preset.id}
                    >
                      <BotAvatar seed={preset.id} icon={preset.id} size="xl" interactive={false} />
                      <span className={styles.petName}>{cli}</span>
                    </button>
                  );
                })}
              </div>
            </section>
          )}

          {uploadErr && (
            <div className={styles.errorText} role="alert">
              {uploadErr}
            </div>
          )}
          {!customizing && <div className={styles.hint}>{t('ui.bots.avatar-upload-hint')}</div>}
        </div>
      </Modal>
    </div>
  );
};
