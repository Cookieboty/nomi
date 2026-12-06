package mobilecp

import (
	"net"
	"os"
	"strings"
)

// SetAdvertisedHost：设置页的「配对链接用的地址」。host 是主机名或 IP（空 = 自动用本机局域网 IPv4），
// 先经 CleanAdvertisedHost 校验：带协议、端口、路径、用户信息、通配符的一律 BAD_INPUT。
//
// 生效范围：之后生成的配对链接改用这个地址；它同时进 Host 白名单（只认这一个名字）
// 与证书的 SAN（用同一把密钥重签，公钥不变，已配对手机的固定值不变）。已经在线的已配对手机
// （直连或经中继）会马上收到 hello.advertised，把通道地址记在配对时的局域网地址旁边，不必重连。
// 认证模型不变：设备 token、一次性配对密钥、Origin / Host 校验、TLS 全部照旧。
func (s *Service) SetAdvertisedHost(host string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	clean, ok := CleanAdvertisedHost(host)
	if !ok {
		return errCode(CodeBadInput, "advertised host must be an IP or a hostname, without scheme, port, path or wildcard")
	}
	// 地址变了 = 证书要覆盖的地址变了：先在内存里换掉，发不出新证书就改回去（不留一个证书覆盖不到的地址）
	s.mu.Lock()
	prev, listening := s.advertised, s.ln != nil
	s.advertised = clean
	s.mu.Unlock()
	if err := s.RefreshCert(); err != nil {
		s.mu.Lock()
		s.advertised = prev
		s.mu.Unlock()
		_ = s.RefreshCert()
		return err
	}
	if err := s.settings.SaveAdvertisedHost(clean); err != nil {
		s.mu.Lock()
		s.advertised = prev
		s.mu.Unlock()
		_ = s.RefreshCert()
		return err
	}
	if prev == clean {
		return nil
	}
	// 广告里的 host 提示跟着变（端口没变，TXT 只是提示，也不广播这个对外地址）
	s.refreshDiscovery()
	// 换地址本身不改认证：已经连着的手机照常在线（它们用的是 token，不是链接里的地址）。
	// 进行中的配对链接作废：它广告的是旧地址，扫了也连不上新名字（只有在监听时才会有配对链接）。
	if listening && s.pairing.active(s.now()) > 0 {
		s.pairing.cancel()
	}
	s.changed()
	// 通知已经在线的已配对手机记下（或丢掉）通道地址，不必等它们下一次重连再调 hello。
	s.pushAdvertised()
	return nil
}

// AdvertisedHost：当前的对外公布地址（空 = 自动用本机局域网 IPv4）
func (s *Service) AdvertisedHost() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.advertised
}

// PreferredHost：配对链接里手机该连的地址：用户填了「对外公布的地址」就用它（用户自己搭的通道，
// Tailscale / Headscale / WireGuard 的地址或 MagicDNS 名、Cloudflare Tunnel 的主机名、frp 的远程地址）；
// 否则是本机非回环 IPv4 里第一个（同一局域网）；都没有就退回回环。
func (s *Service) PreferredHost() string {
	if !s.Enabled() {
		return Loopback
	}
	s.mu.Lock()
	advertised := s.advertised
	s.mu.Unlock()
	if advertised != "" {
		return advertised
	}
	if ips := s.lan(); len(ips) > 0 {
		return ips[0]
	}
	return Loopback
}

// Reachability：hello.reachability / 状态里的可达路径。它是「手机这次是怎么找到电脑的」，
// 不是认证级别：三种路径上的认证、协议与 TLS 固定完全一样。
const (
	// ReachabilityLAN：直连局域网（本机局域网 IPv4）
	ReachabilityLAN = "lan"
	// ReachabilityTunnel：用户自己搭的通道（Tailscale / Headscale / WireGuard / Cloudflare Tunnel / frp……）：
	// 这次连接的 Host 就是用户在设置里填的「对外公布的地址」，不是局域网地址、也不是回环
	ReachabilityTunnel = "tunnel"
	// ReachabilityLoopback：只在本机（开关关着，或没有局域网地址也没填地址）
	ReachabilityLoopback = "loopback"
)

// reachabilityOf：host 属于哪种可达路径
func (s *Service) reachabilityOf(host string) string {
	s.mu.Lock()
	enabled, advertised := s.enabled, s.advertised
	s.mu.Unlock()
	return classifyReachability(host, enabled, advertised, s.lan())
}

