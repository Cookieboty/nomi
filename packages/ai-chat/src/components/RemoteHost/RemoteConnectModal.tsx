import { Button, Checkbox, Input, Modal, SegmentedControl, t } from '@nomi-ai/ui';
import React, { useEffect, useState } from 'react';

import { switchActiveHost } from '../../services/hostSwitch';
import {
  remotePeersClient,
  useRemotePeersState,
  type RemotePeerView,
  type RemoteSshConfigHost,
} from '../../services/remotePeersClient';

import styles from './RemoteConnectModal.module.css';

type ConnectTab = 'link' | 'ssh' | 'pair';
type LinkMode = 'import' | 'create';

export interface RemoteConnectModalProps {
  open: boolean;
  onClose: () => void;
}

function errMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export const RemoteConnectModal: React.FC<RemoteConnectModalProps> = ({ open, onClose }) => {
  const remoteState = useRemotePeersState();
  const [tab, setTab] = useState<ConnectTab>('link');
  const [linkMode, setLinkMode] = useState<LinkMode>('import');

  const [name, setName] = useState('');
  const [link, setLink] = useState('');
  const [relayUrl, setRelayUrl] = useState('');
  const [relayAccessSecret, setRelayAccessSecret] = useState('');
  const [createdLink, setCreatedLink] = useState('');
  const [copied, setCopied] = useState(false);

  const [sshHosts, setSshHosts] = useState<RemoteSshConfigHost[]>([]);
  const [sshHost, setSshHost] = useState('');
  const [sshAlias, setSshAlias] = useState<string | undefined>();
  const [syncRelay, setSyncRelay] = useState(false);
  const [sshProgress, setSshProgress] = useState('');

  const [pairValue, setPairValue] = useState('');

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [addedPeer, setAddedPeer] = useState<RemotePeerView | null>(null);

  useEffect(() => {
    if (!open) return;
    setError('');
    setBusy(false);
    setAddedPeer(null);
    setCreatedLink('');
    setSshProgress('');
    setCopied(false);
    setRelayUrl(remoteState.relayUrl ?? '');
    setSyncRelay(Boolean(remoteState.relayConfigured));
  }, [open, remoteState.relayUrl, remoteState.relayConfigured]);

  useEffect(() => {
    if (!open || tab !== 'ssh') return;
    let alive = true;
    void remotePeersClient
      .listSshHosts()
      .then((list) => {
        if (alive) setSshHosts(list);
      })
      .catch(() => {
        if (alive) setSshHosts([]);
      });
    return () => {
      alive = false;
    };
  }, [open, tab]);

  const handleImportLink = async () => {
    const trimmed = link.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setError('');
    setAddedPeer(null);
    try {
      const peer = await remotePeersClient.importStaticLink({
        link: trimmed,
        ...(name.trim() ? { name: name.trim() } : {}),
      });
      setAddedPeer(peer);
    } catch (e) {
      setError(errMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const handleCreateLink = async () => {
    if (busy) return;
    setBusy(true);
    setError('');
    setAddedPeer(null);
    setCreatedLink('');
    setCopied(false);
    try {
      const res = await remotePeersClient.createStaticLink({
        ...(name.trim() ? { name: name.trim() } : {}),
        ...(relayUrl.trim() ? { relayUrl: relayUrl.trim() } : {}),
        ...(relayAccessSecret.trim() ? { relayAccessSecret: relayAccessSecret.trim() } : {}),
      });
      setCreatedLink(res.link);
      setAddedPeer(res.peer);
    } catch (e) {
      setError(errMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const handleCopyLink = async () => {
    if (!createdLink) return;
    try {
      await navigator.clipboard?.writeText(createdLink);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch (e) {
      setError(errMessage(e));
    }
  };

  const handlePairSsh = async () => {
    const target = sshHost.trim();
    if (!target || busy) return;
    setBusy(true);
    setError('');
    setAddedPeer(null);
    setSshProgress('');
    try {
      const stream = remotePeersClient.pairViaSsh({
        host: target,
        ...(sshAlias ? { configAlias: sshAlias } : {}),
        ...(name.trim() ? { name: name.trim() } : {}),
        syncRelay,
      });
      for await (const ev of stream) {
        setSshProgress(ev.message || ev.stage);
        if (ev.stage === 'error') {
          setError(ev.message || ev.stage);
        }
      }
      const peer = (await stream.result) as RemotePeerView;
      if (peer) {
        setAddedPeer(peer);
        void remotePeersClient.state().catch(() => undefined);
      }
    } catch (e) {
      setError(errMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const handlePairCode = async () => {
    const trimmed = pairValue.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setError('');
    setAddedPeer(null);
    try {
      const lower = trimmed.toLowerCase();
      const peer =
        lower.startsWith('nomi-pair://') || lower.startsWith('nomi-phone://')
          ? await remotePeersClient.pairViaPayload({
              url: trimmed,
              ...(name.trim() ? { name: name.trim() } : {}),
            })
          : await remotePeersClient.pairViaShortCode({
              code: trimmed,
              ...(name.trim() ? { name: name.trim() } : {}),
            });
      setAddedPeer(peer);
    } catch (e) {
      setError(errMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const handleSwitchNow = async () => {
    if (!addedPeer) return;
    await switchActiveHost(addedPeer.id);
    onClose();
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      layer="top"
      size="md"
      title={t('ui.chat-settings.remote-connect-title')}
      data-testid="remote-connect-modal"
    >
      <div className={styles.body}>
        <p className={styles.intro}>{t('ui.chat-settings.remote-connect-intro')}</p>

        <SegmentedControl<ConnectTab>
          block
          value={tab}
          onChange={(next) => {
            setTab(next);
            setError('');
          }}
          aria-label={t('ui.chat-settings.remote-connect-title')}
          options={[
            {
              value: 'link',
              label: t('ui.chat-settings.remote-tab-link'),
              testId: 'remote-tab-link',
            },
            {
              value: 'ssh',
              label: t('ui.chat-settings.remote-tab-ssh'),
              testId: 'remote-tab-ssh',
            },
            {
              value: 'pair',
              label: t('ui.chat-settings.remote-tab-pair'),
              testId: 'remote-tab-pair',
            },
          ]}
        />

        {tab === 'link' && (
          <div className={styles.panel}>
            <SegmentedControl<LinkMode>
              size="sm"
              value={linkMode}
              onChange={(next) => {
                setLinkMode(next);
                setError('');
                setCreatedLink('');
              }}
              aria-label={t('ui.chat-settings.remote-tab-link')}
              options={[
                {
                  value: 'import',
                  label: t('ui.chat-settings.remote-link-mode-import'),
                  testId: 'remote-link-mode-import',
                },
                {
                  value: 'create',
                  label: t('ui.chat-settings.remote-link-mode-create'),
                  testId: 'remote-link-mode-create',
                },
              ]}
            />

            {linkMode === 'import' ? (
              <>
                <label className={styles.field}>
                  <span className={styles.label}>{t('ui.chat-settings.remote-link-label')}</span>
                  <Input
                    value={link}
                    onChange={(e) => setLink(e.target.value)}
                    placeholder={t('ui.chat-settings.remote-link-placeholder')}
                    data-testid="remote-link-input"
                  />
                </label>
                <label className={styles.field}>
                  <span className={styles.label}>{t('ui.chat-settings.remote-name-label')}</span>
                  <Input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder={t('ui.chat-settings.remote-name-placeholder')}
                    data-testid="remote-name-input"
                  />
                </label>
                <div className={styles.actions}>
                  <Button
                    variant="primary"
                    disabled={!link.trim() || busy}
                    onClick={() => void handleImportLink()}
                    data-testid="remote-import-submit"
                  >
                    {t('ui.chat-settings.remote-import-btn')}
                  </Button>
                </div>
              </>
            ) : (
              <>
                <label className={styles.field}>
                  <span className={styles.label}>{t('ui.chat-settings.remote-name-label')}</span>
                  <Input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder={t('ui.chat-settings.remote-name-placeholder')}
                    data-testid="remote-name-input"
                  />
                </label>
                <label className={styles.field}>
                  <span className={styles.label}>
                    {t('ui.chat-settings.remote-relay-url-label')}
                  </span>
                  <Input
                    value={relayUrl}
                    onChange={(e) => setRelayUrl(e.target.value)}
                    placeholder={t('ui.chat-settings.remote-relay-url-placeholder')}
                    data-testid="remote-relay-url-input"
                  />
                </label>
                <label className={styles.field}>
                  <span className={styles.label}>
                    {t('ui.chat-settings.remote-relay-access-label')}
                  </span>
                  <Input
                    type="password"
                    value={relayAccessSecret}
                    onChange={(e) => setRelayAccessSecret(e.target.value)}
                    data-testid="remote-relay-secret-input"
                  />
                </label>
                <div className={styles.actions}>
                  <Button
                    variant="primary"
                    disabled={busy}
                    onClick={() => void handleCreateLink()}
                    data-testid="remote-create-submit"
                  >
                    {t('ui.chat-settings.remote-create-btn')}
                  </Button>
                </div>

                {createdLink && (
                  <div className={styles.createdBox}>
                    <p className={styles.warningText}>
                      {t('ui.chat-settings.remote-created-warning')}
                    </p>
                    <div className={styles.linkRow}>
                      <pre className={styles.codeBox} data-testid="remote-created-link">
                        {createdLink}
                      </pre>
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={() => void handleCopyLink()}
                        data-testid="remote-copy-link"
                      >
                        {copied ? t('ui.usage-tools.copied') : t('ui.knowledge-local.copy')}
                      </Button>
                    </div>
                    <p className={styles.hint}>{t('ui.chat-settings.remote-created-cmd-hint')}</p>
                    <pre className={styles.codeBox} data-testid="remote-created-cmd">
                      {`printf '%s\\n' '${createdLink}' | ./nomi-daemon link import --stdin\nNOMI_LINK_FILE=/run/secrets/nomi_link ./nomi-daemon serve`}
                    </pre>
                  </div>
                )}
              </>
            )}
          </div>
        )}

        {tab === 'ssh' && (
          <div className={styles.panel}>
            <div className={styles.field}>
              <span className={styles.label}>{t('ui.chat-settings.remote-ssh-hosts')}</span>
              {sshHosts.length > 0 ? (
                <div className={styles.chipList}>
                  {sshHosts.map((h) => {
                    const selected = sshAlias === h.alias && sshHost === (h.alias || h.hostName);
                    return (
                      <button
                        key={h.alias}
                        type="button"
                        className={styles.chip}
                        data-active={selected || undefined}
                        onClick={() => {
                          setSshHost(h.alias || h.hostName);
                          setSshAlias(h.alias);
                        }}
                        data-testid="remote-ssh-chip"
                      >
                        {h.alias}
                      </button>
                    );
                  })}
                </div>
              ) : (
                <p className={styles.hint}>{t('ui.chat-settings.remote-ssh-no-hosts')}</p>
              )}
            </div>
            <label className={styles.field}>
              <span className={styles.label}>{t('ui.chat-settings.remote-ssh-host-label')}</span>
              <Input
                value={sshHost}
                onChange={(e) => {
                  setSshHost(e.target.value);
                  setSshAlias(undefined);
                }}
                placeholder={t('ui.chat-settings.remote-ssh-host-placeholder')}
                data-testid="remote-ssh-host-input"
              />
            </label>
            <label className={styles.field}>
              <span className={styles.label}>{t('ui.chat-settings.remote-name-label')}</span>
              <Input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('ui.chat-settings.remote-name-placeholder')}
              />
            </label>
            <label className={styles.checkRow}>
              <Checkbox checked={syncRelay} onChange={(e) => setSyncRelay(e.target.checked)} />
              <span>{t('ui.chat-settings.remote-ssh-sync-relay')}</span>
            </label>
            {sshProgress && <p className={styles.progress}>{sshProgress}</p>}
            <div className={styles.actions}>
              <Button
                variant="primary"
                disabled={!sshHost.trim() || busy}
                onClick={() => void handlePairSsh()}
                data-testid="remote-ssh-submit"
              >
                {t('ui.chat-settings.remote-ssh-connect-btn')}
              </Button>
            </div>
          </div>
        )}

        {tab === 'pair' && (
          <div className={styles.panel}>
            <label className={styles.field}>
              <span className={styles.label}>{t('ui.chat-settings.remote-pair-uri-label')}</span>
              <Input
                value={pairValue}
                onChange={(e) => setPairValue(e.target.value)}
                placeholder={t('ui.chat-settings.remote-pair-uri-placeholder')}
                data-testid="remote-pair-input"
              />
            </label>
            <label className={styles.field}>
              <span className={styles.label}>{t('ui.chat-settings.remote-name-label')}</span>
              <Input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('ui.chat-settings.remote-name-placeholder')}
              />
            </label>
            <div className={styles.actions}>
              <Button
                variant="primary"
                disabled={!pairValue.trim() || busy}
                onClick={() => void handlePairCode()}
                data-testid="remote-pair-submit"
              >
                {t('ui.chat-settings.remote-pair-connect-btn')}
              </Button>
            </div>
          </div>
        )}

        {error && (
          <p className={styles.error} role="alert" data-testid="remote-connect-error">
            {error}
          </p>
        )}

        {addedPeer && (
          <div className={styles.successBox} data-testid="remote-connect-success">
            <span className={styles.successText}>
              {t(
                'ui.chat-settings.remote-connect-success',
                addedPeer.name || addedPeer.hostname || addedPeer.id,
              )}
            </span>
            <Button
              size="sm"
              variant="primary"
              onClick={() => void handleSwitchNow()}
              data-testid="remote-switch-now"
            >
              {t('ui.chat-settings.remote-switch-now')}
            </Button>
          </div>
        )}
      </div>
    </Modal>
  );
};
