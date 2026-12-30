/** 一轮工具写入/修改的图片产物（SVG / PNG / JPG / WEBP / GIF）自动在正文中展示为图片卡片 */
import React, { useEffect, useMemo, useState } from 'react';

import { hostAssetUrl } from '../../services/api';
import { resourcePreviewClient } from '../../services/resourcePreviewClient';
import { basename, workspaceFileHref } from '../../utils/resourceLinks';
import type { ChangeEntry } from '../../utils/sessionChanges';
import { rootOf } from '../../utils/workspacePath';
import {
  isImageFilePath,
  parseSvgDimensions,
  svgTextToDataUrl,
  type ImageDimensions,
} from '../ImageLightbox/imageMeta';

import styles from './AssistantHeader.module.css';
import { MarkdownImage } from './MarkdownImage';

const MAX_TURN_IMAGE_ARTIFACTS = 4;

interface LoadedArtifact {
  src: string;
  dimensions: ImageDimensions | null;
}

const WorkspaceImageArtifact: React.FC<{
  cwd: string;
  file: string;
}> = ({ cwd, file }) => {
  const [loaded, setLoaded] = useState<LoadedArtifact | null>(null);
  const fileName = basename(file);

  useEffect(() => {
    let stale = false;
    let capability: string | undefined;
    void resourcePreviewClient
      .open(cwd, file)
      .then((res) => {
        if (stale) {
          if (res.url?.startsWith('/__nomi/preview/')) {
            void resourcePreviewClient.close(res.url).catch(() => undefined);
          }
          return;
        }
        if (!res.ok) return;
        if (res.url) {
          if (res.url.startsWith('/__nomi/preview/')) capability = res.url;
          setLoaded({ src: hostAssetUrl(res.url), dimensions: null });
          return;
        }
        if (res.content && /\.svg$/i.test(file)) {
          setLoaded({
            src: svgTextToDataUrl(res.content),
            dimensions: parseSvgDimensions(res.content),
          });
        }
      })
      .catch(() => undefined);
    return () => {
      stale = true;
      if (capability) void resourcePreviewClient.close(capability).catch(() => undefined);
    };
  }, [cwd, file]);

  if (!loaded) return null;
  return (
    <MarkdownImage
      src={loaded.src}
      alt={fileName}
      title={fileName}
      dimensions={loaded.dimensions}
      quoteTarget={{ kind: 'file', cwd, path: file }}
      imageInfo={{ origin: 'assistant', kind: 'image' }}
    />
  );
};

export const TurnImageArtifacts: React.FC<{
  entries: readonly ChangeEntry[];
  cwd?: string | null;
  roots?: readonly string[] | null;
  messageText?: string;
}> = ({ entries, cwd, roots, messageText }) => {
  const images = useMemo(() => {
    if (!cwd && !roots?.length) return [];
    const text = messageText ?? '';
    return entries
      .filter((e) => e.status !== 'deleted' && isImageFilePath(e.file))
      .filter((e) => {
        const name = basename(e.file);
        if (!name) return false;
        // 已在 Markdown 正文图片链接中出现的不再重复渲染
        const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
        return !new RegExp(`!\\[[^\\]]*\\]\\([^)]*${escaped}[^)]*\\)`, 'i').test(text);
      })
      .slice(0, MAX_TURN_IMAGE_ARTIFACTS);
  }, [entries, cwd, roots, messageText]);

  if (!images.length) return null;
  return (
    <div className={styles.imageArtifacts} data-testid="turn-image-artifacts">
      {images.map((entry) => {
        const root = (roots?.length ? rootOf(roots, entry.file) : undefined) ?? cwd ?? '';
        if (!root) return null;
        return (
          <WorkspaceImageArtifact
            key={workspaceFileHref(root, entry.file)}
            cwd={root}
            file={entry.file}
          />
        );
      })}
    </div>
  );
};
