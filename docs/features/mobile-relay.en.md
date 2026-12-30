# Host your own Nomi mobile relay

[简体中文](mobile-relay.md) · [Other remote access options](mobile-control-reachability.md)

**The Linux server runs the standalone `mobilecp-relay` binary. It needs no Nomi app, Go toolchain, or Git checkout.** Keep Nomi running on your own computer, awake and online, and pair the Nomi app on your phone.

Both devices make outbound connections. If direct access fails, the relay forwards end-to-end encrypted traffic. The same `mobilecp-relay` binary also relays desktop-to-desktop and desktop-to-`nomi-daemon` connections (including `nomi-link://v1` static links) with zero relay changes; see [Remote computers & headless](remote-computers.md). It sees IPs, mailbox IDs, traffic sizes, and timing. It cannot read messages, files, or device tokens and does not queue offline messages. Relaying is off by default. Nomi operates no public relay.

## 1. Prepare the standalone bundle locally

**Skip compilation if you already have the bundle.** Check the server with `uname -m`. The examples target `x86_64`. For `aarch64`, replace `amd64` with `arm64` throughout.

To build from source, run the [build script](../../apps/desktop-go/cmd/mobilecp-relay/deploy/build.sh) from the [repository root](https://github.com/nomi-agents/nomi) on a Mac or Linux computer with [Go](../../apps/desktop-go/go.mod) and tar. It cross-compiles only the relay.

```bash
sh apps/desktop-go/cmd/mobilecp-relay/deploy/build.sh amd64
```

Upload the bundle using your own SSH username and host.

```bash
scp mobilecp-relay-linux-amd64.tar.gz user@relay.example.com:~/
```

## 2. Start the relay on the Linux server

Run the remaining deployment steps on the server. These scripts use systemd 250 or later, tar, OpenSSL, and curl. Point your domain at the server and open TCP 443. The relay binds to `127.0.0.1:47910`. Keep 47910 private and leave home router ports closed.

```bash
mkdir -p ~/mobilecp-relay-deploy
tar -xzf ~/mobilecp-relay-linux-amd64.tar.gz -C ~/mobilecp-relay-deploy
cd ~/mobilecp-relay-deploy
sudo sh install.sh
```

The [installer](../../apps/desktop-go/cmd/mobilecp-relay/deploy/install.sh) enables the systemd service at boot and checks local health. Once it prints `ok`, read `/etc/mobilecp-relay/access-secret` in a trusted terminal and store the secret in a password manager. The two devices generate their own pairing keys. Keep the secret and QR code private.

## 3. Choose one reverse proxy

### Nginx with an existing certificate

Edit the bundled [nginx.conf](../../apps/desktop-go/cmd/mobilecp-relay/deploy/nginx.conf). Replace every `relay.example.com` and check both certificate paths. This assumes Nginx includes `/etc/nginx/conf.d/*.conf`. Check for an existing site before installing and reload only if validation passes.

```bash
sudo install -m 0644 nginx.conf /etc/nginx/conf.d/mobilecp-relay.conf
sudo nginx -t && sudo systemctl reload nginx
```

### Caddy with automatic HTTPS

Allow TCP 80. Add the bundled [Caddyfile](../../apps/desktop-go/cmd/mobilecp-relay/deploy/Caddyfile) site block to your existing `/etc/caddy/Caddyfile` using your own domain. Keep existing sites intact.

```bash
sudo caddy validate --config /etc/caddy/Caddyfile && sudo systemctl reload caddy
```

### Health checks and service management

```bash
mobilecp-relayctl check
mobilecp-relayctl check https://relay.example.com
sudo mobilecp-relayctl status
sudo mobilecp-relayctl logs
```

Both checks should print `ok`. Run `sudo mobilecp-relayctl restart` to restart, or substitute `stop` or `start`. To upgrade, extract the new bundle and rerun the installer. It keeps the existing secret. Health checks verify HTTP connectivity. Use your phone to test WebSocket authentication and pairing.

## 4. Connect your computer and phone

1. On desktop, open **Settings → Experimental features**, enable **Allow phone connections**, and confirm the experimental feature prompt.
2. Under **Relay (recommended)**, enter `wss://relay.example.com` and the access secret from step 2. Enable **Connect through relay**. Omit the `/healthz` and `/v1/mailbox/` paths.
3. On a **new phone**, scan a fresh pairing QR code generated after enabling the relay. QR pairing works across networks. Short codes require the same LAN. For an **already paired phone**, open the app on the same Wi-Fi to sync the settings. Pair again if the desktop reports a missing relay key.
4. Turn off Wi-Fi on the phone and reconnect over cellular. Check the connection status for the relay indicator and open an existing session to confirm recent updates appear. A working direct connection, including a VPN or tunnel, takes priority.

## Troubleshooting and maintenance

| Symptom                                          | What to check                                                                                                                      |
| ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- |
| Local health check passes but public check fails | Verify DNS, firewall rules, certificates, and proxy logs. Run the proxy and relay on the same server.                              |
| Health checks pass but the client fails          | Check the `wss://` URL and secret. Forward WebSocket upgrades and preserve `Sec-WebSocket-Protocol`. Keep that header out of logs. |
| Only works on Wi-Fi                              | Keep the computer awake, check the desktop relay status, and sync the phone on the same Wi-Fi after changing the URL or secret.    |

After rotating the secret file, run `sudo systemctl restart mobilecp-relay` and update both devices. A restart disconnects existing clients. To retire the relay, turn off **Connect through relay** on desktop and run `sudo systemctl disable --now mobilecp-relay`. Revoke any lost phone on the desktop.

[Server flags and nginx example](../../apps/desktop-go/cmd/mobilecp-relay/README.md) · [Remote computers & headless](remote-computers.md) · [Protocol and security design](../design/mobile-control-plane.md)
