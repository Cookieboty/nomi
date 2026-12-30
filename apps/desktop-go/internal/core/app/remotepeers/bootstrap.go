package remotepeers

import (
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/assetproto"
)

// WireConfig groups dependencies required to wire mobilecp + remotepeers together from bootstrap.
type WireConfig struct {
	UserData        string
	HomeDir         string
	Router          *contract.Router
	Sessions        mobilecp.SessionSource
	BootstrapLink   string
	ServeConvAsset  func(w http.ResponseWriter, r *http.Request, rawURL string) bool
	ChatBgPreset    func() string
	OnPhoneCtlReady func(*mobilecp.Service)
	AddCleanup      func(name string, fn func())
}

// Wire creates mobilecp.Service and remotepeers.Service, imports any bootstrap
// static link, registers HostMux proxying, and hooks cleanups.
func Wire(cfg WireConfig) (*mobilecp.Service, *Service) {
	bootstrapLink := cfg.BootstrapLink
	if envLink := TakeBootstrapStaticLink(); envLink != "" {
		bootstrapLink = envLink
	}
	phoneCtl := mobilecp.New(mobilecp.Options{
		UserData:       cfg.UserData,
		SettingsFile:   filepath.Join(cfg.UserData, "settings.json"),
		Sessions:       cfg.Sessions,
		ContractRouter: cfg.Router,
		ServeChatAsset: func(rawURL string) (int, string, []byte) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/", nil)
			if cfg.ServeConvAsset != nil && cfg.ServeConvAsset(rec, req, rawURL) {
				return rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()
			}
			preset := ""
			if cfg.ChatBgPreset != nil {
				preset = cfg.ChatBgPreset()
			}
			assetproto.ServeChatAssetRequest(rec, req, filepath.Join(cfg.UserData, "chat"), preset, rawURL)
			return rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()
		},
	})
	if bootstrapLink != "" {
		if _, err := phoneCtl.ImportStaticLink(bootstrapLink); err != nil {
			log.Printf("[remote] import bootstrap static link failed: %v", err)
		}
	}
	phoneCtl.OnChanged(func() {
		cfg.Router.EmitTo("mobileCp.changed", phoneCtl.State(), "chat")
		cfg.Router.EmitTo("mobileCp.changed", phoneCtl.State(), "settings")
	})
	svc := New(Options{
		UserData:      cfg.UserData,
		HomeDir:       cfg.HomeDir,
		LocalHostname: mobilecp.ComputerName(),
		Router:        cfg.Router,
		LocalRelay:    phoneCtl,
		Publish: func(ev string, data any) {
			cfg.Router.EmitTo(ev, data, "chat")
			cfg.Router.EmitTo(ev, data, "settings")
		},
	})
	cfg.Router.SetRemoteProxy(svc)
	svc.Start()
	if cfg.AddCleanup != nil {
		cfg.AddCleanup("remote-peers", svc.Stop)
		cfg.AddCleanup("mobilecp", phoneCtl.Stop)
	}
	if cfg.OnPhoneCtlReady != nil {
		cfg.OnPhoneCtlReady(phoneCtl)
	}
	return phoneCtl, svc
}
