/**
 * 通用插件自定义面板调度桥 & 会话脱敏导出桥：
 * - ui.openSurface: 严格限定仅可打开调用方 pluginId 自己声明的 uiSlots（page / side-tab / modal / popover / settings）
 * - ui.closeSurface: 关闭当前挂载的弹窗 / 浮窗
 * - conversations.exportTurns: 经 bridge:conversations.read、统一敏感脱敏、上下文多维授权绑定与逐条勾选预览后导出轮次；
 *   用户拒绝或未勾选任何消息时绝不泄露任何会话元数据。
 */
import { getLocale, t } from '@nomi-ai/ui';
import React, { useEffect, useRef } from 'react';

import { confirmDialog } from '../components/ConfirmDialog';
import type { ActivePluginModalState } from '../components/PluginSlots/PluginModalHost';
import type { ConversationStore } from '../services/conversationStore';
import { loadExportSource } from '../services/exportConversation';
import { hasEffectivePluginPermission, registerLocalBridgeHandler } from '../services/pluginBridge';
import {
  getInstalledPlugins,
  resolvePluginSlotTitle,
  type ActivePluginUISlot,
} from '../services/plugins';
import type { PluginPanelTarget } from '../utils/sideTabs';

export interface PluginSurfaceBridgeOptions {
  openPluginPage?: (slotKey: string) => void;
  openPluginPanel?: (target: PluginPanelTarget) => void;
  openPluginSettings?: (pluginId: string, slotId: string) => void;
  openPluginModal?: (state: ActivePluginModalState) => void;
  closePluginModal?: () => void;
  getConversationStore?: () => ConversationStore | undefined;
  getActiveSessionId?: () => string | null;
}

