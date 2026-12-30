package mobilecp

import (
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
)

// Loopback：开关关闭时唯一的监听地址（默认行为：和今天一样，只在本机回环上有个口子）
const Loopback = "127.0.0.1"

// 与现有契约服务端同一口径：握手必须带子协议 mobilecp.v1；token 放在子协议里
// （浏览器不能给 WebSocket 自定义请求头）。
const tokenPrefix = "mobilecp-token."

// Options
type Options struct {
	// UserData：设备元信息写 <UserData>/mobile-control/devices.json
	UserData string
	// SettingsFile：开关所在文件（通常 <UserData>/settings.json，见 SettingsStore）
	SettingsFile string
	// Port：固定端口（0 = 让系统分配）；有设备配对后跟着上次的端口走，手机不用重新配对
	Port int
	// Now：测试注入时钟
	Now func() time.Time
	// LANAddresses：本机的局域网 IPv4（给配对链接选 host；测试可注入）
	LANAddresses func() []string
	// Sessions：电脑侧会话的窄接口（切片 2）。nil = 会话类方法回 UNAVAILABLE（仍可配对、管设备）
	Sessions SessionSource
	// FileRoot：文件传输的根目录（空 = 用户文档下的「Nomi Mobile」）。测试注入，避免写到真的文档目录。
	FileRoot string
	// ContractRouter：可选，供已鉴权的桌面主控连接通过 framechunk.v1 访问 host-routable 契约过程。
	ContractRouter *contract.Router
	// ServeChatAsset：可选，供远端资产代理通过 framechunk.v1 拉取 chat-asset 图片字节。
	ServeChatAsset func(rawURL string) (status int, contentType string, body []byte)
}

// Service：手机控制面。
//
// 监听地址只由开关决定：关闭 = 127.0.0.1（连通了也没有任何方法可用，pair 回 FORBIDDEN），
// 开启 = 0.0.0.0（每个连接都要认证：配对密钥，或设备 token）。
// 不存在「只听局域网不认证」或「藏着 URL 当密码」的形态。
//
// 两种监听都只说 TLS（HTTPS + WSS，见 tls.go）：0.0.0.0 上没有任何明文 HTTP / WebSocket 口，
// TLS 起不来就不监听，不回退到明文。
type Service struct {
	dir      string
	settings *SettingsStore
	want     int
	now      func() time.Time
	lan      func() []string
	publish  func(event string, data any)

	pairing *pairingStore
	// short：短码配对（与配对链接并行；令牌只在电脑确认后签发，见 shortcode.go）
	short   *shortCodeStore
	devices *deviceStore
	// certs：控制端口的长期密钥与自签证书（userData/mobile-control/tls/；见 tls.go）
	certs *certStore
	// sessions：会话门面（列表 / 历史 / 订阅 / 发送 / 取消 / 批准）；src 可以为 nil
	sessions *sessionFacade
	// discovery：可选的 mDNS 广告（只公布公开信息；新手机仍然要配对链接，见 discovery.go）
	discovery *Discovery
	// relay：可选中继的设置（默认关；由 mu 保护，见 relayconfig.go / relay.go）
	relay RelaySettings
	// relaySched：中继的调度表（每台设备一个 worker；由 mu 保护，见 relay.go 的 relays）
	relaySched *relayScheduler
	// push：可选的推送提醒（默认关；自己的锁，见 push.go）
	push *pusher
	// files：手机 <-> 电脑的文件传输（只走已鉴权的连接，见 files.go）
	files *fileStore
	// imgUploads：会话多模态截图分块暂存（仅在 conn 生命周期内存在，见 sessions_ext.go）
	imgUploads *imageUploadStore
	// voiceUploads：手机端录音分块暂存（仅在 conn 生命周期内存在，见 voice_transcribe.go）
	voiceUploads *voiceUploadStore
	// contractRouter / serveChatAsset：可选，供远程桌面主控连接访问白名单契约与资产代理
	contractRouter *contract.Router
	serveChatAsset func(rawURL string) (status int, contentType string, body []byte)

	opMu    sync.Mutex // 串行化启停 / 换绑监听 / 对外地址配置变更
	mu      sync.Mutex
	enabled bool
	// advertised：用户自己填的「配对链接对外公布的地址」（settings.json 的 mobileCp.advertisedHost）；
	// 空 = 用本机第一个局域网 IPv4。见 host.go 与 docs/features/mobile-control-reachability.md。
	advertised    string
	stopped       bool // Stop 过：不再绑定新的监听（Stop 可重复调用）
	ln            net.Listener
	srv           *http.Server
	httpWG        sync.WaitGroup
	port          int // 正在监听（或上次监听的）端口
	persistedPort int // 已写入 settings.json mobileCp.port 的端口
	conns         map[*conn]struct{}
	// onChanged：开关变化后回调（宿主据此重建手机页面 / 托盘等；可为空）
	onChanged []func()
}

