import { BUILTIN_CLI_ORDER, cliName } from '@nomi-ai/cli-catalog';
import { Button, Icon, IconButton, Input, Select, SettingsGroup, t } from '@nomi-ai/ui';
import { IconChevronDown, IconChevronUp, IconCopy, IconPlus, IconTrash } from '@tabler/icons-react';
import React, { useEffect, useState, useSyncExternalStore } from 'react';

import { api, hasTransport } from '../../../services/api';
import { getCustomAgents, subscribeCustomAgents } from '../../../services/customAgents';
import { projectTitle, useProjects } from '../../../services/projects';
import {
  pickWorkbenchMedia,
  setWorkbenchBackground,
  setWorkbenchBackgroundDebounced,
  type WorkbenchBackgroundKind,
  type WorkbenchBackgroundLayer,
  type WorkbenchScopedBackground,
  type WorkbenchState,
} from '../../../services/workbench';

import {
  ADD_BG_LABELS,
  BackgroundLayerCard,
  createDefaultBackgroundLayer,
} from './BackgroundLayerCard';
import styles from './WorkbenchStudioSection.module.css';

interface ScopedBackgroundSectionProps {
  bg: WorkbenchState['background'];
  nextId: (prefix: string) => string;
}

const CUSTOM_TARGET = '__custom__';

