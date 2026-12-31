package mobilecp

// relay.go：桌面这一侧的可选中继客户端（默认关，见 relayconfig.go）。
//
// 中继是用户自己托管的转发管道，只看到密文（relaycrypto）：电脑为每台配对过、有 relayKey 的手机
// 连一条到 <url>/v1/mailbox/<mailboxId> 的 WebSocket（desktop 角色）。手机连同一个邮箱（phone 角色），
// 中继把二进制帧原样在两边转发。
//
// 一条中继 socket 上可以是多次「逻辑连接」：手机上每次连接先发一条 'P' 握手帧，电脑回一条 'D' 握手帧，
// 两边用 relayKey + 两个盐算出会话密钥（换连接就换一把，nonce 不复用）。解密出来的 mobilecp.v1 明文
// 交给一个 relayTransport，再交给普通的 conn.loop——认证（relay.auth 换设备 token）、方法分发、
// 订阅推送全部沿用直连那一套（见 conn.go）。手机发 token 之前 conn.dev 是 nil，除了 relay.auth 什么
// 方法都用不了；中继上不做配对。
//
// 调度：refreshRelay 把「现在该有连接」和「现在真有连接」对齐（每台设备最多一个 worker，可重复调用）；
// worker 自己重连（失败退避 1s→60s ±20%，连满 30s 后清零）。日志里只有邮箱前缀（前 6 个字符）与
// 错误类别：relayKey、relayAuth、访问口令与任何明文都不进日志。

import (
	"context"
	"encoding/base64"
	"errors"
	"hash/fnv"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/relaycrypto"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/mobilecprelay"
)

// 中继协议的子协议（与 internal/mobilecprelay 一致；浏览器设不了请求头，认证只能走子协议）
const (
	relaySubprotocolRolePrefix   = "nomi-relay-role."
	relaySubprotocolAuthPrefix   = "nomi-relay-auth."
	relaySubprotocolAccessPrefix = "nomi-relay-access."
)

// relayReason：中继上的逻辑连接在 hello.reachability 里报的路
const relayReason = "relay"

// 中继连接的上限与时长
const (
	// maxRelayFrameBytes：一条二进制帧的上限（数据帧 = 明文 + 头 + GCM tag；握手帧固定 34 字节）
	maxRelayFrameBytes = maxFrameBytes + 1 + 8 + 16 + 64
	// relayWriteTimeout：一次写 / 一次 ping 的上限
	relayWriteTimeout = 10 * time.Second
	// relayDialTimeout：一次拨号的上限
	relayDialTimeout = 15 * time.Second
	// relayInbox：逻辑连接的明文队列深度（手机没在读就先堆着；满了断开逻辑连接，由手机重连）
	relayInbox = 64
	// relayCloseGrace：被叫停时让关闭帧先出去的时间
	relayCloseGrace = time.Second
)

// 重连退避：1s 起步，翻倍，封顶 60s，±20% 抖动；一次连满 relayStableAfter 才清零
const (
	relayBackoffMin    = time.Second
	relayBackoffMax    = 60 * time.Second
	relayBackoffJitter = 0.2
	relayStableAfter   = 30 * time.Second
	// relayKeepalive：有会话居在 socket 上时的 ping 间隔（中间设备会掐掉长期静默的连接）
	relayKeepalive = 20 * time.Second
)

// relayWire：连上之后的读循环参数（worker 从 relayDefaultWire 拷一份；ping 间隔测试可以换）
type relayWire struct {
	keepalive time.Duration
}

var relayDefaultWire = relayWire{keepalive: relayKeepalive}

// relayTuning：退避参数（测试钩子，不导出）。0 = 默认。
var relayTuning struct {
	sync.Mutex
	backoffMin, backoffMax, stableAfter time.Duration
}

func relayTiming() (backoffMin, backoffMax, stableAfter time.Duration) {
	relayTuning.Lock()
	defer relayTuning.Unlock()
	pick := func(v, def time.Duration) time.Duration {
		if v > 0 {
			return v
		}
		return def
	}
	return pick(relayTuning.backoffMin, relayBackoffMin),
		pick(relayTuning.backoffMax, relayBackoffMax),
		pick(relayTuning.stableAfter, relayStableAfter)
}

