/**
 * 统一设置页（参考 Codex app 的 Settings：左侧分区导航，右侧内容）。
 * 各分区直接复用原有面板，通过 ModalHostContext 以「内嵌」方式渲染，功能与 test id 不变。
 */
import { Button, SettingRow, t, useLocale } from '@nomi-ai/ui';
import { ModalHostContext } from '@nomi-ai/ui';
import { IconPuzzle } from '@tabler/icons-react';
import React, { Suspense, useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import { hostAssetUrl } from '../../services/api';
import { setProviderEndpoint } from '../../services/chatPrefs';
import { isCliKind } from '../../services/cliSource';
import {
  getInstalledPlugins,
  getPluginSlots,
  resolvePluginSlotTitle,
  subscribePlugins,
  withPluginRevision,
} from '../../services/plugins';
import { useRemotePeersState } from '../../services/remotePeersClient';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import { AiSettingsSection } from '../AiSettingsSection';
import { AppIcon } from '../AppIcons';
import {
  ConnectionsPanel,
  ExtensionsPanel,
  PluginMarketplaceTab,
  QualityPanel,
  UsagePanel,
  WorkbenchStudioSection,
} from '../lazyPanels';
import { onboardingClient } from '../Onboarding/client';
import { PluginSlotFrame } from '../PluginSlots/PluginSlotFrame';

import { AboutSection } from './AboutSection';
import { AccountSettingsCard } from './AccountSettingsCard';
import { ComputerSection } from './ComputerSection';
import { ExperimentalSection } from './ExperimentalSection';
import { GeneralHero } from './GeneralHero';
import styles from './index.module.css';
import { IslandSettings } from './IslandSettings';
import { KnowledgeSection } from './KnowledgeSection';
import { LanguageSettings } from './LanguageSettings';
import { MascotRendererSettings } from './MascotRendererSettings';
import { MascotSizeSettings } from './MascotSizeSettings';
import { NomiSection } from './NomiSection';
import { PrivacySection } from './PrivacySection';
import { SectionPage } from './SectionPage';
import {
  DEV_SECTIONS,
  normalizeSettingsTarget,
  resolveUsageSubTab,
  SECTION_TABS,
  SETTINGS_NAV_CATEGORIES,
  SETTINGS_NAV_GROUPS,
  SETTINGS_SECTIONS,
  tabOf as pickTab,
  type SettingsNavCategory,
  type SettingsNavCategoryId,
  type SettingsSection,
  type SettingsSectionInput,
  type SettingsTab,
} from './sections';
import { ShortcutSettings } from './ShortcutSettings';
import { StartupSettings } from './StartupSettings';
import { VoiceSection } from './VoiceSection';
import type { MarketplaceKindFilter } from './WorkbenchStudio/WorkbenchMarketplaceGroup';

export {
  SETTINGS_NAV_CATEGORIES,
  SETTINGS_NAV_GROUPS,
  SETTINGS_SECTIONS,
  type SettingsNavCategory,
  type SettingsNavCategoryId,
  type SettingsSection,
  type SettingsTab,
};

const LOCAL_ONLY_SECTIONS: ReadonlySet<SettingsSection> = new Set([
  'general',
  'appearance',
  'computer',
  'marketplace',
  'privacy',
  'experimental',
  'about',
]);

/**
 * 调试页只在开发版：生产构建里 import.meta.env.DEV 是常量 false，这个动态 import 连同 DebugSection 整段被去掉；
 * 就算分区被记成了 debug（开发时留下的），打包版也什么都不渲染
 */
const DebugSection = import.meta.env.DEV
  ? React.lazy(() => import('./DebugSection').then((m) => ({ default: m.DebugSection })))
  : null;

interface Props {
  section: SettingsSectionInput;
  onSection: (s: SettingsSection) => void;
  onClose: () => void;
  /**
   * 深链接指定的标签（如从快速视图抽屉「在设置中打开」跳到「知识与记忆 → 长期记忆」）。
   * 每次新建一个对象表示一次新的跳转；不传则用各分区的第一个标签。
   */
  deepLink?: { tab?: SettingsTab };
  /** 左侧导航收起成图标（与对话侧栏同一个状态：标题栏按钮 / Ctrl+B 切换） */
  collapsed?: boolean;
  /** 是否在按下 Esc 时关闭设置（嵌在 SettingsModal 里时由外层焦点陷阱统一接管） */
  closeOnEscape?: boolean;
}

type TabState = Partial<Record<keyof typeof SECTION_TABS, string>>;

export const SettingsView: React.FC<Props> = ({
  section: rawSection,
  onSection,
  onClose,
  deepLink,
  collapsed = false,
  closeOnEscape = true,
}) => {
  const normalized = normalizeSettingsTarget(rawSection, deepLink?.tab);
  const section = normalized.section;
  const linkTab = normalized.tab;

  // 有标签页的分区各自记住当前标签（离开设置页后重置）
  const [tabs, setTabs] = useState<TabState>(() =>
    linkTab && section in SECTION_TABS ? { [section]: linkTab } : {},
  );
  const [marketJump, setMarketJump] = useState<{ kind: MarketplaceKindFilter; seq: number }>({
    kind: 'all',
    seq: 0,
  });
  const openMarketplace = (kind: MarketplaceKindFilter) => {
    setMarketJump((prev) => ({ kind, seq: prev.seq + 1 }));
    go('marketplace');
  };
  const initialUsageSub = resolveUsageSubTab(deepLink?.tab);
  const [qualitySubTab, setQualitySubTab] = useState<'compare' | 'trend' | 'requests'>(
    initialUsageSub.qualityTab ?? 'compare',
  );
  const [configSubTab, setConfigSubTab] = useState<'budget' | 'pricing'>(
    initialUsageSub.configTab ?? 'budget',
  );
  // 新的深链接或旧分区重定向：在渲染期同步到对应分区的标签
  const [seenLink, setSeenLink] = useState(deepLink);
  const [seenRawSection, setSeenRawSection] = useState(rawSection);
  if (deepLink !== seenLink || rawSection !== seenRawSection) {
    setSeenLink(deepLink);
    setSeenRawSection(rawSection);
    if (linkTab && section in SECTION_TABS) setTabs((p) => ({ ...p, [section]: linkTab }));
    if (section === 'usage') {
      const sub = resolveUsageSubTab(deepLink?.tab);
      if (sub.qualityTab) setQualitySubTab(sub.qualityTab);
      if (sub.configTab) setConfigSubTab(sub.configTab);
    }
  }
  const tabOf = <S extends keyof typeof SECTION_TABS>(s: S) =>
    pickTab(s, tabs[s]) ?? (SECTION_TABS[s][0].id as (typeof SECTION_TABS)[S][number]['id']);
  const setTab = (s: keyof typeof SECTION_TABS, tab: string) =>
    setTabs((p) => ({ ...p, [s]: tab }));
  /** 站内跳转：可同时指定目标分区的标签 */
  const go = (s: SettingsSection, tab?: SettingsTab) => {
    if (tab && s in SECTION_TABS) setTab(s as keyof typeof SECTION_TABS, tab);
    onSection(s);
  };
  // 每个分区都有统一页头（标题 + 说明），内嵌面板自己的标题只留给读屏
  const inline = useMemo(() => ({ mode: 'inline' as const, hideTitle: true }), []);
  useEffect(() => {
    if (!closeOnEscape) return undefined;
    const onKey = (e: KeyboardEvent) => {
      // 子对话框打开时 Esc 交给它
      if (e.key === 'Escape' && !document.querySelector('.cd-modal-overlay')) onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [closeOnEscape, onClose]);

  const locale = useLocale();
  const remotePeers = useRemotePeersState();
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const installedPlugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const pluginSettingsSlots = useMemo(() => {
    void installedPlugins;
    if (wb.safeMode) return [];
    return getPluginSlots('settings.section');
  }, [installedPlugins, wb.safeMode]);
  const [warmedPluginKeys, setWarmedPluginKeys] = useState<string[]>([]);
  const [pluginHeights, setPluginHeights] = useState<Record<string, number>>({});
  const activePluginSlot = section.startsWith('plugin:')
    ? (pluginSettingsSlots.find((p) => `plugin:${p.pluginId}:${p.id}` === section) ?? null)
    : null;
  const activePluginKey = activePluginSlot
    ? `${activePluginSlot.pluginId}:${activePluginSlot.id}`
    : null;
  if (activePluginKey && !warmedPluginKeys.includes(activePluginKey)) {
    setWarmedPluginKeys((prev) =>
      prev.includes(activePluginKey) ? prev : [...prev, activePluginKey],
    );
  }
  const warmedPluginSlots = useMemo(
    () =>
      warmedPluginKeys
        .map((k) => pluginSettingsSlots.find((p) => `${p.pluginId}:${p.id}` === k) ?? null)
        .filter((x): x is NonNullable<typeof x> => x !== null),
    [pluginSettingsSlots, warmedPluginKeys],
  );
  const noop = () => undefined;
  const current = SETTINGS_SECTIONS.find((s) => s.id === section) ?? SETTINGS_SECTIONS[0]!;
  const showLocalOnlyBadge = Boolean(
    remotePeers.activeHostId &&
    remotePeers.activeHostId !== 'local' &&
    !activePluginSlot &&
    LOCAL_ONLY_SECTIONS.has(section),
  );
  const body = activePluginSlot
    ? null
    : (() => {
        switch (section) {
          case 'general': {
            const g = tabOf('general');
            return (
              <SectionPage
                testId="settings-general-page"
                tabsLabel="ui.chat-settings.general-sections"
                tabs={SECTION_TABS.general}
                value={g}
                onChange={(x) => setTab('general', x)}
              >
                {g === 'basics' && (
                  <div className={`${styles.groups} ${styles.generalGroups}`}>
                    <GeneralHero
                      onOpenAbout={() => onSection('about')}
                      onOpenAppearance={() => go('appearance', 'layout')}
                    />
                    <AccountSettingsCard />
                    <StartupSettings
                      language={<LanguageSettings />}
                      onOpenCharacterMarket={() => openMarketplace('character')}
                      mascotSize={(shown) => (
                        <>
                          <MascotSizeSettings disabled={!shown} />
                          <MascotRendererSettings disabled={!shown} />
                        </>
                      )}
                      footer={
                        <SettingRow
                          data-testid="settings-onboarding"
                          title={t('ui.mascot-theme.getting-started-guide')}
                          description={t(
                            'ui.chat-settings.go-through-it-again-language-theme-startup-layout',
                          )}
                        >
                          <Button
                            type="button"
                            variant="secondary"
                            size="sm"
                            data-testid="settings-reopen-onboarding"
                            onClick={() => {
                              onClose();
                              void onboardingClient.reopen();
                            }}
                          >
                            {t('ui.chat-settings.reopen')}
                          </Button>
                        </SettingRow>
                      }
                    />
                  </div>
                )}
                {g === 'shortcuts' && <ShortcutSettings />}
                {g === 'voice' && <VoiceSection />}
                {g === 'notify' && <IslandSettings />}
              </SectionPage>
            );
          }
          case 'appearance':
            return (
              <WorkbenchStudioSection
                tab={tabOf('appearance')}
                onTab={(x) => setTab('appearance', x)}
                onOpenThemeMarket={() => openMarketplace('theme')}
              />
            );
          case 'nomi':
            return (
              <NomiSection
                tab={tabOf('nomi')}
                onTab={(x) => setTab('nomi', x)}
                onOpenRouting={() => go('ai', 'routing')}
              />
            );
          case 'ai':
            return (
              <AiSettingsSection
                tab={tabOf('ai')}
                onTab={(x) => setTab('ai', x)}
                onClose={onClose}
                go={go}
              />
            );
          case 'usage': {
            const u = tabOf('usage');
            return (
              <SectionPage
                testId="settings-usage-page"
                tabsLabel="ui.chat-settings.usage-and-analytics-sections"
                tabs={SECTION_TABS.usage}
                value={u}
                onChange={(x) => setTab('usage', x)}
              >
                {u === 'quality' ? (
                  <QualityPanel
                    tab={qualitySubTab}
                    onTab={setQualitySubTab}
                    onOpenPrivacy={() => go('privacy', 'data')}
                  />
                ) : (
                  <UsagePanel
                    activeTab={u}
                    configSubTab={configSubTab}
                    onConfigSubTab={setConfigSubTab}
                    onTabChange={(next) => setTab('usage', next)}
                    onOpenRequests={() => {
                      setQualitySubTab('requests');
                      setTab('usage', 'quality');
                    }}
                    onOpenAgentAccount={(kind) => {
                      if (isCliKind(kind)) setProviderEndpoint(kind);
                      go('ai', 'assistants');
                    }}
                  />
                )}
              </SectionPage>
            );
          }
          case 'knowledge':
            return (
              <KnowledgeSection tab={tabOf('knowledge')} onTab={(x) => setTab('knowledge', x)} />
            );
          case 'ext':
            return (
              <ExtensionsPanel
                isVisible
                onClose={noop}
                initialTab={
                  rawSection === 'studio' && (deepLink?.tab as string | undefined) === 'hooks'
                    ? 'hooks'
                    : undefined
                }
              />
            );
          case 'marketplace':
            return (
              <PluginMarketplaceTab
                initialKind={marketJump.kind}
                initialKindSeq={marketJump.seq}
                onConfigureProvider={() => go('ai', 'providers')}
              />
            );
          case 'computer':
            return <ComputerSection tab={tabOf('computer')} onTab={(x) => setTab('computer', x)} />;
          case 'connections':
            return <ConnectionsPanel onOpenExtensions={() => go('ext')} />;
          case 'privacy':
            return (
              <PrivacySection tab={tabOf('privacy')} onTab={(x) => setTab('privacy', x)} go={go} />
            );
          case 'experimental':
            return <ExperimentalSection />;
          case 'about':
            return <AboutSection />;
          case 'debug':
            return DEV_SECTIONS && DebugSection ? (
              <Suspense fallback={null}>
                <DebugSection />
              </Suspense>
            ) : null;
        }
      })();

  return (
    <div className={styles.settings} data-testid="settings-view">
      <nav
        className={styles.nav}
        data-collapsed={collapsed || undefined}
        aria-label={t('ui.chat-settings.settings-sections')}
        data-testid="settings-nav"
      >
        {SETTINGS_NAV_CATEGORIES.map((cat) => {
          const titleId = `settings-cat-title-${cat.id}`;
          return (
            <div
              key={cat.id}
              className={styles.navSection}
              role="group"
              aria-labelledby={!collapsed ? titleId : undefined}
              aria-label={collapsed ? t(cat.label) : undefined}
              data-testid={`settings-cat-${cat.id}`}
            >
              <div id={titleId} className={styles.navGroupTitle}>
                {t(cat.label)}
              </div>
              {cat.items
                .map((id) => SETTINGS_SECTIONS.find((x) => x.id === id)!)
                .map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    className={`${styles.navItem} ${s.id === section ? styles.navActive : ''}`}
                    aria-current={s.id === section ? 'page' : undefined}
                    onClick={() => {
                      if (s.id === 'marketplace') {
                        setMarketJump((prev) => ({ kind: 'all', seq: prev.seq + 1 }));
                      }
                      onSection(s.id);
                    }}
                    data-testid={`settings-nav-${s.id}`}
                    aria-label={collapsed ? t(s.label) : undefined}
                  >
                    <span className={styles.navIcon}>
                      <AppIcon icon={s.icon} size="nav" />
                    </span>
                    <span className={styles.navLabel}>{t(s.label)}</span>
                  </button>
                ))}
              {cat.id === 'ecosystem' && pluginSettingsSlots.length > 0 && (
                <div data-testid="settings-plugin-suites-group">
                  {!collapsed && (
                    <div
                      className={styles.navGroupTitle}
                      style={{ marginTop: 'var(--cd-space-2)' }}
                    >
                      {t('ui.workbench.settings-provider-suites')}
                    </div>
                  )}
                  {pluginSettingsSlots.map((slot) => {
                    const secId = `plugin:${slot.pluginId}:${slot.id}` as SettingsSection;
                    const slotLabel = resolvePluginSlotTitle(slot, locale);
                    const iconSrc = slot.iconUrl
                      ? hostAssetUrl(withPluginRevision(slot.iconUrl, slot.runtimeRevision))
                      : '';
                    return (
                      <button
                        key={secId}
                        type="button"
                        className={`${styles.navItem} ${secId === section ? styles.navActive : ''}`}
                        aria-current={secId === section ? 'page' : undefined}
                        onClick={() => onSection(secId)}
                        data-testid={`settings-nav-${secId}`}
                        aria-label={collapsed ? slotLabel : undefined}
                      >
                        <span className={styles.navIcon}>
                          {iconSrc ? (
                            <img
                              src={iconSrc}
                              alt=""
                              aria-hidden="true"
                              style={{ width: 16, height: 16, objectFit: 'contain' }}
                            />
                          ) : (
                            <AppIcon icon={IconPuzzle} size="nav" />
                          )}
                        </span>
                        <span className={styles.navLabel}>{slotLabel}</span>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
          );
        })}
      </nav>
      <main
        className={styles.content}
        aria-label={
          activePluginSlot ? resolvePluginSlotTitle(activePluginSlot, locale) : t(current.label)
        }
      >
        <div className={styles.inner}>
          <header className={styles.pageHead} data-testid="settings-page-head">
            <span className={styles.pageBadge} aria-hidden="true">
              {activePluginSlot?.iconUrl ? (
                <img
                  src={hostAssetUrl(
                    withPluginRevision(activePluginSlot.iconUrl, activePluginSlot.runtimeRevision),
                  )}
                  alt=""
                  aria-hidden="true"
                  style={{ width: 22, height: 22, objectFit: 'contain' }}
                />
              ) : (
                <AppIcon icon={activePluginSlot ? IconPuzzle : current.icon} size={22} />
              )}
            </span>
            <div className={styles.pageHeadText}>
              <h1 className={styles.pageTitle} data-testid="settings-section-title">
                {activePluginSlot
                  ? resolvePluginSlotTitle(activePluginSlot, locale)
                  : t(current.label)}
                {showLocalOnlyBadge && (
                  <span
                    className={styles.localOnlyBadge}
                    title={t('ui.chat-settings.remote-local-setting-hint')}
                    data-testid="settings-local-only-badge"
                  >
                    {t('ui.chat-settings.remote-local-setting-badge')}
                  </span>
                )}
              </h1>
              <p className={styles.pageIntro}>
                {activePluginSlot ? activePluginSlot.pluginId : t(current.intro)}
              </p>
            </div>
          </header>
          <div className={styles.columns}>
            <div
              // 所有分区均用满内容区，不再留右侧说明栏
              className={`${styles.mainCol} ${styles.mainColWide}`}
              data-testid="settings-main-col"
            >
              <ModalHostContext.Provider value={inline}>{body}</ModalHostContext.Provider>
              {warmedPluginSlots.map((pSlot) => {
                const pKey = `${pSlot.pluginId}:${pSlot.id}`;
                const isSlotActive = pKey === activePluginKey;
                const slotH = Math.max(560, pluginHeights[pKey] ?? 640);
                return (
                  <div
                    key={pKey}
                    style={{
                      display: isSlotActive ? 'flex' : 'none',
                      minHeight: `${slotH}px`,
                    }}
                    aria-hidden={!isSlotActive}
                    data-testid={`settings-plugin-section-${pSlot.pluginId}-${pSlot.id}`}
                  >
                    <PluginSlotFrame
                      slotItem={pSlot}
                      fill
                      height={slotH}
                      onIntrinsicHeight={(h) => {
                        const nextH = Math.max(560, Math.ceil(h + 16));
                        setPluginHeights((prev) =>
                          prev[pKey] === nextH ? prev : { ...prev, [pKey]: nextH },
                        );
                      }}
                      visible={isSlotActive}
                    />
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      </main>
    </div>
  );
};