export const ScopedBackgroundSection: React.FC<ScopedBackgroundSectionProps> = ({ bg, nextId }) => {
  const projects = useProjects();
  const customAgents = useSyncExternalStore(subscribeCustomAgents, getCustomAgents);
  const [characterPack, setCharacterPack] = useState<{ id: string; name: string } | null>(null);
  const [expandedIds, setExpandedIds] = useState<Record<string, boolean>>({});
  const [customInputIds, setCustomInputIds] = useState<Record<string, boolean>>({});

  useEffect(() => {
    if (!hasTransport()) return;
    let cancelled = false;
    void api.character
      .getActivePack()
      .then((snap) => {
        if (!cancelled && snap.id) {
          const display = snap.displayName?.zh || snap.displayName?.en || snap.id;
          setCharacterPack({ id: snap.id, name: display });
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  const updateScoped = (
    id: string,
    patch: Partial<WorkbenchScopedBackground>,
    debounced = false,
  ) => {
    const next = {
      ...bg,
      scoped: bg.scoped.map((item) => (item.id === id ? { ...item, ...patch } : item)),
    };
    if (debounced) setWorkbenchBackgroundDebounced(next);
    else void setWorkbenchBackground(next);
  };

  const targetOptionsFor = (scope: WorkbenchScopedBackground['scope']) => {
    if (scope === 'project') {
      return projects.map((p) => ({ value: p.id, label: projectTitle(p) }));
    }
    if (scope === 'character') {
      return characterPack
        ? [
            {
              value: characterPack.id,
              label: t('ui.workbench.scoped-current-character', characterPack.name),
            },
          ]
        : [];
    }
    const cliOpts = BUILTIN_CLI_ORDER.map((id) => ({ value: id, label: cliName(id) }));
    const customOpts = customAgents.map((a) => ({ value: a.id, label: a.name }));
    return [...cliOpts, ...customOpts];
  };

  const toggleExpand = (id: string) => {
    setExpandedIds((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const addScopedLayer = (sc: WorkbenchScopedBackground, kind: WorkbenchBackgroundKind) => {
    const layer = createDefaultBackgroundLayer(kind, sc.layers.length, nextId('sbg'));
    updateScoped(sc.id, { layers: [...sc.layers, layer] });
  };

  const patchScopedLayer = (
    sc: WorkbenchScopedBackground,
    layerId: string,
    patch: Partial<WorkbenchBackgroundLayer>,
    debounced: boolean,
  ) => {
    updateScoped(
      sc.id,
      { layers: sc.layers.map((l) => (l.id === layerId ? { ...l, ...patch } : l)) },
      debounced,
    );
  };

  const moveScopedLayer = (sc: WorkbenchScopedBackground, idx: number, delta: -1 | 1) => {
    const nextIdx = idx + delta;
    if (nextIdx < 0 || nextIdx >= sc.layers.length) return;
    const copy = [...sc.layers];
    const [item] = copy.splice(idx, 1);
    if (item) copy.splice(nextIdx, 0, item);
    updateScoped(sc.id, { layers: copy });
  };

  const removeScopedLayer = (sc: WorkbenchScopedBackground, layerId: string) => {
    updateScoped(sc.id, { layers: sc.layers.filter((l) => l.id !== layerId) });
  };

  const handlePickScopedMedia = async (
    sc: WorkbenchScopedBackground,
    layer: WorkbenchBackgroundLayer,
  ) => {
    const kind = layer.kind === 'video' ? 'video' : 'image';
    const picked = await pickWorkbenchMedia(kind);
    if (picked) {
      patchScopedLayer(sc, layer.id, { src: picked.url, name: picked.name || layer.name }, false);
    }
  };

  return (
    <SettingsGroup
      title={t('ui.chat-settings.workbench-bg-scoped')}
      description={t('ui.chat-settings.workbench-bg-scoped-desc')}
      actions={
        <Button
          size="sm"
          variant="secondary"
          data-testid="workbench-scoped-add"
          onClick={() => {
            const id = nextId('sc');
            const nextScoped: WorkbenchScopedBackground = {
              id,
              scope: 'agent',
              targetId: 'claude',
              layers: bg.layers.map((l) => ({ ...l })),
            };
            void setWorkbenchBackground({ ...bg, scoped: [...bg.scoped, nextScoped] });
            setExpandedIds((prev) => ({ ...prev, [id]: true }));
          }}
        >
          <Icon icon={IconPlus} size={14} />
          {t('ui.chat-settings.workbench-bg-scoped-add')}
        </Button>
      }
    >
      {bg.scoped.length > 0
        ? bg.scoped.map((sc) => {
            const opts = targetOptionsFor(sc.scope);
            const matchesKnown = opts.some((o) => o.value === sc.targetId);
            const showCustomInput = Boolean(customInputIds[sc.id]) || !matchesKnown;
            const expanded = Boolean(expandedIds[sc.id]);

            return (
              <div
                key={sc.id}
                className={styles.scopedCard}
                data-testid={`workbench-scoped-${sc.id}`}
              >
                <div className={styles.cardHeader}>
                  <div>
                    <div className={styles.cardTitle}>
                      <span>{`${sc.scope}: ${sc.targetId}`}</span>
                    </div>
                    <div className={styles.cardSub}>
                      {t('ui.chat-settings.workbench-bg-scoped-layers', String(sc.layers.length))}
                    </div>
                  </div>
                  <div className={styles.rowGroup}>
                    <Select
                      size="sm"
                      className={styles.compactSelect}
                      aria-label={t('ui.chat-settings.workbench-bg-scope-type')}
                      value={sc.scope}
                      options={[
                        { value: 'agent', label: t('ui.chat-settings.workbench-scope-agent') },
                        { value: 'project', label: t('ui.chat-settings.workbench-scope-project') },
                        {
                          value: 'character',
                          label: t('ui.chat-settings.workbench-scope-character'),
                        },
                      ]}
                      onChange={(e) => {
                        const nextScope = e.target.value as 'project' | 'agent' | 'character';
                        const nextOpts = targetOptionsFor(nextScope);
                        const nextTarget = nextOpts[0]?.value ?? sc.targetId;
                        setCustomInputIds((prev) => ({ ...prev, [sc.id]: nextOpts.length === 0 }));
                        updateScoped(sc.id, { scope: nextScope, targetId: nextTarget });
                      }}
                    />
                    {opts.length > 0 && (
                      <Select
                        size="sm"
                        className={styles.compactSelect}
                        aria-label={t('ui.chat-settings.workbench-bg-scope-target')}
                        value={showCustomInput && !matchesKnown ? CUSTOM_TARGET : sc.targetId}
                        options={[
                          ...opts,
                          { value: CUSTOM_TARGET, label: t('ui.workbench.scoped-custom-target') },
                        ]}
                        onChange={(e) => {
                          if (e.target.value === CUSTOM_TARGET) {
                            setCustomInputIds((prev) => ({ ...prev, [sc.id]: true }));
                          } else {
                            setCustomInputIds((prev) => ({ ...prev, [sc.id]: false }));
                            updateScoped(sc.id, { targetId: e.target.value });
                          }
                        }}
                      />
                    )}
                    {showCustomInput && (
                      <Input
                        size="sm"
                        className={styles.compactNameInput}
                        value={sc.targetId}
                        placeholder={t('ui.workbench.scoped-target-placeholder')}
                        aria-label={t('ui.chat-settings.workbench-bg-scope-target')}
                        onChange={(e) => updateScoped(sc.id, { targetId: e.target.value }, true)}
                      />
                    )}
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => toggleExpand(sc.id)}
                      data-testid={`workbench-scoped-toggle-${sc.id}`}
                    >
                      <Icon icon={expanded ? IconChevronUp : IconChevronDown} size={14} />
                      {expanded
                        ? t('ui.workbench.scoped-collapse-layers')
                        : t('ui.workbench.scoped-expand-layers', String(sc.layers.length))}
                    </Button>
                    <IconButton
                      icon={<Icon icon={IconTrash} size={14} />}
                      label={t('ui.foundation.delete')}
                      size="sm"
                      onClick={() =>
                        void setWorkbenchBackground({
                          ...bg,
                          scoped: bg.scoped.filter((item) => item.id !== sc.id),
                        })
                      }
                    />
                  </div>
                </div>

                {expanded && (
                  <div
                    className={styles.scopedLayersBox}
                    data-testid={`workbench-scoped-layers-${sc.id}`}
                  >
                    <div className={styles.toolbar}>
                      <div className={styles.rowGroup}>
                        {(
                          [
                            'image',
                            'video',
                            'shader',
                            'gradient',
                            'html',
                          ] as WorkbenchBackgroundKind[]
                        ).map((kind) => (
                          <Button
                            key={kind}
                            size="sm"
                            variant="secondary"
                            onClick={() => addScopedLayer(sc, kind)}
                            data-testid={`workbench-scoped-add-${sc.id}-${kind}`}
                          >
                            <Icon icon={IconPlus} size={14} />
                            {t(ADD_BG_LABELS[kind])}
                          </Button>
                        ))}
                      </div>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() =>
                          updateScoped(sc.id, {
                            layers: bg.layers.map((l) => ({ ...l, id: nextId('sbg') })),
                          })
                        }
                        data-testid={`workbench-scoped-copy-global-${sc.id}`}
                      >
                        <Icon icon={IconCopy} size={14} />
                        {t('ui.workbench.scoped-copy-global')}
                      </Button>
                    </div>

                    {sc.layers.map((layer, idx) => (
                      <BackgroundLayerCard
                        key={layer.id}
                        layer={layer}
                        idx={idx}
                        total={sc.layers.length}
                        onPatch={(layerId, patch) => patchScopedLayer(sc, layerId, patch, true)}
                        onPatchImmediate={(layerId, patch) =>
                          patchScopedLayer(sc, layerId, patch, false)
                        }
                        onMove={(i, delta) => moveScopedLayer(sc, i, delta)}
                        onRemove={(layerId) => removeScopedLayer(sc, layerId)}
                        onPickMedia={(l) => void handlePickScopedMedia(sc, l)}
                      />
                    ))}
                  </div>
                )}
              </div>
            );
          })
        : null}
    </SettingsGroup>
  );
};
