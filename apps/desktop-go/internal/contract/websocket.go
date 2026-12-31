package contract

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	defaultWSWriteTimeout        = 10 * time.Second
	defaultWSPingInterval        = 30 * time.Second
	defaultWSSendQueueSize       = 512
	defaultWSReadLimit     int64 = 64 << 20
)

// callerSeq：每条连接一个调用方 id（契约 caller.id）
var callerSeq atomic.Int64

// 与 packages/contract/src/websocket.ts 一致
const (
	WSProtocol      = "nomi.contract.v1"
	WSTokenPrefix   = "nomi-token."
	WSSurfacePrefix = "nomi-surface."
)

// WSServer：只听 127.0.0.1，校验 Origin、token、surface。
//
// 每个窗口一份 token（Issue），服务端记 token → 界面：caller 的界面由 token 决定，
// 子协议里自报的界面只用来核对，与 token 不符直接拒绝握手。
// 窗口关闭时撤销它的 token（Issue 返回的 revoke），同时断开还连着的连接，之后用这份 token 重连也被拒。
type WSServer struct {
	Router  *Router
	Origins map[string]bool
	URL     string
	ln      net.Listener

	// WriteTimeout：单帧写入 / Ping 超时（零值取 defaultWSWriteTimeout）；防止慢/挂起连接无限阻塞广播。
	WriteTimeout time.Duration
	// PingInterval：空闲心跳周期（零值取 defaultWSPingInterval；负值禁用心跳）。
	PingInterval time.Duration
	// SendQueueSize：单连接异步发送队列容量（零值取 defaultWSSendQueueSize）；满则主动断开卡死连接。
	SendQueueSize int
	// ReadLimit：单帧读取上限（字节，零值取 defaultWSReadLimit）。
	ReadLimit int64

	mu     sync.Mutex
	grants map[string]*wsGrant // token → 窗口身份
}

// wsGrant：一份 token 绑定的界面，与用它连上的连接（撤销时断开）
type wsGrant struct {
	surface string
	conns   map[*context.CancelFunc]struct{}
}

// Issue 给一个窗口发 token，绑定界面 surface（chat / mascot）；返回的 revoke 撤销 token 并断开用它连上的连接
// （可重复调用）。窗口重建时发新 token，旧窗口关闭时撤销旧的。
func (s *WSServer) Issue(surface string) (token string, revoke func()) {
	if surface != "chat" && surface != "mascot" {
		panic("contract: no WebSocket surface " + surface)
	}
	token = NewToken()
	s.mu.Lock()
	if s.grants == nil {
		s.grants = map[string]*wsGrant{}
	}
	s.grants[token] = &wsGrant{surface: surface, conns: map[*context.CancelFunc]struct{}{}}
	s.mu.Unlock()
	return token, func() { s.revoke(token) }
}

func (s *WSServer) revoke(token string) {
	// g.conns 也会被 serve 退出时并发删除，锁内拷出来再锁外取消（#208）
	s.mu.Lock()
	var cancels []context.CancelFunc
	if g := s.grants[token]; g != nil {
		for c := range g.conns {
			cancels = append(cancels, *c)
		}
	}
	delete(s.grants, token)
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

// grant 按 token 找窗口身份（逐个定长比较，不按 map 查找泄露时序）；调用方持有 s.mu
func (s *WSServer) grant(token string) *wsGrant {
	var found *wsGrant
	for t, g := range s.grants {
		if subtle.ConstantTimeCompare([]byte(t), []byte(token)) == 1 {
			found = g
		}
	}
	return found
}

func NewToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *WSServer) Start() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	s.ln = ln
	s.URL = "ws://" + ln.Addr().String()
	go http.Serve(ln, http.HandlerFunc(s.serve))
	return nil
}

