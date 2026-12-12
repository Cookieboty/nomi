package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"github.com/google/uuid"
)

type ManagerDeps struct {
	DBFile       string
	Secrets      security.SecretBox
	WebhookPort  int
	TunnelBase   string
	HTTPDo            HTTPDo
	GuardLookup       gatewaynet.LookupAll
	MCPExecute        func(ctx context.Context, req bots.ConnectorRequest) (bots.ConnectorResponse, error)
	IsMCPToolReadOnly func(action string) bool
	OnTrigger         func(bots.TriggerEvent)
	DeliverTrigger    func(bots.TriggerEvent) error
	Emit              func(event string, payload any)
	Now          func() int64
	PollInterval time.Duration
}

// Manager coordinates Webhook, GitHub, and Email connectors, credential sealing,
// inbound polling/webhook dispatch, and outbound action execution for bots.Engine.
type Manager struct {
	Store   *Store
	Webhook *WebhookServer
	d       ManagerDeps

	mu            sync.Mutex
	started       bool
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	pluginPresets []ConnectorCreateInput
}

func NewManager(d ManagerDeps) (*Manager, error) {
	store, err := NewStore(d.DBFile, d.Secrets, d.Now)
	if err != nil {
		return nil, err
	}
	if d.PollInterval <= 0 {
		d.PollInterval = 60 * time.Second
	}
	tunnelBase := strings.TrimSpace(d.TunnelBase)
	if tunnelBase == "" {
		if savedTunnel, err := store.GetMeta("tunnel_base_url"); err == nil && savedTunnel != "" {
			tunnelBase = savedTunnel
		}
	}
	mgr := &Manager{Store: store, d: d}
	mgr.Webhook = NewWebhookServer(store, tunnelBase, func(ev bots.TriggerEvent) {
		if d.OnTrigger != nil {
			d.OnTrigger(ev)
		}
	}, d.Now)
	mgr.Webhook.SetDeliverTrigger(mgr.deliverTrigger)
	return mgr, nil
}

func (m *Manager) deliverTrigger(ev bots.TriggerEvent) error {
	m.mu.Lock()
	deliver := m.d.DeliverTrigger
	onTrigger := m.d.OnTrigger
	m.mu.Unlock()
	if deliver != nil {
		return deliver(ev)
	}
	if onTrigger != nil {
		onTrigger(ev)
	}
	return nil
}

func (m *Manager) SetMCPToolReadOnly(fn func(action string) bool) {
	m.mu.Lock()
	m.d.IsMCPToolReadOnly = fn
	m.mu.Unlock()
}

func (m *Manager) emit(ev string, payload any) {
	if m.d.Emit != nil {
		m.d.Emit(ev, payload)
	}
}

func (m *Manager) SetTunnelBaseURL(raw string) (WebhookRouteStatus, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed != "" {
		u, err := url.Parse(trimmed)
		if err != nil || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || u.Host == "" {
			return WebhookRouteStatus{}, fmt.Errorf("%w: tunnel URL must be http or https", ErrBadConfig)
		}
	}
	if err := m.Store.SetMeta("tunnel_base_url", trimmed); err != nil {
		return WebhookRouteStatus{}, err
	}
	m.Webhook.SetTunnelBaseURL(trimmed)
	st := m.Webhook.Status()
	m.emit("connectors.changed", st)
	return st, nil
}

func (m *Manager) SetMCPExecute(fn func(ctx context.Context, req bots.ConnectorRequest) (bots.ConnectorResponse, error)) {
	m.mu.Lock()
	m.d.MCPExecute = fn
	m.mu.Unlock()
}

func (m *Manager) SetPluginPresets(presets []ConnectorCreateInput) {
	m.mu.Lock()
	m.pluginPresets = append([]ConnectorCreateInput(nil), presets...)
	m.mu.Unlock()
}

func (m *Manager) PluginPresets() []ConnectorCreateInput {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ConnectorCreateInput(nil), m.pluginPresets...)
}

func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.ctx, m.cancel = context.WithCancel(ctx)
	cancel := m.cancel
	m.started = true
	m.mu.Unlock()

	var startErr error
	if m.d.WebhookPort > 0 {
		startErr = m.Webhook.Start(m.d.WebhookPort)
	}
	if m.d.WebhookPort == 0 || startErr != nil {
		if rawPort, merr := m.Store.GetMeta("webhook_port"); merr == nil && rawPort != "" {
			if savedPort, perr := strconv.Atoi(strings.TrimSpace(rawPort)); perr == nil && savedPort > 0 && savedPort != m.d.WebhookPort {
				if pErr := m.Webhook.Start(savedPort); pErr == nil {
					startErr = nil
					goto webhookStarted
				}
			}
		}
		startErr = m.Webhook.Start(0)
	}
