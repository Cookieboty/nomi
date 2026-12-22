package mobilecp

// relay_test.go：可选中继（切片 3）的桌面客户端。进程内的中继服务（internal/mobilecprelay）挂在
// httptest 上（ws://127.0.0.1:端口），手机关机那一侧用一个假的「手机」：按中继的规矩以 phone 角色连
// 同一个邮箱、握手、用 relayKey 加解密——电脑那一侧要做的事与真实手机完全一样。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/relaycrypto"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/mobilecprelay"
)

// shortRelayBackoff：测试里把退避换成几十毫秒（结束前恢复默认）
func shortRelayBackoff(t *testing.T) {
	t.Helper()
	setRelayBackoff(20*time.Millisecond, 200*time.Millisecond, 200*time.Millisecond)
	t.Cleanup(func() { setRelayBackoff(0, 0, 0) })
}

// startTestRelay：进程内的中继服务，返回 ws:// 地址与服务器
func startTestRelay(t *testing.T) (*httptest.Server, *mobilecprelay.Server) {
	t.Helper()
	srv := mobilecprelay.New(mobilecprelay.Config{})
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	return hs, srv
}

func relayWSURL(hs *httptest.Server) string {
	return "ws" + strings.TrimPrefix(hs.URL, "http")
}

// relayDevice：起服务、配对一台手机、打开中继（默认关 → 这一步才连）
func relayDevice(t *testing.T, hs *httptest.Server) (*Service, PairResult) {
	t.Helper()
	s, _ := newTestService(t, true)
	startService(t, s)
	p := pair(t, s, decodeSecret(t, s))
	if err := s.SetRelay(true, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}
	return s, p
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// ---- 假手机：中继上的那次连接 ----

type fakePhone struct {
	t       *testing.T
	key     []byte
	mailbox string
	ws      *websocket.Conn
	sess    *relaycrypto.Session
	ctx     context.Context
}

// dialPhone：按中继的认证约定以 phone 角色连邮箱，发 'P' 握手帧，读 'D' 握手帧，建手机这一侧的会话
func dialPhone(t *testing.T, wsURL string, cred RelayCredential) *fakePhone {
	t.Helper()
	key, err := base64.RawURLEncoding.DecodeString(cred.Key)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, auth, err := relaycrypto.Derive(key)
	if err != nil || mailbox != cred.Mailbox {
		t.Fatalf("derive: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, wsURL+mobilecprelay.PathPrefix+mailbox, &websocket.DialOptions{
		Subprotocols: []string{
			mobilecprelay.Protocol,
			"nomi-relay-role." + string(mobilecprelay.RolePhone),
			"nomi-relay-auth." + auth,
		},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		t.Fatalf("phone dial: %v", err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	ws.SetReadLimit(int64(maxRelayFrameBytes))
	ph := &fakePhone{t: t, key: key, mailbox: mailbox, ws: ws, ctx: context.Background()}

	frame, salt, err := relaycrypto.NewHandshake(relaycrypto.RolePhone)
	if err != nil {
		t.Fatal(err)
	}
	ph.write(frame)
	typ, dFrame, err := ph.read()
	if err != nil || typ != websocket.MessageBinary || !relaycrypto.IsHandshake(dFrame) {
		t.Fatalf("desktop handshake: %v (binary=%v)", err, typ == websocket.MessageBinary)
	}
	role, dSalt, err := relaycrypto.ParseHandshake(dFrame)
	if err != nil || role != relaycrypto.RoleDesktop {
		t.Fatalf("desktop handshake role = %#x, %v", role, err)
	}
	ph.sess, err = relaycrypto.NewSession(key, relaycrypto.RolePhone, dSalt, salt, mailbox)
	if err != nil {
		t.Fatal(err)
	}
	return ph
}

func (p *fakePhone) write(frame []byte) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.ws.Write(ctx, websocket.MessageBinary, frame); err != nil {
		p.t.Fatalf("phone write: %v", err)
	}
}

func (p *fakePhone) read() (websocket.MessageType, []byte, error) {
	ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
	defer cancel()
	return p.ws.Read(ctx)
}

// req：封一条请求帧发出去
func (p *fakePhone) req(id, method string, params any) {
	p.t.Helper()
	frame := map[string]any{"v": 1, "id": id, "method": method}
	if params != nil {
		frame["params"] = params
	}
	b, _ := json.Marshal(frame)
	p.write(p.sess.Seal(b))
}

// resp：读一条响应（跳过服务端推的事件帧）
func (p *fakePhone) resp(id string) (json.RawMessage, string) {
	p.t.Helper()
	for {
		typ, frame, err := p.read()
		if err != nil {
			p.t.Fatalf("phone read (waiting for %q): %v", id, err)
		}
		if typ != websocket.MessageBinary {
			continue
		}
		plain, err := p.sess.Open(frame)
		if err != nil {
			p.t.Fatalf("open: %v", err)
		}
		var f struct {
			ID     string          `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code string `json:"code"`
			} `json:"error"`
			Event string `json:"event"`
		}
		if err := json.Unmarshal(plain, &f); err != nil {
			p.t.Fatalf("bad frame %s: %v", plain, err)
		}
		if f.Event != "" && f.ID == "" {
			continue
		}
		if f.ID != id {
			p.t.Fatalf("response id = %q, want %q (%s)", f.ID, id, plain)
		}
		if f.Error != nil {
			return nil, f.Error.Code
		}
		return f.Result, ""
	}
}

// call：发请求、读响应
func (p *fakePhone) call(id, method string, params any) (json.RawMessage, string) {
	p.t.Helper()
	p.req(id, method, params)
	return p.resp(id)
}

// event：等一条指定名字的事件帧（跳过其他事件；遇到响应则失败）。
func (p *fakePhone) event(name string) map[string]any {
	p.t.Helper()
	for {
		typ, frame, err := p.read()
		if err != nil {
			p.t.Fatalf("phone read (waiting for event %q): %v", name, err)
		}
		if typ != websocket.MessageBinary {
			continue
		}
		plain, err := p.sess.Open(frame)
		if err != nil {
			p.t.Fatalf("open: %v", err)
		}
		var f struct {
			ID    string         `json:"id"`
			Event string         `json:"event"`
			Data  map[string]any `json:"data"`
		}
		if err := json.Unmarshal(plain, &f); err != nil {
			p.t.Fatalf("bad frame %s: %v", plain, err)
		}
		if f.ID != "" {
			p.t.Fatalf("got response %q while waiting for event %s (%s)", f.ID, name, plain)
		}
		if f.Event == name {
			return f.Data
		}
	}
}

func (p *fakePhone) hello() Hello {
	p.t.Helper()
	raw, code := p.call("hello", "hello", nil)
	if code != "" {
		p.t.Fatalf("hello: %s", code)
	}
	var h Hello
	if err := json.Unmarshal(raw, &h); err != nil {
		p.t.Fatal(err)
	}
	return h
}

// ---- 连接调度 ----

// 中继默认关：什么都不连。
func TestRelayDefaultOffNoDial(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	pair(t, s, decodeSecret(t, s))

	// 配对完、开关开着，但中继没开：等一会儿也没有任何邮箱
	time.Sleep(100 * time.Millisecond)
	if n := rs.MailboxCount(); n != 0 {
		t.Fatalf("relay mailboxes = %d with the relay off, want 0", n)
	}
	if n := s.relayLive(); n != 0 {
		t.Fatalf("relay workers = %d with the relay off, want 0", n)
	}
	// 打开中继才连
	if err := s.SetRelay(true, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the desktop to join its mailbox", func() bool { return s.relayLive() == 1 && rs.MailboxCount() == 1 })
}

// 中继上的整条链路：握手 → relay.auth → hello（reachability = relay）→ 方法可用。
func TestRelaySessionAuthAndHello(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	_, dev := relayDevice(t, hs)
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })

	ph := dialPhone(t, relayWSURL(hs), dev.Relay)
	// 认证之前除了 relay.auth 什么都不能用
	if _, code := ph.call("pre", "devices.list", nil); code != CodeUnauthorized {
		t.Fatalf("unauthenticated devices.list = %q, want UNAUTHORIZED", code)
	}
	if raw, code := ph.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth: %s", code)
	} else {
		var out struct {
			OK bool `json:"ok"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || !out.OK {
			t.Fatalf("relay.auth result = %s (%v), want {ok:true}", raw, err)
		}
	}
	h := ph.hello()
	if h.Reachability != ReachabilityRelayForTest {
		t.Fatalf("hello.reachability = %q, want relay", h.Reachability)
	}
	if h.DeviceID != dev.Device.ID {
		t.Fatalf("hello.deviceId = %q, want %q", h.DeviceID, dev.Device.ID)
	}
	if _, code := ph.call("list", "devices.list", nil); code != "" {
		t.Fatalf("devices.list over relay: %s", code)
	}
	// 会话门面没接真相源：sessions.list 回它平时的 UNAVAILABLE（说明已经走进正常的分发）
	if _, code := ph.call("sessions", "sessions.list", nil); code != CodeUnavailable {
		t.Fatalf("sessions.list over relay = %q, want UNAVAILABLE", code)
	}
}

// ReachabilityRelayForTest：中继这条路在 hello 里的值
const ReachabilityRelayForTest = "relay"

// 错的 token / 别的设备的 token：UNAUTHORIZED，并且这条逻辑连接被断开。
func TestRelayAuthRejectsWrongAndForeignTokens(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, a := relayDevice(t, hs)
	b := pair(t, s, decodeSecret(t, s)) // 第二台：有自己的邮箱，不该能用 A 的邮箱
	waitFor(t, "both mailboxes", func() bool { d, _ := rs.Presence(a.Relay.Mailbox); return d && s.relayLive() == 2 })

	for name, token := range map[string]string{"wrong": DeviceTokenPrefix + strings.Repeat("0", 64), "foreign": b.Token} {
		ph := dialPhone(t, relayWSURL(hs), a.Relay)
		if _, code := ph.call("auth", relayAuthMethod, map[string]any{"token": token}); code != CodeUnauthorized {
			t.Fatalf("%s token: relay.auth = %q, want UNAUTHORIZED", name, code)
		}
		// 失败后这条逻辑连接就结束了：再发一帧不会有响应（等读超时）
		ph.req("again", "hello", nil)
		if _, _, err := ph.read(); err == nil {
			t.Fatalf("%s token: the logical connection must close after a failed relay.auth", name)
		}
	}
}

// 中继上不做配对：pair.complete / pair.offer 一律 FORBIDDEN（认证前后都是）。
func TestPairCompleteForbiddenOverRelay(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, dev := relayDevice(t, hs)
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })
	secret := decodeSecret(t, s)

	ph := dialPhone(t, relayWSURL(hs), dev.Relay)
	if _, code := ph.call("pair", "pair.complete", map[string]any{"secret": secret}); code != CodeForbidden {
		t.Fatalf("pair.complete over relay = %q, want FORBIDDEN", code)
	}
	if _, code := ph.call("offer", "pair.offer", map[string]any{"code": "22222222", "name": "x"}); code != CodeForbidden {
		t.Fatalf("pair.offer over relay = %q, want FORBIDDEN", code)
	}
	if _, code := ph.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth: %s", code)
	}
	b, _ := json.Marshal(map[string]any{"v": 1, "id": "pair2", "method": "pair.complete", "params": map[string]any{"secret": secret}})
	ph.write(ph.sess.Seal(b))
	var f struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	typ, frame, err := ph.read()
	if err != nil || typ != websocket.MessageBinary {
		t.Fatalf("read: %v", err)
	}
	plain, err := ph.sess.Open(frame)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(plain, &f); err != nil || f.Error == nil || f.Error.Code != CodeForbidden {
		t.Fatalf("pair.complete on an authenticated relay conn = %s", plain)
	}
	if !strings.Contains(f.Error.Message, "relay") {
		t.Fatalf("pair.complete refusal message = %q, want it to mention the relay", f.Error.Message)
	}
	// 配对密钥没有被用掉（没有发设备凭据）
	if n := len(s.devices.list()); n != 1 {
		t.Fatalf("devices after pair.complete over relay = %d, want 1", n)
	}
}

// 撤销设备：中继 worker 被叫停，邮箱从服务器上消失（3s 内）。
func TestRevokeDeviceStopsRelayWorker(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, dev := relayDevice(t, hs)
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })

	// 电脑上撤销：另一条路（局域网直连带这个 token）接着就该被拒
	if err := s.RevokeDevice(dev.Device.ID); err != nil {
		t.Fatal(err)
	}
	// 手机自己还连在中继上，邮箱不会消失；看的是桌面这一侧离开了
	waitFor(t, "the desktop to leave the mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return !d })
	if n := s.relayLive(); n != 0 {
		t.Fatalf("relay workers after revoke = %d, want 0", n)
	}
	// 撤销后这个 token 在直连上也不能用（握手阶段就 401）
	if c, _ := dial(t, s, dev.Token, ""); c != nil {
		t.Fatal("revoked device token still upgrades")
	}
	// 撤销后中继 worker 不会自己回来
	time.Sleep(100 * time.Millisecond)
	if n := rs.MailboxCount(); n != 0 {
		t.Fatalf("relay mailbox came back after revoke: %d", n)
	}
}

