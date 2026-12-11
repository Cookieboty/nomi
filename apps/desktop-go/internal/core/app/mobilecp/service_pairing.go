package mobilecp

import (
	"time"
)

// ---- 设置页 ----

// PairingLinkResult：PairingLinkInfo 的结果；URL 与 Payload 都是口令，不进日志。
type PairingLinkResult struct {
	URL       string
	Payload   string
	ExpiresIn time.Duration
	ViaRelay  bool
}

// PairingLinkInfo：生成配对链接（5 分钟、一次性）。返回的 URL 与 JSON 都是口令（其中的 TLS 固定值是
// 公钥的指纹，不是秘密）：
// 只交给设置页显示 / 编码成二维码，不写日志、不进诊断、不推送给订阅者。
// 中继开着且有地址时，附带一把一次性配对中继密钥并启动临时中继通道。
// 开关关着 / 没在监听时回 FORBIDDEN / UNAVAILABLE；成功或重新生成后推一次 changed()
// （状态里只有 pairingOpen / pairingSecs，没有链接本身）。
func (s *Service) PairingLinkInfo() (PairingLinkResult, error) {
	if !s.Enabled() {
		return PairingLinkResult{}, errCode(CodeForbidden, "phone access is off")
	}
	port := s.Port()
	if port == 0 || s.Addr() == "" {
		return PairingLinkResult{}, errCode(CodeUnavailable, "mobile control service is not running")
	}
	pin := s.TLSPin()
	if pin == "" {
		// 没有证书就没有可以固定的公钥：宁可报错，也不发一条「只能明文连」的配对链接
		return PairingLinkResult{}, errCode(CodeUnavailable, "mobile control TLS is not ready")
	}
	s.mu.Lock()
	r := s.relay
	s.mu.Unlock()
	withRelay := r.Enabled && r.URL != ""
	var pairRelay *PairRelay
	if withRelay {
		pairRelay = &PairRelay{
			URL:    r.URL,
			Access: relayAccessSecret(),
		}
	}
	secret, exp := s.pairing.start(s.now, withRelay)
	p := PairPayload{
		Version: PairPayloadVersion, Host: s.PreferredHost(), Port: port,
		Secret: secret, Hostname: ComputerName(), TLS: &TLSInfo{SPKISHA256: pin},
		Relay: pairRelay,
	}
	payload := EncodePairPayload(p)
	u := "nomi-phone://pair#" + payload
	s.refreshRelay()
	if pairRelay != nil {
		time.AfterFunc(PairingTTL+time.Second, s.refreshRelay)
	}
	s.changed()
	return PairingLinkResult{
		URL:       u,
		Payload:   payload,
		ExpiresIn: exp.Sub(s.now()),
		ViaRelay:  pairRelay != nil,
	}, nil
}

// PairingLink：兼容旧签名（测试与原有调用方用）。
func (s *Service) PairingLink() (url, payload string, expiresIn time.Duration, err error) {
	res, err := s.PairingLinkInfo()
	if err != nil {
		return "", "", 0, err
	}
	return res.URL, res.Payload, res.ExpiresIn, nil
}

// CancelPairing：作废进行中的配对链接（设置页「取消配对」），并推一次 changed()。
// 若带有临时中继通道也会一并收掉。不影响并行的短码配对（短码用 CancelShortCode）。
func (s *Service) CancelPairing() {
	s.pairing.cancel()
	s.refreshRelay()
	s.changed()
}

// ShortCode：生成一组短码（5 分钟、最多 5 次猜错）。明文只在这一次返回里出现，
// 不写日志、不进状态、不进事件。短码本身不能授权：手机 pair.offer 之后，必须由
// 电脑用户调用 ConfirmPair 才会签发令牌。重新生成会作废上一组及其中待确认的请求。
// 开关关着 / 没在监听 / TLS 没就绪时回 FORBIDDEN / UNAVAILABLE。
func (s *Service) ShortCode() (code string, expiresIn time.Duration, err error) {
	if !s.Enabled() {
		return "", 0, errCode(CodeForbidden, "phone access is off")
	}
	if s.Port() == 0 || s.Addr() == "" {
		return "", 0, errCode(CodeUnavailable, "mobile control service is not running")
	}
	if s.TLSPin() == "" {
		return "", 0, errCode(CodeUnavailable, "mobile control TLS is not ready")
	}
	code, exp, displaced := s.short.start(s.now)
	if displaced != nil {
		displaced.finish(nil, errShortCodeCancelled)
	}
	s.changed()
	return code, exp.Sub(s.now()), nil
}

