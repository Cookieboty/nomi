/**
 * 设置 → 实验性功能 → 手机连接（docs/design/mobile-control-plane.md）：
 * 1. 手机连接：总开关（默认关、打开前确认）、监听状态与电脑休眠提示；
 * 2. 扫码绑定手机：首次开启无已绑定设备时自动生成绑定二维码；提供扫码引导、刷新/复制/收起、
 *    隐藏原始链接折叠区、配对码备用绑定、短码待确认卡片以及扫码成功即时提示；
 * 3. 已配对的手机：查看并撤销已授权设备；
 * 4. 手机连接方式：通过 Tabs 切换「局域网（mDNS）」「自建通道」「自托管中继」三种连接方式
 *   （推送提醒已统一放到手机端配置，电脑端默认实时下发事件）。
 *
 * - 状态只来自 `mobileCp.state` / `mobileCp.changed`：里面没有口令。开关在读到状态之前显示为关、不可点；
 * - 配对链接按口令对待：只在 `pairingLink()` 的一次结果里，留在内存里显示 / 编码进二维码（不请求网络），
 *   不写日志、不进错误消息；过期、取消、绑新设备成功或关掉开关后整条丢掉；
 * - 二维码是内核返回的 `qrDataUrl`（data URL），直接当 `<img src>` 用。
 */
import { isRelayUrl } from '@nomi-ai/contract/app';
import {
  Button,
  Disclosure,
  Icon,
  Input,
  Notice,
  SettingRow,
  SettingsGroup,
  Switch,
  getLocale,
  t,
} from '@nomi-ai/ui';
import { IconQrcode } from '@tabler/icons-react';
import React, { useCallback, useEffect, useRef, useState } from 'react';

import { hasTransport } from '../../services/api';
import {
  mobileCpClient,
  pairingClock,
  pairingLeft,
  type MobileCpDevice,
  type MobileCpPairingLink,
  type MobileCpRelayState,
  type MobileCpSetRelay,
  type MobileCpState,
} from '../../services/mobileCpClient';
import { confirmDialog } from '../ConfirmDialog';

import {
  MobileCpPairModal,
  PendingPairCard,
  type PendingPairLink,
  type PendingShortCode,
} from './MobileCpPairPanels';
import styles from './MobileCpSettings.module.css';

/** 手头这条配对链接：内存里只放这一次的结果 + 本地到点时刻 */
type Pending = PendingPairLink;

const errorText = (e: unknown): string => (e instanceof Error ? e.message : String(e));

/** `pairingReachability` → 一行小字（局域网 / 自建通道 / 只在本机） */
const REACHABILITY_KEY: Record<MobileCpState['pairingReachability'], string> = {
  lan: 'ui.chat-settings.mobile-reachability-lan',
  tunnel: 'ui.chat-settings.mobile-reachability-tunnel',
  loopback: 'ui.chat-settings.mobile-reachability-loopback',
};

/** 旧内核的状态里没有 relay：按关处理 */
const RELAY_OFF: MobileCpRelayState = {
  enabled: false,
  url: '',
  hasAccessSecret: false,
  workers: 0,
  online: 0,
  lastError: '',
  pairingOnline: false,
};

function relayErrorText(raw: string): string {
  if (raw === 'auth rejected') return t('ui.chat-settings.mobile-relay-err-auth');
  if (raw === 'timeout' || raw === 'connection error')
    return t('ui.chat-settings.mobile-relay-err-unreachable');
  if (raw.startsWith('http 404')) return t('ui.chat-settings.mobile-relay-err-not-relay');
  if (raw === 'mailbox capacity') return t('ui.chat-settings.mobile-relay-err-full');
  return t('ui.chat-settings.mobile-relay-err-generic', raw);
}