// 手机在中继上撤销自己：响应发出后中继 worker 也停掉。
func TestSelfRevokeOverRelayStopsWorker(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, dev := relayDevice(t, hs)
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })

	ph := dialPhone(t, relayWSURL(hs), dev.Relay)
	if _, code := ph.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth: %s", code)
	}
	if _, code := ph.call("revoke", "devices.revoke", map[string]any{"id": dev.Device.ID}); code != "" {
		t.Fatalf("devices.revoke: %s", code)
	}
	// 手机自己还连在中继上，邮箱不会消失；看的是桌面这一侧离开了
	waitFor(t, "the desktop to leave the mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return !d })
	if n := len(s.devices.list()); n != 0 {
		t.Fatalf("devices after self revoke = %d", n)
	}
}

// 关掉「允许手机连接」：发到中继的会话断开，worker 停掉；重新打开后连回来、照常认证。
func TestAllowPhoneOffStopsRelayWorkers(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, dev := relayDevice(t, hs)
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })

	ph := dialPhone(t, relayWSURL(hs), dev.Relay)
	if _, code := ph.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth: %s", code)
	}
	ph.hello()

	if err := s.SetAllowPhone(false); err != nil {
		t.Fatal(err)
	}
	// 手机自己还连在中继上，邮箱不会消失；看的是桌面这一侧离开了
	waitFor(t, "the desktop to leave the mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return !d })
	if n := s.relayLive(); n != 0 {
		t.Fatalf("relay workers with phone access off = %d, want 0", n)
	}

	// 重新打开：worker 回来，手机（设备记录还在）照常在中继上认证
	if err := s.SetAllowPhone(true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "desktop mailbox after re-enable", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })
	ph2 := dialPhone(t, relayWSURL(hs), dev.Relay)
	if _, code := ph2.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth after re-enable: %s", code)
	}
	if h := ph2.hello(); h.Reachability != ReachabilityRelayForTest {
		t.Fatalf("hello.reachability after re-enable = %q", h.Reachability)
	}
}

