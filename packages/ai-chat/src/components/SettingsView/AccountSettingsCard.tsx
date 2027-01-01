/**
 * 设置 → 常规 里的可选账号卡片：
 * - 未登录时说明登录完全可选、不影响任何本地功能，提供 GitHub / Google 登录按钮；
 * - 已登录时展示头像、昵称、唯一验证邮箱、绑定渠道、活跃设备列表（可踢出）、跳转官网管理与退出登录。
 */
import { Button, t } from '@nomi-ai/ui';
import {
  IconBrandGithub as BrandGithub,
  IconBrandGoogle as BrandGoogle,
  IconExternalLink as ExternalLink,
  IconRefresh as RefreshCw,
} from '@tabler/icons-react';
import React, { useCallback, useEffect, useState } from 'react';

import {
  accountClient,
  useAccountState,
  type AccountDeviceView,
} from '../../services/accountClient';
import { AppIcon } from '../AppIcons';
import { confirmDialog } from '../ConfirmDialog';

import styles from './AccountSettingsCard.module.css';

function initialChar(name: string): string {
  for (const ch of name.trim()) {
    if (/\p{L}|\p{N}/u.test(ch)) return ch.toUpperCase();
  }
  return 'U';
}

export const AccountSettingsCard: React.FC = () => {
  const account = useAccountState();
  const [devices, setDevices] = useState<AccountDeviceView[]>([]);
  const [loadingDevices, setLoadingDevices] = useState(false);
  const [imgFailed, setImgFailed] = useState(false);

  const loadDevices = useCallback(async () => {
    if (account.status !== 'signed_in') {
      setDevices([]);
      return;
    }
    setLoadingDevices(true);
    try {
      const list = await accountClient.listDevices();
      setDevices(list);
    } catch {
      // Keep previous list on transient offline error.
    } finally {
      setLoadingDevices(false);
    }
  }, [account.status]);

  useEffect(() => {
    if (account.status !== 'signed_in') return undefined;
    let active = true;
    void accountClient
      .listDevices()
      .then((list) => {
        if (active) setDevices(list);
      })
      .catch(() => {
        // Keep previous list on transient offline error.
      });
    return () => {
      active = false;
    };
  }, [account.status]);

  if (!accountClient.available()) return null;

  const handleSignOut = async () => {
    const ok = await confirmDialog({
      title: t('ui.models.local-auth-logout'),
      message: t('ui.foundation.account-sign-out-confirm'),
      confirmLabel: t('ui.models.local-auth-logout'),
      danger: true,
    });
    if (ok) {
      await accountClient.signOut();
      setDevices([]);
    }
  };

  const handleRevoke = async (dev: AccountDeviceView) => {
    const ok = await confirmDialog({
      title: t('ui.foundation.account-device-revoke'),
      message: t('ui.foundation.account-device-revoke-confirm', dev.name),
      confirmLabel: t('ui.foundation.account-device-revoke'),
      danger: true,
    });
    if (ok) {
      const revoked = await accountClient.revokeDevice(dev.id);
      if (revoked) setDevices((prev) => prev.filter((item) => item.id !== dev.id));
    }
  };

  if (account.status !== 'signed_in' || !account.user) {
    return (
      <section className={styles.card} data-testid="settings-account-card">
        <div className={styles.header}>
          <div className={styles.meta}>
            <h3 className={styles.title}>{t('ui.foundation.account-sign-in-title')}</h3>
            <p className={styles.desc}>{t('ui.foundation.account-sign-in-optional')}</p>
          </div>
          <div className={styles.actions}>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={account.status === 'signing_in'}
              onClick={() => void accountClient.startLogin('github')}
            >
              <AppIcon icon={BrandGithub} size={15} />
              <span>{t('ui.foundation.account-continue-github')}</span>
            </Button>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={account.status === 'signing_in'}
              onClick={() => void accountClient.startLogin('google')}
            >
              <AppIcon icon={BrandGoogle} size={15} />
              <span>{t('ui.foundation.account-continue-google')}</span>
            </Button>
          </div>
        </div>
        {account.status === 'signing_in' && (
          <p className={styles.desc}>{t('ui.foundation.account-signing-in')}</p>
        )}
        {account.lastError === 'verified_email_required' && (
          <p className={styles.errorNote}>{t('ui.foundation.account-error-verified-email')}</p>
        )}
      </section>
    );
  }

  const user = account.user;

  return (
    <section className={styles.card} data-testid="settings-account-card">
      <div className={styles.header}>
        {user.avatarUrl && !imgFailed ? (
          <img
            src={user.avatarUrl}
            alt=""
            className={styles.avatar}
            width={40}
            height={40}
            onError={() => setImgFailed(true)}
          />
        ) : (
          <span className={styles.avatar} aria-hidden="true">
            {initialChar(user.displayName)}
          </span>
        )}
        <div className={styles.meta}>
          <div className={styles.titleRow}>
            <h3 className={styles.title}>{user.displayName}</h3>
            {!account.online && (
              <span className={styles.offlinePill}>
                {t('ui.chat-settings.remote-status-offline')}
              </span>
            )}
          </div>
          <div className={styles.emailMeta}>
            {t('ui.foundation.account-verified-email')}: {user.email}
          </div>
          <div className={styles.badges} style={{ marginTop: 6 }}>
            {user.providers.includes('github') && (
              <span className={styles.pill}>
                <AppIcon icon={BrandGithub} size={12} />
                <span>{t('ui.bots.connector-provider-github')}</span>
              </span>
            )}
            {user.providers.includes('google') && (
              <span className={styles.pill}>
                <AppIcon icon={BrandGoogle} size={12} />
                <span>{t('ui.foundation.account-google')}</span>
              </span>
            )}
          </div>
        </div>
        <div className={styles.actions}>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            onClick={() => void accountClient.openWebAccount()}
          >
            <AppIcon icon={ExternalLink} size={14} />
            <span>{t('ui.foundation.account-manage-web')}</span>
          </Button>
          <Button type="button" variant="secondary" size="sm" onClick={() => void handleSignOut()}>
            {t('ui.models.local-auth-logout')}
          </Button>
        </div>
      </div>

      <div className={styles.devicesSection}>
        <div className={styles.devicesHead}>
          <span className={styles.devicesTitle}>{t('ui.foundation.account-devices-title')}</span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={loadingDevices}
            aria-label={t('ui.foundation.account-devices-refresh')}
            onClick={() => void loadDevices()}
          >
            <AppIcon icon={RefreshCw} size={13} />
          </Button>
        </div>
        {devices.length === 0 ? (
          <p className={styles.emptyDevices}>{t('ui.foundation.account-devices-empty')}</p>
        ) : (
          devices.map((dev) => (
            <div key={dev.id} className={styles.deviceRow}>
              <div>
                <div className={styles.deviceName}>
                  <span>{dev.name}</span>
                  {dev.current && (
                    <span className={styles.pill}>{t('ui.foundation.account-device-current')}</span>
                  )}
                </div>
                <div className={styles.deviceSub}>
                  {[dev.platform, dev.appVersion, dev.country].filter(Boolean).join(' · ')}
                </div>
              </div>
              {!dev.current && (
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => void handleRevoke(dev)}
                >
                  {t('ui.foundation.account-device-revoke')}
                </Button>
              )}
            </div>
          ))
        )}
      </div>
    </section>
  );
};
