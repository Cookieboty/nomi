import { getLocale, t } from '@nomi-ai/ui';
import React, { useEffect, useRef } from 'react';

import { confirmDialog } from '../components/ConfirmDialog';
import type { SelectionActions } from '../contexts/SelectionActionsContext';
import { api, hasTransport } from '../services/api';
import {
  broadcastBridgeEvent,
  hasEffectivePluginPermission,
  registerLocalBridgeHandler,
} from '../services/pluginBridge';
import { getInstalledPlugins } from '../services/plugins';
import { findPluginForStudioType, initStudio, subscribeStudioHandoff } from '../services/studio';
import type { PluginStudioTarget } from '../utils/sideTabs';

interface BridgeItemSummary {
  id?: string;
  title?: string;
  group?: string;
  variant?: string;
}

interface BridgeCommentSummary {
  itemId?: string;
  body?: string;
  author?: string;
}

const SEND_RATE_MAX = 10;
const SEND_RATE_WINDOW_MS = 60_000;

function buildStudioContextMarkdown(params: Record<string, unknown>): {
  source: string;
  text: string;
} {
  const docId = typeof params.docId === 'string' ? params.docId.trim() : '';
  const title =
    typeof params.title === 'string' && params.title.trim()
      ? params.title.trim()
      : t('ui.session-workspace.studio-untitled');
  const rawItems = Array.isArray(params.items) ? (params.items as BridgeItemSummary[]) : [];
  const rawItemIds = Array.isArray(params.itemIds)
    ? params.itemIds.filter((x): x is string => typeof x === 'string')
    : [];
  const rawComments = Array.isArray(params.comments)
    ? (params.comments as BridgeCommentSummary[])
    : [];
  const summary = typeof params.summary === 'string' ? params.summary.trim() : '';

  const lines: string[] = [];
  if (docId) {
    lines.push(`doc: studio://doc/${docId}`);
  }
  if (summary) {
    lines.push(summary);
  }
  if (rawItems.length > 0) {
    lines.push(
      `items (${rawItems.length}): ` +
        rawItems
          .slice(0, 12)
          .map((it) => {
            const parts = [it.title || it.id || 'item'];
            if (it.group || it.variant) {
              parts.push(`[${[it.group, it.variant].filter(Boolean).join(' · ')}]`);
            }
            if (it.id) parts.push(`(${it.id})`);
            return parts.join(' ');
          })
          .join(', '),
    );
  } else if (rawItemIds.length > 0) {
    lines.push(`itemIds: ${rawItemIds.slice(0, 20).join(', ')}`);
  }
  if (rawComments.length > 0) {
    lines.push('comments:');
    for (const c of rawComments.slice(0, 10)) {
      const prefix = c.itemId ? `[${c.itemId}] ` : '';
      lines.push(`- ${prefix}${c.body ?? ''}`.trim());
    }
  }
  if (lines.length === 0) {
    lines.push(title);
  }
  return {
    source: `${t('ui.session-workspace.studio-section-title')} · ${title}`,
    text: lines.join('\n'),
  };
}

