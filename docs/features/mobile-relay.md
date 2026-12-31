# 自建 Nomi 手机中继

[English](mobile-relay.en.md) · [手机远程连接](mobile-control-reachability.md)

**Linux 中继机只运行独立程序 `mobilecp-relay`，无需安装 Nomi、Go 或 Git。** Nomi 桌面端仍在你自己的电脑上运行，手机用 Nomi App 配对。电脑需保持唤醒并联网。

电脑和手机各自向中继发起出站连接。只有直连失败时才通过中继交换端到端加密的消息。同一套 `mobilecp-relay` 服务也支持桌面端连接另一台 Nomi 电脑或 Linux 无头服务端（`nomi-daemon`，包括 `nomi-link://v1` 固定连接串），无需修改中继程序，见 [跨机连接与无头服务器](remote-computers.md)。中继能看到 IP、邮箱标识、流量大小和时间，看不到会话正文、文件内容或设备令牌，也不会保存离线消息。中继默认关闭，Nomi 不提供公共中继。

## 1. 在本地准备独立部署包

**已有部署包可以跳过编译。** 先在服务器用 `uname -m` 查看架构。下文以 `x86_64` 为例，若为 `aarch64`，把命令中的 `amd64` 换成 `arm64`。

需要打包时，在有 [Go](../../apps/desktop-go/go.mod) 和 tar 的本地电脑上，从 [Nomi 源码](https://github.com/nomi-agents/nomi)根目录运行[构建脚本](../../apps/desktop-go/cmd/mobilecp-relay/deploy/build.sh)。它只编译中继，支持在 macOS 或 Linux 上交叉编译。

```bash
sh apps/desktop-go/cmd/mobilecp-relay/deploy/build.sh amd64
```

把部署包上传到服务器，替换示例用户名和主机名。

```bash
scp mobilecp-relay-linux-amd64.tar.gz user@relay.example.com:~/
```

## 2. 在 Linux 服务器上启动中继

以下步骤在服务器上执行。示例使用 systemd 250 或更高版本、tar、OpenSSL 和 curl。准备域名指向服务器，开放 TCP 443。中继只监听 `127.0.0.1:47910`，不用对外开放 47910 或转发家中电脑的端口。

```bash
mkdir -p ~/mobilecp-relay-deploy
tar -xzf ~/mobilecp-relay-linux-amd64.tar.gz -C ~/mobilecp-relay-deploy
cd ~/mobilecp-relay-deploy
sudo sh install.sh
```

[安装脚本](../../apps/desktop-go/cmd/mobilecp-relay/deploy/install.sh)注册 systemd 服务、设置开机启动并检查本机健康状态。看到 `ok` 后，用受信任的终端读取 `/etc/mobilecp-relay/access-secret`，将文件里的口令保存在密码管理器中。配对密钥由两端自动生成。请勿分享口令或配对二维码。

## 3. 选择一种反向代理

### Nginx 已有证书

编辑包里的 [nginx.conf](../../apps/desktop-go/cmd/mobilecp-relay/deploy/nginx.conf)，替换所有 `relay.example.com` 并核对证书和私钥路径。以下示例假设 Nginx 已加载 `/etc/nginx/conf.d/*.conf`。先检查同名站点是否已存在，测试成功再重载。

```bash
sudo install -m 0644 nginx.conf /etc/nginx/conf.d/mobilecp-relay.conf
sudo nginx -t && sudo systemctl reload nginx
```

### Caddy 自动申请证书

放行 TCP 80，把包内 [Caddyfile](../../apps/desktop-go/cmd/mobilecp-relay/deploy/Caddyfile) 的站点块加到现有 `/etc/caddy/Caddyfile`，替换域名并保留原站点。

```bash
sudo caddy validate --config /etc/caddy/Caddyfile && sudo systemctl reload caddy
```

### 健康检查与日常管理

```bash
mobilecp-relayctl check
mobilecp-relayctl check https://relay.example.com
sudo mobilecp-relayctl status
sudo mobilecp-relayctl logs
```

两次检查都应返回 `ok`。还可以用 `sudo mobilecp-relayctl restart` 重启，或将 `restart` 换成 `stop`、`start`。升级时解压新包后重新运行安装脚本，原访问口令会保留。健康检查只验证 HTTP 链路，还要用手机验证 WebSocket 和配对。

## 4. 连接桌面端和手机

1. 在电脑的 **设置 → 实验性功能** 打开 **允许手机连接**，确认实验性功能提示。
2. 在 **外网访问 → 中继（推荐）** 填写 `wss://relay.example.com`，填入安装脚本生成的访问口令，打开 **通过中继连接**。地址只填到域名，不加 `/healthz` 或 `/v1/mailbox/`。
3. **新手机**用 Nomi App 扫描开启中继后新生成的配对二维码。扫码可以跨网络配对，短码限同一局域网。**已绑定的手机**先在同一 Wi-Fi 下打开 App 同步配置。若桌面提示旧设备缺少中继密钥，请重新扫码。
4. 手机关掉 Wi-Fi，切换到蜂窝网络后重新连接。在没有其他直连通道时，手机会显示 **经中继**。打开一个已有会话，确认能看到最新内容。若已配置 VPN 或隧道，直连成功时会优先使用直连。

## 排查与维护

| 现象                         | 检查方法                                                                                                              |
| ---------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| 本机正常，公网健康检查失败   | 核对域名解析、防火墙、证书与 代理日志，确认代理和中继在同一台服务器上。                                               |
| 健康检查成功，客户端连接失败 | 检查地址是否为 `wss://`、口令是否一致。代理需支持 WebSocket 升级并保留 `Sec-WebSocket-Protocol`，避免记录该头的内容。 |
| 同一 Wi-Fi 可用，外出后离线  | 确认桌面没有休眠、中继已连接，手机已同步配置。更换地址或口令后，在同一 Wi-Fi 下重新同步。                             |

更换口令文件后执行 `sudo systemctl restart mobilecp-relay`，再更新桌面端和手机。重启会中断现有连接。停用时先在桌面关闭 **通过中继连接**，再执行 `sudo systemctl disable --now mobilecp-relay`。手机遗失时，在桌面端撤销该设备的配对。

[服务参数与 nginx 示例](../../apps/desktop-go/cmd/mobilecp-relay/README.md) · [跨机连接与无头服务器](remote-computers.md) · [协议与安全设计](../design/mobile-control-plane.md)
