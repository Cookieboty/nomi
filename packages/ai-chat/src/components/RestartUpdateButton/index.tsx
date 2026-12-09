/**
 * 标题栏右侧更新控制胶囊：
 * - downloading：显示带实时进度底条的紧凑胶囊，点击跳转到「设置 → 关于」查看详情；
 * - installing：显示安装阶段百分比与旋转图标（禁用态）；
 * - downloaded：显示「重启更新」与版本号尾标，点击触发重启并安装。
 */
import { Icon, t, useLocale } from '@nomi-ai/ui';
import { IconDownload as Download, IconRefresh as RefreshCw } from '@tabler/icons-react';
import React, { useCallback, useState } from 'react';

import { api, hasTransport } from '../../services/api';
import { useUpdateState } from '../SettingsView/UpdateSettings';

import styles from './index.module.css';

export interface RestartUpdateButtonProps {
  /** Visual placement for styling hooks / tests. */
  placement?: 'titlebar';
  className?: string;
  onOpenAbout?: () => void;
}

/** 主进程更新服务（`updates.install`）；没有契约传输时为 null */
function updatesApi(): { install: () => Promise<unknown> } | null {
  return hasTransport() ? { install: () => api.updates.install() } : null;
}

/** True when quitAndInstall can run (update file already on disk). */
export function isUpdateReadyToInstall(status: string | undefined): boolean {
  return status === 'downloaded';
}

export const RestartUpdateButton: React.FC<RestartUpdateButtonProps> = ({
  placement: _placement = 'titlebar',
  className,
  onOpenAbout,
}) => {
  useLocale();
  const [state, setState] = useUpdateState();
  const [busy, setBusy] = useState(false);
  const label = t('ui.mascot-theme.restart-to-update');
  const status = state?.status;
  const ready = isUpdateReadyToInstall(status);
  const api = updatesApi();

  const onClick = useCallback(() => {
    if (!api || busy) return;
    setBusy(true);
    void api
      .install()
      .then((s) => {
        if (s && typeof s === 'object' && 'status' in (s as object)) {
          setState(s as Parameters<typeof setState>[0]);
        }
      })
      .finally(() => setBusy(false));
  }, [api, busy, setState]);

  if (!api || !state) return null;

  const version = state.availableVersion;
  const pct = Math.max(0, Math.min(100, Math.round(state.percent ?? 0)));

  if (status === 'downloading') {
    const dlLabel = t('ui.mascot-theme.titlebar-downloading-update').replace('{0}', String(pct));
    return (
      <button
        type="button"
        className={[styles.titlebarBtn, styles.progressBtn, 'cd-motion-pop', className]
          .filter(Boolean)
          .join(' ')}
        onClick={() => onOpenAbout?.()}
        aria-label={version ? `${dlLabel} · v${version}` : dlLabel}
        data-testid="update-downloading-titlebar"
      >
        <span className={styles.progressFill} style={{ width: `${pct}%` }} aria-hidden />
        <span className={styles.btnContent}>
          <Icon icon={Download} size={14} />
          <span className={styles.numText}>{dlLabel}</span>
        </span>
      </button>
    );
  }

  if (status === 'installing') {
    const instLabel = t('ui.mascot-theme.titlebar-installing-update').replace('{0}', String(pct));
    return (
      <button
        type="button"
        disabled
        className={[styles.titlebarBtn, styles.progressBtn, 'cd-motion-pop', className]
          .filter(Boolean)
          .join(' ')}
        aria-label={version ? `${instLabel} · v${version}` : instLabel}
        data-testid="update-installing-titlebar"
      >
        <span className={styles.progressFill} style={{ width: `${pct}%` }} aria-hidden />
        <span className={styles.btnContent}>
          <Icon icon={RefreshCw} size={14} className={styles.spin} />
          <span className={styles.numText}>{instLabel}</span>
        </span>
      </button>
    );
  }

  if (!ready) return null;

  return (
    <button
      type="button"
      className={[styles.titlebarBtn, 'cd-motion-pop', className].filter(Boolean).join(' ')}
      onClick={onClick}
      disabled={busy}
      // 版本号进无障碍名，不用原生 title（图标按钮不加悬停提示，见 docs/development/frontend-standards.md）
      aria-label={version ? `${label} · v${version}` : label}
      data-testid="restart-update-titlebar"
    >
      <Icon icon={RefreshCw} size={14} />
      <span>{label}</span>
      {version ? <span className={styles.versionTag}>v{version}</span> : null}
    </button>
  );
};