// 中继重启：worker 自己按退避连回来（手机上那条照常可用）。
func TestRelayReconnectsAfterServerRestart(t *testing.T) {
	shortRelayBackoff(t)
	// 固定端口的 httptest：同一个地址上先停再起，模拟中继重启
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	rs := mobilecprelay.New(mobilecprelay.Config{})
	hs := &httptest.Server{Listener: ln, Config: &http.Server{Handler: rs.Handler()}}
	hs.Start()
	wsURL := "ws://" + addr

	s, _ := newTestService(t, true)
	startService(t, s)
	dev := pair(t, s, decodeSecret(t, s))
	if err := s.SetRelay(true, wsURL, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })

	// 停掉（同样丢掉了内存里的邮箱）再在同一个端口上起一个新的中继
	// httptest.Server.Close 不会关已经升级的 WebSocket：连同中继自己的连接一起关
	rs.CloseAll()
	hs.Close()
	waitFor(t, "the worker to notice the relay is gone", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return !d })
	ln2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("port %s busy after close: %v", addr, err)
	}
	rs2 := mobilecprelay.New(mobilecprelay.Config{})
	hs2 := &httptest.Server{Listener: ln2, Config: &http.Server{Handler: rs2.Handler()}}
	hs2.Start()
	t.Cleanup(hs2.Close)

	waitFor(t, "the worker to reconnect", func() bool { d, _ := rs2.Presence(dev.Relay.Mailbox); return d })
	ph := dialPhone(t, wsURL, dev.Relay)
	if _, code := ph.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth after reconnect: %s", code)
	}
	if h := ph.hello(); h.Reachability != ReachabilityRelayForTest {
		t.Fatalf("hello.reachability after reconnect = %q", h.Reachability)
	}
}