func New(o Options) *Service {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	lan := o.LANAddresses
	if lan == nil {
		lan = LANAddresses
	}
	dir := filepath.Join(o.UserData, "mobile-control")
	d := newDiscovery(dir)
	s := &Service{
		dir:        dir,
		discovery:  d,
		settings:   NewSettingsStore(o.SettingsFile),
		want:       o.Port,
		now:        now,
		lan:        lan,
		pairing:    &pairingStore{},
		short:      &shortCodeStore{},
		devices:    newDeviceStore(filepath.Join(dir, deviceStoreFile), now),
		certs:      newCertStore(filepath.Join(dir, TLSDir), Hostname(), now),
		conns:      map[*conn]struct{}{},
		port:       o.Port,
		sessions:   &sessionFacade{src: o.Sessions, hub: newLiveHub()},
		files:        newFileStore(o.FileRoot, nil),
		imgUploads:     newImageUploadStore(),
		voiceUploads:   newVoiceUploadStore(),
		contractRouter: o.ContractRouter,
		serveChatAsset: o.ServeChatAsset,
	}
	settings := s.settings.Load()
	s.enabled = settings.AllowPhone
	s.advertised = settings.AdvertisedHost
	s.relay = settings.Relay
	s.push = newPusher(settings.Push)
	s.persistedPort = settings.Port
	if o.Port == 0 && settings.Port > 0 {
		s.port = settings.Port
	}
	d.intent = settings.Discoverable
	d.refreshFn = s.refreshDiscovery
	d.onNetworkChangeFn = s.onLANNetworkChange
	return s
}

// OnChanged：订阅「开关变了」（通道里推 mobilecp.changed 的同一份状态）
func (s *Service) OnChanged(fn func()) { s.onChanged = append(s.onChanged, fn) }

func (s *Service) changed() {
	for _, fn := range s.onChanged {
		fn()
	}
	if s.publish != nil {
		s.publish("mobilecp.changed", s.State())
	}
}

// SetPublisher：把状态变化推给对话窗口（= router.Emit("mobilecp.changed", …)）
func (s *Service) SetPublisher(publish func(event string, data any)) { s.publish = publish }

// SourceEvent：把电脑上的一件事交给门面——toSession 的会话记进水位、推给订阅了它的手机
// （见 sessions.go 的 SourceEvent）。可以在任意 goroutine 上调；门面没接真相源 / 会话 id 不对时什么也不做。
func (s *Service) SourceEvent(toSession string, ev SourceEvent) {
	if s == nil || s.sessions == nil {
		return
	}
	s.sessions.sourceEvent(toSession, ev)
	if validSessionID(toSession) {
		if ev.Type == EventUpdate {
			d := withSession(toSession, ev.Summary)
			d["type"] = EventUpdate
			s.broadcastOtherSessions(toSession, EventUpdate, d)
		}
		s.pushFromEvent(toSession, ev)
	}
}

// broadcastOtherSessions：把桌面实时事件发给所有已认证、但当前未订阅 exceptSessionID 的在线手机
// （正在订阅 exceptSessionID 的连接已通过 liveHub 收到带 seq 水位的同类流事件或页面本身已展示，不重复发）。
func (s *Service) broadcastOtherSessions(exceptSessionID, event string, data map[string]any) {
	s.mu.Lock()
	if !s.enabled || s.stopped {
		s.mu.Unlock()
		return
	}
	targets := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		if c.device() != nil && c.subscribed() != exceptSessionID {
			targets = append(targets, c)
		}
	}
	s.mu.Unlock()
	for _, c := range targets {
		c.push(serverFrame{Event: event, Data: data})
	}
}

// BroadcastBotEvent 将 Bot / 黑板实时变更推给所有已认证的在线手机（不推给未认证配对连接）。
func (s *Service) BroadcastBotEvent(event string, data map[string]any) {
	if s == nil {
		return
	}
	payload := map[string]any{"type": event}
	for k, v := range data {
		payload[k] = v
	}
	s.mu.Lock()
	if !s.enabled || s.stopped {
		s.mu.Unlock()
		return
	}
	targets := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		if c.device() != nil {
			targets = append(targets, c)
		}
	}
	s.mu.Unlock()
	for _, c := range targets {
		c.push(serverFrame{Event: event, Data: payload})
	}
}

