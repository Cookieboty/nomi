import { Button, Icon, Input, Select, t } from '@nomi-ai/ui';
import {
  IconCheck as Check,
  IconFolderOpen as FolderOpen,
  IconPlugConnected as PlugConnected,
  IconPlus as Plus,
  IconServer as Server,
} from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import {
  projectsClient,
  type ProjectSshAuthKind,
  type ProjectSshInput,
  type SshConfigHost,
} from '../../services/projects';

import styles from './index.module.css';

/** 解析粘贴的 `user@host:2222`、`ssh -p 2222 user@host`、`ssh://user@host:2222/path` */
export function parseHostSpec(input: string): { user?: string; host: string; port?: number } {
  let s = input.trim();
  if (!s) return { host: '' };
  if (s.toLowerCase().startsWith('ssh://')) {
    try {
      const u = new URL(s);
      return {
        host: u.hostname,
        ...(u.username ? { user: decodeURIComponent(u.username) } : {}),
        ...(u.port ? { port: Number(u.port) } : {}),
      };
    } catch {
      return { host: s };
    }
  }
  let port: number | undefined;
  if (/^ssh\s+/i.test(s)) {
    s = s.replace(/^ssh\s+/i, '');
    const pm = /(?:^|\s)-p\s*(\d+)(?:\s|$)/i.exec(s);
    if (pm?.[1]) port = Number(pm[1]);
    const parts = s.split(/\s+/);
    let skip = false;
    for (const f of parts) {
      if (skip) {
        skip = false;
        continue;
      }
      if (['-p', '-i', '-l', '-J', '-o', '-F'].includes(f)) {
        skip = true;
        continue;
      }
      if (f.startsWith('-')) continue;
      s = f;
      break;
    }
  }
  let user: string | undefined;
  const at = s.lastIndexOf('@');
  if (at >= 0) {
    user = s.slice(0, at).trim();
    s = s.slice(at + 1).trim();
  }
  const slash = s.indexOf('/');
  if (slash >= 0) s = s.slice(0, slash);
  const bracket = /^\[([^\]]+)\]:(\d+)$/.exec(s);
  if (bracket?.[1] && bracket[2]) {
    return { user, host: bracket[1], port: Number(bracket[2]) };
  }
  const simple = /^([^:/\s]+):(\d+)$/.exec(s);
  if (simple?.[1] && simple[2]) {
    return { user, host: simple[1], port: Number(simple[2]) };
  }
  return { user, host: s, port };
}

export interface SshConnectionFieldsProps {
  projectId?: string;
  value: ProjectSshInput;
  hasPassword?: boolean;
  hasPassphrase?: boolean;
  onChange: (next: ProjectSshInput) => void;
  onTested?: (homeDir?: string) => void;
}