// CancelShortCode：作废进行中的短码与待确认请求（设置页「收起短码」）
func (s *Service) CancelShortCode() {
	if p := s.short.cancel(); p != nil {
		p.finish(nil, errShortCodeCancelled)
	}
	s.changed()
}

// ConfirmPair：电脑用户确认这台正在等待的手机后，才签发设备令牌，并只写回那条
// pair.offer 连接。id 是状态里 pendingPair.id。短码随后作废。
func (s *Service) ConfirmPair(id string) error {
	if id == "" {
		return errShortPendingGone
	}
	p := s.short.takePendingAndVoid(id)
	if p == nil {
		return errShortPendingGone
	}
	dev, token, relay, err := s.devices.issue(p.name, p.digest)
	if err != nil {
		// 短码已作废：把请求结束掉，避免手机一直等
		p.finish(nil, errCode(CodeInternal, "could not store the device credential"))
		s.changed()
		return errCode(CodeInternal, "could not store the device credential")
	}
	s.changed()
	s.refreshRelay()
	p.finish(PairResult{Device: dev, Token: token, Protocol: ProtocolVersion, Relay: relay}, nil)
	return nil
}

// RejectPair：电脑拒绝这台手机。不签发令牌；短码作废（需重新生成）。
func (s *Service) RejectPair(id string) error {
	if id == "" {
		return errShortPendingGone
	}
	p := s.short.takePendingAndVoid(id)
	if p == nil {
		return errShortPendingGone
	}
	p.finish(nil, errCode(CodeForbidden, "pairing was declined"))
	s.changed()
	return nil
}

// abortShortOffer：pair.offer 的连接在确认前结束（手机断开 / 循环退出）。
// 作废短码，不签发令牌。已经 take 走的请求不受影响。
func (s *Service) abortShortOffer(c *conn) {
	p := s.short.takePendingOfAndVoid(c)
	if p == nil {
		return
	}
	p.finish(nil, errShortCodeCancelled)
	s.changed()
}

// Devices：已配对的手机（不含任何 token）
func (s *Service) Devices() []Device {
	devs := s.devices.list()
	r := s.RelayConfig()
	for i := range devs {
		if devs[i].RelayMailbox != "" && r.Enabled && r.URL != "" && devs[i].RelaySyncedURL == r.URL {
			devs[i].RelayReady = true
		}
	}
	return devs
}

// RevokeDevice：电脑（设置页 / 契约 mobileCp.revokeDevice）撤销任意一台手机；它之后再用 token 连一律被拒。
// 不存在的设备回 NOT_FOUND。这是唯一能撤销别的设备的入口：手机协议上的 devices.revoke 只能撤销自己
// （见 protocol.go 的 dispatch / 撤销范围）。
func (s *Service) RevokeDevice(id string) error {
	ok, err := s.devices.revoke(id)
	if err != nil {
		return err
	}
	if !ok {
		return errCode(CodeNotFound, "unknown device")
	}
	s.closeDevice(id)
	// 中继 worker 跟着设备走：撤销后这个邮箱不再连（钥匙串里的 relayKey 也已经删了）
	s.refreshRelay()
	s.changed()
	return nil
}