/** 中继连接状态的一行字（关 / 暂无可用手机 / 待同步 / 错误 / 连接中；已连接正常时不再冗长提示） */
function relayStatusText(
  r: MobileCpRelayState,
  devicesCount: number,
): {
  tone: 'info' | 'warning';
  text: string;
} | null {
  if (!r.enabled) return { tone: 'info', text: t('ui.chat-settings.mobile-relay-status-off') };
  if (r.workers === 0) {
    return {
      tone: 'info',
      text:
        devicesCount === 0
          ? t('ui.chat-settings.mobile-relay-status-none-unpaired')
          : t('ui.chat-settings.mobile-relay-status-none'),
    };
  }
  if (r.online === r.workers) {
    if (typeof r.ready === 'number' && r.ready < r.workers) {
      return {
        tone: 'warning',
        text: t('ui.chat-settings.mobile-relay-status-needs-sync', r.workers - r.ready),
      };
    }
    return null;
  }
  if (r.lastError) {
    return {
      tone: 'warning',
      text: t('ui.chat-settings.mobile-relay-status-error', relayErrorText(r.lastError)),
    };
  }
  return {
    tone: 'info',
    text: t('ui.chat-settings.mobile-relay-status-connecting'),
  };
}

function remoteRouteStatus(state: MobileCpState): {
  tone: 'success' | 'warning' | 'info' | 'muted';
  text: string;
  canSetUp: boolean;
} {
  const r = state.relay ?? RELAY_OFF;
  if (r.enabled) {
    if (r.workers > 0 && r.online === r.workers) {
      if (typeof r.ready === 'number' && r.ready < r.workers) {
        return {
          tone: 'warning',
          text: t('ui.chat-settings.mobile-route-remote-sync'),
          canSetUp: false,
        };
      }
      return {
        tone: 'success',
        text: t('ui.chat-settings.mobile-route-remote-relay'),
        canSetUp: false,
      };
    }
    if (r.lastError) {
      return {
        tone: 'warning',
        text: t('ui.chat-settings.mobile-route-remote-error'),
        canSetUp: false,
      };
    }
    if (r.workers === 0) {
      return {
        tone: 'info',
        text: t('ui.chat-settings.mobile-route-remote-pending'),
        canSetUp: false,
      };
    }
    return {
      tone: 'info',
      text: t('ui.chat-settings.mobile-route-remote-connecting'),
      canSetUp: false,
    };
  }
  if (state.advertisedHost) {
    return {
      tone: 'info',
      text: t('ui.chat-settings.mobile-route-remote-tunnel'),
      canSetUp: false,
    };
  }
  return {
    tone: 'muted',
    text: t('ui.chat-settings.mobile-route-remote-off'),
    canSetUp: true,
  };
}

/**
 * 可选的自托管中继面板。地址草稿 / 口令草稿只在这里；口令保存后立刻清空，界面上永远不显示已存的口令。
 */