// setRelayBackoff 是测试钩子：把退避窗口换成短值（0 = 回到默认）
func setRelayBackoff(min, max, stable time.Duration) {
	relayTuning.Lock()
	relayTuning.backoffMin, relayTuning.backoffMax, relayTuning.stableAfter = min, max, stable
	relayTuning.Unlock()
}

// relayScheduler：正在连的 worker（设备 id → 叫停它的通道）
type relayScheduler struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	closed  bool
	workers map[string]chan struct{}
	// status：每个 worker 最近一次的连接结果（设备 id → 状态），给设置页看；worker 叫停时一起删
	status map[string]relayWorkerStatus
	// nudge：网络恢复或配置更新时关闭并替换，立即唤醒正在退避等待的 worker
	nudge chan struct{}
}

// relayWorkerStatus：一个 worker 现在连没连上邮箱，以及最近一次失败的类别（errorClass，不含对端文本）
type relayWorkerStatus struct {
	online  bool
	errText string
}

// RelayStatus：设置页的中继连接状态（State.Relay 的一部分）。只有计数与错误类别，没有邮箱名、没有 key。
type RelayStatus struct {
	// Workers：应该连着中继的已配对手机数（中继开着、允许手机连接、配对时拿到了中继密钥的设备）
	Workers int `json:"workers"`
	// Online：其中已经连上自己邮箱的数量（连上邮箱 ≠ 手机在线：手机来了才会建会话）
	Online int `json:"online"`
	// Ready：手机端已同步当前中继地址、离网后可以直接连到中继的设备数
	Ready int `json:"ready"`
	// LastError：最近一次连不上的类别（"auth rejected" / "mailbox capacity" / "timeout" / "http 404" …），没有 = ""
	LastError string `json:"lastError"`
	// PairingOnline：当前正在等待扫码配对的临时中继通道是否已连上
	PairingOnline bool `json:"pairingOnline"`
}

const pairingWorkerPrefix = "pair:"

// relayTarget：中继调度表里的一个目标（已配对设备，或当前配对二维码的一次性临时通道）
type relayTarget struct {
	id      string
	dev     Device
	pairing bool
	key     []byte
}

// refreshRelay：把中继连接对齐到现在的设置、设备与进行中的配对。可重复调用：多退少补。
//
// 该有中继连接 = 允许手机连接 && 没 Stop && 中继开着且有地址；每台有 relayMailbox、钥匙串里有 relayKey
// 的设备一条；如果有进行中且带中继密钥的配对二维码，再加一条临时配对连接（"pair:<mailbox>"）。
//
// 只看 s.enabled / s.stopped / s.relay 三个字段，不持有 s.mu（SetAllowPhone / Stop 在不拿锁的地方调）。
func (s *Service) refreshRelay() {
	want := map[string]relayTarget{}
	s.mu.Lock()
	allowPhone := s.enabled
	desired := !s.stopped && s.relay.Enabled && s.relay.URL != ""
	s.mu.Unlock()
	if desired {
		for _, dev := range s.devices.list() {
			if dev.ID != "" && dev.RelayMailbox != "" && (allowPhone || dev.StaticLink) {
				want[dev.ID] = relayTarget{id: dev.ID, dev: dev}
			}
		}
		if allowPhone {
			if k := s.pairing.relayKeyIfActive(s.now()); len(k) > 0 {
				if mailbox, _, err := relaycrypto.Derive(k); err == nil {
					pid := pairingWorkerPrefix + mailbox
					want[pid] = relayTarget{
						id:      pid,
						dev:     Device{ID: pid, RelayMailbox: mailbox},
						pairing: true,
						key:     k,
					}
				}
			}
		}
	}
	// 调度表也要用 s.mu 保护：第一次用是两个 goroutine 同时建表的时候（Start 与 SetRelay 并发）
	s.mu.Lock()
	if s.relaySched == nil {
		s.relaySched = newRelayScheduler()
	}
	sch := s.relaySched
	s.mu.Unlock()
	sch.mu.Lock()
	defer sch.mu.Unlock()
	for id, stop := range sch.workers {
		if _, ok := want[id]; !ok {
			close(stop)
			delete(sch.workers, id)
			delete(sch.status, id)
		}
	}
	// Stop may have changed the desired state while the device and pairing
	// records were being read. Recheck at the same scheduler boundary that
	// protects WaitGroup.Add so no worker can be registered after shutdown.
	s.mu.Lock()
	hasStatic := false
	for _, dev := range s.devices.list() {
		if dev.StaticLink && dev.RelayMailbox != "" {
			hasStatic = true
			break
		}
	}
	stillDesired := (s.enabled || hasStatic) && !s.stopped && s.relay.Enabled && s.relay.URL != ""
	s.mu.Unlock()
	if !stillDesired || sch.closed {
		want = nil
	}
	for id, target := range want {
		if _, ok := sch.workers[id]; ok {
			continue // 已经在连了（设置里的地址会由它自己的下一次重连跟上）
		}
		stop := make(chan struct{})
		sch.workers[id] = stop
		sch.wg.Add(1)
		go func(t relayTarget, ch chan struct{}) {
			defer sch.wg.Done()
			s.runRelayWorker(t, ch)
		}(target, stop)
	}
}

