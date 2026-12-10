package connectors

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"github.com/google/uuid"
)

type ManagerDeps struct {
	DBFile       string
	Secrets      security.SecretBox
	WebhookPort  int
	TunnelBase   string
	HTTPDo       HTTPDo
	GuardLookup  gatewaynet.LookupAll
	OnTrigger    func(bots.TriggerEvent)
	Emit         func(event string, payload any)
	Now          func() int64
	PollInterval time.Duration
}

// Manager coordinates Webhook, GitHub, and Email connectors, credential sealing,
// inbound polling/webhook dispatch, and outbound action execution for bots.Engine.
type Manager struct {
	Store   *Store
	Webhook *WebhookServer
	d       ManagerDeps

	mu      sync.Mutex
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func NewManager(d ManagerDeps) (*Manager, error) {
	store, err := NewStore(d.DBFile, d.Secrets, d.Now)
	if err != nil {
		return nil, err
	}
	if d.HTTPDo == nil {
		d.HTTPDo = http.DefaultClient.Do
	}
	if d.PollInterval <= 0 {
		d.PollInterval = 60 * time.Second
	}
	mgr := &Manager{Store: store, d: d}
	mgr.Webhook = NewWebhookServer(store, d.TunnelBase, func(ev bots.TriggerEvent) {
		if d.OnTrigger != nil {
			d.OnTrigger(ev)
		}
	}, d.Now)
	return mgr, nil
}

func (m *Manager) emit(ev string, payload any) {
	if m.d.Emit != nil {
		m.d.Emit(ev, payload)
	}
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
	m.started = true
	m.mu.Unlock()

	if err := m.Webhook.Start(m.d.WebhookPort); err != nil {
		return err
	}

	m.wg.Add(1)
	go m.pollLoop(m.ctx)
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
			evs, err := PollGitHub(ctx, m.Store, full, sec, m.d.HTTPDo)
			m.recordPollStatus(full, err)
			for _, ev := range evs {
				if m.d.OnTrigger != nil {
					m.d.OnTrigger(ev)
				}
			}
		case ProviderEmail:
			evs, err := PollEmail(m.Store, full, sec)
			m.recordPollStatus(full, err)
			for _, ev := range evs {
				if m.d.OnTrigger != nil {
					m.d.OnTrigger(ev)
				}
			}
		}
	}
}

func (m *Manager) recordPollStatus(cfg ConnectorConfig, err error) {
	if err != nil {
		cfg.Status = "error"
		cfg.LastError = err.Error()
	} else if cfg.Status != "ok" || cfg.LastError != "" {
		cfg.Status = "ok"
		cfg.LastError = ""
	} else {
		return
	}
	_, _ = m.Store.Save(cfg, nil, false)
	m.emit("connectors.changed", cfg)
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
	sec := in.Secret
	if (in.Provider == ProviderWebhook || (in.Provider == ProviderGitHub && strSetting(in.Settings, "mode") == "webhook")) && sec == "" {
		sec = GenerateWebhookSecret()
	}
	var secPtr *string
	if sec != "" {
		secPtr = &sec
	}
	saved, err := m.Store.Save(ConnectorConfig{
		ID:       id,
		Provider: in.Provider,
		Name:     in.Name,
		Enabled:  in.Enabled,
		Settings: in.Settings,
		Status:   "ok",
	}, secPtr, false)
	if err != nil {
		return ConnectorConfig{}, err
	}
	m.emit("connectors.changed", saved)
	return saved, nil
}

func (m *Manager) Update(in ConnectorUpdateInput) (ConnectorConfig, error) {
	existing, _, err := m.Store.GetWithSecret(in.ID)
	if err != nil {
		return ConnectorConfig{}, err
	}
	if in.Name != nil {
		existing.Name = *in.Name
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	if in.Settings != nil {
		existing.Settings = in.Settings
	}
	saved, err := m.Store.Save(existing, in.Secret, in.ClearSecret)
	if err != nil {
		return ConnectorConfig{}, err
	}
	m.emit("connectors.changed", saved)
	return saved, nil
}

func (m *Manager) Delete(id string) error {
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
	cfg, _, err := m.Store.GetWithSecret(id)
	if err != nil {
		return nil, err
	}
	newSec := GenerateWebhookSecret()
	saved, err := m.Store.Save(cfg, &newSec, false)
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
	cfg, sec, err := m.Store.GetWithSecret(id)
	if err != nil {
		return TestResult{OK: false, Message: err.Error()}, err
	}
	switch cfg.Provider {
	case ProviderWebhook:
		if outURL := strSetting(cfg.Settings, "outboundUrl"); outURL != "" {
			if _, _, err := gatewaynet.ResolveUpstreamAddresses(ctx, outURL, gatewaynet.GuardOpts{
				LookupAll: m.d.GuardLookup,
			}); err != nil {
				return TestResult{OK: false, Message: err.Error()}, nil
			}
		}
		return TestResult{OK: true, Message: "Webhook route configured"}, nil
	case ProviderGitHub:
		_, err := ExecuteGitHubAction(ctx, cfg, sec, bots.ConnectorRequest{
			Action: "github.read",
			Params: map[string]any{"endpoint": "issues"},
		}, m.d.HTTPDo)
		if err != nil {
			return TestResult{OK: false, Message: err.Error()}, nil
		}
		return TestResult{OK: true, Message: "GitHub API connection OK"}, nil
	case ProviderEmail:
		ep, err := resolveEmailEndpoints(cfg)
		if err != nil {
			return TestResult{OK: false, Message: err.Error()}, nil
		}
		c, err := dialIMAP(ep)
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

// ExecuteAction implements bots.ConnectorRunner for Engine's NodeConnectorAction.
func (m *Manager) ExecuteAction(ctx context.Context, req bots.ConnectorRequest) (bots.ConnectorResponse, error) {
	cfg, sec, err := m.Store.GetWithSecret(req.ConnectionID)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	if !cfg.Enabled {
		return bots.ConnectorResponse{}, fmt.Errorf("connector %s is disabled", cfg.ID)
	}
	switch {
	case req.Action == "webhook.send" && cfg.Provider == ProviderWebhook:
		return ExecuteWebhookOutbound(ctx, cfg, sec, req, m.d.HTTPDo, m.d.GuardLookup)
	case strings.HasPrefix(req.Action, "github.") && cfg.Provider == ProviderGitHub:
		return ExecuteGitHubAction(ctx, cfg, sec, req, m.d.HTTPDo)
	case strings.HasPrefix(req.Action, "email.") && cfg.Provider == ProviderEmail:
		return ExecuteEmailAction(cfg, sec, req)
	default:
		return bots.ConnectorResponse{}, fmt.Errorf("%w: action %q incompatible with provider %s", ErrBadConfig, req.Action, cfg.Provider)
	}
}