const RelayPanel: React.FC<{
  relay: MobileCpRelayState;
  devicesCount: number;
  disabled: boolean;
  onSave: (
    input: MobileCpSetRelay,
    options?: { collapseOnSuccess?: boolean },
  ) => Promise<MobileCpState>;
}> = ({ relay, devicesCount, disabled, onSave }) => {
  const [urlDraft, setUrlDraft] = useState<string | null>(null);
  const [secretDraft, setSecretDraft] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const url = (urlDraft ?? relay.url).trim();

  const save = (input: MobileCpSetRelay, options?: { collapseOnSuccess?: boolean }) => {
    if (input.enabled && !isRelayUrl(input.url)) {
      setError(t('ui.chat-settings.mobile-relay-url-invalid'));
      return;
    }
    setSaving(true);
    setError(null);
    void onSave(input, options)
      .then(() => {
        setUrlDraft(null);
        if (input.accessSecret !== undefined) {
          setSecretDraft('');
        }
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setSaving(false));
  };
  const status = relayStatusText(relay, devicesCount);
  const busy = disabled || saving;

  return (
    <>
      <p className={styles.panelDesc}>{t('ui.chat-settings.mobile-relay-desc')}</p>
      <SettingRow
        title={t('ui.chat-settings.mobile-relay-switch')}
        description={t('ui.chat-settings.mobile-relay-switch-desc')}
      >
        <Switch
          checked={relay.enabled}
          disabled={busy}
          onChange={(on) => save({ enabled: on, url })}
          aria-label={t('ui.chat-settings.mobile-relay-switch')}
          data-testid="mobile-relay-switch"
        />
      </SettingRow>
      <SettingRow title={t('ui.chat-settings.mobile-relay-url-label')}>
        <div className={styles.hostCtl}>
          <Input
            size="sm"
            className={styles.hostField}
            spellCheck={false}
            autoComplete="off"
            maxLength={512}
            placeholder="wss://relay.example.com"
            value={urlDraft ?? relay.url}
            invalid={!!error}
            aria-label={t('ui.chat-settings.mobile-relay-url-label')}
            data-testid="mobile-relay-url"
            onChange={(e) => {
              setUrlDraft(e.target.value);
              setError(null);
            }}
          />
        </div>
      </SettingRow>
      <SettingRow
        title={t('ui.chat-settings.mobile-relay-secret-label')}
        description={t('ui.chat-settings.mobile-relay-secret-desc')}
      >
        <div className={styles.hostCtl}>
          <Input
            size="sm"
            type="password"
            className={styles.hostField}
            spellCheck={false}
            autoComplete="off"
            maxLength={256}
            placeholder={
              relay.hasAccessSecret
                ? t('ui.chat-settings.mobile-relay-secret-saved')
                : t('ui.chat-settings.mobile-relay-secret-placeholder')
            }
            value={secretDraft}
            aria-label={t('ui.chat-settings.mobile-relay-secret-label')}
            data-testid="mobile-relay-secret"
            onChange={(e) => {
              setSecretDraft(e.target.value);
              setError(null);
            }}
          />
          {relay.hasAccessSecret && (
            <Button
              size="sm"
              variant="ghost"
              disabled={busy}
              data-testid="mobile-relay-secret-clear"
              onClick={() => save({ enabled: relay.enabled, url: relay.url, accessSecret: '' })}
            >
              {t('ui.chat-settings.mobile-relay-secret-clear')}
            </Button>
          )}
          <Button
            size="sm"
            variant="secondary"
            disabled={busy}
            data-testid="mobile-relay-save"
            onClick={() =>
              save(
                {
                  enabled: relay.enabled,
                  url,
                  ...(secretDraft ? { accessSecret: secretDraft } : {}),
                },
                { collapseOnSuccess: true },
              )
            }
          >
            {t('ui.foundation.save')}
          </Button>
        </div>
      </SettingRow>
      {error && (
        <Notice tone="danger" data-testid="mobile-relay-error">
          {error}
        </Notice>
      )}
      {status && (
        <Notice tone={status.tone} data-testid="mobile-relay-status">
          {status.text}
        </Notice>
      )}
      <p className={styles.hint} data-testid="mobile-relay-hint">
        {t('ui.chat-settings.mobile-relay-hint')}
      </p>
    </>
  );
};

function formatDate(ms: number): string {
  return ms > 0 ? new Date(ms).toLocaleString(getLocale()) : '';
}

/** 本地倒数：只在定时器回调里更新 state，到 0 触发 onExpire，满足 React Compiler 纯度规则 */
function useCountdown(deadline: number | null, initialLeft: number, onExpire: () => void): number {
  const [tick, setTick] = useState<{ deadline: number; left: number } | null>(null);
  const onExpireRef = useRef(onExpire);
  useEffect(() => {
    onExpireRef.current = onExpire;
  }, [onExpire]);
  useEffect(() => {
    if (deadline == null) return;
    const timer = window.setInterval(() => {
      const rem = pairingLeft({ deadline });
      setTick({ deadline, left: rem });
      if (rem <= 0) {
        window.clearInterval(timer);
        onExpireRef.current();
      }
    }, 1000);
    return () => window.clearInterval(timer);
  }, [deadline]);
  if (deadline == null) return 0;
  return tick?.deadline === deadline ? tick.left : initialLeft;
}

const DeviceRows: React.FC<{
  devices: MobileCpDevice[];
  relayEnabled: boolean;
  hasRelayReadyState: boolean;
  busy: boolean;
  onRevoke: (d: MobileCpDevice) => void;
}> = ({ devices, relayEnabled, hasRelayReadyState, busy, onRevoke }) =>
  devices.length === 0 ? (
    <p className={styles.empty} data-testid="mobile-devices">
      {t('ui.chat-settings.mobile-no-devices')}
    </p>
  ) : (
    <div data-testid="mobile-devices">
      {devices.map((d) => (
        <SettingRow
          key={d.id}
          data-testid="mobile-device"
          title={d.name}
          description={
            <>
              <span>{t('ui.chat-settings.mobile-device-paired-at', formatDate(d.createdAt))}</span>
              {' · '}
              <span>
                {d.lastSeenAt > 0
                  ? t('ui.chat-settings.mobile-device-last-seen', formatDate(d.lastSeenAt))
                  : t('ui.chat-settings.mobile-device-never-seen')}
              </span>
              {relayEnabled && (
                <>
                  {' · '}
                  <span
                    className={
                      !d.relayMailbox || (hasRelayReadyState && !d.relayReady)
                        ? styles.deviceLanOnly
                        : undefined
                    }
                    data-testid="mobile-device-remote-badge"
                  >
                    {!d.relayMailbox
                      ? t('ui.chat-settings.mobile-device-lan-only')
                      : hasRelayReadyState && !d.relayReady
                        ? t('ui.chat-settings.mobile-device-relay-pending')
                        : t('ui.chat-settings.mobile-device-remote-ready')}
                  </span>
                </>
              )}
            </>
          }
        >
          <Button
            size="sm"
            variant="ghost"
            className={styles.revokeBtn}
            disabled={busy}
            data-testid="mobile-revoke"
            aria-label={t('ui.chat-settings.mobile-revoke-device', d.name)}
            onClick={() => onRevoke(d)}
          >
            {t('ui.chat-settings.mobile-revoke')}
          </Button>
        </SettingRow>
      ))}
    </div>
  );

export const MobileCpSettings: React.FC = () => {
  const available = hasTransport();
  /** null = 还没读到状态：开关显示为关且不可点 */
  const [state, setState] = useState<MobileCpState | null>(null);
  const [pairing, setPairing] = useState<Pending | null>(null);
  const [expired, setExpired] = useState(false);
  const [short, setShort] = useState<PendingShortCode | null>(null);
  const [shortExpired, setShortExpired] = useState(false);
  const [copiedCode, setCopiedCode] = useState(false);
  const [mode, setMode] = useState<'qr' | 'code'>('qr');
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [msg, setMsg] = useState<{ tone: 'danger' | 'success'; text: string } | null>(null);
  const [pairModalOpen, setPairModalOpen] = useState(false);
  const [pairError, setPairError] = useState<string | null>(null);
  const [relayOpenOverride, setRelayOpenOverride] = useState<boolean | null>(null);
  const [tunnelOpen, setTunnelOpen] = useState(false);
  const [hostDraft, setHostDraft] = useState<string | null>(null);
  const [hostError, setHostError] = useState<string | null>(null);
  const knownDeviceIdsRef = useRef<Set<string> | null>(null);
  const pairModalOpenRef = useRef(false);
  useEffect(() => {
    pairModalOpenRef.current = pairModalOpen;
  }, [pairModalOpen]);
  const remoteRef = useRef<HTMLDivElement | null>(null);

  const scrollToRemote = useCallback(() => {
    setRelayOpenOverride(true);
    remoteRef.current?.scrollIntoView({ block: 'start' });
  }, []);

  const dropLink = useCallback(() => {
    setPairing(null);
    setCopied(false);
  }, []);
  const dropShort = useCallback(() => {
    setShort(null);
    setCopiedCode(false);
  }, []);
  const handleLinkExpire = useCallback(() => {
    dropLink();
    setExpired(true);
  }, [dropLink]);
  const handleShortExpire = useCallback(() => {
    dropShort();
    setShortExpired(true);
  }, [dropShort]);

  const left = useCountdown(pairing?.deadline ?? null, pairing?.initialLeft ?? 0, handleLinkExpire);
  const shortLeft = useCountdown(
    short?.deadline ?? null,
    short?.initialLeft ?? 0,
    handleShortExpire,
  );

  const applyPairingLink = useCallback((link: MobileCpPairingLink) => {
    const clock = pairingClock(link.expiresIn);
    setExpired(false);
    setCopied(false);
    setMode('qr');
    setPairing({
      ...clock,
      initialLeft: pairingLeft(clock),
      url: link.url,
      qrDataUrl: link.qrDataUrl,
      viaRelay: link.viaRelay ?? false,
    });
  }, []);

  /**
   * 同步来自内核的最新状态：
   * 若检测到新设备加入（扫码或短码确认成功），立即收起配对口令并给出成功提示。
   */
  const syncState = useCallback(
    (s: MobileCpState) => {
      const nextIds = new Set(s.devices.map((d) => d.id));
      const prevIds = knownDeviceIdsRef.current;
      if (prevIds === null) {
        knownDeviceIdsRef.current = nextIds;
      } else {
        const added = s.devices.find((d) => !prevIds.has(d.id));
        knownDeviceIdsRef.current = nextIds;
        if (added) {
          setPairModalOpen(false);
          setPairError(null);
          dropLink();
          dropShort();
          setExpired(false);
          setShortExpired(false);
          setMsg({
            tone: 'success',
            text: t('ui.chat-settings.mobile-pair-success', added.name),
          });
        }
      }
      setState(s);
      if (!s.enabled) {
        setPairModalOpen(false);
        setPairError(null);
      }
      setPairing((p) => (p && (!s.enabled || !s.pairingOpen) ? null : p));
      setShort((c) => (c && (!s.enabled || !s.shortCodeOpen) ? null : c));
    },
    [dropLink, dropShort],
  );

  useEffect(() => {
    if (!available) return;
    let alive = true;
    const adopt = (s: MobileCpState) => {
      if (!alive) return;
      syncState(s);
    };
    const off = mobileCpClient.onChanged(adopt);
    void mobileCpClient
      .state()
      .then((s) => {
        if (!alive) return;
        setMsg(null);
        syncState(s);
      })
      .catch((e: unknown) => {
        /* 读不到就保持「关」：开关不会被默认打开，同时展示失败原因便于排查 */
        if (!alive) return;
        setMsg({ tone: 'danger', text: errorText(e) });
      });
    return () => {
      alive = false;
      off();
    };
  }, [available, syncState]);

  const enabled = state?.enabled ?? false;
  const listening = state?.listening ?? false;

  const run = useCallback(async (fn: () => Promise<void>) => {
    setBusy(true);
    setMsg(null);
    try {
      await fn();
    } catch (e) {
      const text = errorText(e);
      if (pairModalOpenRef.current) setPairError(text);
      else setMsg({ tone: 'danger', text });
    } finally {
      setBusy(false);
    }
  }, []);

  const runPair = useCallback(async (fn: () => Promise<void>) => {
    setBusy(true);
    setPairError(null);
    setMsg(null);
    try {
      await fn();
    } catch (e) {
      setPairError(errorText(e));
    } finally {
      setBusy(false);
    }
  }, []);

  const toggle = (on: boolean) =>
    void run(async () => {
      if (on) {
        const ok = await confirmDialog({
          title: t('ui.chat-settings.mobile-allow-phone-confirm-title'),
          message: t('ui.chat-settings.mobile-allow-phone-off-confirm'),
        });
        if (!ok) return;
      }
      const next = await mobileCpClient.setAllowPhone(on);
      let synced = next;
      if (on && next.enabled && next.discoverable === false) {
        try {
          synced = await mobileCpClient.setDiscoverable(true);
        } catch {
          // 局域网发现失败不影响开关本身，配对码面板会根据 state.discoverable 提示
        }
      }
      if (!on) {
        setPairModalOpen(false);
        setPairError(null);
        dropLink();
        dropShort();
        setExpired(false);
        setShortExpired(false);
      }
      syncState(synced);
      // 首次打开且尚未绑定任何设备时自动打开绑定弹窗并生成二维码，减少一次手动点击
      if (on && synced.enabled && synced.listening && synced.devices.length === 0) {
        setPairError(null);
        setMode('qr');
        setPairModalOpen(true);
        try {
          applyPairingLink(await mobileCpClient.pairingLink());
        } catch (e) {
          setPairError(errorText(e));
        }
      }
    });

  const pair = useCallback(
    () =>
      runPair(async () => {
        applyPairingLink(await mobileCpClient.pairingLink());
      }),
    [applyPairingLink, runPair],
  );

  const showShort = useCallback(
    () =>
      runPair(async () => {
        const next = await mobileCpClient.shortCode();
        const clock = pairingClock(next.expiresIn);
        setShortExpired(false);
        setCopiedCode(false);
        setMode('code');
        setShort({ ...clock, initialLeft: pairingLeft(clock), code: next.code });
      }),
    [runPair],
  );

  const openPairModal = () => {
    if (!canPair) return;
    setPairError(null);
    setMode('qr');
    setPairModalOpen(true);
    if (!pairing) void pair();
  };

  const closePairModal = useCallback(() => {
    setPairModalOpen(false);
    setPairError(null);
    if (pairing) {
      dropLink();
      setExpired(false);
      void mobileCpClient
        .cancelPairing()
        .then(syncState)
        .catch(() => undefined);
    }
    if (short && !state?.pendingPair) {
      dropShort();
      setShortExpired(false);
      void mobileCpClient
        .cancelShortCode()
        .then(syncState)
        .catch(() => undefined);
    }
  }, [dropLink, dropShort, pairing, short, state?.pendingPair, syncState]);

  const handleModeChange = (nextMode: 'qr' | 'code') => {
    setPairError(null);
    setMode(nextMode);
    if (nextMode === 'qr' && !pairing) void pair();
    if (nextMode === 'code' && !short) void showShort();
  };

  const handleOpenRemoteFromModal = () => {
    closePairModal();
    scrollToRemote();
  };

  const copyCode = () => {
    if (!short) return;
    void navigator.clipboard
      ?.writeText(short.code)
      .then(() => setCopiedCode(true))
      .catch(() => {
        setPairError(t('ui.chat-settings.mobile-copy-failed'));
      });
  };

  const confirmPending = (id: string) =>
    run(async () => {
      syncState(await mobileCpClient.confirmPair(id));
    });

  const rejectPending = (id: string) =>
    run(async () => {
      syncState(await mobileCpClient.rejectPair(id));
    });

  const copy = () => {
    if (!pairing) return;
    void navigator.clipboard
      ?.writeText(pairing.url)
      .then(() => setCopied(true))
      .catch(() => {
        setPairError(t('ui.chat-settings.mobile-copy-failed'));
      });
  };

  const saveHost = () => {
    const host = (hostDraft ?? state?.advertisedHost ?? '').trim();
    setBusy(true);
    setHostError(null);
    setMsg(null);
    void mobileCpClient
      .setAdvertisedHost(host)
      .then((next) => {
        dropLink();
        setExpired(false);
        setHostDraft(null);
        syncState(next);
        setMsg({ tone: 'success', text: t('ui.chat-settings.mobile-advertised-saved') });
        if (next.advertisedHost) {
          setTunnelOpen(false);
        }
      })
      .catch((e: unknown) => setHostError(errorText(e)))
      .finally(() => setBusy(false));
  };

  const revoke = (d: MobileCpDevice) =>
    run(async () => {
      const ok = await confirmDialog({
        message: t('ui.chat-settings.mobile-revoke-confirm', d.name),
        danger: true,
      });
      if (!ok) return;
      syncState(await mobileCpClient.revokeDevice(d.id));
    });

  if (!available) return null;

  const canPair = !busy && enabled && listening;
  const remoteRoute = state ? remoteRouteStatus(state) : null;
  const relayState = state?.relay ?? RELAY_OFF;
  const relayConfigured = Boolean(relayState.enabled && relayState.url);
  const tunnelConfigured = Boolean(state?.advertisedHost);
  const relayHasIssue = Boolean(
    relayState.enabled &&
    (relayState.lastError ||
      (typeof relayState.ready === 'number' && relayState.ready < relayState.workers)),
  );
  const relayOpen = relayOpenOverride ?? relayHasIssue;

  return (
    <div className={styles.groups}>
      {/* 卡片 A：手机连接总开关 + 线路状态 */}
      <SettingsGroup title={t('ui.chat-settings.mobile-title')}>
        <div className={styles.masterWell}>
          <SettingRow
            title={t('ui.chat-settings.mobile-allow-phone-title')}
            description={t('ui.chat-settings.mobile-allow-phone-desc')}
          >
            <Switch
              checked={enabled}
              disabled={busy || state === null}
              onChange={toggle}
              aria-label={t('ui.chat-settings.mobile-allow-phone-title')}
              data-testid="mobile-allow-switch"
            />
          </SettingRow>
        </div>
        {!enabled ? (
          <Notice tone="info" data-testid="mobile-off-hint">
            {t('ui.chat-settings.mobile-off-desc')}
          </Notice>
        ) : (
          <div className={styles.routeRow} data-testid="mobile-route-status">
            {listening && (
              <span
                className={styles.routeBadge}
                data-tone="success"
                data-testid="mobile-route-lan"
              >
                {t('ui.chat-settings.mobile-route-lan-ok')}
              </span>
            )}
            {remoteRoute && (
              <span
                className={styles.routeBadge}
                data-tone={remoteRoute.tone}
                data-testid="mobile-route-remote"
              >
                {remoteRoute.text}
              </span>
            )}
            {remoteRoute?.canSetUp && (
              <Button
                size="sm"
                variant="ghost"
                data-testid="mobile-open-remote"
                onClick={scrollToRemote}
              >
                {t('ui.chat-settings.mobile-open-remote')}
              </Button>
            )}
          </div>
        )}
      </SettingsGroup>

      {/* 卡片 2：我的手机（已绑定列表 + 右上角弹窗触发按钮） */}
      <div className={enabled ? undefined : styles.subDim}>
        <SettingsGroup
          title={t('ui.chat-settings.mobile-phones-title')}
          description={t('ui.chat-settings.mobile-phones-desc')}
          data-testid="mobile-phones"
          actions={
            <Button
              size="sm"
              variant="primary"
              disabled={!canPair}
              data-testid="mobile-pair-open"
              onClick={openPairModal}
            >
              <Icon icon={IconQrcode} size={14} />
              {t('ui.chat-settings.mobile-pair-title')}
            </Button>
          }
        >
          {!pairModalOpen && state?.pendingPair && (
            <PendingPairCard
              pending={state.pendingPair}
              busy={busy}
              onConfirm={(id) => void confirmPending(id)}
              onReject={(id) => void rejectPending(id)}
            />
          )}

          <DeviceRows
            devices={state?.devices ?? []}
            relayEnabled={state?.relay?.enabled ?? false}
            hasRelayReadyState={typeof state?.relay?.ready === 'number'}
            busy={busy}
            onRevoke={(d) => void revoke(d)}
          />
        </SettingsGroup>
      </div>

      {/* 卡片 D：外网访问（中继 + 自建通道折叠区，默认收起） */}
      {enabled && (
        <div ref={remoteRef}>
          <SettingsGroup
            title={t('ui.chat-settings.mobile-conn-methods-title')}
            description={t('ui.chat-settings.mobile-conn-methods-desc')}
            data-testid="mobile-conn-methods"
          >
            <Disclosure
              open={relayOpen}
              onOpenChange={setRelayOpenOverride}
              className={styles.relayDisclosure}
              bodyClassName={styles.disclosureBody}
              summary={
                <>
                  <span>{t('ui.chat-settings.mobile-relay-title')}</span>
                  {relayConfigured && (
                    <span
                      className={styles.routeBadge}
                      data-tone={relayState.lastError ? 'warning' : 'success'}
                      data-testid="mobile-relay-configured-badge"
                    >
                      {t('ui.chat-settings.mobile-configured')}
                    </span>
                  )}
                </>
              }
              data-testid="mobile-relay-disclosure"
            >
              <RelayPanel
                relay={relayState}
                devicesCount={state?.devices.length ?? 0}
                disabled={busy || state === null}
                onSave={async (input, options) => {
                  const hadPairing = pairing !== null;
                  const next = await mobileCpClient.setRelay(input);
                  syncState(next);
                  if (options?.collapseOnSuccess) {
                    if (next.relay?.enabled && next.relay?.url && !next.relay?.lastError) {
                      setRelayOpenOverride(false);
                    }
                  } else {
                    setRelayOpenOverride(true);
                  }
                  if (hadPairing && next.enabled && next.listening) {
                    try {
                      applyPairingLink(await mobileCpClient.pairingLink());
                    } catch {
                      // 中继设置已保存；若自动刷新二维码失败，用户可手动重新生成
                    }
                  }
                  return next;
                }}
              />
            </Disclosure>

            <Disclosure
              open={tunnelOpen}
              onOpenChange={setTunnelOpen}
              className={styles.tunnelDisclosure}
              bodyClassName={styles.disclosureBody}
              summary={
                <>
                  <span>{t('ui.chat-settings.mobile-tunnel-title')}</span>
                  {tunnelConfigured && (
                    <span
                      className={styles.routeBadge}
                      data-tone="success"
                      data-testid="mobile-tunnel-configured-badge"
                    >
                      {t('ui.chat-settings.mobile-configured')}
                    </span>
                  )}
                </>
              }
              data-testid="mobile-tunnel-disclosure"
            >
              <p className={styles.panelDesc}>{t('ui.chat-settings.mobile-advertised-desc')}</p>
              <SettingRow title={t('ui.chat-settings.mobile-advertised-label')}>
                <div className={styles.hostCtl}>
                  <Input
                    size="sm"
                    className={styles.hostField}
                    spellCheck={false}
                    autoComplete="off"
                    maxLength={260}
                    placeholder={t('ui.chat-settings.mobile-advertised-placeholder')}
                    value={hostDraft ?? state?.advertisedHost ?? ''}
                    invalid={!!hostError}
                    aria-label={t('ui.chat-settings.mobile-advertised-label')}
                    aria-describedby="mobile-advertised-hint"
                    data-testid="mobile-advertised-input"
                    onChange={(e) => {
                      setHostDraft(e.target.value);
                      setHostError(null);
                    }}
                  />
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={busy || state === null}
                    data-testid="mobile-advertised-save"
                    onClick={saveHost}
                  >
                    {t('ui.foundation.save')}
                  </Button>
                </div>
              </SettingRow>
              {hostError && (
                <Notice tone="danger" data-testid="mobile-advertised-error">
                  {hostError}
                </Notice>
              )}
              {state?.pairingHost && (
                <p className={styles.reach} data-testid="mobile-reachability">
                  <span>{t('ui.chat-settings.mobile-advertised-current', state.pairingHost)}</span>
                  <span className={styles.reachLabel} data-reachability={state.pairingReachability}>
                    {t(REACHABILITY_KEY[state.pairingReachability])}
                  </span>
                </p>
              )}
              <p
                id="mobile-advertised-hint"
                className={styles.hint}
                data-testid="mobile-advertised-hint"
              >
                {t('ui.chat-settings.mobile-advertised-hint')}
              </p>
            </Disclosure>
          </SettingsGroup>
        </div>
      )}

      {msg && (
        <Notice tone={msg.tone} role="status" data-testid="mobile-message">
          {msg.text}
        </Notice>
      )}

      <MobileCpPairModal
        open={pairModalOpen}
        mode={mode}
        pairing={pairing}
        left={left}
        expired={expired}
        copied={copied}
        pairingOnline={state?.relay?.pairingOnline ?? false}
        short={short}
        shortLeft={shortLeft}
        shortExpired={shortExpired}
        copiedCode={copiedCode}
        discoverableWarning={enabled && !!state && !state.discoverable}
        pendingPair={state?.pendingPair ?? null}
        error={pairError}
        busy={busy}
        onClose={closePairModal}
        onModeChange={handleModeChange}
        onRegenQr={() => void pair()}
        onCopyLink={copy}
        onOpenRemote={handleOpenRemoteFromModal}
        onRegenShort={() => void showShort()}
        onCopyShort={copyCode}
        onConfirmPending={(id) => void confirmPending(id)}
        onRejectPending={(id) => void rejectPending(id)}
      />
    </div>
  );
};