// classifyReachability：reachabilityOf 的纯函数部分（不拿锁）：
//   - 回环 / localhost，或者开关关着（只监听回环，这台电脑对外没有别的地址）→ loopback；
//   - 用户填的地址（主机名大小写不敏感；IP 按数值比较）→ tunnel；
//   - 本机现在的局域网地址 → lan；
//   - 别的名字 / 别的 IP（用户没填过的）→ tunnel：手机只能经一条本机不知道名字的通道才到得了这里。
func classifyReachability(host string, enabled bool, advertised string, lan []string) string {
	if !enabled {
		return ReachabilityLoopback
	}
	host = trimBrackets(host)
	if host == "" || strings.EqualFold(host, "localhost") {
		return ReachabilityLoopback
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		return ReachabilityLoopback
	}
	if advertised != "" {
		if aip := net.ParseIP(advertised); aip != nil && ip != nil && aip.Equal(ip) {
			return ReachabilityTunnel
		}
	}
	if ip == nil {
		if advertised != "" && sameHostName(host, advertised) {
			return ReachabilityTunnel
		}
		for _, addr := range lan {
			if strings.EqualFold(host, trimBrackets(addr)) {
				return ReachabilityLAN
			}
		}
		return ReachabilityTunnel
	}
	for _, addr := range lan {
		if aip := net.ParseIP(trimBrackets(addr)); aip != nil && aip.Equal(ip) {
			return ReachabilityLAN
		}
	}
	return ReachabilityTunnel
}

// isBenchmarkFakeIP：RFC 2544（198.18.0.0/15）常见于本地代理软件的 TUN fake-ip 网卡，
// 并非真实的局域网地址，手机无法经它连回电脑。
func isBenchmarkFakeIP(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

func isPrivateLANv4(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 10 ||
		(v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) ||
		(v4[0] == 192 && v4[1] == 168)
}

// isCGNATv4：RFC 6598（100.64.0.0/10）常见于 Tailscale / 运营商 CGNAT 虚拟网络。
func isCGNATv4(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
}

// isVirtualOrTunnelIface：常见的容器、虚拟机网桥与隧道网卡前缀，降权排在真实物理网卡之后。
func isVirtualOrTunnelIface(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	for _, prefix := range []string{
		"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "bridge",
		"utun", "tun", "tap", "wg", "tailscale", "zt", "awdl", "llw", "anpi", "p2p",
	} {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

type lanCandidate struct {
	iface string
	ip    net.IP
}

// rankLANAddresses：把候选局域网 IPv4 按优先级排序并去重：
// 1) 真实物理网卡的 RFC 1918 私网地址；
// 2) 真实物理网卡的其他非 CGNAT IPv4；
// 3) 虚拟/网桥网卡或 CGNAT 地址（保留兜底，避免特殊组网回归）。
func rankLANAddresses(entries []lanCandidate) []string {
	var tier1, tier2, tier3 []string
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		ip := e.ip.To4()
		if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || isBenchmarkFakeIP(ip) {
			continue
		}
		s := ip.String()
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		virtual := isVirtualOrTunnelIface(e.iface)
		switch {
		case !virtual && isPrivateLANv4(ip):
			tier1 = append(tier1, s)
		case !virtual && !isCGNATv4(ip):
			tier2 = append(tier2, s)
		default:
			tier3 = append(tier3, s)
		}
	}
	out := make([]string, 0, len(tier1)+len(tier2)+len(tier3))
	out = append(out, tier1...)
	out = append(out, tier2...)
	out = append(out, tier3...)
	return out
}

// LANAddresses：本机的局域网 IPv4（排除未启用/回环/点对点接口，排除回环、链路本地及 198.18.0.0/15
// 虚拟 fake-ip 段），真实物理网卡上的 RFC 1918 私网地址优先。
func LANAddresses() []string {
	ifaces, err := net.Interfaces()
	if err == nil {
		var entries []lanCandidate
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagPointToPoint != 0 {
				continue
			}
			addrs, aerr := iface.Addrs()
			if aerr != nil {
				continue
			}
			for _, a := range addrs {
				ipn, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				entries = append(entries, lanCandidate{iface: iface.Name, ip: ipn.IP})
			}
		}
		return rankLANAddresses(entries)
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return []string{}
	}
	entries := make([]lanCandidate, 0, len(addrs))
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		entries = append(entries, lanCandidate{ip: ipn.IP})
	}
	return rankLANAddresses(entries)
}

// Hostname：电脑名（给手机显示，不参与认证）
func Hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return h
}

func trimBrackets(h string) string {
	if len(h) >= 2 && h[0] == '[' && h[len(h)-1] == ']' {
		return h[1 : len(h)-1]
	}
	return h
}

func splitList(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			v := s[start:i]
			for len(v) > 0 && (v[0] == ' ' || v[0] == '\t') {
				v = v[1:]
			}
			for len(v) > 0 && (v[len(v)-1] == ' ' || v[len(v)-1] == '\t') {
				v = v[:len(v)-1]
			}
			if v != "" {
				out = append(out, v)
			}
			start = i + 1
		}
	}
	return out
}
