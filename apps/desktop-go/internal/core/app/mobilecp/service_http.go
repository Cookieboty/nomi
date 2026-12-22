package mobilecp

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/coder/websocket"
)

// serve：这个 HTTPS 服务只说 WebSocket（mobilecp.v1）：每个连接都要认证——要么是配对（唯一允许在认证前
// 调用的方法），要么带设备 token。手机端只有原生 App（apps/mobile），不提供任何网页、静态文件或证书下载：
// 普通 HTTP 请求一律 404（不暴露版本、不设缓存）。
//
// 明文 HTTP 到不了这里：监听上就是 TLS（见 bind）。
func (s *Service) serve(w http.ResponseWriter, r *http.Request) {
	s.httpWG.Add(1)
	defer s.httpWG.Done()
	if !isUpgrade(r) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	s.serveWS(w, r)
}

func isUpgrade(r *http.Request) bool {
	if r.Header.Get("Sec-WebSocket-Key") != "" || r.Header.Get("Sec-WebSocket-Version") != "" {
		return true
	}
	for _, v := range splitList(r.Header.Get("Connection")) {
		if strings.EqualFold(v, "upgrade") {
			return true
		}
	}
	return false
}

// serveWS：升级前就挡掉：Host 不是自己、没有子协议（浏览器的简单跨站请求带不了）、
// 带了 Origin（只有浏览器里的网页会带）、token 不对。
func (s *Service) serveWS(w http.ResponseWriter, r *http.Request) {
	if !s.hostsHeaderOK(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var token string
	hasProto := false
	if raw := r.Header.Get("Sec-WebSocket-Protocol"); raw != "" {
		for _, p := range splitList(raw) {
			switch {
			case p == Protocol:
				hasProto = true
			case len(p) > len(tokenPrefix) && p[:len(tokenPrefix)] == tokenPrefix:
				token = p[len(tokenPrefix):]
			}
		}
	}
	if !hasProto {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// 来源：手机只有原生 App，它不带 Origin。任何带 Origin 的握手都来自浏览器里的网页（这里不提供网页），
	// 一律 403，哪怕 token 有效：偷到 token 的网页也连不进来。
	if r.Header.Get("Origin") != "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	opts := &websocket.AcceptOptions{Subprotocols: []string{Protocol}, CompressionMode: websocket.CompressionDisabled}
	var dev *Device
	if token != "" {
		d, ok := s.devices.authenticate(token)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		dev = d
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &conn{s: s, reason: s.reachabilityForRequest(r), ctx: ctx, cancel: cancel}
	c.setDevice(dev)
	// 先登记再升级：锁内复检停止状态与设备未被撤销（开关关闭时回环上带有效 token 的本机连接仍放行）
	s.mu.Lock()
	if s.stopped || (dev != nil && !s.devices.exists(dev.ID)) {
		s.mu.Unlock()
		cancel()
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	ws, err := websocket.Accept(w, r, opts)
	if err != nil {
		c.cancel()
		s.forget(c)
		return
	}
	c.t = newWSTransport(ws)
	if ctx.Err() != nil {
		// 升级期间被叫停了：不进读循环
		s.forget(c)
		return
	}
	if wsKeepaliveInterval > 0 {
		go keepaliveWS(ctx, ws, c.cancel)
	}
	// 已配对手机连上时立即推送 mobilecp.changed，让桌面设置页即时更新 lastSeenAt（不再停留「还没连接过」）。
	if dev != nil {
		s.changed()
	}
	defer func() {
		c.cancel()
		s.forget(c)
	}()
	c.loop(ctx)
}

func (s *Service) forget(c *conn) {
	s.mu.Lock()
	delete(s.conns, c)
	stopped := s.stopped
	s.mu.Unlock()
	if c.t != nil {
		c.t.Close()
	}
	if !stopped && c.device() != nil && s.devices.exists(c.device().ID) {
		// 设备仍在名单里：断开要推一次，让设置页更新 lastSeen / 在线状态。
		// 已经撤销的设备由 RevokeDevice 推过最终状态，这里再推会多一条重复的 mobileCp.changed。
		s.changed()
	}
}

// hostsHeaderOK：Host 必须是服务器自己的地址：回环（127.0.0.1 / ::1 / localhost）、IP 字面量（与以前一样），
// 或者用户在设置里填的「对外公布的地址」（主机名：只认这一个名字，见 host.go）。
// 这挡掉 DNS 重绑定 / 里外不对称的地址（别的域名不解析、不认），配对密钥因此不会被导到别的名字下：
// 随机的域名、用户没填过的隧道主机名一律不认。填了主机名不等于放开任意 IP：IP 字面量照旧全部接受。
func (s *Service) hostsHeaderOK(r *http.Request) bool {
	s.mu.Lock()
	enabled, advertised := s.enabled, s.advertised
	s.mu.Unlock()
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = trimBrackets(host)
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	if net.ParseIP(host) != nil {
		return true
	}
	// 主机名：只认用户填的那一个（大小写不敏感，别的名字不解析、不放行）。
	// 开关关着时不认：那时只监听回环，手机上根本到不了（与以前一样只认回环）。
	return enabled && advertised != "" && sameHostName(host, advertised)
}

// closeConns：断开所有连接（撤销设备、关闭开关时）
func (s *Service) closeConns() {
	s.mu.Lock()
	conns := s.conns
	s.conns = map[*conn]struct{}{}
	s.mu.Unlock()
	for c := range conns {
		c.cancel()
	}
}

// closeDevice：断开用某台手机 token 连着的连接（撤销后立即生效）
func (s *Service) closeDevice(id string) {
	s.mu.Lock()
	var hit []*conn
	for c := range s.conns {
		if dev := c.device(); dev != nil && dev.ID == id {
			hit = append(hit, c)
		}
	}
	s.mu.Unlock()
	for _, c := range hit {
		c.cancel()
	}
}