const FILE_URI_RE = /file:\/\/\/[^\s"'`<>)\]]+/gi;
const UNIX_ABS_PATH_RE =
  /(^|[\s"'`(=:,;[\]{}])(\/(?:Users|home|private\/var|private\/tmp|var\/folders|opt\/homebrew)\/[^\s"'`<>)\],;]+|~\/[^\s"'`<>)\],;]+)/g;
const WIN_ABS_PATH_RE = /(^|[\s"'`(=:,;[\]{}])([A-Za-z]:\\[^\s"'`<>)\],;]+|\\\\[^\s"'`<>)\],;]+)/g;
const PEM_BLOCK_RE = /-----BEGIN [A-Z0-9 ]+-----[\s\S]*?(?:-----END [A-Z0-9 ]+-----|$)/g;
const BEARER_RE = /\bBearer\s+[A-Za-z0-9._~+/=-]{12,}/gi;
const KNOWN_TOKEN_RE =
  /\b(?:r1-[A-Za-z0-9_-]{10,}|sk-[A-Za-z0-9_-]{14,}|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{20,}|xox[baprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})\b/g;
const SECRET_KV_RE =
  /\b(api[_-]?key|access[_-]?token|refresh[_-]?token|id[_-]?token|session[_-]?token|client[_-]?secret|secret[_-]?key|private[_-]?key|password|secret|token)(\s*[:=]\s*)(["']?)[^\s"',;}\])]+\3/gi;

/** 统一遮盖常见本机绝对路径与凭据特征，覆盖正文、标题、错误信息与附件文件名 */
export function redactSensitiveExportText(raw: string): string {
  if (!raw) return '';
  return raw
    .replace(PEM_BLOCK_RE, '[REDACTED_SECRET]')
    .replace(BEARER_RE, 'Bearer [REDACTED_SECRET]')
    .replace(KNOWN_TOKEN_RE, '[REDACTED_SECRET]')
    .replace(SECRET_KV_RE, '$1$2$3[REDACTED_SECRET]$3')
    .replace(FILE_URI_RE, '[REDACTED_PATH]')
    .replace(UNIX_ABS_PATH_RE, '$1[REDACTED_PATH]')
    .replace(WIN_ABS_PATH_RE, '$1[REDACTED_PATH]');
}

/** 仅保留附件文件名 basename 并执行敏感脱敏 */
export function sanitizeAttachmentName(name: string): string {
  const trimmed = name.trim();
  if (!trimmed) return '';
  const base = trimmed.split(/[\\/]/).pop() ?? '';
  return redactSensitiveExportText(base);
}

interface ExportTurnCandidate {
  id: string;
  role: 'user' | 'assistant';
  content: string;
  timestamp: number;
  model?: string;
  responseModel?: string;
  runtimeBackend?: string;
  error?: string;
  stopped?: boolean;
}

const ExportTurnsSelectionPreview: React.FC<{
  header: string;
  targetLabel?: string;
  turns: ExportTurnCandidate[];
  selectedIds: Set<string>;
}> = ({ header, targetLabel, turns, selectedIds }) => {
  const [tick, setTick] = React.useState(0);
  const allSelected = turns.length > 0 && turns.every((turn) => selectedIds.has(turn.id));

  const toggleAll = () => {
    if (allSelected) {
      selectedIds.clear();
    } else {
      for (const turn of turns) selectedIds.add(turn.id);
    }
    setTick((n) => n + 1);
  };

  const toggleOne = (id: string) => {
    if (selectedIds.has(id)) selectedIds.delete(id);
    else selectedIds.add(id);
    setTick((n) => n + 1);
  };

  return React.createElement(
    'div',
    {
      'data-tick': tick,
      style: { display: 'flex', flexDirection: 'column', gap: 'var(--cd-space-2)' },
    },
    React.createElement('div', { style: { whiteSpace: 'pre-wrap' } }, header),
    targetLabel
      ? React.createElement(
          'div',
          { style: { fontSize: 'var(--cd-font-size-xs)', color: 'var(--cd-color-text-muted)' } },
          targetLabel,
        )
      : null,
    turns.length > 0
      ? React.createElement(
          React.Fragment,
          null,
          React.createElement(
            'label',
            {
              style: {
                display: 'inline-flex',
                alignItems: 'center',
                gap: 'var(--cd-space-2)',
                fontSize: 'var(--cd-font-size-xs)',
                cursor: 'pointer',
              },
            },
            React.createElement('input', {
              type: 'checkbox',
              checked: allSelected,
              onChange: toggleAll,
            }),
            React.createElement(
              'span',
              null,
              t(
                'ui.workbench.plugin-export-select-all',
                String(selectedIds.size),
                String(turns.length),
              ),
            ),
          ),
          React.createElement(
            'div',
            {
              style: {
                maxHeight: 280,
                overflow: 'auto',
                display: 'flex',
                flexDirection: 'column',
                gap: 'var(--cd-space-2)',
                padding: 'var(--cd-space-2)',
                border: '1px solid var(--cd-color-border)',
                borderRadius: 'var(--cd-radius-sm)',
                background: 'var(--cd-color-surface-sunken)',
              },
            },
            turns.map((turn) => {
              const checked = selectedIds.has(turn.id);
              const previewText =
                turn.content.length > 160 ? `${turn.content.slice(0, 160)}…` : turn.content;
              const roleText =
                turn.role === 'user'
                  ? t('ui.slash-commands.user')
                  : t('ui.workbench.plugin-export-role-assistant');
              return React.createElement(
                'label',
                {
                  key: turn.id,
                  style: {
                    display: 'flex',
                    alignItems: 'flex-start',
                    gap: 'var(--cd-space-2)',
                    fontSize: 'var(--cd-font-size-xs)',
                    cursor: 'pointer',
                  },
                },
                React.createElement('input', {
                  type: 'checkbox',
                  checked,
                  onChange: () => toggleOne(turn.id),
                }),
                React.createElement(
                  'div',
                  { style: { minWidth: 0, flex: 1 } },
                  React.createElement('strong', null, roleText),
                  React.createElement(
                    'div',
                    {
                      style: {
                        whiteSpace: 'pre-wrap',
                        wordBreak: 'break-word',
                        color: 'var(--cd-color-text-muted)',
                      },
                    },
                    previewText || (turn.error ? `[error] ${turn.error}` : ''),
                  ),
                ),
              );
            }),
          ),
        )
      : React.createElement(
          'div',
          { style: { fontSize: 'var(--cd-font-size-xs)', color: 'var(--cd-color-text-muted)' } },
          t('ui.workbench.plugin-export-no-new'),
        ),
  );
};

function findOwnedSlot(pluginId: string, slotId: string): ActivePluginUISlot | null {
  const plug = getInstalledPlugins().find((p) => p.id === pluginId && p.enabled && !p.error);
  const slot = plug?.resolvedUISlots?.find((s) => s.id === slotId);
  if (!plug || !slot) return null;
  return {
    ...slot,
    pluginId: plug.id,
    runtimeRevision: plug.runtimeRevision,
    settings: plug.settings,
  };
}

function emptyCancelledExport() {
  return {
    cancelled: true,
    sessionId: '',
    title: '',
    backend: '',
    updatedAt: 0,
    turns: [] as ExportTurnCandidate[],
  };
}

export function usePluginSurfaceBridge(opts: PluginSurfaceBridgeOptions): void {
  const optsRef = useRef(opts);
  const exportApprovedRef = useRef<Set<string>>(new Set());

  useEffect(() => {
    optsRef.current = opts;
  });

  useEffect(() => {
    const offOpenSurface = registerLocalBridgeHandler('ui.openSurface', (ctx, params) => {
      const slotId = typeof params.id === 'string' ? params.id.trim() : '';
      if (!slotId) {
        throw Object.assign(new Error('surface id is required'), { code: 'BAD_INPUT' });
      }
      const owned = findOwnedSlot(ctx.pluginId, slotId);
      if (!owned) {
        throw Object.assign(new Error('target surface not found in plugin manifest'), {
          code: 'NOT_FOUND',
        });
      }
      const mode = typeof params.mode === 'string' ? params.mode : '';
      const surfaceCtx =
        params.context && typeof params.context === 'object' && !Array.isArray(params.context)
          ? (params.context as Record<string, unknown>)
          : undefined;
      const size =
        params.size && typeof params.size === 'object' && !Array.isArray(params.size)
          ? (params.size as { width?: number; height?: number })
          : undefined;
      const resolvedSlot: ActivePluginUISlot = size
        ? { ...owned, defaultSize: { ...owned.defaultSize, ...size } }
        : owned;

      const targetMode =
        mode ||
        (owned.slot === 'workbench.page'
          ? 'page'
          : owned.slot === 'workspace.panel'
            ? 'side-tab'
            : owned.slot === 'settings.section'
              ? 'settings'
              : owned.slot === 'titlebar.pill' || owned.slot === 'statusbar.pill'
                ? 'popover'
                : 'modal');

      if (targetMode === 'page') {
        optsRef.current.openPluginPage?.(`${ctx.pluginId}:${slotId}`);
        return { opened: true, mode: 'page' };
      }
      if (targetMode === 'side-tab') {
        const title = resolvePluginSlotTitle(owned, getLocale());
        optsRef.current.openPluginPanel?.({
          pluginId: ctx.pluginId,
          slotId,
          title,
          ...(surfaceCtx ? { context: surfaceCtx } : {}),
        });
        return { opened: true, mode: 'side-tab' };
      }
      if (targetMode === 'settings') {
        optsRef.current.openPluginSettings?.(ctx.pluginId, slotId);
        return { opened: true, mode: 'settings' };
      }
      if (targetMode === 'popover') {
        window.dispatchEvent(
          new CustomEvent('nomi:plugin-popover-open', {
            detail: { pluginId: ctx.pluginId, slotId, slot: owned.slot },
          }),
        );
        return { opened: true, mode: 'popover' };
      }
      optsRef.current.openPluginModal?.({ slotItem: resolvedSlot, context: surfaceCtx });
      return { opened: true, mode: 'modal' };
    });

    const offCloseSurface = registerLocalBridgeHandler('ui.closeSurface', (ctx) => {
      if (ctx.requestClose) {
        ctx.requestClose();
        return { closed: true };
      }
      optsRef.current.closePluginModal?.();
      return { closed: true };
    });

    const offExportTurns = registerLocalBridgeHandler(
      'conversations.exportTurns',
      async (ctx, params) => {
        if (!hasEffectivePluginPermission(ctx.pluginId, 'bridge:conversations.read')) {
          throw Object.assign(new Error('missing required permission: bridge:conversations.read'), {
            code: 'PERMISSION_DENIED',
          });
        }
        const store = optsRef.current.getConversationStore?.();
        if (!store) {
          throw Object.assign(new Error('conversation store unavailable'), { code: 'UNAVAILABLE' });
        }
        const reqSession =
          typeof params.sessionId === 'string' && params.sessionId.trim()
            ? params.sessionId.trim()
            : typeof ctx.context?.sessionId === 'string' && ctx.context.sessionId.trim()
              ? ctx.context.sessionId.trim()
              : optsRef.current.getActiveSessionId?.() || '';
        if (!reqSession) {
          throw Object.assign(new Error('no active conversation sessionId'), { code: 'NOT_FOUND' });
        }
        const source = await loadExportSource(store, reqSession);
        const safeTitle = redactSensitiveExportText(source.title);

        const afterId =
          typeof params.afterMessageId === 'string' ? params.afterMessageId.trim() : '';
        const excludeBySession =
          params.excludeBySession &&
          typeof params.excludeBySession === 'object' &&
          !Array.isArray(params.excludeBySession)
            ? (params.excludeBySession as Record<string, unknown>)
            : undefined;
        const scopedExclude = excludeBySession?.[reqSession];
        const rawExclude = Array.isArray(scopedExclude)
          ? scopedExclude
          : Array.isArray(params.excludeMessageIds)
            ? params.excludeMessageIds
            : [];
        const excludeSet = new Set(
          rawExclude.filter((x): x is string => typeof x === 'string' && x.trim().length > 0),
        );

        let msgs = source.messages.filter(
          (m) => !m.id.startsWith('draft_') && m.origin !== 'compaction' && !excludeSet.has(m.id),
        );
        if (afterId) {
          const idx = msgs.findIndex((m) => m.id === afterId);
          if (idx >= 0) msgs = msgs.slice(idx + 1);
        }

        const candidateTurns: ExportTurnCandidate[] = msgs.map((m) => {
          const imageNotes = (m.images ?? []).map((img) => {
            const safeName = img.name ? sanitizeAttachmentName(img.name) : '';
            return safeName ? `[image: ${safeName}]` : '[image]';
          });
          const rawContent = [m.content.trim(), ...imageNotes].filter(Boolean).join('\n');
          return {
            id: m.id,
            role: m.role,
            content: redactSensitiveExportText(rawContent),
            timestamp: m.timestamp,
            ...(m.model ? { model: m.model } : {}),
            ...(m.responseModel ? { responseModel: m.responseModel } : {}),
            ...(m.runtimeBackend ? { runtimeBackend: m.runtimeBackend } : {}),
            ...(m.error ? { error: redactSensitiveExportText(m.error) } : {}),
            ...(m.stopped ? { stopped: true } : {}),
          };
        });

        const scopeRaw =
          params.scope && typeof params.scope === 'object' && !Array.isArray(params.scope)
            ? (params.scope as Record<string, unknown>)
            : undefined;
        const strField = (obj: Record<string, unknown> | undefined, k: string) =>
          typeof obj?.[k] === 'string' ? (obj[k] as string).trim() : '';
        const accountId = strField(scopeRaw, 'accountId');
        const workspaceId = strField(scopeRaw, 'workspaceId');
        const workspaceName = strField(scopeRaw, 'workspaceName');
        const targetConvId = strField(scopeRaw, 'targetConversationId');
        const targetTitle = strField(scopeRaw, 'targetTitle');

        const plug = getInstalledPlugins().find((p) => p.id === ctx.pluginId);
        const lang = getLocale().startsWith('zh') ? 'zh' : 'en';
        const pluginName =
          plug?.manifest.name[lang] ||
          plug?.manifest.name.en ||
          plug?.manifest.name.zh ||
          ctx.pluginId;
        const pluginVersion = plug?.manifest.version || '0.0.0';
        const runtimeRev = plug?.runtimeRevision || 'rev';

        const hasFullScope = Boolean(accountId && workspaceId && targetConvId);
        const approvalKey = hasFullScope
          ? `${ctx.pluginId}@${pluginVersion}:${runtimeRev}:${reqSession}:${accountId}:${workspaceId}:${targetConvId}`
          : '';

        if (
          candidateTurns.length === 0 &&
          approvalKey &&
          exportApprovedRef.current.has(approvalKey)
        ) {
          return {
            sessionId: source.id,
            title: safeTitle,
            backend: source.backend,
            updatedAt: source.updatedAt,
            turns: [],
          };
        }

        const selectedIds = new Set(candidateTurns.map((turn) => turn.id));
        const targetSummary = [workspaceName || workspaceId, targetTitle || targetConvId]
          .filter(Boolean)
          .join(' / ');
        const ok = await confirmDialog({
          title: t('ui.workbench.plugin-export-conv-title'),
          message: React.createElement(ExportTurnsSelectionPreview, {
            header: t('ui.workbench.plugin-export-conv-body', pluginName, safeTitle || reqSession),
            targetLabel: targetSummary
              ? t('ui.providers-schedule.task-card-goal', targetSummary)
              : undefined,
            turns: candidateTurns,
            selectedIds,
          }),
        });
        if (!ok) {
          return emptyCancelledExport();
        }
        if (approvalKey) {
          exportApprovedRef.current.add(approvalKey);
        }
        const selectedTurns = candidateTurns.filter((turn) => selectedIds.has(turn.id));
        if (candidateTurns.length > 0 && selectedTurns.length === 0) {
          return emptyCancelledExport();
        }
        return {
          sessionId: source.id,
          title: safeTitle,
          backend: source.backend,
          updatedAt: source.updatedAt,
          turns: selectedTurns,
        };
      },
    );

    return () => {
      offOpenSurface();
      offCloseSurface();
      offExportTurns();
    };
  }, []);
}