webhookStarted:
	if startErr != nil {
		cancel()
		m.mu.Lock()
		m.started = false
		m.cancel = nil
		m.mu.Unlock()
		return startErr
	}
	if port := m.Webhook.Port(); port > 0 {
		_ = m.Store.SetMeta("webhook_port", strconv.Itoa(port))
	}

	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return nil
	}
	m.wg.Add(1)
	loopCtx := m.ctx
	m.mu.Unlock()

	go m.pollLoop(loopCtx)
	return nil
}

func (m *Manager) Stop() error {
	m.mu.Lock()
	cancel := m.cancel
	m.started = false
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.Webhook.Stop()
	m.wg.Wait()
	return m.Store.Close()
}

func (m *Manager) pollLoop(ctx context.Context) {
	defer m.wg.Done()
	ticker := time.NewTicker(m.d.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.PollOnce(ctx)
		}
	}
}

// PollOnce polls all enabled GitHub (polling mode) and Email connectors.
func (m *Manager) PollOnce(ctx context.Context) {
	list, err := m.Store.List()
	if err != nil {
		return
	}
	for _, c := range list {
		if !c.Enabled {
			continue
		}
		full, sec, err := m.Store.GetWithSecret(c.ID)
		if err != nil {
			continue
		}
		switch full.Provider {
		case ProviderGitHub:
			if strSetting(full.Settings, "mode") == "webhook" {
				continue
			}
			_, err := PollGitHubWithDeliver(ctx, m.Store, full, sec, m.d.HTTPDo, m.d.GuardLookup, m.Webhook.Port(), m.deliverTrigger)
			m.recordPollStatus(full, err)
		case ProviderEmail:
			_, err := PollEmailWithDeliver(ctx, m.Store, full, sec, m.d.GuardLookup, m.deliverTrigger)
			m.recordPollStatus(full, err)
		}
	}
}

func (m *Manager) recordPollStatus(cfg ConnectorConfig, err error) {
	var status, errText string
	if err != nil {
		status = "error"
		errText = err.Error()
		if len(errText) > 2048 {
			errText = errText[:2048] + "...(truncated)"
		}
	} else if cfg.Status != "ok" || cfg.LastError != "" {
		status = "ok"
		errText = ""
	} else {
		return
	}
	if uerr := m.Store.UpdatePollStatus(cfg.ID, status, errText); uerr != nil {
		return
	}
	if updated, _, _, gerr := m.Store.GetWithSecrets(cfg.ID); gerr == nil {
		m.emit("connectors.changed", updated)
	}
}

func isWebhookCapable(provider string, settings map[string]any) bool {
	return provider == ProviderWebhook || (provider == ProviderGitHub && strSetting(settings, "mode") == "webhook")
}

func validateConnectorConfig(store *Store, id, provider string, settings map[string]any) error {
	if isWebhookCapable(provider, settings) {
		authMode := strSetting(settings, "authMode")
		if authMode != "" && authMode != "hmac" && authMode != "hmac_sha256" && authMode != "bearer" {
			return fmt.Errorf("%w: unsupported webhook authMode %q", ErrBadConfig, authMode)
		}
		wantRoute := strSetting(settings, "routeId")
		if wantRoute == "" {
			wantRoute = id
		}
		if strings.Contains(wantRoute, "/") {
			return fmt.Errorf("%w: routeId %q cannot contain '/'", ErrBadConfig, wantRoute)
		}
		list, err := store.List()
		if err != nil {
			return err
		}
		for _, c := range list {
			if c.ID == id || !isWebhookCapable(c.Provider, c.Settings) {
				continue
			}
			if routeIDFor(c) == wantRoute {
				return fmt.Errorf("%w: duplicate webhook routeId %q", ErrBadConfig, wantRoute)
			}
		}
	}
	return nil
}

func (m *Manager) List() ([]ConnectorConfig, error) {
	return m.Store.List()
}

