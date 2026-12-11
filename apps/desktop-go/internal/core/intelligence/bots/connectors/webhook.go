package connectors

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"github.com/google/uuid"
)

const (
	MaxWebhookBodyBytes    = 1 << 20 // 1 MiB
	DefaultTimestampSkewMs = 5 * 60 * 1000
	DefaultNonceTTLMs      = 15 * 60 * 1000
	DefaultRatePerMinute   = 60
)

type HTTPDo func(req *http.Request) (*http.Response, error)

type rateBucket struct {
	tokens float64
	lastMs int64
}

// WebhookServer hosts a strict loopback (127.0.0.1:<port>) inbound webhook listener
// with mandatory HMAC-SHA256 / Bearer verification, timestamp window check,
// SQLite replay protection, body size limit, and per-route rate limiting.
type WebhookServer struct {
	store   *Store
	onEvent func(bots.TriggerEvent)
	deliver func(bots.TriggerEvent) error
	now     func() int64

	mu         sync.Mutex
	server     *http.Server
	ln         net.Listener
	listenAddr string
	port       int
	tunnelBase string
	buckets    map[string]*rateBucket
}

func NewWebhookServer(store *Store, tunnelBaseURL string, onEvent func(bots.TriggerEvent), nowFn func() int64) *WebhookServer {
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	return &WebhookServer{
		store:      store,
		tunnelBase: strings.TrimRight(strings.TrimSpace(tunnelBaseURL), "/"),
		onEvent:    onEvent,
		now:        nowFn,
		buckets:    map[string]*rateBucket{},
	}
}

