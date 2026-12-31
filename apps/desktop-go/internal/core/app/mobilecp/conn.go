package mobilecp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/framechunk"
)

const (
	sendWriteTimeout = 10 * time.Second
	maxConnPushQueue = 256
)

// conn：一条手机连接。认证在握手前完成：dev != nil 表示已带设备 token；
// 否则只允许 pair.complete / pair.offer（短码要等电脑确认才签发令牌；成功后这条连接结束，手机用拿到的 token 重新连）。
type conn struct {
	s *Service
	// t：底下的消息管道（直连 WebSocket 或可选中继，见 transport.go）
	t   transport
	dev atomic.Pointer[Device] // nil = 只在配对
	// reason：这条连接走的路（hello.reachability：lan / tunnel / relay / loopback；只用于显示，不参与认证）
	reason string
	// relay：这条逻辑连接在中继上（见 relay.go）。
	// relayPairing=false 时 dev == nil 只允许 relay.auth；relayPairing=true 时只允许 pair.complete。
	relay        bool
	relayPairing bool
	// relayDevID：中继逻辑连接所属的设备（worker 的）；relay.auth 的 token 必须属于它
	relayDevID string
	ctx        context.Context
	cancel     context.CancelFunc

	wmu      sync.Mutex // 写帧串行
	pushOnce sync.Once
	pushCh   chan []byte
	// live：当前订阅的会话（切片 2；一条连接一个会话）。只经 atomic 读写，推送方不用拿锁。
	live atomic.Value // string

	// bridge：远端桌面契约代理会话（仅在已认证且收到 framechunk 二进制帧时按需创建）
	bridge *contractBridge
	asm    *framechunk.Assembler
}

func (c *conn) ensurePushQueue() chan []byte {
	c.pushOnce.Do(func() {
		c.pushCh = make(chan []byte, maxConnPushQueue)
	})
	return c.pushCh
}

func (c *conn) device() *Device { return c.dev.Load() }

func (c *conn) setDevice(d *Device) { c.dev.Store(d) }

func (c *conn) marshalFrame(f serverFrame) ([]byte, bool) {
	f.V = ProtocolVersion
	b, err := json.Marshal(f)
	return b, err == nil
}

func (c *conn) writeRaw(base context.Context, b []byte) bool {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.t == nil {
		return false
	}
	if base == nil {
		base = c.ctx
	}
	if base == nil {
		base = context.Background()
	}
	wctx, wcancel := context.WithTimeout(base, sendWriteTimeout)
	defer wcancel()
	if err := c.t.Write(wctx, b); err != nil {
		if c.cancel != nil {
			c.cancel()
		}
		return false
	}
	return true
}

// push：服务端主动推一帧（订阅会话的实时事件）。异步入有界队列，慢连接满队列直接断开，绝不阻塞桌面端真相源。
func (c *conn) push(f serverFrame) {
	if c.ctx != nil && c.ctx.Err() != nil {
		return
	}
	b, ok := c.marshalFrame(f)
	if !ok {
		return
	}
	ch := c.ensurePushQueue()
	if c.ctx != nil {
		select {
		case <-c.ctx.Done():
			return
		default:
		}
		select {
		case ch <- b:
		case <-c.ctx.Done():
		default:
			if c.cancel != nil {
				c.cancel()
			}
		}
		return
	}
	select {
	case ch <- b:
	default:
	}
}

// subscribe：这条连接现在只订阅 id 的实时事件。
func (c *conn) subscribe(id string) { c.live.Store(id) }

// subscribed：当前订阅的会话 id（没订阅为空）。
func (c *conn) subscribed() string {
	s, _ := c.live.Load().(string)
	return s
}

func (c *conn) send(f serverFrame) {
	if b, ok := c.marshalFrame(f); ok {
		c.writeRaw(c.ctx, b)
	}
}

func (c *conn) sendErr(id string, err error) {
	code, msg := CodeInternal, "internal error"
	var pe *Error
	if errors.As(err, &pe) {
		code, msg = pe.Code, pe.Message
	}
	c.send(serverFrame{ID: id, Error: &errorPayload{Code: code, Message: msg}})
}

