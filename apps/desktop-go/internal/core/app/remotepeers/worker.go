package remotepeers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/framechunk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/relaycrypto"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/mobilecprelay"
)

type peerWorker struct {
	s      *Service
	id     string
	ctx    context.Context
	cancel context.CancelFunc
	nudge  chan struct{}

	mu           sync.Mutex
	link         *peerLink
	ctlWaiters   map[string]chan ctlResp
	reqWaiters   map[string]reqWaiter
	assetWaiters map[string]chan mobilecp.AssetResponse
	replacedAt   []time.Time
}

func (w *peerWorker) stop() {
	w.cancel()
	w.mu.Lock()
	if w.link != nil {
		_ = w.link.ws.CloseNow()
		w.link = nil
	}
	w.mu.Unlock()
	w.failAllWaiters("remote host disconnected")
}

func (w *peerWorker) nudgeReconnect() {
	w.mu.Lock()
	w.replacedAt = nil
	w.mu.Unlock()
	select {
	case w.nudge <- struct{}{}:
	default:
	}
}

func (w *peerWorker) run() {
	backoff := backoffMin
	for {
		if w.ctx.Err() != nil {
			return
		}
		rec, ok := w.s.store.get(w.id)
		if !ok {
			return
		}
		sec := w.s.store.secrets(w.id)
		w.s.setStatus(w.id, liveStatus{status: StatusConnecting})
		link, err := w.dialBestPath(w.ctx, rec, sec)
		if err != nil {
			if w.ctx.Err() != nil {
				return
			}
			w.s.setStatus(w.id, liveStatus{status: StatusDisconnected, lastError: shortErr(err), retryAfterMs: backoff.Milliseconds()})
			if !w.sleepOrNudge(backoff) {
				return
			}
			backoff = min(backoff*2, backoffMax)
			continue
		}
		started := time.Now()
		w.mu.Lock()
		w.link = link
		w.mu.Unlock()

		readDone := make(chan error, 1)
		go func() { readDone <- w.readLoop(w.ctx, link) }()

		cv, err := w.postConnect(w.ctx, rec, sec, link)
		if err != nil {
			_ = link.ws.CloseNow()
			<-readDone
			w.clearLink(link)
			w.s.setStatus(w.id, liveStatus{status: StatusDisconnected, lastError: shortErr(err), retryAfterMs: backoff.Milliseconds()})
			if !w.sleepOrNudge(backoff) {
				return
			}
			backoff = min(backoff*2, backoffMax)
			continue
		}
		w.s.setStatus(w.id, liveStatus{status: StatusOnline, path: link.path, contractVersion: cv})
		w.s.store.patch(w.id, func(p *PeerRecord) { p.LastSeenAt = time.Now().UnixMilli() })

		if activeID, _ := w.s.ActiveHost(); activeID == w.id && w.s.opts.Router != nil {
			go w.syncSubscriptions(w.s.opts.Router.ActiveRemoteSubscriptions())
		}

		pingStop := make(chan struct{})
		go func() {
			tk := time.NewTicker(pingInterval)
			defer tk.Stop()
			for {
				select {
				case <-pingStop:
					return
				case <-w.ctx.Done():
					return
				case <-tk.C:
					pctx, pcancel := context.WithTimeout(w.ctx, writeTimeout)
					err := link.ws.Ping(pctx)
					pcancel()
					if err != nil {
						_ = link.ws.CloseNow()
						return
					}
				}
			}
		}()
		readErr := <-readDone
		close(pingStop)
		w.clearLink(link)
		w.failAllWaiters("remote host disconnected")
		if w.ctx.Err() != nil {
			return
		}
		if websocket.CloseStatus(readErr) == mobilecprelay.CloseReplaced && w.recordReplaced() {
			w.s.setStatus(w.id, liveStatus{status: StatusConflict, path: link.path, lastError: "conflict_replaced"})
			log.Printf("[remotepeers] %s: paused after repeated relay CloseReplaced (4000)", shortID(w.id))
			if !w.waitNudgeOnly() {
				return
			}
			backoff = backoffMin
			continue
		}
		if time.Since(started) >= stableResetAfter {
			backoff = backoffMin
		}
		w.s.setStatus(w.id, liveStatus{status: StatusDisconnected, lastError: shortErr(readErr), retryAfterMs: backoff.Milliseconds()})
		if !w.sleepOrNudge(backoff) {
			return
		}
		backoff = min(backoff*2, backoffMax)
	}
}

