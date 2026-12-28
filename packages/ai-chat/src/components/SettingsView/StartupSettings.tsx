/**
 * 设置 → 通用：「启动与窗口」与「桌面角色」两组。
 * 零内置角色态下隐藏「桌面角色」启动选项与开关，展示轻量引导卡（「前往角色市场」+「导入本地角色包」）；
 * 安装 ≥1 个角色插件后支持下拉切换激活角色并联动显示开关、大小滑块与动画切换。
 */
import {
  Badge,
  Button,
  Icon,
  Notice,
  SegmentedControl,
  Select,
  SettingRow,
  SettingsGroup,
  Switch,
  t,
  tName,
  useLocale,
} from '@nomi-ai/ui';
import { IconDownload, IconFolderOpen, IconSparkles } from '@tabler/icons-react';
import React, { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import { api, hasTransport, hostAssetUrl } from '../../services/api';
import { characterName, characterPronoun, useCharacterName } from '../../services/characterName';
import {
  ensureMarketplaceCatalog,
  getInstalledPlugins,
  getMarketplaceCatalog,
  importLocalPlugin,
  installFromMarketplace,
  subscribeMarketplaceCatalog,
  subscribePlugins,
  type PluginMarketplaceCatalogEntry,
} from '../../services/plugins';
import {
  startupClient,
  type CloseMainAction,
  type StartupView,
} from '../../services/startupClient';

import base from './index.module.css';

type CharacterListData = Awaited<ReturnType<typeof api.character.list>>;

const OPTIONS: { id: StartupView; label: () => string; hint: () => string }[] = [
  {
    id: 'mascot',
    label: () => characterName(),
    hint: () =>
      tName(
        'ui.mascot-theme.startup-mascot-first',
        characterName(),
        characterPronoun('possessive'),
      ),
  },
  {
    id: 'main',
    label: () => t('ui.mascot-theme.main-window'),
    hint: () =>
      tName('ui.mascot-theme.open-the-main-window-right-after-launch-nomi', characterName()),
  },
];

const CLOSE_OPTIONS: { id: CloseMainAction; label: () => string; hint: () => string }[] = [
  {
    id: 'hide',
    label: () => t('ui.mascot-theme.hide-to-tray'),
    hint: () => tName('ui.mascot-theme.only-the-main-window-closes-nomi-and-the', characterName()),
  },
  {
    id: 'quit',
    label: () => t('ui.mascot-theme.quit-nomi'),
    hint: () =>
      tName(
        'ui.mascot-theme.closing-the-main-window-quits-nomi-completely-including',
        characterName(),
      ),
  },
];

export const StartupSettings: React.FC<{
  /** 放在「启动与窗口」最上面的行（语言） */
  language?: React.ReactNode;
  /** 「桌面<角色名>」组里开关下面的行（大小）；参数为桌面角色当前是否显示 */
  mascotSize?: (shown: boolean) => React.ReactNode;
  /** 接在「启动与窗口」最后的行 */
  footer?: React.ReactNode;
  /** 跳转到角色与工作台插件市场 */
  onOpenCharacterMarket?: () => void;
}> = ({ language, mascotSize, footer, onOpenCharacterMarket }) => {
  const locale = useLocale();
  const sep = locale === 'zh-CN' ? '' : ' ';
  const name = useCharacterName();
  const [view, setView] = useState<StartupView | null>(null);
  const [closeMain, setCloseMain] = useState<CloseMainAction | null>(null);
  const [showMascot, setShowMascot] = useState<boolean | null>(null);
  const [switchedNotice, setSwitchedNotice] = useState(false);
  const [charList, setCharList] = useState<CharacterListData | null>(null);
  const [importError, setImportError] = useState('');
  const [busyImport, setBusyImport] = useState(false);
  const [installingCharId, setInstallingCharId] = useState<string | null>(null);
  const catalog = useSyncExternalStore(subscribeMarketplaceCatalog, getMarketplaceCatalog);
  const installedPlugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);

  useEffect(() => {
    void ensureMarketplaceCatalog(false);
  }, []);

  const remoteCharacters = useMemo(() => {
    const installedIds = new Set(installedPlugins.map((p) => p.id));
    return catalog.entries.filter((e) => e.kind === 'character' && !installedIds.has(e.id));
  }, [catalog.entries, installedPlugins]);

  const handleInstallRemoteChar = async (entry: PluginMarketplaceCatalogEntry) => {
    if (installingCharId) return;
    setImportError('');
    setInstallingCharId(entry.id);
    try {
      await installFromMarketplace(entry.sourceId, entry.id, entry.version);
      loadChars();
    } catch (e) {
      setImportError(e instanceof Error ? e.message : String(e));
    } finally {
      setInstallingCharId(null);
    }
  };

  const loadChars = useCallback(() => {
    if (!hasTransport()) return;
    void api.character
      .list()
      .then((res) => {
        if (res && Array.isArray(res.items)) setCharList(res);
      })
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    let alive = true;
    let offStartup: () => void = () => undefined;
    let offPack: () => void = () => undefined;
    let offPlugins: () => void = () => undefined;
    if (startupClient.available()) {
      void startupClient.get().then((v) => alive && setView(v));
      void startupClient.getCloseMain().then((v) => alive && setCloseMain(v));
      void startupClient.getShowMascot().then((v) => alive && setShowMascot(v));
      offStartup = startupClient.onShowMascotChange((v, dv) => {
        if (!alive) return;
        setShowMascot(v);
        if (dv) setView(dv);
      });
    }
    if (hasTransport()) {
      loadChars();
      offPack = api.on('character.packChanged', () => loadChars());
      offPlugins = api.on('plugins.changed', () => loadChars());
    }
    return () => {
      alive = false;
      offStartup();
      offPack();
      offPlugins();
    };
  }, [loadChars]);

  const handleImportLocal = async () => {
    setImportError('');
    setBusyImport(true);
    try {
      await importLocalPlugin();
      loadChars();
    } catch (e) {
      setImportError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusyImport(false);
    }
  };

  const handleSelectCharacter = async (uid: string) => {
    setImportError('');
    try {
      await api.character.select({ uid });
      loadChars();
    } catch (e) {
      setImportError(e instanceof Error ? e.message : String(e));
    }
  };

  if (!startupClient.available() || !view || !closeMain || showMascot === null)
    return language ? (
      <SettingsGroup
        title={t('ui.chat-settings.startup-windows')}
        data-testid="settings-basic-group"
        id="settings-basic"
      >
        {language}
        {footer}
      </SettingsGroup>
    ) : null;

  // Legacy mock hosts (or before character.list resolves) keep legacy controls visible;
  // an explicit empty array from the real Zero-Character kernel shows the empty-state card.
  const hasChars = charList === null || charList.items.length > 0;
  const activeItem =
    charList?.items.find((it) => it.uid === charList.activeUid) ?? charList?.items[0] ?? null;

  const toggleMascot = (next: boolean) => {
    const prev = showMascot;
    const prevView = view;
    setShowMascot(next);
    setSwitchedNotice(false);
    void startupClient.setShowMascot(next).then((saved) => {
      if (!saved) {
        setShowMascot(prev);
        return;
      }
      setShowMascot(saved.showMascot);
      setView(saved.defaultView);
      if (!saved.showMascot && prevView === 'mascot' && saved.defaultView === 'main')
        setSwitchedNotice(true);
    });
  };

  const chooseClose = (next: CloseMainAction) => {
    if (next === closeMain) return;
    const prev = closeMain;
    setCloseMain(next);
    void startupClient.setCloseMain(next).then((saved) => setCloseMain(saved ?? prev));
  };

  const choose = (next: StartupView) => {
    if (next === view) return;
    const prev = view;
    setView(next);
    if (next === 'mascot') setShowMascot(true);
    setSwitchedNotice(false);
    void startupClient.set(next).then((saved) => setView(saved ?? prev));
  };

  const viewHint = OPTIONS.find((o) => o.id === view)!.hint();
  const closeHint = CLOSE_OPTIONS.find((o) => o.id === closeMain)!.hint();
  const itemLabel = (it: CharacterListData['items'][number]) => {
    const lang = locale.startsWith('zh') ? 'zh' : 'en';
    return (lang === 'en' ? it.displayName.en : it.displayName.zh) || it.characterId;
  };
  const charModeLabel = (mode?: string) => {
    if (mode === 'rive') return t('ui.workbench.market-char-mode-rive');
    if (mode === 'sprite') return t('ui.workbench.market-char-mode-sprite');
    if (mode === 'static') return t('ui.workbench.market-char-mode-static');
    return mode || '';
  };

  return (
    <>
      <SettingsGroup
        title={t('ui.chat-settings.startup-windows')}
        data-testid="settings-basic-group"
        id="settings-basic"
      >
        {language}
        {hasChars && (
          <SettingRow
            data-testid="settings-startup"
            title={t('ui.mascot-theme.show-on-startup')}
            description={[viewHint, t('ui.mascot-theme.takes-effect-on-the-next-launch')].join(sep)}
          >
            <SegmentedControl
              aria-label={t('ui.mascot-theme.show-on-startup')}
              value={view}
              onChange={choose}
              options={OPTIONS.map((o) => ({
                value: o.id,
                label: o.label(),
                testId: `startup-view-${o.id}`,
              }))}
            />
          </SettingRow>
        )}
        <SettingRow
          title={t('ui.mascot-theme.when-closing-the-main-window')}
          description={[closeHint, t('ui.chat-settings.q-macos-and-quit-in-the-tray-menu')].join(
            sep,
          )}
        >
          <SegmentedControl
            aria-label={t('ui.mascot-theme.when-closing-the-main-window')}
            data-testid="settings-close-main"
            value={closeMain}
            onChange={chooseClose}
            options={CLOSE_OPTIONS.map((o) => ({
              value: o.id,
              label: o.label(),
              testId: `close-main-${o.id}`,
            }))}
          />
        </SettingRow>
        {footer}
      </SettingsGroup>

      <SettingsGroup
        title={
          hasChars ? tName('ui.mascot-theme.desktop-nomi', name) : t('ui.mascot-theme.the-mascot')
        }
        data-testid="settings-mascot-group"
      >
        {importError ? (
          <Notice tone="danger" role="alert">
            {importError}
          </Notice>
        ) : null}
        {!hasChars ? (
          <SettingRow
            data-testid="settings-character-empty"
            title={t('ui.chat-settings.character-empty-title')}
            description={t('ui.chat-settings.character-empty-desc')}
          >
            <div className={base.characterActions}>
              <Button
                type="button"
                size="sm"
                variant="secondary"
                disabled={busyImport}
                data-testid="settings-character-import"
                onClick={() => void handleImportLocal()}
              >
                <Icon icon={IconFolderOpen} size={14} />
                {t('ui.chat-settings.plugin-import-local')}
              </Button>
              {onOpenCharacterMarket && (
                <Button
                  type="button"
                  size="sm"
                  variant="primary"
                  data-testid="settings-character-open-market"
                  onClick={onOpenCharacterMarket}
                >
                  <Icon icon={IconSparkles} size={14} />
                  {t('ui.chat-settings.character-open-market')}
                </Button>
              )}
            </div>
          </SettingRow>
        ) : (
          <>
            {charList !== null && (
              <SettingRow
                data-testid="settings-character-selector"
                title={t('ui.chat-settings.character-active')}
                description={t('ui.chat-settings.character-active-desc')}
              >
                <div className={base.characterActions}>
                  {charList.items.length > 1 ? (
                    <Select
                      size="sm"
                      className={base.characterSelect}
                      aria-label={t('ui.chat-settings.character-active')}
                      value={activeItem?.uid ?? ''}
                      options={charList.items.map((it) => ({
                        value: it.uid,
                        label: itemLabel(it),
                      }))}
                      onChange={(e) => void handleSelectCharacter(e.target.value)}
                    />
                  ) : activeItem ? (
                    <Badge tone="neutral">
                      {`${itemLabel(activeItem)} · ${charModeLabel(activeItem.mode)}`}
                    </Badge>
                  ) : null}
                  <Button
                    type="button"
                    size="sm"
                    variant="secondary"
                    disabled={busyImport}
                    data-testid="settings-character-import"
                    onClick={() => void handleImportLocal()}
                  >
                    <Icon icon={IconFolderOpen} size={14} />
                    {t('ui.foundation.import')}
                  </Button>
                  {onOpenCharacterMarket && (
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      data-testid="settings-character-open-market"
                      onClick={onOpenCharacterMarket}
                    >
                      {t('ui.chat-settings.character-more')}
                    </Button>
                  )}
                </div>
              </SettingRow>
            )}
            <div className={base.masterWell}>
              <SettingRow
                title={tName('ui.mascot-theme.show-nomi', name)}
                description={
                  view === 'mascot'
                    ? tName('ui.mascot-theme.when-off-nomi-is-hidden-from-your-desktop', name)
                    : tName('ui.mascot-theme.when-off-mascot-hidden-island-ok', name)
                }
              >
                <Switch
                  checked={showMascot}
                  onChange={toggleMascot}
                  aria-label={tName('ui.mascot-theme.show-nomi', name)}
                  data-testid="startup-show-mascot"
                />
              </SettingRow>
            </div>
            {switchedNotice && (
              <Notice tone="info" role="status" data-testid="startup-mascot-switched">
                {tName('ui.mascot-theme.nomi-is-closed-show-on-startup-has-been', name)}
              </Notice>
            )}
            <div className={!showMascot ? base.subDim : undefined}>{mascotSize?.(showMascot)}</div>
          </>
        )}
        {remoteCharacters.length > 0 && (
          <div className={base.remoteCharList}>
            {remoteCharacters.slice(0, 2).map((entry) => {
              const langKey = locale.startsWith('zh') ? 'zh' : 'en';
              const title = entry.name[langKey] || entry.name.en || entry.name.zh || entry.id;
              const modeLabel = charModeLabel(entry.characterMode);
              const desc =
                entry.description?.[langKey] || entry.description?.en || entry.license || '';
              return (
                <div
                  key={`${entry.sourceId}:${entry.id}`}
                  className={base.remoteCharCard}
                  data-testid={`settings-character-remote-${entry.id}`}
                >
                  <span className={base.remoteCharAvatar} aria-hidden="true">
                    {entry.previewUrl ? (
                      <img src={hostAssetUrl(entry.previewUrl)} alt="" />
                    ) : (
                      <Icon icon={IconSparkles} size={20} />
                    )}
                  </span>
                  <div className={base.remoteCharMeta}>
                    <div className={base.remoteCharTitle}>
                      <span className={base.remoteCharTitleText} title={title}>
                        {title}
                      </span>
                      {modeLabel ? <Badge tone="neutral">{modeLabel}</Badge> : null}
                    </div>
                    {desc ? (
                      <span className={base.remoteCharDesc} title={desc}>
                        {desc}
                      </span>
                    ) : null}
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="secondary"
                    disabled={!!installingCharId}
                    data-testid={`settings-character-install-${entry.id}`}
                    onClick={() => void handleInstallRemoteChar(entry)}
                  >
                    <Icon icon={IconDownload} size={14} />
                    {installingCharId === entry.id
                      ? t('ui.foundation.getting-started-installing')
                      : t('ui.chat-settings.plugin-market-install')}
                  </Button>
                </div>
              );
            })}
          </div>
        )}
      </SettingsGroup>
    </>
  );
};
