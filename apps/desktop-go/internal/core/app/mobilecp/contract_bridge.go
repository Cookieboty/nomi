package mobilecp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/framechunk"
)

const (
	// maxRemoteAssetBytes caps a single proxied chat-asset response (25 MiB).
	maxRemoteAssetBytes = 25 << 20
	// coalesceInterval batches high-frequency replaceable contract events for relay headroom.
	coalesceInterval = 50 * time.Millisecond
)

var replaceableRemoteEvents = map[string]bool{
	"conversations.runtimeChanged": true,
	"fleet.changed":                true,
	"harness.tabsChanged":          true,
	"agents.changed":               true,
}

// AssetRequest is carried inside framechunk.KindAssetReq.
type AssetRequest struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// AssetResponse is carried inside framechunk.KindAssetRes.
type AssetResponse struct {
	ID          string `json:"id"`
	Status      int    `json:"status"`
	ContentType string `json:"contentType,omitempty"`
	BodyB64     string `json:"bodyB64,omitempty"`
	Error       string `json:"error,omitempty"`
}

// contractBridge attaches a restricted remote contract.Session (Caller.Remote=true)
// to one authenticated mobilecp connection. It never exposes local-only or denied procs.
type contractBridge struct {
	router     *contract.Router
	serveAsset func(rawURL string) (status int, contentType string, body []byte)
	sendChunk  func(ctx context.Context, kind byte, payload []byte) error
	ctx        context.Context

	mu       sync.Mutex
	sess     *contract.Session
	pending  map[string][]byte
	timer    *time.Timer
	closed   bool
	assetCap chan struct{}
}

func newContractBridge(
	ctx context.Context,
	router *contract.Router,
	serveAsset func(string) (int, string, []byte),
	dev *Device,
	sendChunk func(context.Context, byte, []byte) error,
) *contractBridge {
	b := &contractBridge{
		router:     router,
		serveAsset: serveAsset,
		sendChunk:  sendChunk,
		ctx:        ctx,
		pending:    map[string][]byte{},
		assetCap:   make(chan struct{}, 4),
	}
	if router != nil && dev != nil {
		b.sess = router.NewSession(ctx, contract.Caller{
			Surface:      "chat",
			ID:           nextRemoteCallerID(),
			Done:         ctx.Done(),
			Remote:       true,
			RemoteScopes: scopesMap(dev.Scopes),
		}, b.onServerFrame)
	}
	return b
}

var (
	remoteCallerMu  sync.Mutex
	remoteCallerSeq = 1_000_000
)

func nextRemoteCallerID() int {
	remoteCallerMu.Lock()
	remoteCallerSeq++
	id := remoteCallerSeq
	remoteCallerMu.Unlock()
	return id
}

func scopesMap(scopes []string) map[string]bool {
	out := map[string]bool{"control": true}
	if len(scopes) == 0 {
		return out
	}
	out = make(map[string]bool, len(scopes))
	for _, s := range scopes {
		if s != "" {
			out[s] = true
		}
	}
	if len(out) == 0 {
		out["control"] = true
	}
	return out
}

func (b *contractBridge) handleContract(raw []byte) {
	if b == nil || b.sess == nil {
		return
	}
	b.sess.Handle(raw)
}

func (b *contractBridge) handleAssetReq(raw []byte) {
	if b == nil {
		return
	}
	var req AssetRequest
	if err := json.Unmarshal(raw, &req); err != nil || req.ID == "" {
		return
	}
	go func() {
		select {
		case b.assetCap <- struct{}{}:
			defer func() { <-b.assetCap }()
		case <-b.ctx.Done():
			return
		}
		resp := AssetResponse{ID: req.ID, Status: 404, Error: "asset handler unavailable"}
		if b.serveAsset != nil {
			status, ct, body := b.serveAsset(req.URL)
			if len(body) > maxRemoteAssetBytes {
				resp = AssetResponse{ID: req.ID, Status: 413, Error: "asset exceeds 25 MiB limit"}
			} else {
				resp = AssetResponse{
					ID:          req.ID,
					Status:      status,
					ContentType: ct,
					BodyB64:     base64.StdEncoding.EncodeToString(body),
				}
			}
		}
		data, err := json.Marshal(resp)
		if err != nil {
			return
		}
		_ = b.sendChunk(b.ctx, framechunk.KindAssetRes, data)
	}()
}

func (b *contractBridge) onServerFrame(f contract.ServerFrame) {
	raw, err := contract.EncodeWire(f)
	if err != nil {
		return
	}
	if f.T == "event" && replaceableRemoteEvents[f.Event] {
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return
		}
		b.pending[f.Event] = raw
		if b.timer == nil {
			b.timer = time.AfterFunc(coalesceInterval, b.flushPending)
		}
		b.mu.Unlock()
		return
	}
	_ = b.sendChunk(b.ctx, framechunk.KindContract, raw)
}

func (b *contractBridge) flushPending() {
	b.mu.Lock()
	b.timer = nil
	if b.closed || len(b.pending) == 0 {
		b.mu.Unlock()
		return
	}
	batch := b.pending
	b.pending = map[string][]byte{}
	b.mu.Unlock()
	for _, raw := range batch {
		if err := b.sendChunk(b.ctx, framechunk.KindContract, raw); err != nil {
			return
		}
	}
}

func (b *contractBridge) close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closed = true
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.pending = nil
	sess := b.sess
	b.sess = nil
	b.mu.Unlock()
	if sess != nil {
		sess.Close()
	}
}

// sendFramedBinary splits payload into framechunk binary frames and writes them sequentially.
func (c *conn) sendFramedBinary(ctx context.Context, kind byte, payload []byte) error {
	chunks, err := framechunk.Split(kind, framechunk.NextMsgID(), payload)
	if err != nil {
		return err
	}
	bt, ok := c.t.(binaryTransport)
	if !ok {
		return errCode(CodeUnavailable, "binary framing unavailable on this transport")
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if ctx == nil {
		ctx = c.ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, ch := range chunks {
		wctx, cancel := context.WithTimeout(ctx, sendWriteTimeout)
		err := bt.WriteBinary(wctx, ch)
		cancel()
		if err != nil {
			if c.cancel != nil {
				c.cancel()
			}
			return err
		}
	}
	return nil
}

func (c *conn) ensureContractBridge() *contractBridge {
	if c.bridge != nil {
		return c.bridge
	}
	dev := c.device()
	if dev == nil || c.s == nil {
		return nil
	}
	if c.s.contractRouter == nil && c.s.serveChatAsset == nil {
		return nil
	}
	c.bridge = newContractBridge(c.ctx, c.s.contractRouter, c.s.serveChatAsset, dev, c.sendFramedBinary)
	return c.bridge
}

func (c *conn) handleBinaryChunk(raw []byte) {
	if c.device() == nil {
		return // never accept contract/asset traffic before auth
	}
	if c.asm == nil {
		c.asm = framechunk.NewAssembler(framechunk.AssemblerOptions{})
	}
	kind, payload, done, err := c.asm.Push(raw)
	if err != nil || !done {
		return
	}
	switch kind {
	case framechunk.KindContract:
		if b := c.ensureContractBridge(); b != nil {
			b.handleContract(payload)
		}
	case framechunk.KindAssetReq:
		if b := c.ensureContractBridge(); b != nil {
			b.handleAssetReq(payload)
		}
	}
}