func (s *Service) waitRelayBounded(timeout time.Duration) {
	s.mu.Lock()
	sch := s.relaySched
	s.mu.Unlock()
	if sch == nil {
		return
	}
	// Mark closed under sch.mu so refreshRelay cannot call wg.Add after we
	// start waiting, then wait outside the lock so exiting workers calling
	// setRelayStatus are never stalled until timeout.
	sch.mu.Lock()
	sch.closed = true
	sch.mu.Unlock()
	waitWGBounded(&sch.wg, timeout)
}

// relays：调度表
func (s *Service) relays() *relayScheduler {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.relaySched == nil {
		s.relaySched = newRelayScheduler()
	}
	return s.relaySched
}

// stopRelay：叫停所有中继 worker 并断开它们上面的逻辑连接（Stop / 关「允许手机连接」用）。
// worker 之后还会自己远离：conns 已经摘掉、socket 正在关，不会再认证上。连接在这里就断，
// 不用等 worker 收尾（中继还没把 socket 收掉时，手机也不能继续用）。
func (s *Service) stopRelay() {
	sch := s.relays()
	sch.mu.Lock()
	for id, stop := range sch.workers {
		close(stop)
		delete(sch.workers, id)
		delete(sch.status, id)
	}
	sch.mu.Unlock()
	s.mu.Lock()
	var relayConns []*conn
	for c := range s.conns {
		if c.relay {
			relayConns = append(relayConns, c)
		}
	}
	s.mu.Unlock()
	for _, c := range relayConns {
		c.cancel()
	}
}

func newRelayScheduler() *relayScheduler {
	return &relayScheduler{
		workers: map[string]chan struct{}{},
		status:  map[string]relayWorkerStatus{},
		nudge:   make(chan struct{}),
	}
}

// nudgeRelay：网络恢复或变化时立即唤醒正在长退避的 worker 重试。
func (s *Service) nudgeRelay() {
	sch := s.relays()
	sch.mu.Lock()
	if sch.nudge != nil {
		close(sch.nudge)
	}
	sch.nudge = make(chan struct{})
	sch.mu.Unlock()
}

// setRelayStatus：worker 报告自己的连接结果。worker 已经被叫停（不在调度表里，或者表里已经是另一个
// worker）就不记；状态真的变了才通知设置页（避免重连时刷屏）。
func (s *Service) setRelayStatus(devID string, stop chan struct{}, online bool, errText string) {
	sch := s.relays()
	sch.mu.Lock()
	if cur, ok := sch.workers[devID]; !ok || cur != stop {
		sch.mu.Unlock()
		return
	}
	next := relayWorkerStatus{online: online, errText: errText}
	prev, had := sch.status[devID]
	sch.status[devID] = next
	sch.mu.Unlock()
	if !had || prev != next {
		s.changed()
	}
}

