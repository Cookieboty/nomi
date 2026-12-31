package remotepeers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/framechunk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/relaycrypto"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
)

const (
	dialTimeout       = 4 * time.Second
	relayDialTimeout  = 12 * time.Second
	writeTimeout      = 10 * time.Second
	pingInterval      = 20 * time.Second
	backoffMin        = 1 * time.Second
	backoffMax        = 30 * time.Second
	stableResetAfter  = 25 * time.Second
	conflictWindow    = 30 * time.Second
	conflictThreshold = 3
	maxRelayWireBytes = 320 << 10
)

var errOffline = errors.New("remote host is offline")

type liveStatus struct {
	status          string
	path            string
	lastError       string
	retryAfterMs    int64
	contractVersion *ContractVersion
}

// Service manages all paired remote desktop/daemon hosts and implements contract.RemoteProxy.
type Service struct {
	opts    Options
	store   *peerStore
	assets  *assetCache
	pairMu  sync.Mutex
	pairCtx context.CancelFunc

	mu         sync.Mutex
	stopped    bool
	activeID   string
	epoch      int64
	workers    map[string]*peerWorker
	statuses   map[string]liveStatus
	ctlSeq     atomic.Uint64
	contractID atomic.Uint64
}

// New constructs a Service and restores persisted peers without dialing yet.
func New(opts Options) *Service {
	return &Service{
		opts:     opts,
		store:    newPeerStore(opts.UserData),
		assets:   newAssetCache(),
		activeID: contract.LocalHostID,
		epoch:    1,
		workers:  map[string]*peerWorker{},
		statuses: map[string]liveStatus{},
	}
}

// TakeBootstrapStaticLink reads and immediately scrubs NOMI_LINK / NOMI_LINK_FILE
// so AI agents or child terminals never inherit the root connection key.
func TakeBootstrapStaticLink() string {
	link := strings.TrimSpace(os.Getenv("NOMI_LINK"))
	_ = os.Unsetenv("NOMI_LINK")
	linkFile := strings.TrimSpace(os.Getenv("NOMI_LINK_FILE"))
	_ = os.Unsetenv("NOMI_LINK_FILE")
	if link != "" {
		return link
	}
	if linkFile != "" {
		raw, err := security.ReadPrivateFile(linkFile)
		if err == nil {
			return strings.TrimSpace(string(raw))
		}
		log.Printf("[remotepeers] rejected NOMI_LINK_FILE: %v", err)
	}
	return ""
}

// Start launches background connection workers for all persisted peers.
func (s *Service) Start() {
	for _, p := range s.store.all() {
		s.ensureWorker(p.ID)
	}
}

// Stop shuts down all active remote peer workers and cancels any pairing attempt.
func (s *Service) Stop() {
	s.CancelPairing()
	s.mu.Lock()
	s.stopped = true
	ws := make([]*peerWorker, 0, len(s.workers))
	for id, w := range s.workers {
		ws = append(ws, w)
		delete(s.workers, id)
	}
	s.mu.Unlock()
	for _, w := range ws {
		w.stop()
	}
}

// ActiveHost implements contract.RemoteProxy.
func (s *Service) ActiveHost() (string, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeID == "" || s.activeID == contract.LocalHostID {
		return "", s.epoch
	}
	return s.activeID, s.epoch
}

// State returns the sanitized UI snapshot (no secrets/links).
func (s *Service) State() State {
	peers := s.store.all()
	s.mu.Lock()
	active := s.activeID
	epoch := s.epoch
	views := make([]PeerView, 0, len(peers))
	for _, p := range peers {
		st := s.statuses[p.ID]
		if st.status == "" {
			st.status = StatusDisconnected
		}
		views = append(views, PeerView{
			PeerRecord:      p,
			Status:          st.status,
			Path:            st.path,
			LastError:       st.lastError,
			RetryAfterMs:    st.retryAfterMs,
			ContractVersion: st.contractVersion,
		})
	}
	s.mu.Unlock()
	relayEnabled, relayURL := false, ""
	if s.opts.LocalRelay != nil {
		relayEnabled, relayURL, _ = s.opts.LocalRelay.RelayConfigSnapshot()
	}
	return State{
		ActiveHostID:    active,
		Epoch:           epoch,
		LocalHostname:   s.opts.LocalHostname,
		RelayConfigured: relayEnabled && relayURL != "",
		RelayURL:        relayURL,
		Peers:           views,
	}
}

func (s *Service) emitChanged() {
	if s.opts.Publish != nil {
		s.opts.Publish("remotePeers.changed", s.State())
	}
}

func (s *Service) emitActiveChanged(hostID string, epoch int64) {
	if s.opts.Publish != nil {
		s.opts.Publish("remotePeers.activeHostChanged", map[string]any{
			"activeHostId": hostID,
			"epoch":        epoch,
		})
	}
}

// SetActiveHost switches the active host for the window, clears old subscriptions,
// syncs active subscriptions onto the new host, and advances mount epoch.
func (s *Service) SetActiveHost(peerID string) (SetActiveHostResult, error) {
	if peerID == "" {
		peerID = contract.LocalHostID
	}
	if peerID != contract.LocalHostID {
		if _, ok := s.store.get(peerID); !ok {
			return SetActiveHostResult{}, &contract.Error{Code: "NOT_FOUND", Message: "remote host not found"}
		}
	}
	s.mu.Lock()
	prevID := s.activeID
	s.activeID = peerID
	s.epoch++
	epoch := s.epoch
	prevW := s.workers[prevID]
	nextW := s.workers[peerID]
	s.mu.Unlock()

	if prevW != nil && prevID != peerID {
		prevW.abortAllContract()
	}
	if peerID != contract.LocalHostID {
		s.ensureWorker(peerID)
		if nextW != nil && s.opts.Router != nil {
			go nextW.syncSubscriptions(s.opts.Router.ActiveRemoteSubscriptions())
		}
	}
	st := s.State()
	s.emitActiveChanged(peerID, epoch)
	s.emitChanged()
	return SetActiveHostResult{ActiveHostID: peerID, Epoch: epoch, State: st}, nil
}