export const SshConnectionFields: React.FC<SshConnectionFieldsProps> = ({
  projectId,
  value,
  hasPassword,
  hasPassphrase,
  onChange,
  onTested,
}) => {
  const [hosts, setHosts] = useState<SshConfigHost[]>([]);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    let alive = true;
    void projectsClient
      .sshConfigHosts()
      .then((list) => {
        if (alive) setHosts(list);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, []);

  const authKind: ProjectSshAuthKind = value.authKind ?? 'config';

  const applyConfigHost = (alias: string) => {
    setTestResult(null);
    if (!alias) {
      onChange({ ...value, configAlias: undefined });
      return;
    }
    const found = hosts.find((h) => h.alias === alias);
    if (!found) return;
    onChange({
      ...value,
      configAlias: found.alias,
      host: found.hostName || found.alias,
      port: found.port ?? 22,
      user: found.user ?? '',
      authKind: 'config',
      keyPath: found.identityFile ?? value.keyPath,
    });
  };

  const handleHostChange = (raw: string) => {
    setTestResult(null);
    if (raw.includes('@') || /^ssh\s+/i.test(raw) || raw.includes('://') || /:\d+$/.test(raw)) {
      const parsed = parseHostSpec(raw);
      onChange({
        ...value,
        host: parsed.host,
        ...(parsed.user ? { user: parsed.user } : {}),
        ...(parsed.port ? { port: parsed.port } : {}),
        configAlias: undefined,
      });
      return;
    }
    onChange({ ...value, host: raw, configAlias: undefined });
  };

  const runTest = async () => {
    if (!value.host.trim() || testing) return;
    setTesting(true);
    setTestResult(null);
    try {
      const res = await projectsClient.sshTest({ projectId, ssh: value });
      if (res.ok) {
        const detail = [res.platform, res.homeDir].filter(Boolean).join(' · ') || 'OK';
        setTestResult({ ok: true, text: t('ui.cli-monitor.project-ssh-test-ok', detail) });
        onTested?.(res.homeDir);
      } else {
        setTestResult({
          ok: false,
          text: t('ui.cli-monitor.project-ssh-test-failed', res.error || 'unknown error'),
        });
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setTestResult({ ok: false, text: t('ui.cli-monitor.project-ssh-test-failed', msg) });
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className={styles.sshCard} data-testid="project-ssh-card">
      <div className={styles.sshHeader}>
        <span className={styles.sshHeaderTitle}>
          <Icon icon={Server} size={14} />
          {t('ui.cli-monitor.project-ssh-connection')}
        </span>
        <div className={styles.sshHeaderActions}>
          {hosts.length > 0 && (
            <Select
              size="sm"
              variant="ghost"
              className={styles.sshConfigSelect}
              value={value.configAlias ?? ''}
              placeholder={t('ui.cli-monitor.project-ssh-import-config')}
              onChange={(e) => applyConfigHost(e.target.value)}
              options={[
                { value: '', label: t('ui.cli-monitor.project-ssh-config-custom') },
                ...hosts.map((h) => ({
                  value: h.alias,
                  label: `${h.alias} (${h.user ? `${h.user}@` : ''}${h.hostName}${h.port && h.port !== 22 ? `:${h.port}` : ''})`,
                })),
              ]}
              aria-label={t('ui.cli-monitor.project-ssh-config-host')}
              data-testid="project-ssh-config-select"
            />
          )}
          <Button
            variant="ghost"
            size="sm"
            disabled={!value.host.trim() || testing}
            onClick={() => void runTest()}
            data-testid="project-ssh-test"
          >
            <Icon icon={testResult?.ok ? Check : PlugConnected} size={14} />
            {testing ? t('ui.foundation.connecting') : t('ui.foundation.test-connection')}
          </Button>
        </div>
      </div>

      <div className={styles.sshBody}>
        <div className={styles.sshGrid}>
          <div className={styles.sshField}>
            <span className={styles.sshLabel}>{t('ui.cli-monitor.project-ssh-host')}</span>
            <Input
              size="sm"
              value={value.host}
              placeholder={t('ui.cli-monitor.project-ssh-host-placeholder')}
              aria-label={t('ui.cli-monitor.project-ssh-host')}
              onChange={(e) => handleHostChange(e.target.value)}
              data-testid="project-ssh-host"
            />
          </div>
          <div className={styles.sshField}>
            <span className={styles.sshLabel}>{t('ui.cli-monitor.project-ssh-port')}</span>
            <Input
              size="sm"
              type="number"
              min={1}
              max={65535}
              value={String(value.port ?? 22)}
              aria-label={t('ui.cli-monitor.project-ssh-port')}
              onChange={(e) => {
                setTestResult(null);
                const n = Number(e.target.value);
                onChange({
                  ...value,
                  port: Number.isFinite(n) && n > 0 ? Math.min(65535, Math.floor(n)) : 22,
                });
              }}
              data-testid="project-ssh-port"
            />
          </div>
        </div>

        <div className={styles.sshGridTwo}>
          <div className={styles.sshField}>
            <span className={styles.sshLabel}>{t('ui.cli-monitor.project-ssh-user')}</span>
            <Input
              size="sm"
              value={value.user ?? ''}
              placeholder="ubuntu / root"
              aria-label={t('ui.cli-monitor.project-ssh-user')}
              onChange={(e) => {
                setTestResult(null);
                onChange({ ...value, user: e.target.value });
              }}
              data-testid="project-ssh-user"
            />
          </div>
          <div className={styles.sshField}>
            <span className={styles.sshLabel}>{t('ui.cli-monitor.project-ssh-auth')}</span>
            <Select
              size="sm"
              value={authKind}
              onChange={(e) => {
                setTestResult(null);
                onChange({ ...value, authKind: e.target.value as ProjectSshAuthKind });
              }}
              options={[
                { value: 'config', label: t('ui.cli-monitor.project-ssh-auth-config') },
                { value: 'agent', label: t('ui.cli-monitor.project-ssh-auth-agent') },
                { value: 'key', label: t('ui.cli-monitor.project-ssh-auth-key') },
                { value: 'password', label: t('ui.cli-monitor.project-ssh-auth-password') },
              ]}
              aria-label={t('ui.cli-monitor.project-ssh-auth')}
              data-testid="project-ssh-auth"
            />
          </div>
        </div>

        {authKind === 'password' && (
          <div className={styles.sshField}>
            <span className={styles.sshLabel}>{t('ui.cli-monitor.project-ssh-auth-password')}</span>
            <Input
              size="sm"
              type="password"
              value={value.password ?? ''}
              placeholder={
                hasPassword
                  ? t('ui.cli-monitor.project-ssh-password-saved')
                  : t('ui.cli-monitor.project-ssh-auth-password')
              }
              aria-label={t('ui.cli-monitor.project-ssh-auth-password')}
              onChange={(e) => {
                setTestResult(null);
                onChange({ ...value, password: e.target.value });
              }}
              data-testid="project-ssh-password"
            />
          </div>
        )}

        {authKind === 'key' && (
          <div className={styles.sshGridTwo}>
            <div className={styles.sshField}>
              <span className={styles.sshLabel}>{t('ui.cli-monitor.project-ssh-key-path')}</span>
              <Input
                size="sm"
                value={value.keyPath ?? ''}
                placeholder={t('ui.cli-monitor.project-ssh-key-placeholder')}
                aria-label={t('ui.cli-monitor.project-ssh-key-path')}
                onChange={(e) => {
                  setTestResult(null);
                  onChange({ ...value, keyPath: e.target.value });
                }}
                data-testid="project-ssh-key-path"
              />
            </div>
            <div className={styles.sshField}>
              <span className={styles.sshLabel}>{t('ui.cli-monitor.project-ssh-passphrase')}</span>
              <Input
                size="sm"
                type="password"
                value={value.passphrase ?? ''}
                placeholder={
                  hasPassphrase
                    ? t('ui.cli-monitor.project-ssh-passphrase-saved')
                    : t('ui.cli-monitor.project-ssh-passphrase')
                }
                aria-label={t('ui.cli-monitor.project-ssh-passphrase')}
                onChange={(e) => {
                  setTestResult(null);
                  onChange({ ...value, passphrase: e.target.value });
                }}
                data-testid="project-ssh-passphrase"
              />
            </div>
          </div>
        )}

        {testResult && (
          <p
            className={testResult.ok ? styles.sshTestOk : styles.sshTestErr}
            role={testResult.ok ? 'status' : 'alert'}
            data-testid="project-ssh-test-status"
          >
            {testResult.text}
          </p>
        )}
      </div>
    </div>
  );
};

export const RemoteResourceEmpty: React.FC<{
  onBrowse: () => void;
  onAddManual: (path: string) => void;
}> = ({ onBrowse, onAddManual }) => {
  const [manualOpen, setManualOpen] = useState(false);
  const [manual, setManual] = useState('');
  const add = () => {
    const trimmed = manual.trim();
    if (!trimmed) return;
    onAddManual(trimmed);
    setManual('');
  };
  return (
    <div className={styles.remoteEmptyCard}>
      <button
        type="button"
        className={styles.remoteEmptyAction}
        onClick={onBrowse}
        data-testid="project-ssh-browse-open"
      >
        <Icon icon={Plus} size={16} />
        {t('ui.cli-monitor.project-ssh-add-folder')}
      </button>
      <div className={styles.remoteEmptyFooter}>
        <p className={styles.remoteEmptyDesc}>
          {t('ui.cli-monitor.project-ssh-remote-hint')}{' '}
          <button
            type="button"
            className={styles.remoteManualToggle}
            aria-expanded={manualOpen}
            onClick={() => setManualOpen((v) => !v)}
            data-testid="project-ssh-manual-toggle"
          >
            {t('ui.cli-monitor.project-ssh-manual-toggle')}
          </button>
        </p>
        {manualOpen && (
          <div className={styles.remoteManualRow}>
            <Input
              size="sm"
              autoFocus
              value={manual}
              placeholder={t('ui.cli-monitor.project-ssh-path-placeholder')}
              aria-label={t('ui.cli-monitor.project-ssh-path-placeholder')}
              onChange={(e) => setManual(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  add();
                }
              }}
              data-testid="project-ssh-manual-path"
            />
            <Button
              variant="ghost"
              size="sm"
              disabled={!manual.trim()}
              onClick={add}
              data-testid="project-ssh-add-manual"
            >
              <Icon icon={FolderOpen} size={14} />
              {t('ui.cli-monitor.project-ssh-add-path')}
            </Button>
          </div>
        )}
      </div>
    </div>
  );
};
