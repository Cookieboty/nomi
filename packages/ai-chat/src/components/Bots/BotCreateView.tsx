import { Badge, Button, Icon, Notice, Select, t, useLocale } from '@nomi-ai/ui';
import {
  IconFolder,
  IconInfoCircle,
  IconPlugConnected,
  IconPlus,
  IconX,
} from '@tabler/icons-react';
import React, { useMemo, useState } from 'react';

import { useProjects } from '../../services/projects';

import { BotAvatarPicker } from './BotAvatarPicker';
import { BRAND_AVATAR_PRESETS } from './botAvatarPresets';
import styles from './BotCreateView.module.css';
import { buildNewBotSpec } from './botDefaults';
import { BotRuntimeModelPicker, type BotRuntimeModelValue } from './BotRuntimeModelPicker';
import type { BotSpec, ConnectorConfig } from './DagEditor/types';

interface BotCreateViewProps {
  existingCount: number;
  connectors: ConnectorConfig[];
  busy: boolean;
  onCancel: () => void;
  onCreate: (spec: BotSpec) => Promise<void>;
}

const EXAMPLES = [
  {
    id: 'assistant',
    nameKey: 'ui.bots.create-example-assistant-name',
    roleKey: 'ui.bots.create-example-assistant-role',
  },
  {
    id: 'dev',
    nameKey: 'ui.bots.create-example-dev-name',
    roleKey: 'ui.bots.create-example-dev-role',
  },
  {
    id: 'digest',
    nameKey: 'ui.bots.create-example-digest-name',
    roleKey: 'ui.bots.create-example-digest-role',
  },
] as const;