// RenamePeer updates the local display label of a paired host.
func (s *Service) RenamePeer(id, name string) State {
	s.store.patch(id, func(p *PeerRecord) { p.Name = strings.TrimSpace(name) })
	s.emitChanged()
	return s.State()
}

// RemovePeer deletes local metadata and keyring secrets, stops the worker, and falls back to local if active.
func (s *Service) RemovePeer(id string, revokeRemote bool) State {
	if revokeRemote {
		if w := s.workerFor(id); w != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = w.callControl(ctx, "devices.revoke", map[string]any{"id": id})
			cancel()
		}
	}
	s.mu.Lock()
	w := s.workers[id]
	delete(s.workers, id)
	delete(s.statuses, id)
	needFallback := s.activeID == id
	var newEpoch int64
	if needFallback {
		s.activeID = contract.LocalHostID
		s.epoch++
		newEpoch = s.epoch
	}
	s.mu.Unlock()
	if w != nil {
		w.stop()
	}
	s.store.remove(id)
	if needFallback {
		s.emitActiveChanged(contract.LocalHostID, newEpoch)
	}
	s.emitChanged()
	return s.State()
}

// Reconnect wakes a peer's backoff loop immediately (clearing conflict pause).
func (s *Service) Reconnect(id string) State {
	if _, ok := s.store.get(id); !ok {
		return s.State()
	}
	s.ensureWorker(id)
	if w := s.workerFor(id); w != nil {
		w.nudgeReconnect()
	}
	return s.State()
}

// Forward implements contract.RemoteProxy.
func (s *Service) Forward(ctx context.Context, peerID string, epoch int64, frame contract.ClientFrame, reply func(contract.ServerFrame)) {
	w := s.workerFor(peerID)
	if w == nil {
		reply(contract.ServerFrame{T: "err", ID: frame.ID, Error: &contract.ErrorPayload{Code: "UNAVAILABLE", Message: "remote host is offline"}})
		return
	}
	w.forwardContract(ctx, epoch, frame, reply)
}

// OnSubscriptionChanged implements contract.RemoteProxy.
func (s *Service) OnSubscriptionChanged(event string, active bool) {
	peerID, _ := s.ActiveHost()
	if peerID == "" {
		return
	}
	w := s.workerFor(peerID)
	if w == nil {
		return
	}
	kind := "unsub"
	if active {
		kind = "sub"
	}
	raw, _ := json.Marshal(contract.ClientFrame{T: kind, Event: event})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
		defer cancel()
		_ = w.sendContractRaw(ctx, raw)
	}()
}

func (s *Service) workerFor(id string) *peerWorker {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.workers[id]
}

func (s *Service) ensureWorker(id string) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if _, ok := s.workers[id]; ok {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &peerWorker{
		s:            s,
		id:           id,
		ctx:          ctx,
		cancel:       cancel,
		nudge:        make(chan struct{}, 1),
		ctlWaiters:   map[string]chan ctlResp{},
		reqWaiters:   map[string]reqWaiter{},
		assetWaiters: map[string]chan mobilecp.AssetResponse{},
	}
	s.workers[id] = w
	s.statuses[id] = liveStatus{status: StatusConnecting}
	s.mu.Unlock()
	go w.run()
}

func (s *Service) setStatus(id string, st liveStatus) {
	s.mu.Lock()
	if _, ok := s.workers[id]; !ok {
		s.mu.Unlock()
		return
	}
	s.statuses[id] = st
	s.mu.Unlock()
	s.emitChanged()
}

type ctlResp struct {
	result json.RawMessage
	err    *contract.ErrorPayload
}

type reqWaiter struct {
	epoch int64
	reply func(contract.ServerFrame)
}

type peerLink struct {
	ws      *websocket.Conn
	sess    *relaycrypto.Session
	path    string
	wmu     sync.Mutex
	asm     *framechunk.Assembler
	isRelay bool
}

func (l *peerLink) sendControl(ctx context.Context, msg []byte) error {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if l.sess != nil {
		sealed := l.sess.Seal(msg)
		if sealed == nil {
			return errors.New("relay counter exhausted")
		}
		return l.ws.Write(wctx, websocket.MessageBinary, sealed)
	}
	return l.ws.Write(wctx, websocket.MessageText, msg)
}

func (l *peerLink) sendChunk(ctx context.Context, kind byte, payload []byte) error {
	chunks, err := framechunk.Split(kind, framechunk.NextMsgID(), payload)
	if err != nil {
		return err
	}
	l.wmu.Lock()
	defer l.wmu.Unlock()
	for _, ch := range chunks {
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		var werr error
		if l.sess != nil {
			sealed := l.sess.Seal(ch)
			if sealed == nil {
				cancel()
				return errors.New("relay counter exhausted")
			}
			werr = l.ws.Write(wctx, websocket.MessageBinary, sealed)
		} else {
			werr = l.ws.Write(wctx, websocket.MessageBinary, ch)
		}
		cancel()
		if werr != nil {
			return werr
		}
	}
	return nil
}