func (w *peerWorker) recordReplaced() bool {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.replacedAt[:0]
	for _, t := range w.replacedAt {
		if now.Sub(t) <= conflictWindow {
			kept = append(kept, t)
		}
	}
	kept = append(kept, now)
	w.replacedAt = kept
	return len(kept) >= conflictThreshold
}

func (w *peerWorker) sleepOrNudge(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-w.ctx.Done():
		return false
	case <-w.nudge:
		return true
	case <-t.C:
		return true
	}
}

func (w *peerWorker) waitNudgeOnly() bool {
	select {
	case <-w.ctx.Done():
		return false
	case <-w.nudge:
		return true
	}
}

func (w *peerWorker) clearLink(link *peerLink) {
	w.mu.Lock()
	if w.link == link {
		w.link = nil
	}
	w.mu.Unlock()
}

func (w *peerWorker) failAllWaiters(msg string) {
	w.mu.Lock()
	ctls := w.ctlWaiters
	w.ctlWaiters = map[string]chan ctlResp{}
	reqs := w.reqWaiters
	w.reqWaiters = map[string]reqWaiter{}
	assets := w.assetWaiters
	w.assetWaiters = map[string]chan mobilecp.AssetResponse{}
	w.mu.Unlock()
	for _, ch := range ctls {
		ch <- ctlResp{err: &contract.ErrorPayload{Code: "UNAVAILABLE", Message: msg}}
	}
	for id, rw := range reqs {
		rw.reply(contract.ServerFrame{T: "err", ID: id, Error: &contract.ErrorPayload{Code: "UNAVAILABLE", Message: msg}})
	}
	for _, ch := range assets {
		ch <- mobilecp.AssetResponse{Status: 502, Error: msg}
	}
}

func (w *peerWorker) dialBestPath(ctx context.Context, rec PeerRecord, sec peerSecrets) (*peerLink, error) {
	if sec.Token == "" {
		return nil, errors.New("missing device token")
	}
	if rec.TLSPin != "" && rec.LANPort > 0 {
		for _, host := range rec.LANAddresses {
			if link, err := w.dialDirect(ctx, host, rec.LANPort, rec.TLSPin, sec.Token, PathLAN); err == nil {
				return link, nil
			}
		}
	}
	if rec.TLSPin != "" && rec.AdvertisedHost != "" && rec.AdvertisedPort > 0 {
		if link, err := w.dialDirect(ctx, rec.AdvertisedHost, rec.AdvertisedPort, rec.TLSPin, sec.Token, PathTunnel); err == nil {
			return link, nil
		}
	}
	if rec.RelayURL != "" && sec.RelayKey != "" {
		return w.dialRelay(ctx, rec.RelayURL, sec.RelayKey, sec.RelayAccess)
	}
	return nil, errors.New("no reachable path configured")
}

func (w *peerWorker) dialDirect(ctx context.Context, host string, port int, tlsPin, token, path string) (*peerLink, error) {
	if mobilecp.NormalizePin(tlsPin) == "" {
		return nil, errors.New("invalid TLS pin")
	}
	tlsCfg := mobilecp.PinnedTLSConfig(tlsPin)
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	addr := fmt.Sprintf("wss://%s:%d/", host, port)
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		addr = fmt.Sprintf("wss://[%s]:%d/", host, port)
	}
	ws, _, err := websocket.Dial(dctx, addr, &websocket.DialOptions{
		Subprotocols:    []string{mobilecp.Protocol, "mobilecp-token." + token},
		HTTPClient:      &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg}},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(maxRelayWireBytes)
	return &peerLink{ws: ws, path: path, asm: framechunk.NewAssembler(framechunk.AssemblerOptions{})}, nil
}

