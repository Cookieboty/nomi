/**
 * 三栏上下文胶囊的第 1 栏：运行环境（此计算机 / 已保存远程主机 / ~/.ssh/config 快速连接 / 新建远程项目）。
 */
import { Icon, t, useLocale, usePresence } from '@nomi-ai/ui';
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconCloud as Cloud,
  IconDeviceDesktop as Desktop,
  IconPlus as Plus,
} from '@tabler/icons-react';
import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import {
  isRemoteProject,
  projectsClient,
  sshConfigHostKey,
  sshHostKey,
  sshHostLabel,
  type Project,
  type ProjectSshInput,
  type SshConfigHost,
} from '../../services/projects';
import { ProjectDialog } from '../ProjectDialog';
import styles from '../ProjectPicker/index.module.css';

export type EnvironmentSelection =
  | { kind: 'local' }
  | { kind: 'ssh'; hostKey?: string; label?: string; initialSsh?: Partial<ProjectSshInput> };

interface SavedHostGroup {
  key: string;
  label: string;
  alias?: string;
  projects: Project[];
}

export const EnvironmentPicker: React.FC<{
  value: EnvironmentSelection;
  projects: readonly Project[];
  disabled?: boolean;
  up?: boolean;
  className?: string;
  testId?: string;
  onSelectLocal: () => void;
  onSelectSshHost: (hostKey: string, targetProject: Project) => void;
  onCreatedProject: (project: Project) => void;
}> = ({
  value,
  projects,
  disabled,
  up = false,
  className,
  testId = 'new-chat-env',
  onSelectLocal,
  onSelectSshHost,
  onCreatedProject,
}) => {
  useLocale();
  const [open, setOpen] = useState(false);
  const menuP = usePresence(open);
  const [configHosts, setConfigHosts] = useState<SshConfigHost[]>([]);
  const [dialogSsh, setDialogSsh] = useState<{ initialSsh?: Partial<ProjectSshInput> } | null>(
    null,
  );
  const ref = useRef<HTMLSpanElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<React.CSSProperties>({});

  useLayoutEffect(() => {
    if (!open || !ref.current) return;
    const r = ref.current.getBoundingClientRect();
    const left = Math.max(8, Math.min(r.left, window.innerWidth - 336));
    setPos(up ? { left, bottom: window.innerHeight - r.top + 4 } : { left, top: r.bottom + 4 });
  }, [open, up]);

  useEffect(() => {
    if (!open) return;
    let alive = true;
    void projectsClient
      .sshConfigHosts()
      .then((list) => {
        if (alive) setConfigHosts(list);
      })
      .catch(() => {
        if (alive) setConfigHosts([]);
      });
    const close = () => setOpen(false);
    const onDown = (e: MouseEvent) => {
      const el = e.target as Node;
      if (!ref.current?.contains(el) && !menuRef.current?.contains(el)) setOpen(false);
    };
    const onScroll = (e: Event) => {
      if (!menuRef.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    window.addEventListener('resize', close);
    window.addEventListener('scroll', onScroll, true);
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      alive = false;
      window.removeEventListener('resize', close);
      window.removeEventListener('scroll', onScroll, true);
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const savedHosts = useMemo<SavedHostGroup[]>(() => {
    const map = new Map<string, SavedHostGroup>();
    for (const p of projects) {
      if (!isRemoteProject(p)) continue;
      const key = sshHostKey(p);
      if (!key) continue;
      const existing = map.get(key);
      if (existing) {
        existing.projects.push(p);
      } else {
        map.set(key, {
          key,
          label: sshHostLabel(p),
          alias: p.ssh?.configAlias,
          projects: [p],
        });
      }
    }
    return [...map.values()];
  }, [projects]);

  const quickConfigHosts = useMemo(() => {
    const savedKeys = new Set(savedHosts.map((h) => h.key));
    const savedAliases = new Set(savedHosts.map((h) => h.alias).filter(Boolean));
    return configHosts.filter(
      (h) => !savedKeys.has(sshConfigHostKey(h)) && !savedAliases.has(h.alias),
    );
  }, [configHosts, savedHosts]);

  const isLocal = value.kind === 'local';
  const displayLabel = isLocal
    ? t('ui.cli-monitor.project-location-local')
    : value.label || t('ui.cli-monitor.project-location-remote');

  return (
    <span className={`${styles.wrap} ${className ?? ''}`} ref={ref} data-testid={testId}>
      <button
        type="button"
        className={styles.chip}
        data-size="sm"
        data-variant="ghost"
        disabled={disabled}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={`${t('ui.cli-monitor.runtime-environment')}: ${displayLabel}`}
        data-testid={`${testId}-button`}
        onClick={() => setOpen((v) => !v)}
      >
        <Icon icon={isLocal ? Desktop : Cloud} size={14} />
        <span className={styles.path} data-testid={`${testId}-name`}>
          {displayLabel}
        </span>
        <Icon icon={ChevronDown} size={12} className={styles.chevron} />
      </button>
      {menuP.value &&
        createPortal(
          <div
            ref={menuRef}
            className={`${styles.menu} cd-motion-pop`}
            data-closing={menuP.closing || undefined}
            data-nested-popover="true"
            style={pos}
            role="menu"
            data-testid={`${testId}-menu`}
          >
            <button
              type="button"
              role="menuitemradio"
              aria-checked={isLocal}
              className={styles.item}
              data-testid="env-picker-local"
              onClick={() => {
                setOpen(false);
                onSelectLocal();
              }}
            >
              <Icon icon={Desktop} size={14} />
              <span className={styles.itemPath}>{t('ui.cli-monitor.project-location-local')}</span>
              <span className={styles.checkEnd}>
                {isLocal ? <Icon icon={Check} size={14} /> : null}
              </span>
            </button>
            {savedHosts.length > 0 && (
              <>
                <div className={styles.group}>{t('ui.cli-monitor.project-ssh-hosts-group')}</div>
                {savedHosts.map((host) => {
                  const active = value.kind === 'ssh' && value.hostKey === host.key;
                  return (
                    <button
                      key={host.key}
                      type="button"
                      role="menuitemradio"
                      aria-checked={active}
                      className={styles.item}
                      data-testid="env-picker-ssh-host"
                      onClick={() => {
                        setOpen(false);
                        onSelectSshHost(host.key, host.projects[0]!);
                      }}
                    >
                      <Icon icon={Cloud} size={14} />
                      <span className={styles.itemPath}>{host.label}</span>
                      {host.projects.length > 1 && (
                        <span className={styles.count}>{host.projects.length}</span>
                      )}
                      <span className={styles.checkEnd}>
                        {active ? <Icon icon={Check} size={14} /> : null}
                      </span>
                    </button>
                  );
                })}
              </>
            )}
            {quickConfigHosts.length > 0 && (
              <>
                <div className={styles.group}>{t('ui.cli-monitor.project-ssh-config-group')}</div>
                {quickConfigHosts.map((h) => (
                  <button
                    key={h.alias}
                    type="button"
                    role="menuitem"
                    className={styles.item}
                    data-testid="env-picker-config-host"
                    onClick={() => {
                      setOpen(false);
                      setDialogSsh({
                        initialSsh: {
                          configAlias: h.alias,
                          host: h.hostName || h.alias,
                          port: h.port ?? 22,
                          user: h.user ?? '',
                          authKind: 'config',
                          keyPath: h.identityFile,
                        },
                      });
                    }}
                  >
                    <Icon icon={Cloud} size={14} />
                    <span className={styles.itemPath}>{h.alias}</span>
                    {h.hostName && h.hostName !== h.alias && (
                      <span className={styles.itemMeta}>{h.hostName}</span>
                    )}
                  </button>
                ))}
              </>
            )}
            <button
              type="button"
              role="menuitem"
              className={`${styles.item} ${styles.browse}`}
              data-testid={`${testId}-new-ssh`}
              onClick={() => {
                setOpen(false);
                setDialogSsh({});
              }}
            >
              <span className={styles.check}>
                <Icon icon={Plus} size={14} />
              </span>
              {t('ui.cli-monitor.project-ssh-new-ellipsis')}
            </button>
          </div>,
          document.body,
        )}
      {dialogSsh && (
        <ProjectDialog
          initialKind="ssh"
          initialSsh={dialogSsh.initialSsh}
          onClose={() => setDialogSsh(null)}
          onSaved={(p) => onCreatedProject(p)}
        />
      )}
    </span>
  );
};