// 灯：数据帧在会话建立前丢掉；连满之后再来一次握手 = 新的逻辑连接（旧的断开）。
func TestRelayNewHandshakeReplacesLogicalConn(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, dev := relayDevice(t, hs)
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })

	ph := dialPhone(t, relayWSURL(hs), dev.Relay)
	if _, code := ph.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth: %s", code)
	}
	ph.hello()

	// 同一条 socket 上再握手一次：电脑回新的 'D' 握手帧，旧逻辑连接被换掉
	frame, salt, err := relaycrypto.NewHandshake(relaycrypto.RolePhone)
	if err != nil {
		t.Fatal(err)
	}
	ph.write(frame)
	typ, dFrame, err := ph.read()
	if err != nil || typ != websocket.MessageBinary || !relaycrypto.IsHandshake(dFrame) {
		t.Fatalf("second handshake: %v", err)
	}
	role, dSalt, err := relaycrypto.ParseHandshake(dFrame)
	if err != nil || role != relaycrypto.RoleDesktop {
		t.Fatalf("second desktop handshake role %#x: %v", role, err)
	}
	sess2, err := relaycrypto.NewSession(ph.key, relaycrypto.RolePhone, dSalt, salt, ph.mailbox)
	if err != nil {
		t.Fatal(err)
	}
	// 新会话是新的逻辑连接：先认证再说话
	b, _ := json.Marshal(map[string]any{"v": 1, "id": "a2", "method": relayAuthMethod, "params": map[string]any{"token": dev.Token}})
	ph.write(sess2.Seal(b))
	typ, frame, err = ph.read()
	if err != nil || typ != websocket.MessageBinary {
		t.Fatalf("read after re-handshake: %v", err)
	}
	if _, err := sess2.Open(frame); err != nil {
		t.Fatalf("new session could not open the reply: %v", err)
	}
	waitFor(t, "exactly one relay conn in s.conns", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		n := 0
		for c := range s.conns {
			if c.relay {
				n++
			}
		}
		return n == 1
	})
}

// 灯：不会往日志里写任何密钥（这里只核对日志格式函数不回显错误文本）。
func TestRelayErrorClassHasNoDetails(t *testing.T) {
	if got := errorClass(errRelayAuth, 0); got != "auth rejected" {
		t.Fatalf("errorClass(errRelayAuth) = %q", got)
	}
	if got := errorClass(context.Canceled, 0); got != "canceled" {
		t.Fatalf("errorClass(canceled) = %q", got)
	}
	if got := mailboxPrefix("abcdefghij"); got != "abcdef" {
		t.Fatalf("mailboxPrefix = %q", got)
	}
}

// 灯：退避的抖动在 ±20% 内，且对同一个种子稳定。
func TestRelayBackoffJitterRange(t *testing.T) {
	for i := 0; i < 200; i++ {
		seed := string(rune('a'+i%26)) + string(rune('a'+i/26))
		d := jitterBackoff(10*time.Second, seed)
		if d < 8*time.Second || d > 12*time.Second {
			t.Fatalf("jitterBackoff(10s, %q) = %v, want within ±20%%", seed, d)
		}
		if d != jitterBackoff(10*time.Second, seed) {
			t.Fatal("jitterBackoff must be deterministic per seed")
		}
	}
}

// State.Relay：设置 + 连接状态；连上邮箱后 online，换到连不上的地址后报错误类别（不含对端文本）。
// 换地址会让 worker 断开旧中继、去连新的。
func TestRelayStateReportsStatusAndSwitchesURL(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, dev := relayDevice(t, hs)
	waitFor(t, "relay online in State", func() bool {
		r := s.State().Relay
		return r.Enabled && r.Workers == 1 && r.Online == 1 && r.LastError == ""
	})
	st := s.State().Relay
	if st.URL != relayWSURL(hs) || st.HasAccessSecret {
		t.Fatalf("State.Relay = %+v", st)
	}
	raw, _ := json.Marshal(s.State())
	// 邮箱名是公开给中继的（devices[].relayMailbox），relayKey 永远不能出现
	if strings.Contains(string(raw), dev.Relay.Key) {
		t.Fatalf("State leaks the relay key: %s", raw)
	}

	// 换到一个不存在的路径：旧邮箱里的桌面要离开，状态变成 http 404
	if err := s.SetRelay(true, relayWSURL(hs)+"/nowhere", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the desktop to leave the old mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return !d })
	waitFor(t, "a relay error in State", func() bool {
		r := s.State().Relay
		return r.Workers == 1 && r.Online == 0 && r.LastError == "http 404"
	})

	// 关掉中继：没有 worker、没有错误
	if err := s.SetRelay(false, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "relay off in State", func() bool {
		r := s.State().Relay
		return !r.Enabled && r.Workers == 0 && r.Online == 0 && r.LastError == ""
	})
}