func (w *peerWorker) dialRelay(ctx context.Context, relayURL, relayKeyB64, relayAccess string) (*peerLink, error) {
	key, err := base64.RawURLEncoding.DecodeString(relayKeyB64)
	if err != nil {
		return nil, errors.New("invalid relay key")
	}
	mailbox, auth, err := relaycrypto.Derive(key)
	if err != nil {
		return nil, err
	}
	protos := []string{
		mobilecprelay.Protocol,
		"nomi-relay-role." + string(mobilecprelay.RolePhone),
		"nomi-relay-auth." + auth,
	}
	if relayAccess != "" {
		protos = append(protos, "nomi-relay-access."+relayAccess)
	}
	dctx, cancel := context.WithTimeout(ctx, relayDialTimeout)
	defer cancel()
	endpoint := strings.TrimRight(relayURL, "/") + mobilecprelay.PathPrefix + mailbox
	ws, _, err := websocket.Dial(dctx, endpoint, &websocket.DialOptions{
		Subprotocols:    protos,
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(maxRelayWireBytes)
	pFrame, pSalt, err := relaycrypto.NewHandshake(relaycrypto.RolePhone)
	if err != nil {
		_ = ws.CloseNow()
		return nil, err
	}
	if err := ws.Write(dctx, websocket.MessageBinary, pFrame); err != nil {
		_ = ws.CloseNow()
		return nil, err
	}
	// If the remote host joins the relay mailbox shortly after us, the first 'P' frame
	// may be dropped by the stateless relay. Re-send the same 'P' handshake periodically.
	hsCtx, hsCancel := context.WithTimeout(dctx, relayDialTimeout)
	defer hsCancel()
	retryDone := make(chan struct{})
	go func() {
		tk := time.NewTicker(400 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-retryDone:
				return
			case <-hsCtx.Done():
				return
			case <-tk.C:
				_ = ws.Write(hsCtx, websocket.MessageBinary, pFrame)
			}
		}
	}()
	typ, dFrame, err := ws.Read(hsCtx)
	close(retryDone)
	if err != nil || typ != websocket.MessageBinary || !relaycrypto.IsHandshake(dFrame) {
		_ = ws.CloseNow()
		return nil, errors.New("relay handshake failed")
	}
	role, dSalt, err := relaycrypto.ParseHandshake(dFrame)
	if err != nil || role != relaycrypto.RoleDesktop {
		_ = ws.CloseNow()
		return nil, errors.New("invalid host handshake")
	}
	sess, err := relaycrypto.NewSession(key, relaycrypto.RolePhone, dSalt, pSalt, mailbox)
	if err != nil {
		_ = ws.CloseNow()
		return nil, err
	}
	return &peerLink{ws: ws, sess: sess, path: PathRelay, asm: framechunk.NewAssembler(framechunk.AssemblerOptions{}), isRelay: true}, nil
}

func (w *peerWorker) postConnect(ctx context.Context, rec PeerRecord, sec peerSecrets, link *peerLink) (*ContractVersion, error) {
	if link.isRelay {
		if _, err := w.callControl(ctx, "relay.auth", map[string]any{"token": sec.Token}); err != nil {
			return nil, err
		}
	}
	rawHello, err := w.callControl(ctx, "hello", nil)
	if err != nil {
		return nil, err
	}
	var h mobilecp.Hello
	if json.Unmarshal(rawHello, &h) == nil {
		if w.s.opts.LocalRelay != nil && h.TLS.SPKISHA256 != "" && h.TLS.SPKISHA256 == w.s.opts.LocalRelay.TLSPin() {
			return nil, errors.New("refusing to connect to self")
		}
		if rec.TLSPin != "" && h.TLS.SPKISHA256 != "" && rec.TLSPin != h.TLS.SPKISHA256 {
			return nil, errors.New("remote TLS pin mismatch")
		}
		w.s.store.patch(w.id, func(p *PeerRecord) {
			if p.TLSPin == "" && h.TLS.SPKISHA256 != "" {
				p.TLSPin = h.TLS.SPKISHA256
			}
			if h.Hostname != "" {
				p.Hostname = h.Hostname
			}
			if len(h.LANAddresses) > 0 && h.LANPort > 0 {
				p.LANAddresses = h.LANAddresses
				p.LANPort = h.LANPort
			}
			if h.AdvertisedHost != "" && h.Port > 0 {
				p.AdvertisedHost = h.AdvertisedHost
				p.AdvertisedPort = h.Port
			}
		})
	}
	return w.verifyContractVersion(ctx)
}

func (w *peerWorker) verifyContractVersion(ctx context.Context) (*ContractVersion, error) {
	reqID := fmt.Sprintf("mv-%d", w.s.contractID.Add(1))
	ch := make(chan contract.ServerFrame, 1)
	w.mu.Lock()
	w.reqWaiters[reqID] = reqWaiter{epoch: 0, reply: func(f contract.ServerFrame) {
		select {
		case ch <- f:
		default:
		}
	}}
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.reqWaiters, reqID)
		w.mu.Unlock()
	}()
	raw, _ := json.Marshal(contract.ClientFrame{T: "req", ID: reqID, Kind: "call", Name: "meta.version"})
	if err := w.sendContractRaw(ctx, raw); err != nil {
		return nil, err
	}
	vctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case resp := <-ch:
		if resp.T == "err" && resp.Error != nil {
			return nil, errors.New(resp.Error.Message)
		}
		b, _ := json.Marshal(resp.Output)
		var meta struct {
			Version ContractVersion `json:"version"`
		}
		if err := json.Unmarshal(b, &meta); err != nil {
			return nil, err
		}
		if meta.Version.Major != contract.ContractVersion.Major {
			return nil, fmt.Errorf("contract major version mismatch (local=%d remote=%d)", contract.ContractVersion.Major, meta.Version.Major)
		}
		return &meta.Version, nil
	case <-vctx.Done():
		return nil, vctx.Err()
	}
}