func (s *WSServer) serve(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if !s.Origins[origin] {
		log.Printf("[ws] origin rejected: %q", origin)
		http.Error(w, "origin is not allowed", http.StatusForbidden)
		return
	}
	var token, surface string
	hasProto := false
	for _, p := range strings.Split(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
		p = strings.TrimSpace(p)
		switch {
		case p == WSProtocol:
			hasProto = true
		case strings.HasPrefix(p, WSTokenPrefix):
			token = p[len(WSTokenPrefix):]
		case strings.HasPrefix(p, WSSurfacePrefix):
			surface = p[len(WSSurfacePrefix):]
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// 界面取 token 绑定的那个；自报的界面必须存在且与之一致（桌面角色的 token 自报 chat 被拒）
	s.mu.Lock()
	g := s.grant(token)
	ok := hasProto && token != "" && g != nil && surface == g.surface
	if ok {
		g.conns[&cancel] = struct{}{}
		defer func() {
			s.mu.Lock()
			delete(g.conns, &cancel)
			s.mu.Unlock()
		}()
	}
	s.mu.Unlock()
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{WSProtocol}, InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer c.CloseNow()
	readLimit := s.ReadLimit
	if readLimit <= 0 {
		readLimit = defaultWSReadLimit
	}
	c.SetReadLimit(readLimit)

	writeTimeout := s.WriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = defaultWSWriteTimeout
	}
	qSize := s.SendQueueSize
	if qSize <= 0 {
		qSize = defaultWSSendQueueSize
	}
	pingInterval := s.PingInterval
	if pingInterval == 0 {
		pingInterval = defaultWSPingInterval
	}

	// 不 close(sendCh)，只靠 ctx.Done() 退出 writer，避免并发 Router.Emit 往已关闭 channel 发送 panic。
	// 可覆盖的状态快照事件（如 fleet.changed / harness.tabsChanged / agents.changed）在队列压力大时
	// 合并为最新一份，避免瞬时突发把整条连接与所有活跃流一起杀掉。
	sendCh := make(chan []byte, qSize)
	snapNotify := make(chan struct{}, 1)
	var snapMu sync.Mutex
	snapPending := map[string][]byte{}
	replaceableEvents := map[string]bool{
		"fleet.changed":       true,
		"harness.tabsChanged": true,
		"agents.changed":      true,
	}
	popSnapshot := func() ([]byte, bool) {
		snapMu.Lock()
		defer snapMu.Unlock()
		for k, v := range snapPending {
			delete(snapPending, k)
			return v, true
		}
		return nil, false
	}
	var writerWG sync.WaitGroup
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		var pingC <-chan time.Time
		if pingInterval > 0 {
			tk := time.NewTicker(pingInterval)
			defer tk.Stop()
			pingC = tk.C
		}
		writeFrame := func(b []byte) bool {
			wctx, wcancel := context.WithTimeout(ctx, writeTimeout)
			err := c.Write(wctx, websocket.MessageText, b)
			wcancel()
			if err != nil {
				log.Printf("[ws] write failed (surface=%s): %v; closing connection", g.surface, err)
				cancel()
				return false
			}
			return true
		}
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-sendCh:
				if !writeFrame(b) {
					return
				}
			case <-snapNotify:
				for {
					b, ok := popSnapshot()
					if !ok {
						break
					}
					if !writeFrame(b) {
						return
					}
				}
			case <-pingC:
				// 优先把积压在队列里的帧发完
				select {
				case b := <-sendCh:
					if !writeFrame(b) {
						return
					}
					continue
				default:
				}
				pctx, pcancel := context.WithTimeout(ctx, writeTimeout)
				err := c.Ping(pctx)
				pcancel()
				if err != nil {
					log.Printf("[ws] ping failed (surface=%s): %v; closing connection", g.surface, err)
					cancel()
					return
				}
			}
		}
	}()
	defer func() {
		cancel()
		c.CloseNow()
		writerWG.Wait()
	}()

	sess := s.Router.NewSession(ctx, Caller{Surface: g.surface, ID: int(callerSeq.Add(1)), Done: ctx.Done()}, func(f ServerFrame) {
		b, err := EncodeWire(f)
		if err != nil {
			return
		}
		if f.T == "event" && replaceableEvents[f.Event] {
			select {
			case <-ctx.Done():
				return
			case sendCh <- b:
				return
			default:
				snapMu.Lock()
				snapPending[f.Event] = b
				snapMu.Unlock()
				select {
				case snapNotify <- struct{}{}:
				default:
				}
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case sendCh <- b:
		default:
			log.Printf("[ws] send queue full (surface=%s, cap=%d); closing stalled connection", g.surface, qSize)
			cancel()
		}
	})
	defer sess.Close()
	for {
		typ, b, err := c.Read(ctx)
		if err != nil {
			if ctx.Err() == nil && !isNormalWSClose(err) {
				log.Printf("[ws] read failed (surface=%s): %v; closing connection", g.surface, err)
			}
			return
		}
		if typ == websocket.MessageText {
			sess.Handle(b)
		}
	}
}

func isNormalWSClose(err error) bool {
	if errors.Is(err, context.Canceled) {
		return true
	}
	st := websocket.CloseStatus(err)
	return st == websocket.StatusNormalClosure || st == websocket.StatusGoingAway
}
