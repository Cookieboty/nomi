import { t } from '@nomi-ai/ui';
import React, { useEffect, useState } from 'react';

import type { ResourceEntry } from '../../contexts/ResourceContext';
import { hostAssetUrl } from '../../services/api';
import { resourcePreviewClient, type PreviewResult } from '../../services/resourcePreviewClient';
import { resourceTarget, workspaceFileHref } from '../../utils/resourceLinks';
import { confirmDialog } from '../ConfirmDialog';

import { ImageLightbox, type ImageQuoteTarget } from './ImageLightbox';
import { parseImageMeta, parseSvgDimensions, svgTextToDataUrl } from './imageMeta';

/** This viewer owns its URL whitelist independently of Markdown renderers. */
const sanitizeImgSrc = (url: string) =>
  /^(https:\/\/|data:image\/|blob:|chat-asset:\/\/)/i.test(url.trim()) ? url.trim() : '';

interface LoadedImageState {
  result: PreviewResult;
  resolvedCwd?: string;
  resolvedPath?: string;
}

export function ResourceImageModal({
  entry,
  mismatch,
  onClose,
}: {
  entry: ResourceEntry;
  mismatch: boolean;
  onClose: () => void;
}) {
  const [loadedState, setLoadedState] = useState<LoadedImageState | null>(null);
  useEffect(() => {
    let stale = false;
    let capability: string | undefined;
    const read = async () => {
      const target = resourceTarget(entry.href);
      let result: PreviewResult;
      let resolvedCwd: string | undefined;
      let resolvedPath: string | undefined;
      if (!target) result = { ok: false, code: 'invalid' };
      else if (!target.path && !target.web) {
        const src = sanitizeImgSrc(entry.href);
        result = src
          ? { ok: true, kind: 'image', url: hostAssetUrl(src) }
          : { ok: false, code: 'invalid' };
      } else if (target.web) result = await resourcePreviewClient.web(entry.href);
      else {
        let cwd = entry.scope.cwd ?? '';
        let path = target.path!;
        result = await resourcePreviewClient.open(cwd, path);
        const isRelativePath =
          !/^(?:\/|~[\\/]|…[\\/]|\.{3}[\\/]|[A-Za-z]:[\\/])/.test(path) && !path.includes('..');
        const base = cwd.replace(/\\/g, '/').replace(/\/$/, '');
        const original = path.replace(/\\/g, '/');
        if (!stale && result.code === 'missing' && entry.scope.fallbackCwds?.length) {
          if (isRelativePath) {
            for (const fallback of entry.scope.fallbackCwds) {
              if (stale || result.code !== 'missing') break;
              cwd = fallback;
              path = target.path!;
              result = await resourcePreviewClient.open(cwd, path);
            }
          } else if (base && original.startsWith(`${base}/`)) {
            const relative = original.slice(base.length + 1);
            for (const fallback of entry.scope.fallbackCwds) {
              if (stale || result.code !== 'missing') break;
              cwd = fallback;
              path = resourceTarget(workspaceFileHref(cwd, relative))!.path!;
              result = await resourcePreviewClient.open(cwd, path);
            }
          }
        }
        if (!stale && result.code === 'authorization') {
          const approved = await confirmDialog({
            title: t('ui.session-workspace.preview-authorize-title'),
            message: t('ui.session-workspace.preview-authorize-message', result.path ?? path),
            confirmLabel: t('ui.session-workspace.preview-authorize-file'),
          });
          if (approved && !stale) result = await resourcePreviewClient.open(cwd, path, true);
        }
        resolvedCwd = cwd;
        resolvedPath = result.path ?? path;
      }
      if (result.url?.startsWith('/__nomi/preview/')) capability = result.url;
      if (stale) {
        if (capability) void resourcePreviewClient.close(capability).catch(() => undefined);
      } else setLoadedState({ result, resolvedCwd, resolvedPath });
    };
    void read().catch(() => {
      if (!stale) setLoadedState({ result: { ok: false, code: 'read' } });
    });
    return () => {
      stale = true;
      if (capability) void resourcePreviewClient.close(capability).catch(() => undefined);
    };
  }, [entry]);

  const loaded = loadedState?.result ?? null;
  const isSvgText = Boolean(
    loaded?.ok &&
    !loaded.url &&
    loaded.content &&
    /\.svg(?:[?#].*)?$/i.test(loaded.path ?? entry.href),
  );
  const src = loaded?.url
    ? hostAssetUrl(loaded.url)
    : isSvgText && loaded?.content
      ? svgTextToDataUrl(loaded.content)
      : '';
  const meta = parseImageMeta(loaded?.path ?? entry.href);
  const displayTitle = entry.image?.title?.trim() || meta.fileName || undefined;
  const displayAlt = entry.image?.alt?.trim() || loaded?.path || meta.fileName;
  const svgDimensions = isSvgText && loaded?.content ? parseSvgDimensions(loaded.content) : null;
  const target = resourceTarget(entry.href);
  const quoteTarget: ImageQuoteTarget | null = entry.image?.quoteFile
    ? {
        kind: 'file',
        cwd: entry.image.quoteFile.cwd,
        path: entry.image.quoteFile.path,
      }
    : target?.path && loadedState?.resolvedCwd && loadedState?.resolvedPath
      ? { kind: 'file', cwd: loadedState.resolvedCwd, path: loadedState.resolvedPath }
      : /^chat-asset:\/\/|^https:\/\//i.test(entry.href.trim())
        ? { kind: 'url', url: entry.href.trim() }
        : src
          ? { kind: 'image', src, name: displayTitle }
          : null;

  return (
    <ImageLightbox
      src={src}
      alt={displayAlt}
      title={displayTitle}
      format={meta.format || undefined}
      dimensions={svgDimensions ?? meta.dimensions}
      quoteTarget={quoteTarget}
      quoteDisabled={mismatch}
      onClose={onClose}
      pending={!loaded}
      error={
        loaded && (!loaded.ok || (loaded.kind !== 'image' && !isSvgText) || !src)
          ? t('ui.usage-tools.image-failed-to-load')
          : undefined
      }
    />
  );
}
