/** 助手 Markdown 中的图片：协议白名单 + 懒加载 + 卡片式预览（格式图标 + 文件名 + 尺寸 + 放大）+ 居中卡片弹窗。 */
import { Icon, t, useLocale } from '@nomi-ai/ui';
import { IconMaximize } from '@tabler/icons-react';
import React, { memo, useEffect, useMemo, useState } from 'react';

import { useResourceContext, type ResourceImageInfo } from '../../contexts/ResourceContext';
import { api, hasTransport, hostAssetUrl } from '../../services/api';
import { resourceTarget, workspaceFileHref } from '../../utils/resourceLinks';
import { ImageLightbox, type ImageQuoteTarget } from '../ImageLightbox/ImageLightbox';
import {
  formatDimensions,
  formatIconOf,
  parseImageMeta,
  type ImageDimensions,
} from '../ImageLightbox/imageMeta';

import { ConversationLink } from './ConversationLink';
import { isLocalImagePath, sanitizeImgSrc } from './Markdown.helpers';
import styles from './MarkdownImage.module.css';

/**
 * 本机图片（CLI 把二维码、截图存成本地文件，回复里写的是路径）：请内核读成 data URL。
 * undefined = 读取中；null = 读不了（不在工作区 / 授权文件夹 / 临时目录，不是图片，或太大）
 */
function useLocalImage(src: string): string | null | undefined {
  const live = !!src && hasTransport();
  const [got, setGot] = useState<{ src: string; url: string | null } | null>(null);
  useEffect(() => {
    if (!live) return;
    let alive = true;
    api.chatAssets
      .localImage({ src })
      .then((r) => alive && setGot({ src, url: r?.dataUrl ?? null }))
      .catch(() => alive && setGot({ src, url: null }));
    return () => {
      alive = false;
    };
  }, [src, live]);
  if (!live) return null;
  return got?.src === src ? got.url : undefined;
}

export const MarkdownImage: React.FC<{
  src: string;
  alt?: string;
  imageInfo?: ResourceImageInfo;
  /** 显式文件名覆盖（如工作区图片产物） */
  title?: string;
  /** 显式像素尺寸覆盖（如 SVG viewBox 尺寸） */
  dimensions?: ImageDimensions | null;
  /** 显式引用目标覆盖 */
  quoteTarget?: ImageQuoteTarget | null;
}> = memo(({ src, alt, imageInfo, title, dimensions, quoteTarget }) => {
  useLocale();
  const resource = useResourceContext();
  const resolved = src;
  const local = isLocalImagePath(resolved);
  const localUrl = useLocalImage(local ? resolved : '');
  const safe = local ? (localUrl ?? '') : hostAssetUrl(sanitizeImgSrc(resolved));
  const [failed, setFailed] = useState(false);
  const [open, setOpen] = useState(false);
  const [natural, setNatural] = useState<{ src: string; dim: ImageDimensions } | null>(null);

  const meta = useMemo(() => parseImageMeta(resolved, alt, title), [resolved, alt, title]);
  const displayName = title?.trim() || meta.fileName || t('ui.providers-schedule.image');
  const displayFormat = meta.format;
  const activeDim =
    dimensions && dimensions.width > 0 && dimensions.height > 0
      ? dimensions
      : (meta.dimensions ?? (natural?.src === safe ? natural.dim : null));
  const dimText = formatDimensions(activeDim);
  const FormatIcon = formatIconOf(displayFormat);
  const isPortraitOrSmall =
    Boolean(activeDim) && (activeDim!.height > activeDim!.width || activeDim!.width < 320);

  if (local && localUrl === undefined) return null;
  if (!safe && resource && resourceTarget(resolved))
    return <ConversationLink href={resolved}>{alt || src}</ConversationLink>;
  if (local && !safe) {
    return (
      <span className={styles.failed} title={src}>
        [{t('ui.usage-tools.local-image-unavailable')}：{src}]
      </span>
    );
  }
  if (!safe) {
    return <span className={styles.unsafe}>[{t('ui.usage-tools.unsupported-image-link')}]</span>;
  }
  if (failed) {
    return <span className={styles.failed}>[{t('ui.usage-tools.image-failed-to-load')}]</span>;
  }

  const openViewer = () => {
    if (resource) {
      if (quoteTarget?.kind === 'file' && quoteTarget.cwd && quoteTarget.path) {
        resource.open(
          workspaceFileHref(quoteTarget.cwd, quoteTarget.path),
          { ...resource.scope, cwd: quoteTarget.cwd },
          {
            ...(imageInfo ?? { origin: 'assistant' }),
            kind: 'image',
            title: displayName,
            alt: alt ?? displayName,
            quoteFile: { cwd: quoteTarget.cwd, path: quoteTarget.path },
          },
        );
        return;
      }
      resource.open(resolved, resource.scope, {
        ...(imageInfo ?? { origin: 'assistant' }),
        kind: 'image',
        title: displayName,
        alt: alt ?? displayName,
      });
    } else {
      setOpen(true);
    }
  };

  const resolvedQuoteTarget: ImageQuoteTarget | null =
    quoteTarget !== undefined
      ? quoteTarget
      : local && resource?.scope.cwd
        ? { kind: 'file', cwd: resource.scope.cwd, path: resolved }
        : /^chat-asset:\/\/|^https:\/\//i.test(resolved.trim())
          ? { kind: 'url', url: resolved.trim() }
          : safe
            ? { kind: 'image', src: safe, name: displayName }
            : null;

  return (
    <>
      <div className={styles.card} data-testid="md-img-card">
        <button
          type="button"
          className={styles.imgBtn}
          onClick={openViewer}
          aria-label={t('ui.usage-tools.view-full-image')}
          data-testid="md-img"
        >
          <img
            src={safe}
            alt={alt ?? displayName}
            loading="lazy"
            decoding="async"
            referrerPolicy="no-referrer"
            onLoad={(e) => {
              const { naturalWidth, naturalHeight } = e.currentTarget;
              if (naturalWidth > 0 && naturalHeight > 0) {
                setNatural({ src: safe, dim: { width: naturalWidth, height: naturalHeight } });
              }
            }}
            onError={() => setFailed(true)}
            className={isPortraitOrSmall ? `${styles.img} ${styles.imgContain}` : styles.img}
          />
        </button>
        <div className={styles.footer} data-testid="md-img-footer">
          <div className={styles.meta}>
            <Icon icon={FormatIcon} size={16} className={styles.fileIcon} />
            <span className={styles.fileName} title={displayName}>
              {displayName}
            </span>
            {dimText && <span className={styles.dimensions}>{dimText}</span>}
          </div>
          <button
            type="button"
            className={styles.expandBtn}
            onClick={openViewer}
            aria-label={t('ui.usage-tools.view-full-image')}
            data-testid="md-img-expand"
          >
            <Icon icon={IconMaximize} size={16} />
          </button>
        </div>
      </div>
      {open && (
        <ImageLightbox
          src={safe}
          alt={alt ?? displayName}
          title={displayName}
          format={displayFormat || undefined}
          dimensions={activeDim}
          quoteTarget={resolvedQuoteTarget}
          onClose={() => setOpen(false)}
          data-testid="md-img-preview"
        />
      )}
    </>
  );
});
MarkdownImage.displayName = 'MarkdownImage';
