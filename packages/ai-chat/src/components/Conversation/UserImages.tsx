/**
 * 用户消息里的图片：缩略图可以点开看大图、复制到剪贴板；存下了原图的（url）还能「以此修改 / 作为参考」，
 * 把带图片地址的一句话填进输入框，Nomi 收到后带着这张图调 image_generate。原图只存在本地聊天目录里，
 * 不进素材库列表。
 * 早期消息只有缩略图（没有 url）：放大看的是缩略图，不能引用。
 */
import { Button, Icon, t, useLocale } from '@nomi-ai/ui';
import {
  IconCopy as Copy,
  IconDownload as Download,
  IconPhotoPlus as ImagePlus,
  IconPencil as PencilLine,
} from '@tabler/icons-react';
import React, { useState } from 'react';

import { api, hostAssetUrl } from '../../services/api';
import type { ChatMessage } from '../../types/chat';
import { copyImage } from '../../utils/copyImage';
import { assetFileOf } from '../AssetLibrary/ImageViewer';
import { ImageLightbox } from '../ImageLightbox/ImageLightbox';
import { useChangesUi } from '../SessionWorkspace/ChangesUiContext';

import styles from './UserImages.module.css';

type Img = NonNullable<ChatMessage['images']>[number];

const altOf = (im: Img) =>
  im.source === 'snip' ? t('ui.providers-schedule.screenshot') : t('ui.providers-schedule.image');

export const UserImages: React.FC<{ images: Img[] }> = ({ images }) => {
  useLocale();
  const [index, setIndex] = useState<number | null>(null);
  const open = index === null ? null : (images[index] ?? null);
  const [note, setNote] = useState('');
  const { fillComposer } = useChangesUi();
  const file = open?.url ? assetFileOf(open.url) : null;
  const attachment = open?.url?.match(/^chat-asset:\/\/attachments\/([^/]+)\/([a-f0-9]{24})$/);
  const src = open ? (open.url ? hostAssetUrl(open.url) : open.thumb) : '';
  const close = () => {
    setIndex(null);
    setNote('');
  };
  const compose = (key: 'ui.media.compose-edit' | 'ui.media.compose-reference') => {
    if (!open?.url) return;
    const url = open.url;
    close();
    fillComposer(t(key, url));
  };
  return (
    <>
      <div className={styles.row} data-testid="message-images">
        {images.map((im, i) => (
          <button
            key={i}
            type="button"
            className={styles.thumbBtn}
            onClick={() => setIndex(i)}
            aria-label={t('ui.usage-tools.view-full-image')}
            data-testid="message-image"
          >
            {/* src 直接用原图（有的话）：WebKit 原生右键菜单的「Copy Image」复制的就是
                img 当前加载的图片，用缩略图会复制出缩略图。缩略图只在没有原图（早期消息）时当兜底。
                显示尺寸由 CSS 固定，解码按显示尺寸渲染；懒加载避免一屏几十张时拖慢首屏。 */}
            <img
              src={im.url ? hostAssetUrl(im.url) : im.thumb}
              alt={altOf(im)}
              className={styles.thumb}
              loading="lazy"
              decoding="async"
            />
          </button>
        ))}
      </div>
      {open && (
        <ImageLightbox
          src={src}
          alt={altOf(open)}
          quoteTarget={
            open.url ? { kind: 'url', url: open.url } : { kind: 'image', src, name: altOf(open) }
          }
          onClose={close}
          index={index ?? 0}
          count={images.length}
          onIndex={(next) => {
            setIndex(next);
            setNote('');
          }}
          data-testid="message-image-preview"
          actions={
            open.url && (
              <button
                type="button"
                aria-label={t('ui.media.edit-this')}
                onClick={() => compose('ui.media.compose-edit')}
                data-testid="image-lightbox-edit"
              >
                <Icon icon={PencilLine} size={16} />
              </button>
            )
          }
          download={
            file || attachment ? (
              <button
                type="button"
                aria-label={t('ui.knowledge-local.download')}
                data-testid="image-lightbox-download"
                onClick={() =>
                  void (
                    attachment
                      ? api.conversations.attachmentSaveAs({
                          id: attachment[1]!,
                          attachmentId: attachment[2]!,
                        })
                      : api.chatAssets.saveAs({ file: file! })
                  ).catch((error: unknown) => setNote(String(error)))
                }
              >
                <Icon icon={Download} size={16} />
              </button>
            ) : undefined
          }
          details={
            <div className={styles.actions}>
              <Button
                variant="secondary"
                onClick={() =>
                  void copyImage(src)
                    .then(() => setNote(t('ui.usage-tools.copied')))
                    .catch((e: unknown) =>
                      setNote(
                        t('ui.media.copy-image-failed', e instanceof Error ? e.message : String(e)),
                      ),
                    )
                }
                data-testid="message-image-copy"
              >
                <Icon icon={Copy} size={14} />
                {t('ui.media.copy-image')}
              </Button>
              {open.url && (
                <>
                  <Button
                    variant="secondary"
                    onClick={() => compose('ui.media.compose-edit')}
                    data-testid="message-image-edit"
                  >
                    <Icon icon={PencilLine} size={14} />
                    {t('ui.media.edit-this')}
                  </Button>
                  <Button
                    variant="secondary"
                    onClick={() => compose('ui.media.compose-reference')}
                    data-testid="message-image-reference"
                  >
                    <Icon icon={ImagePlus} size={14} />
                    {t('ui.media.use-as-reference')}
                  </Button>
                </>
              )}
            </div>
          }
        />
      )}
      {open && note && (
        <span className={styles.note} role="status">
          {note}
        </span>
      )}
    </>
  );
};