// advertisedEventData：hello.advertised 与 hello 共用的对外公布地址字段。
// 没填地址，或控制服务没在监听（没有可连的端口）时，不带 advertisedHost / port（手机据此丢掉已记的通道地址）。
func (s *Service) advertisedEventData() map[string]any {
	d := map[string]any{"type": EventAdvertised}
	host := s.AdvertisedHost()
	if host == "" {
		return d
	}
	if port := s.listenPort(); port > 0 {
		d["advertisedHost"] = host
		d["port"] = port
	}
	return d
}

// pushAdvertised：把当前对外公布地址推给所有已认证的在线手机（含经中继的连接）。
// 未认证的配对连接收不到（conn.device 为空），地址也不进未认证广播。
func (s *Service) pushAdvertised() {
	data := s.advertisedEventData()
	s.mu.Lock()
	if !s.enabled || s.stopped {
		s.mu.Unlock()
		return
	}
	targets := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		if c.device() != nil {
			targets = append(targets, c)
		}
	}
	s.mu.Unlock()
	for _, c := range targets {
		c.push(serverFrame{Event: EventAdvertised, Data: data})
	}
}

// lanEventData：hello.lan 推送载荷，包含电脑当前局域网地址列表与监听端口。
func (s *Service) lanEventData() map[string]any {
	d := map[string]any{"type": EventLAN}
	if !s.Enabled() {
		return d
	}
	if port := s.listenPort(); port > 0 {
		if lans := s.lan(); len(lans) > 0 {
			d["lanAddresses"] = lans
			d["lanPort"] = port
		}
	}
	return d
}

// pushLAN：向所有已认证的在线手机（含经中继的连接）推送最新局域网地址与端口。
func (s *Service) pushLAN() {
	data := s.lanEventData()
	s.mu.Lock()
	if !s.enabled || s.stopped {
		s.mu.Unlock()
		return
	}
	targets := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		if c.device() != nil {
			targets = append(targets, c)
		}
	}
	s.mu.Unlock()
	for _, c := range targets {
		c.push(serverFrame{Event: EventLAN, Data: data})
	}
}

// pushRelayUpdated：中继设置变动后，为每台已认证在线手机生成各自的非秘密 RelayInfo 并推送。
func (s *Service) pushRelayUpdated() {
	s.mu.Lock()
	if !s.enabled || s.stopped {
		s.mu.Unlock()
		return
	}
	type target struct {
		c   *conn
		dev Device
	}
	targets := make([]target, 0, len(s.conns))
	for c := range s.conns {
		if dev := c.device(); dev != nil {
			targets = append(targets, target{c: c, dev: *dev})
		}
	}
	s.mu.Unlock()
	for _, item := range targets {
		info := s.relayInfo(item.dev)
		data := map[string]any{
			"type":    EventRelayUpdated,
			"enabled": info.Enabled,
		}
		if info.URL != "" {
			data["url"] = info.URL
		}
		if info.AccessSecret != "" {
			data["accessSecret"] = info.AccessSecret
		}
		if info.Mailbox != "" {
			data["mailbox"] = info.Mailbox
		}
		// 只推送新配置；Ready 要等手机侧确认（relay.info / 认证 / 配对），不能在推送时提前 markRelaySynced。
		item.c.push(serverFrame{Event: EventRelayUpdated, Data: data})
	}
}

// onLANNetworkChange：局域网地址变化时联动刷新 TLS 证书 SAN、mDNS 广告、推送最新 LAN 地址并唤醒中继重连。
func (s *Service) onLANNetworkChange() {
	if s == nil {
		return
	}
	if err := s.RefreshCert(); err != nil {
		log.Printf("[mobilecp] refresh cert on network change: %v", err)
	}
	s.refreshDiscovery()
	s.pushLAN()
	s.nudgeRelay()
}

// Enabled：开关（「允许手机连接」）
func (s *Service) Enabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled
}

// Start：按当前开关开始监听。开关关着 = 只听 127.0.0.1。
// 已经在监听时按新状态重新绑定。
func (s *Service) Start() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	allow, stopped := s.enabled, s.stopped
	s.mu.Unlock()
	if stopped {
		return errors.New("mobile control service is stopped")
	}
	if err := s.RefreshCert(); err != nil {
		return err
	}
	err := s.bind(allow)
	s.refreshDiscovery()
	s.refreshRelay()
	return err
}