// State：给设置页 / 事件的状态。没有配对密钥、没有短码、没有 token。
type State struct {
	Enabled      bool     `json:"enabled"`
	Listening    bool     `json:"listening"`
	Address      string   `json:"address"` // 正在监听的地址（开关关着时是 127.0.0.1:端口）
	LANAddresses []string `json:"lanAddresses"`
	// Hostname：界面上显示的电脑名（macOS 用系统「电脑名称」，其它平台用 hostname；
	// 不参与认证，也不是 mDNS 用的那个 hostname，见 computer_name.go）。
	// 侧栏底部的用户入口也用它显示这台机器，不再写死「本地」。
	Hostname string `json:"hostname"`
	// AdvertisedHost：用户在设置里填的「配对链接对外公布的地址」（空 = 自动用本机局域网 IPv4）
	AdvertisedHost string `json:"advertisedHost"`
	// Discoverable：「在局域网里被发现」（mDNS 广告，settings.json 的 mobileCp.discoverable，默认开）。
	// 只在「允许手机连接」开着时生效；它不是凭据（见 discovery.go）。
	Discoverable bool `json:"discoverable"`
	// PairingHost：配对链接现在实际会广告的地址（用户填的那个，或本机第一个局域网 IPv4，或回环）。
	// 给设置页显示「手机会连到这里」用；开关关着时是 127.0.0.1。
	PairingHost string `json:"pairingHost"`
	// PairingReachability：PairingHost 对应的可达路径："lan"（局域网）/ "tunnel"（用户自己搭的通道）/
	// "loopback"（只在本机，手机连不上）
	PairingReachability string `json:"pairingReachability"`
	PairingOpen         bool   `json:"pairingOpen"` // 有进行中的配对链接
	PairingSecs         int64  `json:"pairingSecs"` // 还剩几秒
	// ShortCodeOpen / ShortCodeSecs：有进行中的短码（状态里没有短码本身）
	ShortCodeOpen bool  `json:"shortCodeOpen"`
	ShortCodeSecs int64 `json:"shortCodeSecs"`
	// PendingPair：正在等电脑确认的手机（只有 id 与显示名；没有短码、没有令牌）
	PendingPair *PendingPair `json:"pendingPair,omitempty"`
	Devices     []Device     `json:"devices"`
	// TLSPin：控制服务证书公钥的固定值（SPKI 的 SHA-256 hex）。公共信息，配对链接里也是它；
	// 设置页显示指纹给用户核对，手机 App 按它固定证书。
	TLSPin string `json:"tlsPin"`
	// Relay：可选的自托管中继（默认关；只转发密文，不是真相源）：设置 + 连接状态
	Relay RelayState `json:"relay"`
	// Push：可选的推送提醒（默认关；只发到用户自己的 ntfy，正文不带会话内容）
	Push PushState `json:"push"`
	// FileTransfer：落盘位置与单文件上限（没有文件内容、没有临时路径）
	FileTransfer FileTransferState `json:"fileTransfer"`
}

// RelayState：设置页看到的中继（设置 + 连接状态）。没有访问口令本身、没有 relayKey、没有邮箱名。
type RelayState struct {
	RelayConfig
	RelayStatus
}

func (s *Service) State() State {
	s.mu.Lock()
	enabled, addr := s.enabled, ""
	if s.ln != nil {
		addr = s.ln.Addr().String()
	}
	s.mu.Unlock()
	left := s.pairing.active(s.now())
	shortLeft := s.short.active(s.now())
	host := s.PreferredHost()
	devs := s.Devices()
	readyCount := 0
	for i := range devs {
		if devs[i].RelayReady {
			readyCount++
		}
	}
	relayState := RelayState{RelayConfig: s.RelayConfig(), RelayStatus: s.RelayStatus()}
	relayState.Ready = readyCount
	st := State{
		Enabled: enabled, Listening: addr != "", Address: addr,
		LANAddresses:   []string{},
		Hostname:       ComputerName(),
		AdvertisedHost: s.AdvertisedHost(),
		Discoverable:   s.Discoverable(),
		PairingHost:    host, PairingReachability: s.reachabilityOf(host),
		PairingOpen: left > 0, PairingSecs: int64(left.Seconds()),
		ShortCodeOpen: shortLeft > 0, ShortCodeSecs: int64(shortLeft.Seconds()),
		PendingPair:  s.short.pendingView(),
		Devices:      devs,
		TLSPin:       s.certs.pin(),
		Relay:        relayState,
		Push:         s.PushState(),
		FileTransfer: s.files.state(),
	}
	if enabled {
		if lans := s.lan(); len(lans) > 0 {
			st.LANAddresses = lans
		}
	}
	return st
}