func (w *peerWorker) readLoop(ctx context.Context, link *peerLink) error {
	for {
		typ, data, err := link.ws.Read(ctx)
		if err != nil {
			return err
		}
		var plain []byte
		if link.sess != nil {
			if typ != websocket.MessageBinary || len(data) == 0 {
				continue
			}
			plain, err = link.sess.Open(data)
			if err != nil {
				continue
			}
		} else {
			plain = data
		}
		if framechunk.IsChunkFrame(plain) {
			kind, payload, done, err := link.asm.Push(plain)
			if err != nil || !done {
				continue
			}
			switch kind {
			case framechunk.KindContract:
				w.handleContractFrame(payload)
			case framechunk.KindAssetRes:
				w.handleAssetResp(payload)
			}
			continue
		}
		w.handleControlFrame(plain)
	}
}

func (w *peerWorker) handleControlFrame(raw []byte) {
	var f struct {
		ID     string                 `json:"id"`
		Result json.RawMessage        `json:"result"`
		Error  *contract.ErrorPayload `json:"error"`
		Event  string                 `json:"event"`
		Data   map[string]any         `json:"data"`
	}
	if json.Unmarshal(raw, &f) != nil {
		return
	}
	if f.ID != "" {
		w.mu.Lock()
		ch := w.ctlWaiters[f.ID]
		delete(w.ctlWaiters, f.ID)
		w.mu.Unlock()
		if ch != nil {
			ch <- ctlResp{result: f.Result, err: f.Error}
		}
		return
	}
	switch f.Event {
	case mobilecp.EventLAN:
		w.s.store.patch(w.id, func(p *PeerRecord) {
			if addrs, ok := toStringSlice(f.Data["lanAddresses"]); ok {
				p.LANAddresses = addrs
			}
			if port, ok := f.Data["lanPort"].(float64); ok {
				p.LANPort = int(port)
			}
		})
	case mobilecp.EventAdvertised:
		w.s.store.patch(w.id, func(p *PeerRecord) {
			h, _ := f.Data["advertisedHost"].(string)
			p.AdvertisedHost = h
			if port, ok := f.Data["port"].(float64); ok {
				p.AdvertisedPort = int(port)
			} else if h == "" {
				p.AdvertisedPort = 0
			}
		})
	case mobilecp.EventRelayUpdated:
		url, _ := f.Data["url"].(string)
		acc, _ := f.Data["accessSecret"].(string)
		if url != "" {
			w.s.store.patch(w.id, func(p *PeerRecord) { p.RelayURL = url })
		}
		if acc != "" {
			_ = w.s.store.upsert(PeerRecord{ID: w.id}, &peerSecrets{RelayAccess: acc})
		}
	}
}

func (w *peerWorker) handleContractFrame(raw []byte) {
	var f contract.ServerFrame
	if json.Unmarshal(raw, &f) != nil {
		return
	}
	if f.T == "event" {
		if activeID, epoch := w.s.ActiveHost(); activeID == w.id && w.s.opts.Router != nil {
			w.s.opts.Router.EmitRemoteEvent(w.id, epoch, f.Event, f.Data)
		}
		return
	}
	w.mu.Lock()
	rw, ok := w.reqWaiters[f.ID]
	if ok && (f.T == "res" || f.T == "end" || f.T == "err") {
		delete(w.reqWaiters, f.ID)
	}
	w.mu.Unlock()
	if ok && rw.reply != nil {
		rw.reply(f)
	}
}