func (w *WebhookServer) Start(port int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ln != nil {
		return nil
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	mux := http.NewServeMux()
	mux.HandleFunc("/hooks/", w.handleHook)

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	w.ln = ln
	w.server = srv
	w.port = actualPort
	w.listenAddr = fmt.Sprintf("127.0.0.1:%d", actualPort)
	go func() { _ = srv.Serve(ln) }()
	return nil
}

func (w *WebhookServer) Stop() {
	w.mu.Lock()
	srv := w.server
	w.server = nil
	w.ln = nil
	w.listenAddr = ""
	w.port = 0
	w.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

func (w *WebhookServer) SetDeliverTrigger(fn func(bots.TriggerEvent) error) {
	w.mu.Lock()
	w.deliver = fn
	w.mu.Unlock()
}

func (w *WebhookServer) SetTunnelBaseURL(base string) {
	w.mu.Lock()
	w.tunnelBase = strings.TrimRight(strings.TrimSpace(base), "/")
	w.mu.Unlock()
}

func (w *WebhookServer) Status() WebhookRouteStatus {
	w.mu.Lock()
	port := w.port
	addr := w.listenAddr
	listening := w.ln != nil
	globalTunnel := w.tunnelBase
	w.mu.Unlock()

	list, _ := w.store.List()
	routes := make([]WebhookRouteView, 0)
	for _, c := range list {
		if c.Provider != ProviderWebhook && !(c.Provider == ProviderGitHub && strSetting(c.Settings, "mode") == "webhook") {
			continue
		}
		routeID := routeIDFor(c)
		authMode := strSetting(c.Settings, "authMode")
		if authMode == "" {
			authMode = "hmac_sha256"
		}
		tunnel := strSetting(c.Settings, "tunnelBaseUrl")
		if tunnel == "" {
			tunnel = globalTunnel
		}
		localURL := ""
		if listening {
			localURL = fmt.Sprintf("http://127.0.0.1:%d/hooks/%s", port, routeID)
		}
		pubURL := localURL
		if tunnel != "" {
			pubURL = strings.TrimRight(tunnel, "/") + "/hooks/" + routeID
		}
		routes = append(routes, WebhookRouteView{
			ConnectorID:   c.ID,
			Name:          c.Name,
			RouteID:       routeID,
			LocalURL:      localURL,
			PublicURL:     pubURL,
			AuthMode:      authMode,
			TunnelBaseURL: tunnel,
		})
	}
	return WebhookRouteStatus{
		Listening:     listening,
		ListenAddr:    addr,
		Port:          port,
		TunnelBaseURL: globalTunnel,
		Routes:        routes,
	}
}

func routeIDFor(c ConnectorConfig) string {
	if r := strSetting(c.Settings, "routeId"); r != "" {
		return r
	}
	return c.ID
}

func strSetting(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func intSetting(m map[string]any, key string, def int) int {
	if m == nil {
		return def
	}
	switch v := m[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return def
}

func (w *WebhookServer) Port() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.port
}

func (w *WebhookServer) DropBucket(routeID string) {
	if routeID == "" {
		return
	}
	w.mu.Lock()
	delete(w.buckets, routeID)
	w.mu.Unlock()
}

func (w *WebhookServer) allowRate(routeID string, perMin int) bool {
	if perMin <= 0 {
		perMin = DefaultRatePerMinute
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	b, ok := w.buckets[routeID]
	if !ok {
		b = &rateBucket{tokens: float64(perMin), lastMs: now}
		w.buckets[routeID] = b
	}
	elapsedMin := float64(now-b.lastMs) / 60_000.0
	if elapsedMin > 0 {
		b.tokens += elapsedMin * float64(perMin)
		if b.tokens > float64(perMin) {
			b.tokens = float64(perMin)
		}
		b.lastMs = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens -= 1
	return true
}

func (w *WebhookServer) findConnectorByRoute(routeID string) (ConnectorConfig, string, bool) {
	list, err := w.store.List()
	if err != nil {
		return ConnectorConfig{}, "", false
	}
	for _, c := range list {
		if !c.Enabled {
			continue
		}
		if c.Provider != ProviderWebhook && !(c.Provider == ProviderGitHub && strSetting(c.Settings, "mode") == "webhook") {
			continue
		}
		if routeIDFor(c) == routeID {
			full, _, whSec, err := w.store.GetWithSecrets(c.ID)
			if err == nil {
				return full, whSec, true
			}
		}
	}
	return ConnectorConfig{}, "", false
}

func (w *WebhookServer) handleHook(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	routeID := strings.TrimPrefix(r.URL.Path, "/hooks/")
	routeID = strings.TrimSpace(routeID)
	if routeID == "" || strings.Contains(routeID, "/") {
		http.NotFound(rw, r)
		return
	}

	cfg, secret, ok := w.findConnectorByRoute(routeID)
	if !ok {
		http.NotFound(rw, r)
		return
	}

	r.Body = http.MaxBytesReader(rw, r.Body, MaxWebhookBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(rw, ErrPayloadTooLarge.Error(), http.StatusRequestEntityTooLarge)
		} else {
			http.Error(rw, "failed to read webhook body", http.StatusBadRequest)
		}
		return
	}

	tsRaw := firstHeader(r.Header, "X-Timestamp", "X-Webhook-Timestamp", "X-Signature-Timestamp")
	if tsRaw != "" {
		tsMs, ok := parseTimestampMs(tsRaw)
		skew := w.now() - tsMs
		if skew < 0 {
			skew = -skew
		}
		if !ok || skew > DefaultTimestampSkewMs {
			http.Error(rw, "timestamp outside allowed window", http.StatusUnauthorized)
			return
		}
	}

	// Mandatory authentication check BEFORE rate limiting so unauthenticated spam
	// cannot exhaust route rate limits for legitimate callers.
	var nonce string
	if cfg.Provider == ProviderGitHub {
		nonce = strings.TrimSpace(r.Header.Get("X-GitHub-Delivery"))
		if secret == "" || nonce == "" || !verifyGitHubWebhookHMAC(secret, r.Header, body) {
			http.Error(rw, ErrUnauthorized.Error(), http.StatusUnauthorized)
			return
		}
	} else {
		nonce = firstHeader(r.Header, "X-Webhook-Id", "X-Delivery-Id", "X-Idempotency-Key")
		if nonce == "" || tsRaw == "" {
			http.Error(rw, ErrUnauthorized.Error(), http.StatusUnauthorized)
			return
		}
		authMode := strSetting(cfg.Settings, "authMode")
		if authMode == "" {
			authMode = "hmac_sha256"
		}
		if secret == "" || !verifyGenericWebhookAuth(authMode, secret, r.Header, nonce, tsRaw, body) {
			http.Error(rw, ErrUnauthorized.Error(), http.StatusUnauthorized)
			return
		}
	}

	if !w.allowRate(routeID, intSetting(cfg.Settings, "ratePerMinute", DefaultRatePerMinute)) {
		http.Error(rw, ErrRateLimited.Error(), http.StatusTooManyRequests)
		return
	}

	if err := w.store.CheckAndRecordNonce(routeID, nonce, DefaultNonceTTLMs); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrReplayDetected) {
			status = http.StatusConflict
		}
		http.Error(rw, err.Error(), status)
		return
	}

	var parsed any
	if len(bytes.TrimSpace(body)) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	payload := map[string]any{
		"connectorId": cfg.ID,
		"routeId":     routeID,
		"deliveryId":  nonce,
		"event":       firstHeader(r.Header, "X-GitHub-Event", "X-Webhook-Event"),
		"data":        parsed,
		"rawBody":     string(body),
	}

	triggerKind := "webhook"
	if cfg.Provider == ProviderGitHub {
		triggerKind = "github"
	}

	ev := bots.TriggerEvent{
		BotID:               strSetting(cfg.Settings, "targetBotId"),
		TriggerKind:         triggerKind,
		Payload:             payload,
		TaintedFromExternal: true,
	}

	w.mu.Lock()
	deliver := w.deliver
	onEvent := w.onEvent
	w.mu.Unlock()

	if deliver != nil {
		if derr := deliver(ev); derr != nil {
			_ = w.store.DeleteNonce(routeID, nonce)
			http.Error(rw, "failed to enqueue trigger", http.StatusInternalServerError)
			return
		}
	} else if onEvent != nil {
		onEvent(ev)
	}

	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(http.StatusAccepted)
	_, _ = rw.Write([]byte(`{"accepted":true}`))
}

func firstHeader(h http.Header, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(h.Get(n)); v != "" {
			return v
		}
	}
	return ""
}

func parseTimestampMs(raw string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	if n < 10_000_000_000 { // seconds -> ms
		n *= 1000
	}
	return n, true
}

func verifyGitHubWebhookHMAC(secret string, h http.Header, body []byte) bool {
	sig := strings.TrimSpace(h.Get("X-Hub-Signature-256"))
	if sig == "" || !strings.HasPrefix(sig, "sha256=") {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(sig, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

func verifyGenericWebhookAuth(mode, secret string, h http.Header, id, tsRaw string, body []byte) bool {
	if id == "" || tsRaw == "" {
		return false
	}
	if mode == "bearer" {
		auth := strings.TrimSpace(h.Get("Authorization"))
		token := strings.TrimPrefix(auth, "Bearer ")
		if auth == token || token == "" {
			return false
		}
		return subtle.ConstantTimeCompare([]byte(token), []byte(secret)) == 1
	}

	sig := firstHeader(h, "X-Signature-256", "X-Hub-Signature-256")
	if sig == "" {
		return false
	}
	sig = strings.TrimPrefix(sig, "sha256=")
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(id))
	_, _ = mac.Write([]byte{'.'})
	_, _ = mac.Write([]byte(tsRaw))
	_, _ = mac.Write([]byte{'.'})
	_, _ = mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// GenerateWebhookSecret returns a 32-byte cryptographically random hex secret.
func GenerateWebhookSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ExecuteWebhookOutbound executes webhook.send through gatewaynet SSRF protection and retries 5xx.
func ExecuteWebhookOutbound(
	ctx context.Context,
	cfg ConnectorConfig,
	secret string,
	req bots.ConnectorRequest,
	httpDo HTTPDo,
	guardLookup gatewaynet.LookupAll,
) (bots.ConnectorResponse, error) {
	return ExecuteWebhookOutboundGuarded(ctx, cfg, secret, req, httpDo, guardLookup, 0)
}

func ExecuteWebhookOutboundGuarded(
	ctx context.Context,
	cfg ConnectorConfig,
	secret string,
	req bots.ConnectorRequest,
	httpDo HTTPDo,
	guardLookup gatewaynet.LookupAll,
	selfPort int,
) (bots.ConnectorResponse, error) {
	targetURL, _ := req.Params["url"].(string)
	if targetURL == "" {
		targetURL = strSetting(cfg.Settings, "outboundUrl")
	}
	if strings.TrimSpace(targetURL) == "" {
		return bots.ConnectorResponse{}, fmt.Errorf("%w: outbound webhook url required", ErrBadConfig)
	}

	var allowedPrivate []string
	if rawList, ok := cfg.Settings["allowedPrivateHosts"].([]any); ok {
		for _, x := range rawList {
			allowedPrivate = append(allowedPrivate, fmt.Sprint(x))
		}
	}
	guardOpts := gatewaynet.GuardOpts{
		AllowedPrivateHosts: allowedPrivate,
		LookupAll:           guardLookup,
		SelfPort:            selfPort,
	}
	if httpDo == nil {
		// Pin resolved upstream IPs and block redirects to defeat DNS rebinding and 3xx SSRF.
		fetch := gatewaynet.CreateUpstreamFetch(gatewaynet.FetchOptions{
			GetGuard: func() gatewaynet.GuardOpts { return guardOpts },
		})
		httpDo = HTTPDo(fetch)
	} else {
		if _, _, err := gatewaynet.ResolveUpstreamAddresses(ctx, targetURL, guardOpts); err != nil {
			return bots.ConnectorResponse{}, err
		}
	}

	method, _ := req.Params["method"].(string)
	if method == "" {
		method = http.MethodPost
	}
	bodyBytes, _ := json.Marshal(req.Params["body"])
	idempKey := uuid.NewString()
	if req.RunID != "" || req.NodeID != "" {
		idempKey = fmt.Sprintf("bot:%s:%s:webhook", req.RunID, req.NodeID)
	}

	var respBody []byte
	var statusCode int
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(bodyBytes))
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("X-Nomi-Idempotency-Key", idempKey)
		if secret != "" {
			if strSetting(cfg.Settings, "outboundAuthMode") == "bearer" {
				httpReq.Header.Set("Authorization", "Bearer "+secret)
			} else {
				mac := hmac.New(sha256.New, []byte(secret))
				_, _ = mac.Write(bodyBytes)
				httpReq.Header.Set("X-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
			}
		}
		resp, err := httpDo(httpReq)
		if err != nil {
			lastErr = err
			continue
		}
		respBody, _ = io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		_ = resp.Body.Close()
		statusCode = resp.StatusCode
		if statusCode >= 500 && attempt < 2 {
			lastErr = fmt.Errorf("webhook upstream %d", statusCode)
			continue
		}
		lastErr = nil
		break
	}
	if lastErr != nil {
		return bots.ConnectorResponse{}, lastErr
	}
	if statusCode >= 300 && statusCode < 400 {
		return bots.ConnectorResponse{}, &connections.ExternalNotAppliedError{
			Msg: fmt.Sprintf("webhook upstream redirect blocked status=%d", statusCode),
		}
	}
	if statusCode >= 400 {
		msg := fmt.Sprintf("webhook outbound failed status=%d body=%s", statusCode, string(respBody))
		if statusCode < 500 && statusCode != 408 && statusCode != 429 {
			return bots.ConnectorResponse{}, &connections.ExternalNotAppliedError{Msg: msg}
		}
		return bots.ConnectorResponse{}, errors.New(msg)
	}
	return bots.ConnectorResponse{
		Output: map[string]any{
			"status":         statusCode,
			"idempotencyKey": idempKey,
			"body":           string(respBody),
		},
	}, nil
}