// RelayStatus：汇总所有 worker 的状态（临时配对通道单独报 PairingOnline，不计入 Workers / Online / LastError）
func (s *Service) RelayStatus() RelayStatus {
	sch := s.relays()
	sch.mu.Lock()
	defer sch.mu.Unlock()
	var out RelayStatus
	for id := range sch.workers {
		st := sch.status[id]
		if strings.HasPrefix(id, pairingWorkerPrefix) {
			if st.online {
				out.PairingOnline = true
			}
			continue
		}
		out.Workers++
		if st.online {
			out.Online++
		} else if st.errText != "" && out.LastError == "" {
			out.LastError = st.errText
		}
	}
	return out
}

// relayLive：现在有多少个中继 worker 在跑（测试用）
func (s *Service) relayLive() int {
	sch := s.relays()
	sch.mu.Lock()
	defer sch.mu.Unlock()
	return len(sch.workers)
}

// relaySettingsSnapshot：(启用, 地址)（每次拨号前读：设置可能在这期间改了）
func (s *Service) relaySettingsSnapshot() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.relay.Enabled, s.relay.URL
}

// relayKey：这台设备的 relayKey（钥匙串里的 base64url）。读不到 / 解不开 = nil。
func relayKey(devID string) []byte {
	enc, err := security.KeyringGetFor(hostports.GoProductName, keyringRelayAccount(devID))
	if err != nil || enc == "" {
		return nil
	}
	key, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(key) != relaycrypto.KeySize {
		return nil
	}
	return key
}

// ---- worker ----

// runRelayWorker：一台设备（或临时配对通道）的中继连接。连上 → 读帧直到断开 → 退避重连，直到 stop。
func (s *Service) runRelayWorker(t relayTarget, stop chan struct{}) {
	backoffMin, backoffMax, stableAfter := relayTiming()
	backoff := backoffMin
	prefix := mailboxPrefix(t.dev.RelayMailbox)
	for {
		select {
		case <-stop:
			return
		default:
		}
		enabled, url := s.relaySettingsSnapshot()
		var key []byte
		if t.pairing {
			key = t.key
		} else {
			key = relayKey(t.dev.ID)
		}
		if !enabled || url == "" || key == nil {
			// 设置变了 / 钥匙串里没有 key：等调度叫停，不空转
			if cont, _ := s.waitRelay(stop, backoffMin); !cont {
				return
			}
			continue
		}
		w := &relayConn{s: s, dev: t.dev, key: key, prefix: prefix, pairing: t.pairing, wire: relayDefaultWire, stop: stop}
		w.serve(url, stop)
		if errors.Is(w.lastErr(), errRelayAuth) {
			backoff = backoffMax
		} else if time.Since(w.started) >= stableAfter {
			backoff = backoffMin
		}
		cont, nudged := s.waitRelay(stop, jitterBackoff(backoff, t.dev.RelayMailbox))
		if !cont {
			return
		}
		if nudged {
			backoff = backoffMin
			continue
		}
		backoff *= 2
		if backoff > backoffMax {
			backoff = backoffMax
		}
	}
}

// waitRelay：等 d、被唤醒或被叫停；被叫停返回 cont=false
func (s *Service) waitRelay(stop chan struct{}, d time.Duration) (cont bool, nudged bool) {
	sch := s.relays()
	sch.mu.Lock()
	nudge := sch.nudge
	sch.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-stop:
		return false, false
	case <-nudge:
		return true, true
	case <-t.C:
		return true, false
	}
}

// jitterBackoff：±20% 的抖动（按邮箱派生，够用了）
func jitterBackoff(d time.Duration, seed string) time.Duration {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	f := float64(h.Sum32()%2001)/1000 - 1 // [-1, 1)
	return time.Duration(float64(d) * (1 + f*relayBackoffJitter))
}