func (m *Manager) Create(in ConnectorCreateInput) (ConnectorConfig, error) {
	if in.Provider != ProviderWebhook && in.Provider != ProviderGitHub && in.Provider != ProviderEmail {
		return ConnectorConfig{}, fmt.Errorf("%w: unsupported provider %q", ErrBadConfig, in.Provider)
	}
	if strings.TrimSpace(in.Name) == "" {
		return ConnectorConfig{}, fmt.Errorf("%w: connector name required", ErrBadConfig)
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = uuid.NewString()
	}
	if err := validateConnectorConfig(m.Store, id, in.Provider, in.Settings); err != nil {
		return ConnectorConfig{}, err
	}
	sec := in.Secret
	whSec := in.WebhookSecret
	if in.Provider == ProviderWebhook && sec == "" {
		sec = GenerateWebhookSecret()
	} else if in.Provider == ProviderGitHub && strSetting(in.Settings, "mode") == "webhook" && whSec == "" {
		whSec = GenerateWebhookSecret()
	}
	var secPtr, whSecPtr *string
	if sec != "" {
		secPtr = &sec
	}
	if whSec != "" {
		whSecPtr = &whSec
	}
	saved, err := m.Store.SaveWithSecrets(ConnectorConfig{
		ID:       id,
		Provider: in.Provider,
		Name:     in.Name,
		Enabled:  in.Enabled,
		Settings: in.Settings,
		Status:   "ok",
	}, secPtr, whSecPtr, false)
	if err != nil {
		return ConnectorConfig{}, err
	}
	m.emit("connectors.changed", saved)
	return saved, nil
}