export const BotCreateView: React.FC<BotCreateViewProps> = ({
  existingCount,
  connectors,
  busy,
  onCancel,
  onCreate,
}) => {
  useLocale();
  const projects = useProjects();

  const defaultBrandIcon =
    BRAND_AVATAR_PRESETS[existingCount % BRAND_AVATAR_PRESETS.length]?.id ?? 'nomi:0';

  const [name, setName] = useState('');
  const [icon, setIcon] = useState<string | undefined>(defaultBrandIcon);
  const [roleText, setRoleText] = useState('');
  const [triggerKind, setTriggerKind] = useState('manual');
  const [runtime, setRuntime] = useState<BotRuntimeModelValue>({ kind: 'nomi', modelRef: null });
  const [projectId, setProjectId] = useState('');
  const [connectorIds, setConnectorIds] = useState<string[]>([]);
  const [projectPickerOpen, setProjectPickerOpen] = useState(false);
  const [connectorPickerOpen, setConnectorPickerOpen] = useState(false);

  const selectedProject = useMemo(
    () => projects.find((p) => p.id === projectId) ?? null,
    [projects, projectId],
  );
  const availableConnectors = useMemo(
    () => connectors.filter((c) => !connectorIds.includes(c.id)),
    [connectors, connectorIds],
  );
  const selectedConnectors = useMemo(
    () => connectors.filter((c) => connectorIds.includes(c.id)),
    [connectors, connectorIds],
  );

  const slug = useMemo(() => {
    const cleaned = name
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9\u4e00-\u9fa5_-]+/g, '-')
      .replace(/^-+|-+$/g, '');
    return cleaned || 'bot';
  }, [name]);

  const handleApplyExample = (exampleId: string) => {
    const found = EXAMPLES.find((e) => e.id === exampleId);
    if (!found) return;
    setRoleText(String(t(found.roleKey)));
    if (!name.trim()) {
      setName(String(t(found.nameKey)));
    }
  };

  const handleSubmit = () => {
    if (!name.trim() || busy) return;
    const spec = buildNewBotSpec({
      name,
      icon,
      roleText,
      runtime,
      triggerKind,
      projectId: projectId || undefined,
      connectorIds,
    });
    void onCreate(spec);
  };

  return (
    <div className={styles.scrollHost} data-testid="bot-create-view">
      <div className={styles.container}>
        <div className={styles.eyebrow}>{t('ui.bots.new-bot')}</div>

        <div className={styles.identityRow}>
          <BotAvatarPicker
            size="xl"
            seed={name || `new-bot-${existingCount}`}
            value={icon}
            onChange={setIcon}
          />
          <div className={styles.identityBody}>
            <input
              type="text"
              className={styles.nameInput}
              aria-label={t('ui.bots.bot-name')}
              placeholder={t('ui.bots.create-name-placeholder')}
              value={name}
              autoFocus
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                  e.preventDefault();
                  handleSubmit();
                }
              }}
              data-testid="bot-create-name"
            />
            <div className={styles.metaRow}>
              <span className={styles.slugTag}>@{slug}</span>
              <span className={styles.metaDot} aria-hidden="true">
                ·
              </span>
              <Select
                size="sm"
                variant="ghost"
                className={styles.compactSelect}
                aria-label={t('ui.bots.node-trigger-kind')}
                value={triggerKind}
                onChange={(e) => setTriggerKind(e.target.value)}
                options={[
                  { value: 'manual', label: t('ui.bots.trigger-kind-manual') },
                  { value: 'schedule', label: t('ui.bots.trigger-kind-schedule') },
                  { value: 'webhook', label: t('ui.bots.trigger-kind-webhook') },
                  { value: 'github', label: t('ui.bots.trigger-kind-github') },
                  { value: 'email', label: t('ui.bots.trigger-kind-email') },
                ]}
              />
              <span className={styles.metaDot} aria-hidden="true">
                ·
              </span>
              <BotRuntimeModelPicker value={runtime} onChange={setRuntime} />
            </div>
          </div>
        </div>

        <section className={styles.section}>
          <div className={styles.sectionHead}>
            <div className={styles.sectionTitleRow}>
              <span>{t('ui.bots.create-role-title')}</span>
              <span className={styles.monoTag}>ROLE</span>
            </div>
            <Select
              size="sm"
              variant="ghost"
              className={styles.compactSelect}
              aria-label={t('ui.bots.create-from-example')}
              value=""
              onChange={(e) => {
                if (e.target.value) handleApplyExample(e.target.value);
              }}
              options={[
                { value: '', label: String(t('ui.bots.create-from-example')) },
                ...EXAMPLES.map((ex) => ({
                  value: ex.id,
                  label: String(t(ex.nameKey)),
                })),
              ]}
              data-testid="bot-create-example-select"
            />
          </div>

          <div className={styles.roleCard}>
            <textarea
              className={styles.roleTextarea}
              aria-label={t('ui.bots.create-role-title')}
              placeholder={t('ui.bots.create-role-placeholder')}
              value={roleText}
              onChange={(e) => setRoleText(e.target.value)}
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                  e.preventDefault();
                  handleSubmit();
                }
              }}
              data-testid="bot-create-role"
            />
            <div className={styles.roleFoot}>
              <span>{t('ui.bots.create-role-hint-left')}</span>
              <span>{t('ui.bots.create-role-hint-right')}</span>
            </div>
          </div>
        </section>

        <section className={styles.section}>
          <div>
            <div className={styles.sectionTitleRow}>{t('ui.bots.create-resources-title')}</div>
            <div className={styles.sectionDesc}>{t('ui.bots.create-resources-desc')}</div>
          </div>

          {runtime.kind === 'cli' && !selectedProject && (
            <Notice tone="info" icon={IconInfoCircle}>
              {t('ui.bots.runtime-cli-project-hint')}
            </Notice>
          )}

          <div className={styles.subGroup}>
            <div className={styles.subLabel}>
              {t('ui.session-workspace.new-tab-section-workspace')}
            </div>
            <div className={styles.resourceCard}>
              <div className={styles.resourceLeft}>
                <Icon icon={IconFolder} size={18} />
                <div className={styles.resourceText}>
                  <span className={styles.resourceTitle}>
                    {selectedProject
                      ? selectedProject.name
                      : t('ui.bots.create-workspace-auto-title')}
                  </span>
                  <span className={styles.resourceSub}>
                    {selectedProject
                      ? selectedProject.primary
                      : t('ui.bots.create-workspace-auto-desc')}
                  </span>
                </div>
              </div>
              {selectedProject ? (
                <Button size="sm" variant="ghost" onClick={() => setProjectId('')}>
                  <Icon icon={IconX} size={13} />
                  {t('ui.bots.create-unlink')}
                </Button>
              ) : (
                <Badge tone="neutral">{t('ui.foundation.auto')}</Badge>
              )}
            </div>
          </div>

          <div className={styles.subGroup}>
            <div className={styles.subLabel}>{t('ui.bots.create-projects-title')}</div>
            <button
              type="button"
              className={styles.actionRowBtn}
              onClick={() => setProjectPickerOpen((v) => !v)}
            >
              <Icon icon={IconPlus} size={15} />
              <span>{t('ui.bots.create-add-project')}</span>
            </button>
            {projectPickerOpen && (
              <div className={styles.pickerPanel}>
                {projects.length === 0 ? (
                  <span className={styles.sectionDesc}>{t('ui.bots.create-no-projects')}</span>
                ) : (
                  projects.map((p) => (
                    <button
                      key={p.id}
                      type="button"
                      className={styles.pickerOption}
                      onClick={() => {
                        setProjectId(p.id);
                        setProjectPickerOpen(false);
                      }}
                    >
                      <span>{p.name}</span>
                      <span className={styles.sectionDesc}>{p.primary}</span>
                    </button>
                  ))
                )}
              </div>
            )}
          </div>

          <div className={styles.subGroup}>
            <div className={styles.subLabel}>{t('ui.bots.create-connectors-title')}</div>
            {selectedConnectors.map((conn) => (
              <div key={conn.id} className={styles.resourceCard}>
                <div className={styles.resourceLeft}>
                  <Icon icon={IconPlugConnected} size={17} />
                  <div className={styles.resourceText}>
                    <span className={styles.resourceTitle}>{conn.name}</span>
                    <span className={styles.resourceSub}>{conn.provider}</span>
                  </div>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setConnectorIds((prev) => prev.filter((id) => id !== conn.id))}
                >
                  <Icon icon={IconX} size={13} />
                  {t('ui.bots.create-unlink')}
                </Button>
              </div>
            ))}
            <button
              type="button"
              className={styles.actionRowBtn}
              onClick={() => setConnectorPickerOpen((v) => !v)}
            >
              <Icon icon={IconPlus} size={15} />
              <span>{t('ui.bots.create-add-connector')}</span>
            </button>
            {connectorPickerOpen && (
              <div className={styles.pickerPanel}>
                {availableConnectors.length === 0 ? (
                  <span className={styles.sectionDesc}>{t('ui.bots.create-no-connectors')}</span>
                ) : (
                  availableConnectors.map((conn) => (
                    <button
                      key={conn.id}
                      type="button"
                      className={styles.pickerOption}
                      onClick={() => {
                        setConnectorIds((prev) => [...prev, conn.id]);
                        setConnectorPickerOpen(false);
                      }}
                    >
                      <span>{conn.name}</span>
                      <Badge tone="neutral">{conn.provider}</Badge>
                    </button>
                  ))
                )}
              </div>
            )}
          </div>
        </section>

        <footer className={styles.footerBar}>
          <span className={styles.footerHint}>
            {name.trim() ? t('ui.bots.create-hint-ready') : t('ui.bots.create-hint-need-name')}
          </span>
          <div className={styles.footerActions}>
            <Button size="sm" variant="secondary" disabled={busy} onClick={onCancel}>
              {t('ui.foundation.cancel')}
            </Button>
            <Button
              size="sm"
              variant="primary"
              disabled={!name.trim() || busy}
              onClick={handleSubmit}
              data-testid="bot-create-submit"
            >
              {t('ui.providers-schedule.task-create')}
            </Button>
          </div>
        </footer>
      </div>
    </div>
  );
};
