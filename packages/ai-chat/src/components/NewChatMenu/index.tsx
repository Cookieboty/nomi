/**
 * 唯一的「新建」菜单：侧栏「新对话」与标签栏「+」共用。
 * 端点（图标 + 名称，未安装置灰）+ 项目（新会话放进哪个项目）+ 可选自定义显示项与隐藏未安装 CLI。
 */
import { Icon, Switch, t } from '@nomi-ai/ui';
import {
  IconAdjustmentsHorizontal as SlidersHorizontal,
  IconArrowDown as ArrowDown,
  IconArrowUp as ArrowUp,
  IconFlame as Flame,
  IconLayersSubtract as CustomPresetIcon,
  IconLeaf as Leaf,
  IconScale as Scale,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';

import type { NewChatMenuPrefs } from '../../hooks/useNewChatMenuPrefs';
import { api, hasTransport } from '../../services/api';
import { notifyConversationsChanged } from '../../services/conversationStore';
import {
  getCustomAgents,
  setActiveChatCustomAgent,
  subscribeCustomAgents,
  type CustomAgent,
} from '../../services/customAgents';
import {
  formatRunnerSummary,
  presetDisplayLabel,
  type RunnerPreset,
} from '../../services/delegateClient';
import {
  getExternalAgentDrivers,
  subscribeExternalAgentDrivers,
  type ExternalAgentDriver,
} from '../../services/extAgents';
import type { GatewayState } from '../../services/gatewayClient';
import { isRemoteProject, useProject } from '../../services/projects';
import type { ConversationBackend } from '../../types/chat';
import { isExtAgentBackend } from '../../types/chat';
import { endpointDisplayName, endpointKeyOf } from '../../utils/endpointBadge';
import { confirmDialog } from '../ConfirmDialog';
import { EndpointIcon } from '../EndpointIcon';
import { ProjectPicker } from '../ProjectPicker';

import styles from './index.module.css';
import { isBackendMissing, resolveNewChatBackends } from './menuItems';

function presetIcon(p: RunnerPreset) {
  if (p.id === 'high' || p.costTier === 'high') return Flame;
  if (p.id === 'balanced' || p.costTier === 'medium') return Scale;
  if (p.id === 'low' || p.costTier === 'low') return Leaf;
  return CustomPresetIcon;
}

export interface NewChatMenuProps {
  backends: readonly ConversationBackend[];
  /** 已探测到的 CLI 路径；null / 空 = 未安装；缺省键视为未知（可点） */
  bins: Record<string, string | null | undefined>;
  /** 把「未探测」也当作未安装（侧栏用） */
  strictBins?: boolean;
  lastBackend?: ConversationBackend | null;
  /** 新会话的项目（没选 = 不指定）；不传时不显示项目选择（如侧栏「最近」：新会话不在任何项目里） */
  project?: { chosen: string | undefined; set: (projectId: string) => void };
  importProjectId?: string;
  /** 目标项目是否为 SSH 远程项目：远程项目不在本机判定 CLI 是否已安装 */
  remoteProject?: boolean;
  onImported?: () => void;
  /** 导入会话（ZIP）：统一交给调用方处理（CLI 归档要建同端点标签）；不传则走内置的 Nomi 导入 */
  onImportArchive?: (projectId?: string | null) => void | Promise<void>;
  onPick: (b: ConversationBackend) => void;
  presets?: readonly RunnerPreset[];
  gateway?: GatewayState | null;
  onPickPreset?: (preset: RunnerPreset) => void;
  /** 支持隐藏未安装的 CLI 与自定义显示项（不传则保持全量默认行为） */
  customization?: NewChatMenuPrefs;
  testId?: string;
  itemTestId?: (b: ConversationBackend) => string;
  workspaceTestId?: string;
  className?: string;
  /** 正在收起：放淡出动画（usePresence） */
  closing?: boolean;
}

export const NewChatMenu: React.FC<NewChatMenuProps> = ({
  backends,
  bins,
  strictBins,
  lastBackend,
  project,
  importProjectId,
  remoteProject,
  onImported,
  onPick,
  presets,
  gateway,
  onPickPreset,
  onImportArchive,
  customization,
  testId = 'new-chat-menu',
  itemTestId = (b) => `new-chat-${b}`,
  workspaceTestId = 'new-chat-project',
  closing,
  className,
}) => {
  const ref = useRef<HTMLDivElement>(null);
  const [customizing, setCustomizing] = useState(false);

  const targetProject = useProject(importProjectId ?? project?.chosen);
  const isRemote = remoteProject ?? isRemoteProject(targetProject);
  const missing = (b: ConversationBackend) =>
    isRemote ? false : isBackendMissing(b, bins, strictBins);
  const customAgents = useSyncExternalStore(subscribeCustomAgents, getCustomAgents).filter(
    (a) => a.enabled,
  );
  const extAgents = useSyncExternalStore(
    subscribeExternalAgentDrivers,
    getExternalAgentDrivers,
  ).filter((d: ExternalAgentDriver) => d.enabled);

  const resolved = useMemo(() => {
    if (!customization) {
      return {
        visible: [...backends],
        hiddenUninstalledCount: 0,
        configurableClis: backends.filter((b) => b !== 'nomi'),
        selectedClis: backends.filter((b) => b !== 'nomi'),
      };
    }
    return resolveNewChatBackends({
      backends,
      bins: isRemote ? {} : bins,
      strictBins: isRemote ? false : strictBins,
      hideUninstalled: customization.hideUninstalled,
      customBackends: customization.customBackends,
      sidebarAgentOrder: customization.sidebarAgentOrder,
    });
  }, [backends, bins, strictBins, isRemote, customization]);

  useEffect(() => {
    if (!customizing) {
      ref.current?.querySelector<HTMLButtonElement>('[role=menuitem]:not(:disabled)')?.focus();
    }
  }, [customizing]);

  const onKey = (e: React.KeyboardEvent) => {
    if (customizing) {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setCustomizing(false);
      }
      return;
    }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    const items = Array.from(
      ref.current?.querySelectorAll<HTMLButtonElement>('[role=menuitem]:not(:disabled)') ?? [],
    );
    if (!items.length) return;
    const i = items.indexOf(document.activeElement as HTMLButtonElement);
    const n = (i + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length;
    items[n]?.focus();
    e.preventDefault();
  };

  const presetList = presets && onPickPreset ? presets : [];
  const hasVisiblePreset = presetList.some((p) => !missing(p.cli));

  const selectedSet = new Set(resolved.selectedClis);

  const toggleCli = (cli: ConversationBackend) => {
    if (!customization) return;
    if (selectedSet.has(cli)) {
      customization.onCustomBackendsChange(resolved.selectedClis.filter((b) => b !== cli));
    } else {
      customization.onCustomBackendsChange([...resolved.selectedClis, cli]);
    }
  };

  const moveCli = (cli: ConversationBackend, delta: -1 | 1) => {
    if (!customization) return;
    const list = [...resolved.selectedClis];
    const idx = list.indexOf(cli);
    const target = idx + delta;
    if (idx < 0 || target < 0 || target >= list.length) return;
    [list[idx], list[target]] = [list[target]!, list[idx]!];
    customization.onCustomBackendsChange(list);
  };

  return (
    <div
      ref={ref}
      role="menu"
      aria-label={t('ui.cli-monitor.new-conversation')}
      className={`${styles.menu} ${className ?? ''} cd-motion-pop`}
      data-closing={closing || undefined}
      data-testid={testId}
      onKeyDown={onKey}
    >
      {customizing && customization ? (
        <div
          className={styles.customizePanel}
          data-testid="new-chat-customize-panel"
          onMouseDown={(e) => e.stopPropagation()}
        >
          <div className={styles.customizeHeader}>
            <span className={styles.customizeTitle}>
              {t('ui.cli-monitor.new-chat-customize-items')}
            </span>
            <button
              type="button"
              className={styles.customizeDoneBtn}
              data-testid="new-chat-customize-done"
              onClick={() => setCustomizing(false)}
            >
              {t('ui.usage-tools.done')}
            </button>
          </div>
          <div className={styles.customizeSwitchRow}>
            <span className={styles.customizeSwitchLabel}>
              {t('ui.cli-monitor.new-chat-hide-uninstalled')}
            </span>
            <Switch
              checked={customization.hideUninstalled}
              onChange={customization.onHideUninstalledChange}
              aria-label={t('ui.cli-monitor.new-chat-hide-uninstalled')}
              data-testid="new-chat-hide-uninstalled"
            />
          </div>
          <div className={styles.divider} role="separator" />
          <div className={styles.customizeList}>
            {resolved.configurableClis.map((cli) => {
              const checked = selectedSet.has(cli);
              const selIdx = resolved.selectedClis.indexOf(cli);
              const canUp = checked && selIdx > 0;
              const canDown = checked && selIdx >= 0 && selIdx < resolved.selectedClis.length - 1;
              const epKey = endpointKeyOf(cli);
              const epLabel = endpointDisplayName(cli);
              return (
                <div key={cli} className={styles.customizeRow}>
                  <label className={styles.customizeCheckLabel}>
                    <input
                      type="checkbox"
                      checked={checked}
                      aria-label={t('ui.cli-monitor.new-chat-toggle-backend', epLabel)}
                      data-testid={`new-chat-toggle-${cli}`}
                      onChange={() => toggleCli(cli)}
                    />
                    <EndpointIcon backend={epKey} size={15} decorative />
                    <span>{epLabel}</span>
                    {missing(cli) && (
                      <span className={styles.hint}>{t('ui.mascot-theme.not-installed')}</span>
                    )}
                  </label>
                  <span className={styles.customizeOrderBtns}>
                    <button
                      type="button"
                      className={styles.orderBtn}
                      disabled={!canUp}
                      aria-label={t('ui.models.move-up', epLabel)}
                      data-testid={`new-chat-move-up-${cli}`}
                      onClick={() => moveCli(cli, -1)}
                    >
                      <Icon icon={ArrowUp} size={13} />
                    </button>
                    <button
                      type="button"
                      className={styles.orderBtn}
                      disabled={!canDown}
                      aria-label={t('ui.models.move-down', epLabel)}
                      data-testid={`new-chat-move-down-${cli}`}
                      onClick={() => moveCli(cli, 1)}
                    >
                      <Icon icon={ArrowDown} size={13} />
                    </button>
                  </span>
                </div>
              );
            })}
          </div>
          <div className={styles.customizeFooter}>
            <button
              type="button"
              className={styles.customizeResetBtn}
              data-testid="new-chat-customize-reset"
              onClick={() => customization.onReset()}
            >
              {t('ui.providers-schedule.restore-defaults')}
            </button>
          </div>
        </div>
      ) : (
        <>
          {presetList.length > 0 && hasVisiblePreset && (
            <>
              <div className={styles.groupLabel} data-testid="new-chat-presets">
                {t('ui.models.new-chat-by-preset')}
              </div>
              {presetList.map((p) => {
                const disabled = missing(p.cli);
                return (
                  <button
                    key={p.id}
                    type="button"
                    role="menuitem"
                    className={styles.item}
                    disabled={disabled}
                    data-testid={`new-chat-preset-${p.id}`}
                    onClick={() => onPickPreset?.(p)}
                  >
                    <span className={styles.name}>
                      <Icon icon={presetIcon(p)} size={15} />
                      <span>{presetDisplayLabel(p)}</span>
                    </span>
                    <span className={styles.hint}>
                      {disabled
                        ? t('ui.mascot-theme.not-installed')
                        : formatRunnerSummary(p, gateway)}
                    </span>
                  </button>
                );
              })}
              <div className={styles.divider} role="separator" />
            </>
          )}
          {customAgents.length > 0 && (
            <>
              <div className={styles.groupLabel} data-testid="new-chat-custom-agents">
                {t('ui.models.new-chat-custom-agents')}
              </div>
              {customAgents.map((agent: CustomAgent) => (
                <button
                  key={agent.id}
                  type="button"
                  role="menuitem"
                  className={styles.item}
                  data-testid={`new-chat-custom-agent-${agent.id}`}
                  onClick={() => {
                    setActiveChatCustomAgent(agent.id);
                    onPick('nomi');
                  }}
                >
                  <span className={styles.name}>{agent.name}</span>
                  <span className={styles.hint}>{agent.triggerPrefix ?? ''}</span>
                </button>
              ))}
              <div className={styles.divider} role="separator" />
            </>
          )}
          {extAgents.length > 0 && (
            <>
              <div className={styles.groupLabel} data-testid="new-chat-ext-agents">
                {t('ui.models.new-chat-ext-agents')}
              </div>
              {extAgents.map((driver: ExternalAgentDriver) => (
                <button
                  key={driver.id}
                  type="button"
                  role="menuitem"
                  className={styles.item}
                  data-testid={`new-chat-ext-agent-${driver.id}`}
                  onClick={() => {
                    setActiveChatCustomAgent(null);
                    onPick(`ext.${driver.id}` as ConversationBackend);
                  }}
                >
                  <span className={styles.name}>{driver.name}</span>
                  <span className={styles.hint}>{driver.protocol}</span>
                </button>
              ))}
              <div className={styles.divider} role="separator" />
            </>
          )}
          {resolved.visible.map((b) => (
            <button
              key={b}
              type="button"
              role="menuitem"
              className={styles.item}
              disabled={missing(b)}
              data-testid={itemTestId(b)}
              onClick={() => {
                setActiveChatCustomAgent(null);
                onPick(b);
              }}
            >
              <span className={styles.name}>
                <EndpointIcon backend={isExtAgentBackend(b) ? 'nomi' : b} size={16} decorative />
                {endpointDisplayName(b)}
              </span>
              <span className={styles.hint}>
                {missing(b)
                  ? t('ui.mascot-theme.not-installed')
                  : b === lastBackend
                    ? t('ui.mascot-theme.last-used')
                    : ''}
              </span>
            </button>
          ))}
          {hasTransport() && (
            <button
              type="button"
              role="menuitem"
              className={styles.item}
              data-testid="import-conversation-archive"
              onClick={async () => {
                const projectId = importProjectId ?? project?.chosen;
                if (onImportArchive) {
                  void onImportArchive(projectId ?? null);
                  onImported?.();
                  return;
                }
                try {
                  const result = await api.conversations.importArchive({
                    projectId: importProjectId ?? project?.chosen,
                  });
                  if (result.ok) {
                    notifyConversationsChanged();
                    onImported?.();
                  }
                } catch (error) {
                  await confirmDialog({
                    title: t('ui.attachments.import-archive'),
                    message: String(error),
                  });
                }
              }}
            >
              <span className={styles.name}>{t('ui.attachments.import-archive')}</span>
            </button>
          )}
          {project && (
            <div className={styles.ws}>
              <ProjectPicker
                value={project.chosen}
                onChange={project.set}
                testId={workspaceTestId}
              />
            </div>
          )}
          {customization && (
            <>
              <div className={styles.divider} role="separator" />
              <div className={styles.customizeBar}>
                <button
                  type="button"
                  className={styles.customizeToggleBtn}
                  data-testid="new-chat-customize-toggle"
                  onMouseDown={(e) => e.stopPropagation()}
                  onClick={() => setCustomizing(true)}
                >
                  <Icon icon={SlidersHorizontal} size={13} />
                  <span>{t('ui.cli-monitor.new-chat-customize-items')}</span>
                </button>
                {customization.hideUninstalled && resolved.hiddenUninstalledCount > 0 && (
                  <span className={styles.hint} data-testid="new-chat-hidden-count">
                    {t(
                      'ui.cli-monitor.new-chat-hidden-uninstalled',
                      String(resolved.hiddenUninstalledCount),
                    )}
                  </span>
                )}
              </div>
            </>
          )}
        </>
      )}
    </div>
  );
};