// relayConn：一条中继 socket 与它上面现在那一个逻辑连接。
type relayConn struct {
	s       *Service
	dev     Device
	key     []byte
	prefix  string // 日志用（邮箱前 6 个字符）
	pairing bool   // true = 二维码配对期间的一次性临时连接（只允许 pair.complete）
	wire    relayWire
	stop    chan struct{} // 这个 worker 的叫停通道（报状态时认 worker 用）

	// started / werr：worker 在 serve 返回之后读。serve 返回时它的 goroutine（逻辑连接的 loop、
	// 叫停的监听）都已经退出；werr 只在没有读写并发时写。
	started time.Time
	werr    error

	// wmu：socket 上的写（握手帧、数据帧、ping 共用一个 socket）
	wmu sync.Mutex

	// mu 保护下面的字段
	mu      sync.Mutex
	ws      *websocket.Conn
	session *relaycrypto.Session
	current *conn
}

func (w *relayConn) lastErr() error { return w.werr }

// wsock：现在这条 socket（socket 换了之后逻辑连接的写要落到新的那条上）
func (w *relayConn) wsock() *websocket.Conn {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ws
}

func (w *relayConn) mailbox() string { return w.dev.RelayMailbox }

// serve：连一次邮箱、读帧，直到出错或被 stop 叫停
func (w *relayConn) serve(url string, stop chan struct{}) {
	w.started = time.Now()
	mailbox, auth, err := relaycrypto.Derive(w.key)
	if err != nil || mailbox != w.mailbox() {
		// devices.json 里的 mailbox 与钥匙串里的 relayKey 对不上：不连，也不记 key
		w.werr = errRelayAuth
		w.s.setRelayStatus(w.dev.ID, w.stop, false, errorClass(w.werr, 0))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()

	ws, status, err := w.dial(ctx, url, auth)
	if err != nil {
		w.werr = dialError(status, err)
		log.Printf("[mobilecp] relay %s: connect failed: %s", w.prefix, errorClass(w.werr, status))
		w.s.setRelayStatus(w.dev.ID, w.stop, false, errorClass(w.werr, status))
		return
	}
	w.mu.Lock()
	w.ws = ws
	w.mu.Unlock()
	log.Printf("[mobilecp] relay %s: connected", w.prefix)
	w.s.setRelayStatus(w.dev.ID, w.stop, true, "")

	err = w.readPump(ctx, ws)
	if err != nil {
		w.werr = err
		if !errors.Is(err, context.Canceled) {
			log.Printf("[mobilecp] relay %s: disconnected: %s", w.prefix, errorClass(err, 0))
			w.s.setRelayStatus(w.dev.ID, w.stop, false, errorClass(err, 0))
		}
	}
	w.closeLogical()
	w.closeSocket(ws)
}

// dial：按中继的认证约定拨号：nomi-relay.v1 + 角色 + relayAuth（运营方配了口令时再带口令）
func (w *relayConn) dial(ctx context.Context, base, auth string) (*websocket.Conn, int, error) {
	protos := []string{
		mobilecprelay.Protocol,
		relaySubprotocolRolePrefix + string(mobilecprelay.RoleDesktop),
		relaySubprotocolAuthPrefix + auth,
	}
	if secret := relayAccessSecret(); secret != "" {
		protos = append(protos, relaySubprotocolAccessPrefix+secret)
	}
	dctx, cancel := context.WithTimeout(ctx, relayDialTimeout)
	defer cancel()
	endpoint := strings.TrimRight(base, "/") + mobilecprelay.PathPrefix + w.mailbox()
	ws, res, err := websocket.Dial(dctx, endpoint, &websocket.DialOptions{
		Subprotocols:    protos,
		CompressionMode: websocket.CompressionDisabled,
	})
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	return ws, status, err
}

// errRelayAuth：中继拒绝了邮箱的 relayAuth（重连也没用，退到最长间隔，只记类别）
var errRelayAuth = errors.New("relay rejected the mailbox auth")

// dialError：拨号失败分类（401 / 403 = 认证没过）
func dialError(status int, err error) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return errRelayAuth
	}
	return err
}

// closeSocket：先发关闭帧（让中继把这一条收尾，≤1s），再硬关
func (w *relayConn) closeSocket(ws *websocket.Conn) {
	w.mu.Lock()
	if w.ws == ws {
		w.ws = nil
	}
	w.mu.Unlock()
	// 先发关闭帧让中继把这条连接收尾（对端不回就按库的上限放弃），再硬关
	_ = ws.Close(websocket.StatusNormalClosure, "")
	_ = ws.CloseNow()
}

