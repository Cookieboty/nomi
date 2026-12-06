/**
 * 手机连接设置页「绑定新手机」弹窗与内部面板（二维码扫码 / 8 位配对码 / 待确认卡片）。
 * 通过 ModalHostContext value={null} 脱离设置页内嵌态，作为居中模态框弹出。
 */
import {
  Button,
  Disclosure,
  Icon,
  Modal,
  ModalHostContext,
  Notice,
  SettingRow,
  t,
} from '@nomi-ai/ui';
import { IconCopy, IconQrcode } from '@tabler/icons-react';
import React, { useState } from 'react';

import type { MobileCpPairingLink, PairingClock } from '../../services/mobileCpClient';

import styles from './MobileCpSettings.module.css';

export type PendingPairLink = PairingClock &
  Pick<MobileCpPairingLink, 'url' | 'qrDataUrl'> & { initialLeft: number; viaRelay: boolean };

export type PendingShortCode = PairingClock & { code: string; initialLeft: number };

export interface PendingPairInfo {
  id: string;
  name: string;
}

export interface PendingPairCardProps {
  pending: PendingPairInfo;
  busy: boolean;
  onConfirm: (id: string) => void;
  onReject: (id: string) => void;
}

export const PendingPairCard: React.FC<PendingPairCardProps> = ({
  pending,
  busy,
  onConfirm,
  onReject,
}) => (
  <div className={styles.pending} data-testid="mobile-pending-pair">
    <SettingRow
      title={
        <>
          <span>{t('ui.chat-settings.mobile-pending-title')}</span>
          {pending.name && (
            <>
              {' · '}
              <span className={styles.pendingName} data-testid="mobile-pending-name">
                {pending.name}
              </span>
            </>
          )}
        </>
      }
      description={t('ui.chat-settings.mobile-pending-desc')}
    >
      <div className={styles.pairActions}>
        <Button
          size="sm"
          variant="primary"
          disabled={busy}
          data-testid="mobile-pending-confirm"
          onClick={() => onConfirm(pending.id)}
        >
          {t('ui.chat-settings.mobile-pending-confirm')}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          disabled={busy}
          data-testid="mobile-pending-reject"
          onClick={() => onReject(pending.id)}
        >
          {t('ui.chat-settings.deny')}
        </Button>
      </div>
    </SettingRow>
  </div>
);

export interface PairQrPanelProps {
  pairing: PendingPairLink;
  left: number;
  copied: boolean;
  pairingOnline: boolean;
  busy: boolean;
  onRegen: () => void;
  onCopy: () => void;
  onOpenRemote: () => void;
}

export const PairQrPanel: React.FC<PairQrPanelProps> = ({
  pairing,
  left,
  copied,
  pairingOnline,
  busy,
  onRegen,
  onCopy,
  onOpenRemote,
}) => {
  const [zoomUrl, setZoomUrl] = useState<string | null>(null);
  const modalOpen = Boolean(pairing.qrDataUrl && zoomUrl === pairing.qrDataUrl);

  return (
    <>
      <div className={styles.pairModalCard} data-testid="mobile-pairing">
        <div className={styles.pairReach} data-testid="mobile-pair-reach">
          {pairing.viaRelay ? (
            pairingOnline ? (
              <span className={styles.routeBadge} data-tone="success">
                {t('ui.chat-settings.mobile-pair-via-relay')}
              </span>
            ) : (
              <span className={styles.routeBadge} data-tone="info">
                {t('ui.chat-settings.mobile-pair-via-relay-connecting')}
              </span>
            )
          ) : (
            <>
              <span className={styles.hint}>{t('ui.chat-settings.mobile-pair-lan-only')}</span>
              <Button
                size="sm"
                variant="ghost"
                data-testid="mobile-pair-open-remote"
                onClick={onOpenRemote}
              >
                {t('ui.chat-settings.mobile-open-remote')}
              </Button>
            </>
          )}
        </div>
        {pairing.qrDataUrl && (
          <div className={styles.pairModalQrWrap}>
            <button
              type="button"
              className={styles.qrZoom}
              aria-label={t('ui.chat-settings.mobile-qr-enlarge')}
              data-testid="mobile-pairing-qr-zoom"
              onClick={() => setZoomUrl(pairing.qrDataUrl ?? null)}
            >
              <img
                className={styles.qr}
                src={pairing.qrDataUrl}
                alt={t('ui.chat-settings.mobile-qr-alt')}
                data-testid="mobile-pairing-qr"
              />
            </button>
          </div>
        )}
        <div className={styles.pairModalMeta}>
          <p className={styles.scanSteps}>{t('ui.chat-settings.mobile-scan-steps')}</p>
          <div className={styles.pairModalFooter}>
            <Button
              size="sm"
              variant="secondary"
              disabled={busy}
              data-testid="mobile-regen"
              onClick={onRegen}
            >
              {t('ui.chat-settings.mobile-regen')}
            </Button>
            <Button size="sm" variant="ghost" data-testid="mobile-copy-link" onClick={onCopy}>
              <Icon icon={IconCopy} size={13} />
              {copied ? t('ui.usage-tools.copied') : t('ui.chat-settings.mobile-copy-link')}
            </Button>
            <span
              className={styles.leftInline}
              data-testid="mobile-pairing-left"
              aria-live="polite"
            >
              {t('ui.chat-settings.mobile-link-left', left)}
            </span>
          </div>
          <Disclosure
            summary={t('ui.chat-settings.mobile-link-raw-toggle')}
            className={styles.rawLinkDisclosure}
          >
            <code
              className={styles.link}
              data-testid="mobile-pairing-link"
              aria-label={t('ui.chat-settings.mobile-link')}
            >
              {pairing.url}
            </code>
          </Disclosure>
        </div>
      </div>
      <Modal
        open={modalOpen}
        onClose={() => setZoomUrl(null)}
        title={t('ui.chat-settings.mobile-qr-alt')}
        size="md"
      >
        <div className={styles.qrModalBody}>
          {pairing.qrDataUrl && (
            <img
              className={styles.qrLarge}
              src={pairing.qrDataUrl}
              alt={t('ui.chat-settings.mobile-qr-alt')}
              data-testid="mobile-pairing-qr-large"
            />
          )}
        </div>
      </Modal>
    </>
  );
};

