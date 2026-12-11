import { Button, Icon, Input, t, Textarea } from '@nomi-ai/ui';
import { IconPlus } from '@tabler/icons-react';
import React, { useRef, useState } from 'react';

import { BotAvatar } from '../Bots/BotAvatar';
import { BOT_STARTER_EXAMPLES, type SidebarBotItem } from '../Bots/botDefaults';

import sidebar from './index.module.css';
import { SectionHeader } from './SectionHeader';
import styles from './SidebarBots.module.css';

export type CreateSidebarBot = (name: string, roleText: string) => Promise<void>;

export function SidebarBots({
  items,
  activeId,
  onOpenChat,
  onCreate,
}: {
  items: readonly SidebarBotItem[];
  activeId?: string | null;
  onOpenChat?: (id: string) => void;
  onCreate: CreateSidebarBot;
}) {
  const [expanded, setExpanded] = useState(true);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [roleText, setRoleText] = useState('');
  const [showExamples, setShowExamples] = useState(false);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const header = useRef<HTMLDivElement>(null);
  const enabledBots = items.filter((bot) => bot.enabled);
  const empty = enabledBots.length === 0;
  const createLabel = t('ui.bots.sidebar-new-bot');

  const start = () => {
    setExpanded(true);
    setCreating(true);
  };
  const close = () => {
    setCreating(false);
    setShowExamples(false);
    setFailed(false);
    header.current?.querySelector('button')?.focus();
  };
  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!name.trim() || saving) return;
    setSaving(true);
    setFailed(false);
    try {
      await onCreate(name.trim(), roleText.trim());
      close();
      setName('');
      setRoleText('');
    } catch {
      setFailed(true);
    } finally {
      setSaving(false);
    }
  };

  return (
    <section
      className={styles.section}
      aria-label={t('ui.bots.quick-nav-bots')}
      data-testid="sidebar-bots-section"
    >
      <div ref={header}>
        <SectionHeader
          label={t('ui.bots.quick-nav-bots')}
          open={expanded}
          onToggle={() => setExpanded(!expanded)}
          testId="sidebar-bots-toggle"
          showActions
          actions={
            (!expanded || (!empty && !creating)) && (
              <button
                type="button"
                className={sidebar.headBtn}
                aria-label={createLabel}
                onClick={start}
                data-testid="sidebar-quick-bots-new"
              >
                <Icon icon={IconPlus} size={16} />
              </button>
            )
          }
        />
      </div>
      {expanded && (
        <div className={styles.botsGroup} data-testid="sidebar-bots-list">
          {enabledBots.map((bot) => (
            <button
              key={bot.id}
              type="button"
              className={styles.botRow}
              aria-current={activeId === bot.id ? 'page' : undefined}
              onClick={() => onOpenChat?.(bot.id)}
              data-testid={`sidebar-bot-item-${bot.id}`}
            >
              <BotAvatar seed={bot.id} icon={bot.icon} size="xs" />
              <span className={styles.botRowName}>{bot.name}</span>
              {bot.pendingCount > 0 && <span className={styles.badge}>{bot.pendingCount}</span>}
            </button>
          ))}
          {empty && !creating && (
            <button
              type="button"
              className={styles.emptyAction}
              onClick={start}
              data-testid="sidebar-quick-bots-new"
            >
              <Icon icon={IconPlus} size={16} />
              <span>{createLabel}</span>
            </button>
          )}
          {creating && (
            <form
              className={styles.form}
              aria-label={createLabel}
              onSubmit={(event) => void submit(event)}
              onKeyDown={(event) => {
                if (event.key !== 'Escape') return;
                event.stopPropagation();
                if (!saving) close();
              }}
              data-testid="sidebar-bot-form"
            >
              <label className={styles.field}>
                {t('ui.bots.bot-name')}
                <Input
                  size="sm"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder={t('ui.bots.create-name-placeholder')}
                  autoFocus
                  required
                />
              </label>
              <label className={styles.field}>
                {t('ui.bots.create-role-title')}
                <Textarea
                  className={styles.role}
                  rows={2}
                  value={roleText}
                  onChange={(event) => setRoleText(event.target.value)}
                  placeholder={t('ui.bots.sidebar-role-placeholder')}
                />
              </label>
              <button
                type="button"
                className={styles.examplesToggle}
                aria-expanded={showExamples}
                onClick={() => setShowExamples(!showExamples)}
              >
                {t('ui.bots.sidebar-from-template')}
              </button>
              {showExamples && (
                <div className={styles.examples}>
                  {BOT_STARTER_EXAMPLES.map((example) => (
                    <Button
                      key={example.id}
                      type="button"
                      size="sm"
                      variant="secondary"
                      onClick={() => {
                        if (!name.trim()) setName(String(t(example.nameKey)));
                        setRoleText(String(t(example.roleKey)));
                        setShowExamples(false);
                      }}
                    >
                      {t(example.nameKey)}
                    </Button>
                  ))}
                </div>
              )}
              {failed && (
                <span className={styles.error} role="alert">
                  {t('ui.bots.sidebar-create-failed')}
                </span>
              )}
              <div className={styles.actions}>
                <Button type="button" size="sm" variant="ghost" onClick={close} disabled={saving}>
                  {t('ui.foundation.cancel')}
                </Button>
                <Button type="submit" size="sm" variant="primary" disabled={!name.trim() || saving}>
                  {createLabel}
                </Button>
              </div>
            </form>
          )}
        </div>
      )}
    </section>
  );
}