// relay.info：中继关着什么都不给；开着时给已认证的设备地址、口令与它自己的邮箱名（没有 relayKey）。
func TestRelayInfo(t *testing.T) {
	shortRelayBackoff(t)
	hs, _ := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	dev := pair(t, s, decodeSecret(t, s))
	c, _ := dial(t, s, dev.Token, "")
	raw, code := call(t, c, "1", "relay.info", nil)
	if code != "" || strings.TrimSpace(string(raw)) != `{"enabled":false}` {
		t.Fatalf("relay.info with the relay off = %s %q", raw, code)
	}
	secret := "op-secret"
	if err := s.SetRelay(true, relayWSURL(hs), &secret); err != nil {
		t.Fatal(err)
	}
	raw, code = call(t, c, "2", "relay.info", nil)
	if code != "" {
		t.Fatalf("relay.info: %s", code)
	}
	var info RelayInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	if !info.Enabled || info.URL != relayWSURL(hs) || info.AccessSecret != secret || info.Mailbox != dev.Relay.Mailbox {
		t.Fatalf("relay.info = %+v", info)
	}
	if strings.Contains(string(raw), dev.Relay.Key) {
		t.Fatalf("relay.info leaks the relay key: %s", raw)
	}
	// 没认证：和其他方法一样拿不到
	anon, _ := dial(t, s, "", "")
	if _, code := call(t, anon, "3", "relay.info", nil); code != CodeUnauthorized {
		t.Fatalf("anonymous relay.info = %q, want UNAUTHORIZED", code)
	}
}

// 离开局域网后重连：手机在局域网里配对，之后电脑才填了自建通道地址——已经在中继上的已鉴权
// 会话会立刻收到 hello.advertised；之后再调 hello 也能拿到同一份地址。清空时事件和 hello 都不再带它。
func TestRelayAuthenticatedHelloCarriesAdvertisedHost(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, dev := relayDevice(t, hs)
	waitFor(t, "desktop mailbox", func() bool { d, _ := rs.Presence(dev.Relay.Mailbox); return d })

	ph := dialPhone(t, relayWSURL(hs), dev.Relay)
	if _, code := ph.call("auth", relayAuthMethod, map[string]any{"token": dev.Token}); code != "" {
		t.Fatalf("relay.auth: %s", code)
	}
	h := ph.hello()
	if h.Reachability != ReachabilityRelayForTest {
		t.Fatalf("hello.reachability = %q, want relay", h.Reachability)
	}
	if h.AdvertisedHost != "" || h.Port != 0 {
		t.Fatalf("hello over relay before advertised host = advertised %q port %d, want none", h.AdvertisedHost, h.Port)
	}

	if err := s.SetAdvertisedHost("nomi-laptop.tailnet-name.ts.net"); err != nil {
		t.Fatal(err)
	}
	ev := ph.event(EventAdvertised)
	host, _ := ev["advertisedHost"].(string)
	port, _ := ev["port"].(float64)
	if host != "nomi-laptop.tailnet-name.ts.net" || int(port) != s.Port() || port <= 0 {
		t.Fatalf("live advertised event over relay = %v, want cleaned host and listening port %d", ev, s.Port())
	}
	h = ph.hello()
	if h.AdvertisedHost != "nomi-laptop.tailnet-name.ts.net" || h.Port != s.Port() || h.Port <= 0 {
		t.Fatalf("hello over relay = advertised %q port %d, want %q port %d", h.AdvertisedHost, h.Port, "nomi-laptop.tailnet-name.ts.net", s.Port())
	}

	// 电脑清空地址：同一条中继会话立刻收到事件，再调 hello 也不再带它（桌面 worker 不受影响）
	if err := s.SetAdvertisedHost(""); err != nil {
		t.Fatal(err)
	}
	ev = ph.event(EventAdvertised)
	if ev["advertisedHost"] != nil || ev["port"] != nil {
		t.Fatalf("cleared advertised event over relay = %v, want no host/port", ev)
	}
	if h := ph.hello(); h.AdvertisedHost != "" || h.Port != 0 {
		t.Fatalf("hello.advertisedHost after clearing = %q port %d, want none", h.AdvertisedHost, h.Port)
	}
}

