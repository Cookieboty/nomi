package mobilecp

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/framechunk"
)

var (
	wsKeepaliveInterval = 25 * time.Second
	wsPingTimeout       = 10 * time.Second
)

func keepaliveWS(ctx context.Context, ws *websocket.Conn, cancel context.CancelFunc) {
	t := time.NewTicker(wsKeepaliveInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, pcancel := context.WithTimeout(ctx, wsPingTimeout)
			err := ws.Ping(pctx)
			pcancel()
			if err != nil && ctx.Err() == nil {
				cancel()
				return
			}
		}
	}
}

// transport：一条 mobilecp.v1 连接底下的「消息管道」。conn.loop 只认它：一次 Read 一条完整的
// JSON 消息，一次 Write 发一条。直连（局域网 / 用户自备通道）是 wsTransport；可选中继是
// relayTransport（见 relay.go），解密之后交给 conn.loop 的还是同样的 mobilecp.v1 字节。
type transport interface {
	// Read：下一条消息（明文 JSON）。出错 = 连接结束。
	Read(ctx context.Context) ([]byte, error)
	// Write：发一条消息（明文 JSON）。
	Write(ctx context.Context, msg []byte) error
	// Close：立刻断开（可重复调用）。
	Close()
}

// binaryTransport is implemented by transports that can carry framechunk binary payloads
// (remote desktop contract frames and proxied asset responses).
type binaryTransport interface {
	WriteBinary(ctx context.Context, msg []byte) error
}

// wsTransport：直连的 WebSocket。收发文本消息（mobilecp.v1）并支持二进制分片帧（framechunk.v1）。
type wsTransport struct {
	ws   *websocket.Conn
	once sync.Once
	// onBinary optionally receives framechunk binary frames directly on the read loop.
	onBinary func([]byte)
}

func newWSTransport(ws *websocket.Conn) *wsTransport {
	ws.SetReadLimit(maxRelayFrameBytes)
	return &wsTransport{ws: ws}
}

func (t *wsTransport) Read(ctx context.Context) ([]byte, error) {
	for {
		typ, b, err := t.ws.Read(ctx)
		if err != nil {
			return nil, err
		}
		if typ == websocket.MessageText {
			return b, nil
		}
		if typ == websocket.MessageBinary && framechunk.IsChunkFrame(b) && t.onBinary != nil {
			t.onBinary(b)
		}
	}
}

func (t *wsTransport) Write(ctx context.Context, msg []byte) error {
	return t.ws.Write(ctx, websocket.MessageText, msg)
}

func (t *wsTransport) WriteBinary(ctx context.Context, msg []byte) error {
	return t.ws.Write(ctx, websocket.MessageBinary, msg)
}

func (t *wsTransport) Close() { t.once.Do(func() { _ = t.ws.CloseNow() }) }