export interface PairCodePanelProps {
  short: PendingShortCode;
  shortLeft: number;
  copiedCode: boolean;
  discoverableWarning: boolean;
  busy: boolean;
  onCopy: () => void;
  onRegen: () => void;
}

export const PairCodePanel: React.FC<PairCodePanelProps> = ({
  short,
  shortLeft,
  copiedCode,
  discoverableWarning,
  busy,
  onCopy,
  onRegen,
}) => (
  <div className={styles.pairModalCard} data-testid="mobile-short-code">
    <div className={styles.pairModalCode}>
      <code
        className={styles.code}
        data-testid="mobile-short-code-value"
        aria-label={t('ui.chat-settings.mobile-short-code-alt')}
      >
        {short.code}
      </code>
    </div>
    <div className={styles.pairModalMeta}>
      <p className={styles.hint}>{t('ui.chat-settings.mobile-short-code-desc')}</p>
      {discoverableWarning && (
        <Notice tone="warning" data-testid="mobile-short-code-discoverable">
          {t('ui.chat-settings.mobile-short-code-discoverable-hint')}
        </Notice>
      )}
      <div className={styles.pairModalFooter}>
        <Button size="sm" data-testid="mobile-copy-short-code" onClick={onCopy}>
          <Icon icon={IconCopy} size={13} />
          {copiedCode ? t('ui.usage-tools.copied') : t('ui.chat-settings.mobile-copy-short-code')}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          disabled={busy}
          data-testid="mobile-regen-short-code"
          onClick={onRegen}
        >
          {t('ui.chat-settings.mobile-regen-short-code')}
        </Button>
        <span className={styles.leftInline} data-testid="mobile-short-code-left" aria-live="polite">
          {t('ui.chat-settings.mobile-link-left', shortLeft)}
        </span>
      </div>
    </div>
  </div>
);

export interface MobileCpPairModalProps {
  open: boolean;
  mode: 'qr' | 'code';
  pairing: PendingPairLink | null;
  left: number;
  expired: boolean;
  copied: boolean;
  pairingOnline: boolean;
  short: PendingShortCode | null;
  shortLeft: number;
  shortExpired: boolean;
  copiedCode: boolean;
  discoverableWarning: boolean;
  pendingPair?: PendingPairInfo | null;
  error: string | null;
  busy: boolean;
  onClose: () => void;
  onModeChange: (mode: 'qr' | 'code') => void;
  onRegenQr: () => void;
  onCopyLink: () => void;
  onOpenRemote: () => void;
  onRegenShort: () => void;
  onCopyShort: () => void;
  onConfirmPending: (id: string) => void;
  onRejectPending: (id: string) => void;
}