// readPump：读二进制帧。'P' 握手帧开一条新的逻辑连接；数据帧交给现在的会话。
// 解不开的数据帧丢掉，不断开 socket。
//
// 读不带超时：coder/websocket 的 Read 一旦因 ctx 超时返回就会关掉整条连接。保活另起一个
// goroutine 定期 ping（Ping 要靠这里正在进行的 Read 才能收到 pong），ping 不通就硬关 socket，
// Read 随之出错返回，worker 退避重连。
func (w *relayConn) readPump(ctx context.Context, ws *websocket.Conn) error {
	ws.SetReadLimit(int64(maxRelayFrameBytes))
	keepalive := w.wire.keepalive
	if keepalive <= 0 {
		keepalive = relayKeepalive
	}
	kctx, kcancel := context.WithCancel(ctx)
	defer kcancel()
	go func() {
		t := time.NewTicker(keepalive)
		defer t.Stop()
		for {
			select {
			case <-kctx.Done():
				return
			case <-t.C:
				pctx, pcancel := context.WithTimeout(kctx, relayWriteTimeout)
				err := ws.Ping(pctx)
				pcancel()
				if err != nil && kctx.Err() == nil {
					_ = ws.CloseNow() // 中间设备把连接掐了：断开，worker 重连
					return
				}
			}
		}
	}()
	for {
		typ, frame, err := ws.Read(ctx)
		if err != nil {
			return err
		}
		// 中继本来就只转二进制；文本帧不是这个协议里的东西
		if typ != websocket.MessageBinary || len(frame) == 0 {
			continue
		}
		w.handleFrame(ctx, ws, frame)
	}
}

// hasSession：现在有没有逻辑连接
func (w *relayConn) hasSession() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.session != nil
}

// writeFrame：往 socket 写一帧（与 ping 共用一把写锁）
func (w *relayConn) writeFrame(ctx context.Context, ws *websocket.Conn, frame []byte) error {
	wctx, cancel := context.WithTimeout(ctx, relayWriteTimeout)
	defer cancel()
	w.wmu.Lock()
	defer w.wmu.Unlock()
	return ws.Write(wctx, websocket.MessageBinary, frame)
}

// handleFrame：一条二进制帧
func (w *relayConn) handleFrame(ctx context.Context, ws *websocket.Conn, frame []byte) {
	if relaycrypto.IsHandshake(frame) {
		role, phoneSalt, err := relaycrypto.ParseHandshake(frame)
		if err != nil || role != relaycrypto.RolePhone {
			return
		}
		w.startSession(ctx, ws, phoneSalt)
		return
	}
	w.mu.Lock()
	sess, ch := w.session, w.current
	w.mu.Unlock()
	if sess == nil || ch == nil {
		return // 还没握手：丢掉
	}
	plain, err := sess.Open(frame)
	if err != nil {
		return // 解不开 / 重放：丢掉这一帧，不断开 socket
	}
	mt, _ := ch.t.(*relayTransport)
	if mt == nil {
		return
	}
	if !mt.push(plain) {
		// 手机没在读，队列满了：断开这条逻辑连接（让它重连），不假装都送到了
		ch.cancel()
	}
}

// startSession：手机发来 'P' 握手帧：回 'D' 握手帧，建桌面这一侧的会话，换掉旧的逻辑连接
func (w *relayConn) startSession(ctx context.Context, ws *websocket.Conn, phoneSalt []byte) {
	dFrame, dSalt, err := relaycrypto.NewHandshake(relaycrypto.RoleDesktop)
	if err != nil {
		return
	}
	sess, err := relaycrypto.NewSession(w.key, relaycrypto.RoleDesktop, dSalt, phoneSalt, w.mailbox())
	if err != nil {
		return
	}
	if err := w.writeFrame(ctx, ws, dFrame); err != nil {
		w.werr = err
		return
	}
	lctx, lcancel := context.WithCancel(ctx)
	mt := &relayTransport{w: w, sess: sess, in: make(chan []byte, relayInbox), closed: make(chan struct{}), cancel: lcancel}
	devID := w.dev.ID
	if w.pairing {
		devID = ""
	}
	c := &conn{
		s: w.s, t: mt, reason: relayReason, relay: true, relayPairing: w.pairing, relayDevID: devID,
		ctx: lctx, cancel: lcancel,
	}

	w.mu.Lock()
	prev := w.current
	w.session, w.current = sess, c
	w.mu.Unlock()
	w.s.mu.Lock()
	w.s.conns[c] = struct{}{}
	w.s.mu.Unlock()
	if prev != nil {
		// 旧会话作废：那条逻辑连接断开（握手成功，新的那条接手）
		prev.cancel()
	}
	log.Printf("[mobilecp] relay %s: session opened", w.prefix)
	go func() {
		defer w.s.relayConnDone(w, c)
		c.loop(lctx)
	}()
}

