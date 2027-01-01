package shellhandlers

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/account"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

// HandleDeepLink dispatches nomi://auth/callback and nomi://plugin/install deep links.
func (b *Bundle) HandleDeepLink(r *contract.Router, raw string) bool {
	if b == nil {
		return false
	}
	if b.Account != nil && b.Account.HandleDeepLink(raw) {
		return true
	}
	if offer, ok := plugins.ParseInstallDeepLink(raw); ok {
		r.EmitTo("plugins.installOffer", offer, "chat")
		return true
	}
	return false
}

// InstallAccount registers all local-only account.* procedures.
func InstallAccount(r *contract.Router, svc func() *account.Service) {
	need := func() (*account.Service, error) {
		if s := svc(); s != nil {
			return s, nil
		}
		return nil, unavailable("account")
	}

	contract.CallTyped(r, gen.ProcAccountState, func(context.Context, contract.Caller, gen.AccountStateInputT) (gen.AccountStateOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.AccountStateOutputT{}, err
		}
		return contract.Transcode[gen.AccountStateOutputT](s.State())
	})

	contract.CallTyped(r, gen.ProcAccountStartLogin, func(_ context.Context, _ contract.Caller, in gen.AccountStartLoginInputT) (gen.AccountStartLoginOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.AccountStartLoginOutputT{}, err
		}
		provider := ""
		if in.Provider != nil {
			provider = *in.Provider
		}
		st, err := s.StartLogin(provider)
		if err != nil {
			return gen.AccountStartLoginOutputT{}, err
		}
		return contract.Transcode[gen.AccountStartLoginOutputT](st)
	})

	contract.CallTyped(r, gen.ProcAccountCancelLogin, func(context.Context, contract.Caller, gen.AccountCancelLoginInputT) (gen.AccountCancelLoginOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.AccountCancelLoginOutputT{}, err
		}
		return contract.Transcode[gen.AccountCancelLoginOutputT](s.CancelLogin())
	})

	contract.CallTyped(r, gen.ProcAccountSignOut, func(ctx context.Context, _ contract.Caller, _ gen.AccountSignOutInputT) (gen.AccountSignOutOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.AccountSignOutOutputT{}, err
		}
		return contract.Transcode[gen.AccountSignOutOutputT](s.SignOut(ctx))
	})

	contract.CallTyped(r, gen.ProcAccountRefreshProfile, func(ctx context.Context, _ contract.Caller, _ gen.AccountRefreshProfileInputT) (gen.AccountRefreshProfileOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.AccountRefreshProfileOutputT{}, err
		}
		st, _ := s.RefreshProfile(ctx)
		return contract.Transcode[gen.AccountRefreshProfileOutputT](st)
	})

	contract.CallTyped(r, gen.ProcAccountListDevices, func(ctx context.Context, _ contract.Caller, _ gen.AccountListDevicesInputT) (gen.AccountListDevicesOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.AccountListDevicesOutputT{}, err
		}
		out, err := s.ListDevices(ctx)
		if err != nil {
			return gen.AccountListDevicesOutputT{}, err
		}
		return contract.Transcode[gen.AccountListDevicesOutputT](out)
	})

	contract.CallTyped(r, gen.ProcAccountRevokeDevice, func(ctx context.Context, _ contract.Caller, in gen.AccountRevokeDeviceInputT) (gen.AccountRevokeDeviceOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.AccountRevokeDeviceOutputT{}, err
		}
		out, err := s.RevokeDevice(ctx, in.DeviceId)
		if err != nil {
			return gen.AccountRevokeDeviceOutputT{}, err
		}
		return contract.Transcode[gen.AccountRevokeDeviceOutputT](out)
	})

	contract.CallTyped(r, gen.ProcAccountOpenWebAccount, func(context.Context, contract.Caller, gen.AccountOpenWebAccountInputT) (gen.AccountOpenWebAccountOutputT, error) {
		s, err := need()
		if err != nil {
			return nil, err
		}
		if err := s.OpenWebAccount(); err != nil {
			return nil, err
		}
		return nil, nil
	})
}