// loop：逐帧读；请求串行处理。订阅会话的实时事件由真相源（SourceEvent）在别的 goroutine 上并发推，
// 写帧由 wmu 串行。
func (c *conn) loop(ctx context.Context) {
	ch := c.ensurePushQueue()
	stopWrite := make(chan struct{})
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopWrite:
				return
			case b := <-ch:
				if !c.writeRaw(ctx, b) {
					return
				}
			}
		}
	}()
	defer func() {
		close(stopWrite)
		<-writeDone
	}()
	// 先关传输以打断可能阻塞在 c.t.Write 中的写协程，再等待写协程退出
	defer c.t.Close()
	defer c.s.sessions.hub.unsubscribe(c) // 连接结束就不再往这里推
	defer c.s.abortShortOffer(c)
	defer c.s.files.abortConn(c)
	defer c.s.imgUploads.abortConn(c)
	defer c.s.voiceUploads.abortConn(c)
	defer func() {
		if c.bridge != nil {
			c.bridge.close()
		}
	}()
	if wt, ok := c.t.(*wsTransport); ok {
		wt.onBinary = c.handleBinaryChunk
	}
	for {
		b, err := c.t.Read(ctx)
		if err != nil {
			return
		}
		if framechunk.IsChunkFrame(b) {
			c.handleBinaryChunk(b)
			continue
		}
		var f clientFrame
		if json.Unmarshal(b, &f) != nil || f.ID == "" || f.Method == "" {
			// 坏帧：能给 id 就回错误，否则直接结束（对话方不守规矩）
			if f.ID != "" {
				c.sendErr(f.ID, errCode(CodeBadInput, "expected {id, method, params}"))
			}
			continue
		}
		if f.V != 0 && f.V != ProtocolVersion {
			c.sendErr(f.ID, errCode(CodeBadInput, "unsupported protocol version"))
			continue
		}
		if c.relay && c.relayPairing {
			if f.Method != "pair.complete" || c.device() != nil {
				c.sendErr(f.ID, errNotAuthed)
				continue
			}
		} else if c.relay && isPairingMethod(f.Method) {
			// 普通设备中继连接上没有配对（经中继配对只能走二维码里的一次性配对通道）
			c.sendErr(f.ID, errNoPairOverRelay)
			continue
		}
		if c.relay && !c.relayPairing && f.Method == relayAuthMethod && c.device() == nil {
			// 中继上的第一条会话：设备 token 只认这台 worker 自己的设备（同一邮箱就是这一台手机）
			err := c.s.handleRelayAuth(c, f.Params)
			if err != nil {
				c.sendErr(f.ID, err)
				c.cancel()
				return
			}
			c.send(serverFrame{ID: f.ID, Result: map[string]any{"ok": true}})
			continue
		}
		if c.device() == nil && !isPairingMethod(f.Method) {
			c.sendErr(f.ID, errNotAuthed)
			continue
		}
		var out any
		if f.Method == "pair.complete" && c.device() == nil {
			out, err = c.s.handlePair(ctx, f.Params)
			if err == nil {
				c.send(serverFrame{ID: f.ID, Result: out})
				c.cancel()         // 一次性：配对成功即断开，手机用 token 重连
				c.s.refreshRelay() // 先把响应送达，再收掉临时配对通道并为新设备启动中继 worker
				return
			}
			c.sendErr(f.ID, err)
			// 无论直连还是中继，consume 失败都会作废当前配对：立即收掉临时配对通道
			c.s.refreshRelay()
			continue
		}
		if f.Method == "pair.offer" && c.device() == nil {
			// 登记后立刻返回读循环：结果在电脑确认（或拒绝 / 过期 / 断开）后由 waiter 写回
			if err := c.s.beginPairOffer(ctx, c, f.ID, f.Params); err != nil {
				c.sendErr(f.ID, err)
			}
			continue
		}
		out, err = c.s.dispatch(ctx, c, f.Method, f.Params)
		if err != nil {
			c.sendErr(f.ID, err)
			continue
		}
		// 撤销的结果先把 self 摘掉再发（它不是协议字段）；摘出来的 self 只用来决定响应后是否断开
		self := false
		if r, ok := out.(revokeResult); ok {
			self = r.Self
			r.Self = false
			out = r
		}
		c.send(serverFrame{ID: f.ID, Result: out})
		if self {
			// 手机撤销了自己：响应发出后断开；中继 worker 也在响应之后再停（先停会把响应一起丢掉）
			c.cancel()
			c.s.refreshRelay()
			return
		}
	}
}