// relayConnDone：一条逻辑连接的读循环结束：从 s.conns 摘掉；它还是当前会话就一起清掉
func (s *Service) relayConnDone(w *relayConn, c *conn) {
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
	c.t.Close()
	w.mu.Lock()
	if w.current == c {
		w.current, w.session = nil, nil
	}
	w.mu.Unlock()
}

// closeLogical：socket 断了：断开它上面现在的逻辑连接
func (w *relayConn) closeLogical() {
	w.mu.Lock()
	ch := w.current
	w.current, w.session = nil, nil
	w.mu.Unlock()
	if ch != nil {
		ch.cancel()
	}
}

// ---- 逻辑连接的管道 ----

// relayTransport：一条逻辑连接底下的消息管道。Read 给 conn.loop 下一条明文；Write 把明文封好交给 worker
// 写到 socket。Close 只断开这条逻辑连接，不关中继 socket（手机上别的连接还要用）。
type relayTransport struct {
	w      *relayConn
	sess   *relaycrypto.Session
	in     chan []byte
	closed chan struct{}
	once   sync.Once
	cancel context.CancelFunc
}

func (t *relayTransport) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-t.in:
		return b, nil
	case <-t.closed:
		return nil, errRelayClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (t *relayTransport) Write(ctx context.Context, msg []byte) error {
	select {
	case <-t.closed:
		return errRelayClosed
	default:
	}
	frame := t.sess.Seal(msg)
	if frame == nil {
		// counter 用完：这条会话不能再封帧，断开逻辑连接，手机重连时重新握手
		t.Close()
		return errRelayCounter
	}
	ws := t.w.wsock()
	if ws == nil {
		t.Close()
		return errRelayClosed
	}
	if err := t.w.writeFrame(ctx, ws, frame); err != nil {
		t.Close()
		return err
	}
	return nil
}

// WriteBinary sends an already-framed binary message (framechunk.v1) inside the E2EE session.
func (t *relayTransport) WriteBinary(ctx context.Context, msg []byte) error {
	return t.Write(ctx, msg)
}

func (t *relayTransport) Close() {
	t.once.Do(func() {
		close(t.closed)
		if t.cancel != nil {
			t.cancel()
		}
	})
}

// push：投递一条明文；已经关了或队列满了返回 false
func (t *relayTransport) push(plain []byte) bool {
	select {
	case <-t.closed:
		return false
	default:
	}
	select {
	case t.in <- plain:
		return true
	default:
		return false
	}
}

var (
	errRelayClosed  = errors.New("relay session closed")
	errRelayCounter = errors.New("relay session counter exhausted")
)

// mailboxPrefix：日志里的邮箱前 6 个字符
func mailboxPrefix(mailbox string) string {
	if len(mailbox) <= 6 {
		return mailbox
	}
	return mailbox[:6]
}

// errorClass：日志里只写错误类别（不回显对端文本）
func errorClass(err error, status int) string {
	switch {
	case errors.Is(err, errRelayAuth):
		return "auth rejected"
	case status == http.StatusServiceUnavailable:
		return "mailbox capacity"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	if code := websocket.CloseStatus(err); code > 0 {
		return "closed " + strconv.Itoa(int(code))
	}
	if status >= 400 {
		return "http " + strconv.Itoa(status)
	}
	return "connection error"
}