func (m *Manager) Update(in ConnectorUpdateInput) (ConnectorConfig, error) {
	existing, _, existingWhSec, err := m.Store.GetWithSecrets(in.ID)
	if err != nil {
		return ConnectorConfig{}, err
	}
	oldRoute := routeIDFor(existing)
	if in.Name != nil {
		existing.Name = *in.Name
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	if in.Settings != nil {
		existing.Settings = in.Settings
	}
	if err := validateConnectorConfig(m.Store, existing.ID, existing.Provider, existing.Settings); err != nil {
		return ConnectorConfig{}, err
	}
	whSecPtr := in.WebhookSecret
	if existing.Provider == ProviderGitHub && strSetting(existing.Settings, "mode") == "webhook" && existingWhSec == "" && whSecPtr == nil {
		genSec := GenerateWebhookSecret()
		whSecPtr = &genSec
	}
	saved, err := m.Store.SaveWithSecrets(existing, in.Secret, whSecPtr, in.ClearSecret)
	if err != nil {
		return ConnectorConfig{}, err
	}
	newRoute := routeIDFor(saved)
	if oldRoute != newRoute {
		m.Webhook.DropBucket(oldRoute)
	}
	m.emit("connectors.changed", saved)
	return saved, nil
}

func (m *Manager) Delete(id string) error {
	if existing, _, _, err := m.Store.GetWithSecrets(id); err == nil {
		m.Webhook.DropBucket(routeIDFor(existing))
	}
	if err := m.Store.Delete(id); err != nil {
		return err
	}
	m.emit("connectors.changed", map[string]any{"deletedId": id})
	return nil
}

func (m *Manager) WebhookStatus() WebhookRouteStatus {
	return m.Webhook.Status()
}

func (m *Manager) RotateWebhookSecret(id string) (map[string]any, error) {
	cfg, _, _, err := m.Store.GetWithSecrets(id)
	if err != nil {
		return nil, err
	}
	if !isWebhookCapable(cfg.Provider, cfg.Settings) {
		return nil, fmt.Errorf("%w: rotateWebhookSecret only supported for webhook connectors", ErrBadConfig)
	}
	newSec := GenerateWebhookSecret()
	var saved ConnectorConfig
	if cfg.Provider == ProviderGitHub {
		// Preserve GitHub PAT in enc_secret; rotate independent webhook secret slot.
		saved, err = m.Store.SaveWithSecrets(cfg, nil, &newSec, false)
	} else {
		saved, err = m.Store.SaveWithSecrets(cfg, &newSec, nil, false)
	}
	if err != nil {
		return nil, err
	}
	m.emit("connectors.changed", saved)
	return map[string]any{
		"id":        id,
		"secret":    newSec,
		"updatedAt": saved.UpdatedAt,
	}, nil
}

func (m *Manager) Test(ctx context.Context, id string) (TestResult, error) {
	cfg, sec, _, err := m.Store.GetWithSecrets(id)
	if err != nil {
		return TestResult{OK: false, Message: err.Error()}, err
	}
	switch cfg.Provider {
	case ProviderWebhook:
		if outURL := strSetting(cfg.Settings, "outboundUrl"); outURL != "" {
			var allowedPrivate []string
			if rawList, ok := cfg.Settings["allowedPrivateHosts"].([]any); ok {
				for _, x := range rawList {
					allowedPrivate = append(allowedPrivate, fmt.Sprint(x))
				}
			}
			if _, _, err := gatewaynet.ResolveUpstreamAddresses(ctx, outURL, gatewaynet.GuardOpts{
				AllowedPrivateHosts: allowedPrivate,
				LookupAll:           m.d.GuardLookup,
				SelfPort:            m.Webhook.Port(),
			}); err != nil {
				return TestResult{OK: false, Message: err.Error()}, nil
			}
		}
		return TestResult{OK: true, Message: "Webhook route configured"}, nil
	case ProviderGitHub:
		_, err := ExecuteGitHubActionGuarded(ctx, cfg, sec, bots.ConnectorRequest{
			Action: "github.read",
			Params: map[string]any{"endpoint": "issues"},
		}, m.d.HTTPDo, m.d.GuardLookup, m.Webhook.Port())
		if err != nil {
			return TestResult{OK: false, Message: err.Error()}, nil
		}
		return TestResult{OK: true, Message: "GitHub API connection OK"}, nil
	case ProviderEmail:
		ep, err := resolveEmailEndpoints(cfg)
		if err != nil {
			return TestResult{OK: false, Message: err.Error()}, nil
		}
		c, err := dialIMAP(ctx, ep, m.d.GuardLookup)
		if err != nil {
			return TestResult{OK: false, Message: err.Error()}, nil
		}
		defer c.Close()
		if err := c.Login(ep.Username, sec); err != nil {
			return TestResult{OK: false, Message: err.Error()}, nil
		}
		if _, err := c.Select(ep.Folder); err != nil {
			return TestResult{OK: false, Message: err.Error()}, nil
		}
		return TestResult{OK: true, Message: "IMAP connection OK"}, nil
	default:
		return TestResult{OK: false, Message: "unsupported provider"}, nil
	}
}

var builtinReadOnlyActions = map[string]bool{
	"github.read":          true,
	"github.issues.list":   true,
	"github.commits.list":  true,
	"github.runs.list":     true,
	"github.releases.list": true,
	"email.read":           true,
}

func isMutatingConnectorAction(action string) bool {
	return !builtinReadOnlyActions[strings.ToLower(strings.TrimSpace(action))]
}

// ExecuteAction implements bots.ConnectorRunner for Engine's NodeConnectorAction,
// enforcing ExternalJournal idempotency (intent -> done/failed, HITL on restart intent)
// uniformly across built-in connectors and MCP tools (S5, C3).
func (m *Manager) ExecuteAction(ctx context.Context, req bots.ConnectorRequest) (bots.ConnectorResponse, error) {
	lowerAction := strings.ToLower(strings.TrimSpace(req.Action))
	m.mu.Lock()
	mcpExec := m.d.MCPExecute
	isMCPReadOnly := m.d.IsMCPToolReadOnly
	m.mu.Unlock()

	isMCP := strings.HasPrefix(lowerAction, "mcp.") || strings.HasPrefix(lowerAction, "mcp:")
	var cfg ConnectorConfig
	var sec string
	var mutating bool
	connID := req.ConnectionID

	if isMCP {
		if req.Params != nil {
			if rawTool, exists := req.Params["tool"]; exists && strings.TrimSpace(fmt.Sprint(rawTool)) != "" {
				return bots.ConnectorResponse{}, fmt.Errorf("%w: params.tool override is forbidden for MCP actions", bots.ErrActionDenied)
			}
		}
		if mcpExec == nil {
			return bots.ConnectorResponse{}, fmt.Errorf("%w: mcp executor unavailable for %q", ErrBadConfig, req.Action)
		}
		mutating = isMCPReadOnly == nil || !isMCPReadOnly(req.Action)
		if connID == "" {
			connID = "mcp"
		}
	} else {
		loaded, s, _, err := m.Store.GetWithSecrets(req.ConnectionID)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		if !loaded.Enabled {
			return bots.ConnectorResponse{}, fmt.Errorf("connector %s is disabled", loaded.ID)
		}
		cfg = loaded
		sec = s
		connID = loaded.ID
		mutating = isMutatingConnectorAction(lowerAction)
	}

	idempKey := ""
	if mutating && (req.RunID != "" || req.NodeID != "") {
		idempKey = fmt.Sprintf("bot:%s:%s:%s", req.RunID, req.NodeID, lowerAction)
		prev, found, jerr := m.Store.GetExternalJournal(idempKey)
		if jerr != nil {
			return bots.ConnectorResponse{}, fmt.Errorf("read external journal: %w", jerr)
		}
		if found {
			switch prev.Status {
			case "done":
				var decoded any
				if prev.ResultJSON != "" {
					if err := json.Unmarshal([]byte(prev.ResultJSON), &decoded); err != nil {
						return bots.ConnectorResponse{}, fmt.Errorf("decode external result: %w", err)
					}
				}
				return bots.ConnectorResponse{Output: decoded, Tainted: isMCP}, nil
			case "intent":
				if !req.HITLApproved {
					return bots.ConnectorResponse{}, &bots.PauseForHITL{
						Title:        "Confirm interrupted external action: " + req.Action,
						Summary:      fmt.Sprintf("Previous execution intent for %s did not record completion before restart. Confirm whether to re-execute or abort.", req.Action),
						TargetAction: req.Action,
						ImpactDiff: map[string]any{
							"connectionId": connID,
							"action":       req.Action,
							"idempKey":     idempKey,
							"previous":     prev.Status,
							"params":       req.Params,
						},
						AllowedActions: []string{bots.HITLActionApprove, bots.HITLActionAbort},
					}
				}
			}
		}
		if err := m.Store.recordExternalIntent(ExternalJournalRecord{
			IdempKey:    idempKey,
			ConnectorID: connID,
			Action:      lowerAction,
			RunID:       req.RunID,
			NodeID:      req.NodeID,
		}, found && prev.Status == "intent" && req.HITLApproved); err != nil {
			return bots.ConnectorResponse{}, fmt.Errorf("record external intent: %w", err)
		}
	}

	var resp bots.ConnectorResponse
	var err error
	switch {
	case isMCP:
		resp, err = mcpExec(ctx, req)
	case lowerAction == "webhook.send" && cfg.Provider == ProviderWebhook:
		resp, err = ExecuteWebhookOutboundGuarded(ctx, cfg, sec, req, m.d.HTTPDo, m.d.GuardLookup, m.Webhook.Port())
	case strings.HasPrefix(lowerAction, "github.") && cfg.Provider == ProviderGitHub:
		resp, err = ExecuteGitHubActionGuarded(ctx, cfg, sec, req, m.d.HTTPDo, m.d.GuardLookup, m.Webhook.Port())
	case strings.HasPrefix(lowerAction, "email.") && cfg.Provider == ProviderEmail:
		resp, err = ExecuteEmailActionGuarded(ctx, cfg, sec, req, m.d.GuardLookup)
	default:
		err = fmt.Errorf("%w: action %q incompatible with provider %s", ErrBadConfig, req.Action, cfg.Provider)
	}

	if idempKey != "" {
		if err != nil {
			var notApplied *connections.ExternalNotAppliedError
			var blocked *gatewaynet.UpstreamBlockedError
			if errors.As(err, &notApplied) || errors.As(err, &blocked) || errors.Is(err, ErrBadConfig) || errors.Is(err, ErrRecipientDenied) || errors.Is(err, ErrInsecureTransport) || errors.Is(err, bots.ErrNeverCapability) || errors.Is(err, bots.ErrActionDenied) {
				if jerr := m.Store.FinishExternalJournal(idempKey, "failed", "", "", err.Error()); jerr != nil {
					return bots.ConnectorResponse{}, errors.Join(err, fmt.Errorf("record external failure: %w", jerr))
				}
			}
		} else {
			resBytes, jerr := json.Marshal(resp.Output)
			if jerr == nil {
				jerr = m.Store.FinishExternalJournal(idempKey, "done", extractExternalID(resp.Output), string(resBytes), "")
			}
			if jerr != nil {
				// The external side effect already happened. Keep the intent for manual reconciliation.
				return bots.ConnectorResponse{}, fmt.Errorf("external action succeeded but recording its result failed: %w", jerr)
			}
		}
	}
	return resp, err
}

func extractExternalID(out any) string {
	m, ok := out.(map[string]any)
	if !ok {
		return ""
	}
	for _, k := range []string{"id", "messageId", "idempotencyKey", "movedUid"} {
		if v, exists := m[k]; exists && v != nil {
			return fmt.Sprint(v)
		}
	}
	return ""
}