// Stop：停止服务并断开所有手机（进程退出时调用）；同时撤回 mDNS 广告与等待在途推送结束。
func (s *Service) Stop() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	s.stopped = true
	ln, srv := s.ln, s.srv
	s.ln, s.srv = nil, nil
	s.mu.Unlock()
	if srv != nil {
		_ = srv.Close() // 关监听并断开还没升级的 HTTP 连接
	} else if ln != nil {
		_ = ln.Close()
	}
	s.closeConns()
	s.stopRelay()
	if s.discovery != nil {
		s.discovery.Close()
	}
	s.cancelPushes()
	s.waitHTTPBounded(500 * time.Millisecond)
	s.waitRelayBounded(500 * time.Millisecond)
	s.waitPushesBounded(500 * time.Millisecond)
}

func (s *Service) waitHTTPBounded(timeout time.Duration) {
	waitWGBounded(&s.httpWG, timeout)
}

func waitWGBounded(wg *sync.WaitGroup, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	if timeout <= 0 {
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// SetAllowPhone：设置页的「允许手机连接」。开 = 绑到局域网（仅限电脑上的有效局域网地址），
// 关 = 断开所有手机、撤销的设备凭据不清（重新打开后它们还能连）、再绑回 127.0.0.1。
func (s *Service) SetAllowPhone(allow bool) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.settings.Save(allow); err != nil {
		return err
	}
	s.mu.Lock()
	was := s.enabled
	s.enabled = allow
	s.mu.Unlock()
	if was != allow {
		// 发现广告跟着开关走：关 = 立刻撤回（不让局域网里还能「看到」一台已经不对手机开放的电脑）
		s.refreshDiscovery()
		// 关掉开关 = 断开所有手机。只关监听不会断开已经升级的 WebSocket：
		// 这里显式断开（设备记录与钥匙串里的 token 保留，重新打开后还能连）。
		// 切换监听地址时也一样：旧地址上活着的连接不能再继续用（见 bind）。
		if !allow {
			s.closeConns()
			s.stopRelay()
		}
		// 开关变了，进行中的配对链接 / 短码作废（只有真的有一份时才推事件：重新打开开关时
		// 让 UI 先看到监听地址，而不是先收到一次「配对关了」）
		if s.pairing.active(s.now()) > 0 || s.short.active(s.now()) > 0 || s.short.pendingView() != nil {
			s.pairing.cancel()
			if p := s.short.cancel(); p != nil {
				p.finish(nil, errShortCodeCancelled)
			}
			s.changed()
		}
		if err := s.bind(allow); err != nil {
			// 绑不上（比如没有局域网地址）也保留开关：下次对局域网可见的地址出现时要能用
			log.Printf("[mobilecp] rebind (allowPhone=%v) failed: %v", allow, err)
		}
		// 中继跟着开关走：关 = 断开所有中继 worker，开 = 按已配对的设备重新连上
		s.refreshRelay()
		s.changed()
	}
	return nil
}

// SetDiscoverable：设置页的「在局域网里被发现」（mDNS 广告，settings.json 的 mobileCp.discoverable）。
// 只决定广不广告；关掉立刻撤回。广告里只有公开信息，不改变认证：新手机照样要配对链接，
// 已配对的手机用它刷新 host:port 之后仍然要用保存的 token + 公钥固定值连（见 discovery.go）。
func (s *Service) SetDiscoverable(on bool) error {
	s.mu.Lock()
	was, stopped := s.discovery.Discoverable(), s.stopped
	s.mu.Unlock()
	if was == on {
		return nil
	}
	if err := s.settings.SaveDiscoverable(on); err != nil {
		return err
	}
	s.discovery.SetDiscoverable(on)
	if !stopped {
		s.refreshDiscovery()
	}
	s.changed()
	return nil
}

// Discoverable：设置页的开关（默认开：开关开着就广告）
func (s *Service) Discoverable() bool {
	if s.discovery == nil {
		return false
	}
	return s.discovery.Discoverable()
}

// listenAt：按 host 的地址族起监听（IPv4 指定成 "0.0.0.0" / "127.0.0.1" 一律走 tcp4，
// 不让 "0.0.0.0" 监听同时覆盖 IPv6）。
func listenAt(host string, port int) (net.Listener, error) {
	network := "tcp"
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		network = "tcp4"
	}
	return net.Listen(network, net.JoinHostPort(host, strconv.Itoa(port)))
}