func (w *peerWorker) handleAssetResp(raw []byte) {
	var resp mobilecp.AssetResponse
	if json.Unmarshal(raw, &resp) != nil || resp.ID == "" {
		return
	}
	w.mu.Lock()
	ch := w.assetWaiters[resp.ID]
	delete(w.assetWaiters, resp.ID)
	w.mu.Unlock()
	if ch != nil {
		ch <- resp
	}
}

func (w *peerWorker) callControl(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := fmt.Sprintf("c-%d", w.s.ctlSeq.Add(1))
	ch := make(chan ctlResp, 1)
	w.mu.Lock()
	link := w.link
	if link == nil {
		w.mu.Unlock()
		return nil, errOffline
	}
	w.ctlWaiters[id] = ch
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.ctlWaiters, id)
		w.mu.Unlock()
	}()
	frame := map[string]any{"v": 1, "id": id, "method": method}
	if params != nil {
		frame["params"] = params
	}
	raw, _ := json.Marshal(frame)
	if err := link.sendControl(ctx, raw); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case resp := <-ch:
		if resp.err != nil {
			return nil, &contract.Error{Code: resp.err.Code, Message: resp.err.Message}
		}
		return resp.result, nil
	case <-cctx.Done():
		return nil, cctx.Err()
	}
}

func (w *peerWorker) sendContractRaw(ctx context.Context, raw []byte) error {
	w.mu.Lock()
	link := w.link
	w.mu.Unlock()
	if link == nil {
		return errOffline
	}
	return link.sendChunk(ctx, framechunk.KindContract, raw)
}

func (w *peerWorker) forwardContract(ctx context.Context, epoch int64, frame contract.ClientFrame, reply func(contract.ServerFrame)) {
	origID := frame.ID
	wireID := fmt.Sprintf("px-%d", w.s.contractID.Add(1))
	frame.ID = wireID
	done := make(chan struct{})
	wrapped := func(f contract.ServerFrame) {
		f.ID = origID
		reply(f)
		if f.T == "res" || f.T == "end" || f.T == "err" {
			select {
			case <-done:
			default:
				close(done)
			}
		}
	}
	w.mu.Lock()
	link := w.link
	if link == nil {
		w.mu.Unlock()
		reply(contract.ServerFrame{T: "err", ID: origID, Error: &contract.ErrorPayload{Code: "UNAVAILABLE", Message: "remote host is offline"}})
		return
	}
	w.reqWaiters[wireID] = reqWaiter{epoch: epoch, reply: wrapped}
	w.mu.Unlock()

	raw, _ := json.Marshal(frame)
	if err := link.sendChunk(ctx, framechunk.KindContract, raw); err != nil {
		w.mu.Lock()
		delete(w.reqWaiters, wireID)
		w.mu.Unlock()
		reply(contract.ServerFrame{T: "err", ID: origID, Error: &contract.ErrorPayload{Code: "UNAVAILABLE", Message: err.Error()}})
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
		w.mu.Lock()
		delete(w.reqWaiters, wireID)
		w.mu.Unlock()
		ab, _ := json.Marshal(contract.ClientFrame{T: "abort", ID: wireID})
		_ = link.sendChunk(context.Background(), framechunk.KindContract, ab)
		reply(contract.ServerFrame{T: "err", ID: origID, Error: &contract.ErrorPayload{Code: "ABORTED", Message: "aborted"}})
	}
}

func (w *peerWorker) abortAllContract() {
	w.mu.Lock()
	reqs := w.reqWaiters
	w.reqWaiters = map[string]reqWaiter{}
	link := w.link
	w.mu.Unlock()
	for id, rw := range reqs {
		if link != nil {
			ab, _ := json.Marshal(contract.ClientFrame{T: "abort", ID: id})
			_ = link.sendChunk(context.Background(), framechunk.KindContract, ab)
		}
		rw.reply(contract.ServerFrame{T: "err", ID: id, Error: &contract.ErrorPayload{Code: "ABORTED", Message: "host switched"}})
	}
}

func (w *peerWorker) syncSubscriptions(events []string) {
	for _, ev := range events {
		raw, _ := json.Marshal(contract.ClientFrame{T: "sub", Event: ev})
		ctx, cancel := context.WithTimeout(w.ctx, writeTimeout)
		_ = w.sendContractRaw(ctx, raw)
		cancel()
	}
}

func toStringSlice(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out, true
}

func shortID(id string) string {
	if len(id) <= 6 {
		return id
	}
	return id[:6]
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 120 {
		return s[:120]
	}
	return s
}