export function useStudioHostBridge(opts: {
  selectionActions: SelectionActions;
  openPluginStudio?: (target: PluginStudioTarget) => void;
  openDocument?: (docId: string) => void;
  attachArtifact?: (
    doc: { id: string; title: string; contentVersion?: number; projectId?: string },
    intent: 'reference' | 'edit' | 'derive',
  ) => void;
  openMarket?: (kind?: string) => void;
}): void {
  const actionsRef = useRef(opts.selectionActions);
  const openStudioRef = useRef(opts.openPluginStudio);
  const openDocRef = useRef(opts.openDocument);
  const attachRef = useRef(opts.attachArtifact);
  const openMarketRef = useRef(opts.openMarket);

  useEffect(() => {
    actionsRef.current = opts.selectionActions;
    openStudioRef.current = opts.openPluginStudio;
    openDocRef.current = opts.openDocument;
    attachRef.current = opts.attachArtifact;
    openMarketRef.current = opts.openMarket;
  }, [
    opts.selectionActions,
    opts.openPluginStudio,
    opts.openDocument,
    opts.attachArtifact,
    opts.openMarket,
  ]);

  const sendHistoryRef = useRef<Map<string, number[]>>(new Map());

  useEffect(() => {
    const stopStudio = initStudio();

    const offAttach = registerLocalBridgeHandler('chat.attachContext', (ctx, params) => {
      if (!hasEffectivePluginPermission(ctx.pluginId, 'bridge:chat.attach')) {
        throw Object.assign(new Error('missing required permission: bridge:chat.attach'), {
          code: 'PERMISSION_DENIED',
        });
      }
      const { source, text } = buildStudioContextMarkdown(params);
      const target = params.target === 'side' ? 'side' : 'main';
      if (target === 'side') {
        actionsRef.current.askInSideChat({ source, text });
      } else {
        actionsRef.current.addToChat({ source, text });
      }
      return { attached: true, target };
    });

    const offSend = registerLocalBridgeHandler('chat.sendPrompt', async (ctx, params) => {
      if (!hasEffectivePluginPermission(ctx.pluginId, 'bridge:chat.send')) {
        throw Object.assign(new Error('missing required permission: bridge:chat.send'), {
          code: 'PERMISSION_DENIED',
        });
      }
      const prompt = typeof params.prompt === 'string' ? params.prompt.trim() : '';
      if (!prompt) {
        throw Object.assign(new Error('prompt is required'), { code: 'BAD_INPUT' });
      }
      const now = Date.now();
      const hist = (sendHistoryRef.current.get(ctx.pluginId) ?? []).filter(
        (ts) => now - ts < SEND_RATE_WINDOW_MS,
      );
      if (hist.length >= SEND_RATE_MAX) {
        sendHistoryRef.current.set(ctx.pluginId, hist);
        throw Object.assign(new Error('chat.sendPrompt rate limit exceeded'), {
          code: 'RATE_LIMITED',
        });
      }
      hist.push(now);
      sendHistoryRef.current.set(ctx.pluginId, hist);

      const plugin = getInstalledPlugins().find((p) => p.id === ctx.pluginId);
      const isZh = getLocale().startsWith('zh');
      const pluginName =
        (isZh
          ? plugin?.manifest.name?.zh || plugin?.manifest.name?.en
          : plugin?.manifest.name?.en || plugin?.manifest.name?.zh) || ctx.pluginId;
      const { source, text } = buildStudioContextMarkdown(params);
      const combined = text && text !== prompt ? `${text}\n\n${prompt}` : prompt;
      const preview = prompt.length > 240 ? `${prompt.slice(0, 240)}…` : prompt;
      const needsFullPreview = combined.length > 240 || combined !== prompt;
      const confirmBody: React.ReactNode = needsFullPreview
        ? React.createElement(
            'div',
            { style: { display: 'flex', flexDirection: 'column', gap: 'var(--cd-space-2)' } },
            React.createElement(
              'div',
              { style: { whiteSpace: 'pre-wrap' } },
              t('ui.session-workspace.studio-confirm-send-body', pluginName, preview),
            ),
            React.createElement(
              'details',
              { style: { fontSize: 'var(--cd-font-size-xs)' } },
              React.createElement(
                'summary',
                { style: { cursor: 'pointer', color: 'var(--cd-color-text-muted)' } },
                t('ui.workbench.plugin-send-prompt-expand', String(combined.length)),
              ),
              React.createElement(
                'pre',
                {
                  style: {
                    marginTop: 'var(--cd-space-2)',
                    padding: 'var(--cd-space-2)',
                    maxHeight: 240,
                    overflow: 'auto',
                    whiteSpace: 'pre-wrap',
                    wordBreak: 'break-word',
                    fontFamily: 'var(--cd-font-mono)',
                    fontSize: 'var(--cd-font-size-xs)',
                    background: 'var(--cd-color-surface-sunken)',
                    border: '1px solid var(--cd-color-border)',
                    borderRadius: 'var(--cd-radius-sm)',
                  },
                },
                combined,
              ),
            ),
          )
        : t('ui.session-workspace.studio-confirm-send-body', pluginName, preview);
      const confirmed = await confirmDialog({
        title: t('ui.session-workspace.studio-confirm-send-title'),
        message: confirmBody,
      });
      if (!confirmed) {
        return { accepted: false, cancelled: true };
      }

      const target = params.target === 'side' ? 'side' : 'main';
      if (target === 'side') {
        actionsRef.current.askInSideChat({ source, text: combined });
      } else {
        actionsRef.current.addToChat({ source, text: combined });
      }
      return { accepted: true, target };
    });

    const offOpenTab = registerLocalBridgeHandler('ui.openTab', (ctx, params) => {
      const docId = typeof params.docId === 'string' ? params.docId.trim() : '';
      const studioType = typeof params.studioType === 'string' ? params.studioType.trim() : '';
      const title = typeof params.title === 'string' ? params.title : undefined;
      if (!docId || !studioType) {
        throw Object.assign(new Error('docId and studioType are required'), {
          code: 'BAD_INPUT',
        });
      }
      if (studioType === 'markdown') {
        openDocRef.current?.(docId);
        return { opened: true, docId };
      }
      const plugin = findPluginForStudioType(studioType, ctx.pluginId);
      if (!plugin) {
        throw Object.assign(new Error('no matching enabled studio plugin'), {
          code: 'NOT_FOUND',
        });
      }
      openStudioRef.current?.({
        pluginId: plugin.pluginId,
        studioType,
        docId,
        title,
      });
      return { opened: true, docId };
    });

    const offAttachArtifact = registerLocalBridgeHandler('artifacts.attachRef', (ctx, params) => {
      if (!hasEffectivePluginPermission(ctx.pluginId, 'bridge:chat.attach')) {
        throw Object.assign(new Error('missing required permission: bridge:chat.attach'), {
          code: 'PERMISSION_DENIED',
        });
      }
      const docId = typeof params.docId === 'string' ? params.docId.trim() : '';
      const title = typeof params.title === 'string' ? params.title.trim() : '';
      const version = typeof params.version === 'number' ? params.version : 0;
      const intent =
        params.intent === 'edit' || params.intent === 'derive' ? params.intent : 'reference';
      if (!docId || !title || version < 1) {
        throw Object.assign(new Error('docId, title, and positive version are required'), {
          code: 'BAD_INPUT',
        });
      }
      attachRef.current?.({ id: docId, title, contentVersion: version }, intent);
      return { attached: true, docId, intent };
    });

    const offOpenMarket = registerLocalBridgeHandler('ui.openMarketplace', (_ctx, params) => {
      const kind = typeof params.kind === 'string' ? params.kind : 'workbench';
      openMarketRef.current?.(kind);
      return { opened: true };
    });

    const offImages = hasTransport()
      ? api.on('chatAssets.changed', () => {
          broadcastBridgeEvent('artifacts.imagesChanged', {}, (mount) =>
            hasEffectivePluginPermission(mount.pluginId, 'bridge:artifacts.read'),
          );
        })
      : () => undefined;

    const offHandoff = subscribeStudioHandoff((ev) => {
      const plugin = findPluginForStudioType(ev.targetStudioType);
      if (!plugin) return;
      openStudioRef.current?.({
        pluginId: plugin.pluginId,
        studioType: ev.targetStudioType,
        docId: ev.targetDocId,
        title: ev.targetTitle,
      });
    });

    return () => {
      stopStudio();
      offAttach();
      offSend();
      offOpenTab();
      offAttachArtifact();
      offOpenMarket();
      offImages();
      offHandoff();
    };
  }, []);
}
