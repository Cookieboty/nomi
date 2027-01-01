/**
 * UserMenu 顶部的可选账号入口（非侵入式、零红点、零强登）：
 * - 未登录：一行紧凑栏，提供 GitHub / Google 快捷登录图标按钮（无原生 title）；
 * - 登录中：显示加载指示与取消按钮；
 * - 已登录：展示头像、昵称、唯一验证邮箱与离线状态，点击跳到设置 → 常规账号卡。
 */
import { Tooltip, t } from '@nomi-ai/ui';
import {
  IconBrandGithub as BrandGithub,
  IconBrandGoogle as BrandGoogle,
  IconChevronRight as ChevronRight,
  IconLoader2 as LoaderCircle,
  IconX as CloseIcon,
} from '@tabler/icons-react';
import React, { useState } from 'react';

import { accountClient, useAccountState } from '../../services/accountClient';
import { AppIcon } from '../AppIcons';

import styles from './AccountMenuSection.module.css';

function initialChar(name: string): string {
  for (const ch of name.trim()) {
    if (/\p{L}|\p{N}/u.test(ch)) return ch.toUpperCase();
  }
  return 'U';
}

export interface AccountMenuSectionProps {
  onOpenAccount?: () => void;
}

export const AccountMenuSection: React.FC<AccountMenuSectionProps> = ({ onOpenAccount }) => {
  const account = useAccountState();
  const [imgFailed, setImgFailed] = useState(false);

  if (!accountClient.available()) return null;

  if (account.status === 'signing_in') {
    return (
      <div className={styles.signInRow} data-testid="user-menu-account-signing-in">
        <AppIcon icon={LoaderCircle} size={14} className={styles.spin} />
        <span className={styles.signInLabel}>{t('ui.foundation.account-signing-in')}</span>
        <button
          type="button"
          className={styles.providerIconBtn}
          data-keep-open="true"
          aria-label={t('ui.models.local-auth-logout')}
          onClick={() => void accountClient.cancelLogin()}
        >
          <AppIcon icon={CloseIcon} size={14} />
        </button>
      </div>
    );
  }

  if (account.status === 'signed_in' && account.user) {
    const user = account.user;
    return (
      <button
        type="button"
        className={styles.userCard}
        data-testid="user-menu-account-card"
        onClick={() => onOpenAccount?.()}
      >
        {user.avatarUrl && !imgFailed ? (
          <img
            src={user.avatarUrl}
            alt=""
            className={styles.avatar}
            width={30}
            height={30}
            onError={() => setImgFailed(true)}
          />
        ) : (
          <span className={styles.avatar} aria-hidden="true">
            {initialChar(user.displayName)}
          </span>
        )}
        <div className={styles.userMeta}>
          <div className={styles.userNameRow}>
            <span className={styles.userName}>{user.displayName}</span>
            {!account.online && (
              <span className={styles.offlinePill}>
                {t('ui.chat-settings.remote-status-offline')}
              </span>
            )}
          </div>
          <div className={styles.userEmail}>{user.email}</div>
        </div>
        <AppIcon icon={ChevronRight} size={14} className={styles.arrow} />
      </button>
    );
  }

  return (
    <div data-testid="user-menu-account-signed-out">
      <div className={styles.signInRow}>
        <span className={styles.signInLabel}>{t('ui.foundation.account-sign-in-title')}</span>
        <div className={styles.providerActions}>
          <Tooltip content={t('ui.foundation.account-continue-github')}>
            <button
              type="button"
              className={styles.providerIconBtn}
              data-keep-open="true"
              data-testid="user-menu-login-github"
              aria-label={t('ui.foundation.account-continue-github')}
              onClick={() => void accountClient.startLogin('github')}
            >
              <AppIcon icon={BrandGithub} size={15} />
            </button>
          </Tooltip>
          <Tooltip content={t('ui.foundation.account-continue-google')}>
            <button
              type="button"
              className={styles.providerIconBtn}
              data-keep-open="true"
              data-testid="user-menu-login-google"
              aria-label={t('ui.foundation.account-continue-google')}
              onClick={() => void accountClient.startLogin('google')}
            >
              <AppIcon icon={BrandGoogle} size={15} />
            </button>
          </Tooltip>
        </div>
      </div>
      {account.lastError === 'verified_email_required' && (
        <p className={styles.errorNote}>{t('ui.foundation.account-error-verified-email')}</p>
      )}
    </div>
  );
};
