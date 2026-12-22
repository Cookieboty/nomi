package clisession

import (
	"regexp"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/rpc"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/gemini"
)

var acpAuthRequiredRe = regexp.MustCompile(`(?i)authentication required|auth_required|run .* login`)

// AcpDriverConfig specifies shared parameters for constructing AcpDriverOptions.
type AcpDriverConfig struct {
	BackendID          string
	Child              clisdk.ChildLike
	Kill               func(clisdk.ChildLike)
	NewID              func() string
	PermissionIDPrefix *string
	PromptIdleMs       *int
	DisableElicitation bool
	ApplySessionMeta   bool
	PermissionMode     string
}

// NewAcpDriverOptions constructs drivers.AcpDriverOptions with backend RPC
// timeout, ACP capabilities, and optional session metadata applied consistently.
func NewAcpDriverOptions(cfg AcpDriverConfig) drivers.AcpDriverOptions {
	opts := drivers.AcpDriverOptions{
		Child:              cfg.Child,
		Kill:               cfg.Kill,
		NewID:              cfg.NewID,
		PermissionIDPrefix: cfg.PermissionIDPrefix,
		PromptIdleMs:       cfg.PromptIdleMs,
		RPC:                rpc.ConnectionOptions{TimeoutMessage: cli.AcpTimeoutMessageFor(cfg.BackendID)},
		DisableElicitation: cfg.DisableElicitation,
	}
	cli.ApplyAcpCapability(&opts, cfg.BackendID)
	if cfg.ApplySessionMeta {
		if acpCap := builtin.Acp(cfg.BackendID); acpCap != nil && acpCap.SessionMeta != nil {
			opts.SessionMeta = acpCap.SessionMeta(cfg.PermissionMode)
		}
	}
	return opts
}

// IsAcpAuthRequiredError reports whether err indicates an ACP backend requires login.
func IsAcpAuthRequiredError(err error) bool {
	return err != nil && acpAuthRequiredRe.MatchString(err.Error())
}

// CheckAcpUntrustedModeError maps backend-specific untrusted workspace mode errors
// into gemini.UntrustedError.
func CheckAcpUntrustedModeError(backendID, cwd string, err error) error {
	if err == nil {
		return nil
	}
	if cap := builtin.Acp(backendID); cap != nil && cap.IsUntrustedModeError != nil && cap.IsUntrustedModeError(err.Error()) {
		return gemini.NewUntrustedError(cwd, err)
	}
	return nil
}

// CheckAcpUntrustedExitError maps backend-specific untrusted workspace exit codes
// into gemini.UntrustedError.
func CheckAcpUntrustedExitError(backendID, cwd string, exitCode *int, stderr string, err error) error {
	if cap := builtin.Acp(backendID); cap != nil && cap.IsUntrustedExit != nil && cap.IsUntrustedExit(exitCode, stderr) {
		return gemini.NewUntrustedError(cwd, err)
	}
	return nil
}
