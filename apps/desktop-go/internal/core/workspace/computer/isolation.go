package computer

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"time"
)

// IsolationCapabilities describes whether the current host supports running
// desktop automation inside an isolated virtual desktop or sandbox.
type IsolationCapabilities struct {
	Supported       bool   `json:"supported"`
	Headless        bool   `json:"headless"`
	SupportsPointer bool   `json:"supportsPointer"`
	Reason          string `json:"reason,omitempty"`
}

// DesktopIsolationProvider abstracts cross-platform isolated desktop backends
// (macOS Virtualization.framework via agent-desktop sandbox, future Linux Xvfb/Wayland, or none).
type DesktopIsolationProvider interface {
	Kind() string // "macos-vz" | "linux-xvfb" | "none"
	Capabilities(ctx context.Context) IsolationCapabilities
	List(ctx context.Context) ([]SandboxInfo, error)
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Exec(ctx context.Context, name, stdin string, timeout time.Duration, args ...string) (json.RawMessage, error)
}

// SandboxHostOverride instructs Service.run to execute directly on the host desktop
// even when a default sandbox is configured.
const SandboxHostOverride = "__host__"

type sandboxOverrideKey struct{}

// WithSandboxOverride overrides the target sandbox for this context.
// Empty string clears any override; SandboxHostOverride forces host execution.
func WithSandboxOverride(ctx context.Context, sandbox string) context.Context {
	return context.WithValue(ctx, sandboxOverrideKey{}, strings.TrimSpace(sandbox))
}

// SandboxOverrideOf returns the sandbox override attached to ctx, if any.
func SandboxOverrideOf(ctx context.Context) string {
	return sandboxOverrideOf(ctx)
}

func sandboxOverrideOf(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	sb, _ := ctx.Value(sandboxOverrideKey{}).(string)
	return sb
}

type noneIsolationProvider struct{}

func (noneIsolationProvider) Kind() string { return "none" }
func (noneIsolationProvider) Capabilities(context.Context) IsolationCapabilities {
	return IsolationCapabilities{
		Supported:       false,
		Headless:        false,
		SupportsPointer: false,
		Reason:          "desktop isolation sandbox is not available on this platform",
	}
}
func (noneIsolationProvider) List(context.Context) ([]SandboxInfo, error) {
	return []SandboxInfo{}, nil
}
func (noneIsolationProvider) Start(context.Context, string) error {
	return errf("PLATFORM_NOT_SUPPORTED", "当前平台不支持隔离桌面沙箱")
}
func (noneIsolationProvider) Stop(context.Context, string) error {
	return errf("PLATFORM_NOT_SUPPORTED", "当前平台不支持隔离桌面沙箱")
}
func (noneIsolationProvider) Exec(context.Context, string, string, time.Duration, ...string) (json.RawMessage, error) {
	return nil, errf("PLATFORM_NOT_SUPPORTED", "当前平台不支持隔离桌面沙箱")
}

type macosVzIsolationProvider struct {
	svc *Service
}

func (p macosVzIsolationProvider) Kind() string { return "macos-vz" }

func (p macosVzIsolationProvider) Capabilities(ctx context.Context) IsolationCapabilities {
	if p.svc == nil || p.svc.Bin() == "" {
		return IsolationCapabilities{
			Supported:       false,
			Headless:        false,
			SupportsPointer: false,
			Reason:          "agent-desktop is not installed",
		}
	}
	_, supported := p.svc.Sandboxes(ctx)
	if !supported {
		return IsolationCapabilities{
			Supported:       false,
			Headless:        false,
			SupportsPointer: false,
			Reason:          "installed agent-desktop version does not support sandbox",
		}
	}
	return IsolationCapabilities{
		Supported:       true,
		Headless:        true,
		SupportsPointer: true,
	}
}

func (p macosVzIsolationProvider) List(ctx context.Context) ([]SandboxInfo, error) {
	list, supported := p.svc.Sandboxes(ctx)
	if !supported {
		return []SandboxInfo{}, errf("PLATFORM_NOT_SUPPORTED", "当前 agent-desktop 不支持 sandbox 命令")
	}
	return list, nil
}

func (p macosVzIsolationProvider) Start(ctx context.Context, name string) error {
	return p.svc.SandboxAction(ctx, name, "start")
}

func (p macosVzIsolationProvider) Stop(ctx context.Context, name string) error {
	return p.svc.SandboxAction(ctx, name, "stop")
}

func (p macosVzIsolationProvider) Exec(ctx context.Context, name, stdin string, timeout time.Duration, args ...string) (json.RawMessage, error) {
	wrapped := append([]string{"sandbox", "exec", name, "--"}, args...)
	return p.svc.runRaw(ctx, timeout, stdin, false, wrapped)
}

func defaultIsolationProvider(s *Service) DesktopIsolationProvider {
	if runtime.GOOS == "darwin" {
		return macosVzIsolationProvider{svc: s}
	}
	return noneIsolationProvider{}
}

// IsolationProvider returns the active desktop isolation provider.
func (s *Service) IsolationProvider() DesktopIsolationProvider {
	if s == nil || s.isolation == nil {
		return noneIsolationProvider{}
	}
	return s.isolation
}

// IsolationCapabilities probes whether isolated desktop execution is supported.
func (s *Service) IsolationCapabilities(ctx context.Context) IsolationCapabilities {
	return s.IsolationProvider().Capabilities(ctx)
}

// ResolveReadySandbox finds a running/ready isolated sandbox, preferring `preferred`,
// then the user's configured default Sandbox, then a unique running sandbox.
func (s *Service) ResolveReadySandbox(ctx context.Context, preferred string) (string, bool) {
	prov := s.IsolationProvider()
	list, err := prov.List(ctx)
	if err != nil || len(list) == 0 {
		return "", false
	}
	ready := func(sb SandboxInfo) bool {
		st := strings.ToLower(strings.TrimSpace(sb.State))
		return st == "running" || st == "ready"
	}
	checkName := func(want string) (string, bool) {
		want = strings.TrimSpace(want)
		if want == "" {
			return "", false
		}
		for _, sb := range list {
			if sb.Name == want && ready(sb) {
				return sb.Name, true
			}
		}
		return "", false
	}
	if name, ok := checkName(preferred); ok {
		return name, true
	}
	if name, ok := checkName(s.Settings().Sandbox); ok {
		return name, true
	}
	var running []string
	for _, sb := range list {
		if ready(sb) {
			running = append(running, sb.Name)
		}
	}
	if len(running) == 1 {
		return running[0], true
	}
	return "", false
}