// bindTries：上一次的端口还在系统里（TIME_WAIT / 刚关掉的监听还没完全释放）时重试几次，
// 尽量保持同一个端口——配过对的手机不会因为开关切换就找不到电脑。
const bindTries = 5

func bindKeepingPort(host string, port int) (net.Listener, error) {
	var err error
	for i := 0; i < bindTries; i++ {
		if port == 0 {
			return listenAt(host, 0)
		}
		var ln net.Listener
		if ln, err = listenAt(host, port); err == nil {
			return ln, nil
		}
		time.Sleep(time.Duration(10*(i+1)) * time.Millisecond)
	}
	// 端口实在用不了：退回系统分配的端口（手机用配对链接 / hello 里的端口重连，不靠记住地址）
	return listenAt(host, 0)
}

// bind：换监听先关旧的再开新的（同一端口上两者不能并存），并尽量保持同一个端口，
// 这样配过对的手机不会因为开关切换就找不到电脑。证书覆盖的地址随监听一起更新：
// 开 = 局域网地址，关 = 回环（见 RefreshCert）。
func (s *Service) bind(allow bool) error {
	host := Loopback
	if allow {
		host = "0.0.0.0"
	}
	s.mu.Lock()
	old, oldSrv := s.ln, s.srv
	if old != nil && sameHost(old.Addr(), host) {
		s.mu.Unlock()
		return nil
	}
	port := s.port
	s.ln, s.srv = nil, nil
	s.mu.Unlock()

	// 证书必须先就位：没有证书就根本不监听（不回退到明文 HTTP）。
	if err := s.RefreshCert(); err != nil {
		return err
	}

	// 换绑地址：旧地址上活着的连接一律断开（开关关闭时 SetAllowPhone 已经断过，这里只管重新绑定）。
	// 先断连接再关监听：反过来的话，仍连着旧监听的新握手会落在一个已经要丢弃的监听上。
	s.closeConns()
	if oldSrv != nil {
		_ = oldSrv.Close() // 等 Serve 返回、关掉监听
	} else if old != nil {
		_ = old.Close()
	}
	raw, err := bindKeepingPort(host, port)
	if err != nil {
		return err
	}
	// TLS 就在监听上做：连接的第一个字节必须是 ClientHello，明文 HTTP 在这之前就被拒掉，
	// 没有任何请求会进到 serve。
	ln := tls.NewListener(raw, s.certs.tlsConfig())
	srv := &http.Server{
		Handler:           http.HandlerFunc(s.serve),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}
	s.mu.Lock()
	// 期间 Stop 过：不再起新的监听（否则 Stop 之后又多出一个口子）
	if s.stopped {
		ln.Close()
		s.mu.Unlock()
		return errors.New("mobile control service is stopped")
	}
	var boundPort int
	if fresh, ok := raw.Addr().(*net.TCPAddr); ok {
		s.port = fresh.Port
		boundPort = fresh.Port
	}
	shouldPersistPort := s.want == 0 && boundPort > 0 && boundPort != s.persistedPort &&
		(allow || s.persistedPort > 0 || len(s.devices.list()) > 0)
	if shouldPersistPort {
		s.persistedPort = boundPort
	}
	s.ln, s.srv = ln, srv
	s.mu.Unlock()
	if shouldPersistPort {
		if err := s.settings.SavePort(boundPort); err != nil {
			log.Printf("[mobilecp] save port: %v", err)
		}
	}
	go func() { _ = srv.Serve(ln) }()
	// mDNS 广告跟着监听走（端口可能变了）：放在最后，这时 s.ln / s.port 都已经是新的
	s.refreshDiscovery()
	if allow {
		s.pushLAN()
	}
	// 只记地址与开关：私钥、配对密钥都不进日志。
	log.Printf("[mobilecp] listening on %s over TLS (allowPhone=%v)", raw.Addr(), allow)
	return nil
}

// certSANs：当前证书要覆盖的地址：开关开着 = 本机现在的局域网 IPv4（加上回环与 localhost），
// 关着 = 只有回环与 localhost（方案要求：TLS 在两种监听上都开，证书不必广告局域网地址）。
// 用户填了「对外公布的地址」时也放进去（主机名进 DNS SAN，IP 进 IP SAN），让证书如实描述它服务的地址；
// 手机 App / 测试只固定公钥，重签用同一把密钥，固定值不变。
func (s *Service) certSANs() []string {
	s.mu.Lock()
	allow, advertised := s.enabled, s.advertised
	s.mu.Unlock()
	sans := []string{"127.0.0.1", "localhost"}
	if allow {
		sans = append(sans, s.lan()...)
		if advertised != "" {
			sans = append(sans, advertised)
		}
	}
	return normalizeSANs(sans)
}