func TestSetRelayPushesRelayUpdatedToLiveConnections(t *testing.T) {
	shortRelayBackoff(t)
	hs, _ := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	dev := pair(t, s, decodeSecret(t, s))
	c, status := dial(t, s, dev.Token, "")
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("dial %d", status)
	}
	if _, code := call(t, c, "h1", "hello", nil); code != "" {
		t.Fatalf("hello: %s", code)
	}

	secret := "live-op-secret"
	if err := s.SetRelay(true, relayWSURL(hs), &secret); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, raw, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read relay.updated: %v", err)
	}
	if strings.Contains(string(raw), dev.Relay.Key) {
		t.Fatalf("relay.updated leaks relayKey: %s", raw)
	}
	var ev struct {
		Event string `json:"event"`
		Data  struct {
			Type         string `json:"type"`
			Enabled      bool   `json:"enabled"`
			URL          string `json:"url"`
			AccessSecret string `json:"accessSecret"`
			Mailbox      string `json:"mailbox"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Event != EventRelayUpdated || ev.Data.Type != EventRelayUpdated || !ev.Data.Enabled ||
		ev.Data.URL != relayWSURL(hs) || ev.Data.AccessSecret != secret || ev.Data.Mailbox != dev.Relay.Mailbox {
		t.Fatalf("unexpected relay.updated event: %s", raw)
	}

	if err := s.SetRelay(false, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}
	_, rawOff, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read relay.updated off: %v", err)
	}
	if err := json.Unmarshal(rawOff, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Event != EventRelayUpdated || ev.Data.Enabled {
		t.Fatalf("expected disabled relay.updated, got %s", rawOff)
	}
}

func TestRelayReadyTrackingAndURLChange(t *testing.T) {
	shortRelayBackoff(t)
	hs1, _ := startTestRelay(t)
	hs2, _ := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	dev := pair(t, s, decodeSecret(t, s))

	// 先在没有手机连线时启用中继 1：邮箱在线但手机端尚未同步到中继地址
	if err := s.SetRelay(true, relayWSURL(hs1), nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "relay1 worker online", func() bool {
		return s.RelayStatus().Online == 1
	})
	st := s.State()
	if st.Relay.Workers != 1 || st.Relay.Online != 1 || st.Relay.Ready != 0 {
		t.Fatalf("before phone sync: workers=%d online=%d ready=%d", st.Relay.Workers, st.Relay.Online, st.Relay.Ready)
	}
	if len(st.Devices) != 1 || st.Devices[0].RelayReady {
		t.Fatalf("expected device RelayReady=false before sync: %+v", st.Devices)
	}

	// 手机在局域网直连上拉取 relay.info：立即记为已同步
	c, status := dial(t, s, dev.Token, "")
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("dial %d", status)
	}
	defer func() { _ = c.CloseNow() }()
	if _, code := call(t, c, "ri", "relay.info", nil); code != "" {
		t.Fatalf("relay.info: %s", code)
	}
	st = s.State()
	if st.Relay.Ready != 1 || len(st.Devices) != 1 || !st.Devices[0].RelayReady {
		t.Fatalf("after relay.info: ready=%d devs=%+v", st.Relay.Ready, st.Devices)
	}

	// 换到另一个中继 URL：先断开直连，确认未同步到新 URL 前回到 false
	_ = c.CloseNow()
	if err := s.SetRelay(true, relayWSURL(hs2), nil); err != nil {
		t.Fatal(err)
	}
	st = s.State()
	if st.Relay.Ready != 0 || len(st.Devices) != 1 || st.Devices[0].RelayReady {
		t.Fatalf("after relay URL change: ready=%d devs=%+v", st.Relay.Ready, st.Devices)
	}
}

func TestRelayAuthRejectionUsesLongBackoff(t *testing.T) {
	setRelayBackoff(10*time.Millisecond, 10*time.Second, time.Second)
	t.Cleanup(func() { setRelayBackoff(0, 0, 0) })
	attempts := make(chan struct{}, 2)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case attempts <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(hs.Close)
	s, _ := relayDevice(t, hs)
	waitFor(t, "relay auth rejected", func() bool {
		return s.RelayStatus().LastError == "auth rejected"
	})
	<-attempts
	select {
	case <-attempts:
		t.Fatal("retried rejected credentials at the shortest interval")
	case <-time.After(150 * time.Millisecond):
	}
	s.nudgeRelay()
	select {
	case <-attempts:
	case <-time.After(2 * time.Second):
		t.Fatal("network change did not wake the worker")
	}
}

func TestRelayNudgeWakesBackoffWorker(t *testing.T) {
	// Long backoff so normal retry would take >10s; nudgeRelay() must wake it immediately.
	setRelayBackoff(10*time.Second, 20*time.Second, 20*time.Second)
	t.Cleanup(func() { setRelayBackoff(0, 0, 0) })

	s, _ := newTestService(t, true)
	startService(t, s)
	dev := pair(t, s, decodeSecret(t, s))

	// Point to an unreachable port first so the worker enters backoff.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadURL := "ws://" + ln.Addr().String()
	_ = ln.Close()
	if err := s.SetRelay(true, deadURL, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "worker enters failure state", func() bool {
		return s.RelayStatus().LastError != ""
	})

	// Now start a real relay, update URL without stopRelay() or call SetRelay + nudgeRelay() to wake immediately.
	hs, rs := startTestRelay(t)
	s.mu.Lock()
	s.relay.URL = relayWSURL(hs)
	s.mu.Unlock()
	s.nudgeRelay()

	waitFor(t, "nudged desktop mailbox online", func() bool {
		d, _ := rs.Presence(dev.Relay.Mailbox)
		return d
	})
}

func decodePairPayload(t *testing.T, payload string) PairPayload {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		t.Fatalf("decode pair payload: %v", err)
	}
	var p PairPayload
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("unmarshal pair payload: %v", err)
	}
	return p
}

func dialPhoneAccess(t *testing.T, wsURL string, cred RelayCredential, access string) *fakePhone {
	t.Helper()
	key, err := base64.RawURLEncoding.DecodeString(cred.Key)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, auth, err := relaycrypto.Derive(key)
	if err != nil || mailbox != cred.Mailbox {
		t.Fatalf("derive: %v", err)
	}
	protos := []string{
		mobilecprelay.Protocol,
		"nomi-relay-role." + string(mobilecprelay.RolePhone),
		"nomi-relay-auth." + auth,
	}
	if access != "" {
		protos = append(protos, "nomi-relay-access."+access)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, wsURL+mobilecprelay.PathPrefix+mailbox, &websocket.DialOptions{
		Subprotocols:    protos,
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		t.Fatalf("phone dial: %v", err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	ws.SetReadLimit(int64(maxRelayFrameBytes))
	ph := &fakePhone{t: t, key: key, mailbox: mailbox, ws: ws, ctx: context.Background()}

	frame, salt, err := relaycrypto.NewHandshake(relaycrypto.RolePhone)
	if err != nil {
		t.Fatal(err)
	}
	ph.write(frame)
	typ, dFrame, err := ph.read()
	if err != nil || typ != websocket.MessageBinary || !relaycrypto.IsHandshake(dFrame) {
		t.Fatalf("desktop handshake: %v (binary=%v)", err, typ == websocket.MessageBinary)
	}
	role, dSalt, err := relaycrypto.ParseHandshake(dFrame)
	if err != nil || role != relaycrypto.RoleDesktop {
		t.Fatalf("desktop handshake role = %#x, %v", role, err)
	}
	ph.sess, err = relaycrypto.NewSession(key, relaycrypto.RolePhone, dSalt, salt, mailbox)
	if err != nil {
		t.Fatal(err)
	}
	return ph
}

func TestPairingLinkIncludesRelayWhenEnabled(t *testing.T) {
	shortRelayBackoff(t)
	hs, _ := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)

	resOff, err := s.PairingLinkInfo()
	if err != nil {
		t.Fatal(err)
	}
	if resOff.ViaRelay {
		t.Fatal("expected ViaRelay=false when relay is off")
	}
	pOff := decodePairPayload(t, resOff.Payload)
	if pOff.Relay != nil {
		t.Fatalf("expected nil Relay in payload when relay is off, got %+v", pOff.Relay)
	}

	secret := "pair-access-secret"
	if err := s.SetRelay(true, relayWSURL(hs), &secret); err != nil {
		t.Fatal(err)
	}
	resOn, err := s.PairingLinkInfo()
	if err != nil {
		t.Fatal(err)
	}
	if !resOn.ViaRelay {
		t.Fatal("expected ViaRelay=true when relay is enabled")
	}
	pOn := decodePairPayload(t, resOn.Payload)
	if pOn.Relay == nil {
		t.Fatal("expected non-nil Relay in payload when relay is enabled")
	}
	if pOn.Relay.URL != relayWSURL(hs) || pOn.Relay.Access != secret {
		t.Fatalf("unexpected PairRelay: %+v", pOn.Relay)
	}
	rawKey, err := relaycrypto.DerivePairingKey(pOn.Secret)
	if err != nil || len(rawKey) != relaycrypto.KeySize {
		t.Fatalf("derive relay key from pairing secret: err=%v len=%d", err, len(rawKey))
	}
	waitFor(t, "pairing relay online", func() bool {
		return s.RelayStatus().PairingOnline && s.RelayStatus().Workers == 0
	})
}

func TestPairOverRelay(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	if err := s.SetRelay(true, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}

	res, err := s.PairingLinkInfo()
	if err != nil {
		t.Fatal(err)
	}
	p := decodePairPayload(t, res.Payload)
	if p.Relay == nil {
		t.Fatal("expected relay in payload")
	}
	rawKey, err := relaycrypto.DerivePairingKey(p.Secret)
	if err != nil {
		t.Fatal(err)
	}
	pairKeyB64 := base64.RawURLEncoding.EncodeToString(rawKey)
	pairMailbox, _, err := relaycrypto.Derive(rawKey)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "pairing worker connected", func() bool {
		d, _ := rs.Presence(pairMailbox)
		return d && s.RelayStatus().PairingOnline && s.RelayStatus().Workers == 0
	})

	ph := dialPhoneAccess(t, p.Relay.URL, RelayCredential{Key: pairKeyB64, Mailbox: pairMailbox}, p.Relay.Access)
	raw, code := ph.call("p1", "pair.complete", map[string]any{"secret": p.Secret, "name": "Relay Phone"})
	if code != "" {
		t.Fatalf("pair.complete over relay failed: %s", code)
	}
	var out PairResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Device.ID == "" || !strings.HasPrefix(out.Token, "nomi-dev-") || out.Relay.Key == "" || out.Relay.Mailbox == "" {
		t.Fatalf("unexpected pair result: %+v", out)
	}
	if out.Relay.Mailbox == pairMailbox {
		t.Fatal("permanent device mailbox must differ from one-time pairing mailbox")
	}
	if !out.Device.RelayReady {
		t.Fatal("expected RelayReady=true when paired via QR with relay enabled")
	}

	// 临时配对 worker 退出，只剩新配对设备的 worker
	waitFor(t, "pairing worker replaced by device worker", func() bool {
		dPair, _ := rs.Presence(pairMailbox)
		dDev, _ := rs.Presence(out.Relay.Mailbox)
		st := s.RelayStatus()
		return !dPair && dDev && s.relayLive() == 1 && st.Workers == 1 && st.Online == 1 && !st.PairingOnline
	})
	if st := s.State(); st.Relay.Ready != 1 || len(st.Devices) != 1 || !st.Devices[0].RelayReady {
		t.Fatalf("unexpected relay ready state after relay pair: ready=%d devs=%+v", st.Relay.Ready, st.Devices)
	}

	// 新设备用自己的 token 经永久中继连上来
	ph2 := dialPhone(t, relayWSURL(hs), out.Relay)
	if _, code := ph2.call("a1", relayAuthMethod, map[string]any{"token": out.Token}); code != "" {
		t.Fatalf("relay.auth: %s", code)
	}
	h := ph2.hello()
	if h.Reachability != relayReason {
		t.Fatalf("reachability = %q, want %q", h.Reachability, relayReason)
	}
}

func TestRelayPairingConnRejectsOtherMethods(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	if err := s.SetRelay(true, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}
	res, err := s.PairingLinkInfo()
	if err != nil {
		t.Fatal(err)
	}
	p := decodePairPayload(t, res.Payload)
	rawKey, _ := relaycrypto.DerivePairingKey(p.Secret)
	pairKeyB64 := base64.RawURLEncoding.EncodeToString(rawKey)
	pairMailbox, _, _ := relaycrypto.Derive(rawKey)
	waitFor(t, "pairing worker connected", func() bool {
		d, _ := rs.Presence(pairMailbox)
		return d
	})

	ph := dialPhoneAccess(t, p.Relay.URL, RelayCredential{Key: pairKeyB64, Mailbox: pairMailbox}, p.Relay.Access)
	for _, tc := range []struct {
		id     string
		method string
		params any
	}{
		{"m1", "hello", nil},
		{"m2", relayAuthMethod, map[string]any{"token": "nomi-dev-fake"}},
		{"m3", "pair.offer", map[string]any{"code": "AAAA-BBBB", "name": "x"}},
	} {
		if _, code := ph.call(tc.id, tc.method, tc.params); code == "" {
			t.Fatalf("expected error for %s on pairing relay connection", tc.method)
		}
	}
}

func TestCancelPairingStopsPairingRelay(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	if err := s.SetRelay(true, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}
	res, err := s.PairingLinkInfo()
	if err != nil {
		t.Fatal(err)
	}
	p := decodePairPayload(t, res.Payload)
	rawKey, _ := relaycrypto.DerivePairingKey(p.Secret)
	pairMailbox, _, _ := relaycrypto.Derive(rawKey)
	waitFor(t, "pairing worker connected", func() bool {
		d, _ := rs.Presence(pairMailbox)
		return d && s.relayLive() == 1
	})

	s.CancelPairing()
	waitFor(t, "pairing worker stopped after CancelPairing", func() bool {
		d, _ := rs.Presence(pairMailbox)
		return !d && s.relayLive() == 0 && !s.RelayStatus().PairingOnline
	})

	// 再次开启配对，然后 SetRelay 换地址：进行中的配对必须作废（PairingOpen=false）
	if _, err := s.PairingLinkInfo(); err != nil {
		t.Fatal(err)
	}
	if !s.State().PairingOpen {
		t.Fatal("expected PairingOpen=true")
	}
	hs2, _ := startTestRelay(t)
	if err := s.SetRelay(true, relayWSURL(hs2), nil); err != nil {
		t.Fatal(err)
	}
	if s.State().PairingOpen {
		t.Fatal("expected PairingOpen=false after SetRelay changed URL")
	}
	waitFor(t, "no workers left after SetRelay cancels pairing", func() bool {
		return s.relayLive() == 0
	})
}

func TestDirectPairFailureStopsPairingRelay(t *testing.T) {
	shortRelayBackoff(t)
	hs, rs := startTestRelay(t)
	s, _ := newTestService(t, true)
	startService(t, s)
	if err := s.SetRelay(true, relayWSURL(hs), nil); err != nil {
		t.Fatal(err)
	}
	res, err := s.PairingLinkInfo()
	if err != nil {
		t.Fatal(err)
	}
	p := decodePairPayload(t, res.Payload)
	rawKey, err := relaycrypto.DerivePairingKey(p.Secret)
	if err != nil {
		t.Fatal(err)
	}
	pairMailbox, _, _ := relaycrypto.Derive(rawKey)
	waitFor(t, "pairing worker connected", func() bool {
		d, _ := rs.Presence(pairMailbox)
		return d && s.relayLive() == 1 && s.RelayStatus().PairingOnline
	})

	ws, status := dial(t, s, "", "")
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("direct dial status %d", status)
	}
	defer func() { _ = ws.CloseNow() }()
	if _, code := call(t, ws, "p-bad", "pair.complete", map[string]any{"secret": "wrong-secret", "name": "Bad"}); code != CodeUnauthorized {
		t.Fatalf("pair.complete wrong secret code = %q, want %q", code, CodeUnauthorized)
	}
	waitFor(t, "pairing worker stopped after direct pair failure", func() bool {
		return s.relayLive() == 0 && !s.RelayStatus().PairingOnline
	})
}

func TestWaitRelayBoundedDoesNotHoldLockWhileWorkerExits(t *testing.T) {
	s, _ := newTestService(t, false)
	sch := s.relays()
	stop := make(chan struct{})
	sch.mu.Lock()
	sch.workers["dev-1"] = stop
	sch.wg.Add(1)
	sch.mu.Unlock()

	exited := make(chan struct{})
	go func() {
		defer close(exited)
		defer sch.wg.Done()
		time.Sleep(20 * time.Millisecond)
		// Exiting worker acquires sch.mu; waitRelayBounded must not hold it.
		s.setRelayStatus("dev-1", stop, false, "closed")
	}()

	start := time.Now()
	s.waitRelayBounded(500 * time.Millisecond)
	elapsed := time.Since(start)
	<-exited
	if elapsed >= 250*time.Millisecond {
		t.Fatalf("waitRelayBounded stalled for %v, expected prompt exit without lock contention", elapsed)
	}
	if _, _, _, err := s.devices.issue("phone-2", [32]byte{1}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.enabled = true
	s.stopped = false
	s.relay = RelaySettings{Enabled: true, URL: "ws://127.0.0.1:1"}
	s.mu.Unlock()
	s.refreshRelay()
	if got := s.relayLive(); got != 0 {
		t.Fatalf("refreshRelay must not register new workers after waitRelayBounded, live=%d", got)
	}
}