export const MobileCpPairModal: React.FC<MobileCpPairModalProps> = ({
  open,
  mode,
  pairing,
  left,
  expired,
  copied,
  pairingOnline,
  short,
  shortLeft,
  shortExpired,
  copiedCode,
  discoverableWarning,
  pendingPair,
  error,
  busy,
  onClose,
  onModeChange,
  onRegenQr,
  onCopyLink,
  onOpenRemote,
  onRegenShort,
  onCopyShort,
  onConfirmPending,
  onRejectPending,
}) => (
  <ModalHostContext.Provider value={null}>
    <Modal
      open={open}
      onClose={onClose}
      title={t('ui.chat-settings.mobile-pair-title')}
      size="md"
      data-testid="mobile-pair-modal"
    >
      <div className={styles.pairModalBody}>
        <div className={styles.modeSwitch}>
          <Button
            size="sm"
            variant={mode === 'qr' ? 'secondary' : 'ghost'}
            aria-pressed={mode === 'qr'}
            disabled={busy}
            data-testid="mobile-pair-button"
            onClick={() => onModeChange('qr')}
          >
            <Icon icon={IconQrcode} size={14} />
            {t('ui.chat-settings.mobile-pair-mode-qr')}
          </Button>
          <Button
            size="sm"
            variant={mode === 'code' ? 'secondary' : 'ghost'}
            aria-pressed={mode === 'code'}
            disabled={busy}
            data-testid="mobile-short-code-button"
            onClick={() => onModeChange('code')}
          >
            {t('ui.chat-settings.mobile-short-code-button')}
          </Button>
        </div>

        {error && (
          <Notice tone="danger" data-testid="mobile-pair-error">
            {error}
          </Notice>
        )}

        {mode === 'qr' ? (
          pairing ? (
            <PairQrPanel
              pairing={pairing}
              left={left}
              copied={copied}
              pairingOnline={pairingOnline}
              busy={busy}
              onRegen={onRegenQr}
              onCopy={onCopyLink}
              onOpenRemote={onOpenRemote}
            />
          ) : expired ? (
            <div className={styles.pairModalFallback}>
              <Notice tone="warning" data-testid="mobile-pairing-expired">
                <strong>{t('ui.chat-settings.mobile-link-expired')}</strong>{' '}
                {t('ui.chat-settings.mobile-link-expired-desc')}
              </Notice>
              <Button
                size="sm"
                variant="secondary"
                className={styles.pairModalFallbackBtn}
                disabled={busy}
                data-testid="mobile-regen"
                onClick={onRegenQr}
              >
                {t('ui.chat-settings.mobile-regen')}
              </Button>
            </div>
          ) : busy ? (
            <p className={styles.pairModalLoading}>{t('ui.chat-settings.processing')}</p>
          ) : (
            <div className={styles.pairModalFallback}>
              <Button
                size="sm"
                variant="secondary"
                className={styles.pairModalFallbackBtn}
                disabled={busy}
                data-testid="mobile-regen"
                onClick={onRegenQr}
              >
                {t('ui.chat-settings.mobile-regen')}
              </Button>
            </div>
          )
        ) : (
          <>
            {pendingPair && (
              <PendingPairCard
                pending={pendingPair}
                busy={busy}
                onConfirm={onConfirmPending}
                onReject={onRejectPending}
              />
            )}
            {short ? (
              <PairCodePanel
                short={short}
                shortLeft={shortLeft}
                copiedCode={copiedCode}
                discoverableWarning={discoverableWarning}
                busy={busy}
                onCopy={onCopyShort}
                onRegen={onRegenShort}
              />
            ) : shortExpired ? (
              <div className={styles.pairModalFallback}>
                <Notice tone="warning" data-testid="mobile-short-code-expired">
                  <strong>{t('ui.chat-settings.mobile-short-code-expired')}</strong>{' '}
                  {t('ui.chat-settings.mobile-short-code-expired-desc')}
                </Notice>
                <Button
                  size="sm"
                  variant="primary"
                  className={styles.pairModalFallbackBtn}
                  disabled={busy}
                  data-testid="mobile-short-code-generate"
                  onClick={onRegenShort}
                >
                  {t('ui.chat-settings.mobile-regen-short-code')}
                </Button>
              </div>
            ) : busy ? (
              <p className={styles.pairModalLoading}>{t('ui.chat-settings.processing')}</p>
            ) : (
              <div className={styles.pairModalFallback}>
                <Button
                  size="sm"
                  variant="primary"
                  className={styles.pairModalFallbackBtn}
                  disabled={busy}
                  data-testid="mobile-short-code-generate"
                  onClick={onRegenShort}
                >
                  {t('ui.chat-settings.mobile-regen-short-code')}
                </Button>
              </div>
            )}
          </>
        )}
      </div>
    </Modal>
  </ModalHostContext.Provider>
);