// RefreshCert：按当前开关与本机的局域网地址核对证书，必要时用同一把密钥重签（SAN 变了 / 证书快到期）。
// 公钥不变，所以已经配对、固定了公钥的手机不受影响；只是新地址能继续被证书覆盖。
// 宿主在开机 / 唤醒 / 网络切换时调用它（main.go），不必重启服务。
func (s *Service) RefreshCert() error {
	_, err := s.certs.load(s.certSANs())
	if err != nil {
		log.Printf("[mobilecp] tls: %v", err)
	}
	return err
}

// TLSPin：配对载荷里的 TLS 固定值 = 当前证书公钥（SPKI）的 SHA-256，小写 hex（64 字符）。
// 公钥不变就一直是这个值（重签证书、换 SAN 都不变）；恢复公钥不涉及任何秘密，可以显示。
func (s *Service) TLSPin() string { return s.certs.pin() }

// CertPEM：当前的自签证书（只有公钥证书，没有私钥）。不经网络提供（手机按配对链接里的公钥固定），
// 留给测试与诊断核对。
func (s *Service) CertPEM() []byte { return s.certs.certBytes() }

func sameHost(a net.Addr, host string) bool {
	t, ok := a.(*net.TCPAddr)
	if !ok {
		return false
	}
	if host == Loopback {
		return t.IP.IsLoopback()
	}
	return t.IP.IsUnspecified()
}

// Addr：当前监听的地址（没在听时为空）
func (s *Service) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Port：当前 / 上次的端口
func (s *Service) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// listenPort：正在监听的控制端口；没在监听（或还没绑上）时为 0。与 Port 不同，它不会在 Stop 之后
// 还报一个手机根本连不上的端口（hello.port 用它）。
func (s *Service) listenPort() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil || s.port <= 0 || s.port > 65535 {
		return 0
	}
	return s.port
}



// reachabilityForRequest：这条连接是从哪条路来的（看 Host 头；Host 已经过 hostsHeaderOK）。
func (s *Service) reachabilityForRequest(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return s.reachabilityOf(trimBrackets(host))
}

// hello：自称的身份（hello 的返回）。reachability 是这条连接走的路（lan / tunnel / loopback / relay），
// 不是新的认证模型：同一个 token、同一份协议、同一个公钥固定。只有已认证的连接才调得到它
// （conn.loop 里 hello 不在配对方法里），所以这里也带上「对外公布的地址」（手机在已鉴权的直连 / 中继上
// 记下它，离开局域网后按它连回来，见 docs/features/mobile-control-reachability.md）。
func (s *Service) hello(dev Device, reachability string) Hello {
	advertised := s.AdvertisedHost()
	port := 0
	if advertised != "" {
		// 端口只在有地址时才有意义：没填地址 / 手机那边就该忘掉通道地址，给 0
		port = s.listenPort()
	}
	var lanAddrs []string
	lanPort := 0
	if s.Enabled() {
		if lp := s.listenPort(); lp > 0 {
			if lans := s.lan(); len(lans) > 0 {
				lanAddrs = lans
				lanPort = lp
			}
		}
	}
	return Hello{
		Protocol:       ProtocolVersion,
		Server:         hostports.GoProductName,
		DeviceID:       dev.ID,
		DeviceName:     dev.Name,
		Hostname:       ComputerName(),
		Reachability:   reachability,
		AdvertisedHost: advertised,
		Port:           port,
		LANAddresses:   lanAddrs,
		LANPort:        lanPort,
		// TLS：这一版只走局域网 + 固定公钥；手机 App 在第一次握手后也核对 hello.tlsPin 与配对链接里的一致
		TLS:     TLSInfo{SPKISHA256: s.TLSPin()},
		Methods: methodPlan(),
		Capabilities: []string{
			"devices.list",
			"devices.revoke",
			"sessions.pagination",
			"sessions.images",
			"sessions.structuredTrace",
			"sessions.approvalOptions",
			"sessions.changes",
			"sessions.context",
			"sessions.models",
			"sessions.manage",
			"sessions.rewind",
			"workspace.files",
			"gateway.balances",
			"host.metrics",
			"memory",
			"kb",
			"bots.manage",
			"quota",
			"contract-proxy.v1",
			"frame-chunk.v1",
			"asset-proxy.v1",
		},
	}
}
