package extrt

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/acprt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
)

var errExtNoProject = errors.New("external agent requires an existing selected project; no implicit home-directory access")


// Registrar keeps managed mainchat factories aligned with enabled external drivers.
type Registrar struct {
	mu       sync.Mutex
	registry *mainchat.Registry
	cwd      func(convID string) (string, error)
	checkCwd CheckWorkspaceFn
	launch   func(id, prompt, cwd string) (extagents.LaunchSpec, error)
	home     string
	active   map[string]string // backendID -> protocol
}

// NewRegistrar binds external drivers into a managed registry.
func NewRegistrar(r *mainchat.Registry, cwd func(string) (string, error), check CheckWorkspaceFn, launch func(string, string, string) (extagents.LaunchSpec, error)) *Registrar {
	home, _ := os.UserHomeDir()
	return &Registrar{
		registry: r,
		cwd:      cwd,
		checkCwd: check,
		launch:   launch,
		home:     home,
		active:   map[string]string{},
	}
}

// Sync replaces registered external backends with the current enabled driver set.
func (reg *Registrar) Sync(drivers []extagents.ExternalAgentDriver) {
	if reg == nil || reg.registry == nil {
		return
	}
	wanted := map[string]extagents.ExternalAgentDriver{}
	for _, d := range drivers {
		if !d.Enabled {
			continue
		}
		backend := BackendID(d.ID)
		if backend == "" {
			continue
		}
		wanted[backend] = d
	}

	reg.mu.Lock()
	defer reg.mu.Unlock()
	for backend := range reg.active {
		if _, ok := wanted[backend]; !ok {
			reg.registry.Unregister(backend)
			delete(reg.active, backend)
		}
	}
	for backend, d := range wanted {
		if prev, ok := reg.active[backend]; ok && prev == d.Protocol {
			// Re-register to pick up command/endpoint changes.
		}
		if err := reg.registerLocked(backend, d); err == nil {
			reg.active[backend] = d.Protocol
		}
	}
}

func (reg *Registrar) registerLocked(backend string, d extagents.ExternalAgentDriver) error {
	switch d.Protocol {
	case extagents.ProtocolACP:
		return reg.registerACP(backend, d)
	case extagents.ProtocolExec, extagents.ProtocolHTTPOpenAI, extagents.ProtocolHTTPSSE:
		f := NewFactory(d, reg.cwd, reg.checkCwd, reg.launch)
		reg.registry.RegisterOwned(backend, f.Target, func(string) {})
		return nil
	case extagents.ProtocolStreamJSON:
		// stream-json requires the Claude/Codex managed protocol stack; surface as unavailable choice only.
		return nil
	default:
		return nil
	}
}

func (reg *Registrar) registerACP(backend string, d extagents.ExternalAgentDriver) error {
	exe := AbsExecutable(d.Command)
	if exe == "" {
		return nil
	}
	cfgDir := filepath.Join(reg.home, ".nomi-ext", d.ID)
	_ = os.MkdirAll(cfgDir, 0o700)
	args := append([]string(nil), d.Args...)
	factory := acprt.New(backend, func(convID string) (acprt.Config, error) {
		cwd := ""
		if reg.cwd != nil {
			dir, err := reg.cwd(convID)
			if err != nil {
				return acprt.Config{}, err
			}
			cwd = dir
		}
		if cwd == "" {
			return acprt.Config{}, errExtNoProject
		}
		if reg.checkCwd != nil {
			if reason := reg.checkCwd(cwd); reason != "" {
				return acprt.Config{}, errors.New(reason)
			}
		}
		env := map[string]string{}
		for k, v := range d.Env {
			env[k] = v
		}
		return acprt.Config{
			BackendID:      backend,
			Executable:     exe,
			Cwd:            cwd,
			ConfigDir:      cfgDir,
			ExtraArgs:      append([]string(nil), args...),
			ExtraEnv:       env,
			PermissionMode: "ask",
			Source:         "local",
		}, nil
	})
	reg.registry.RegisterOwned(backend, factory.Target, factory.Release)
	return nil
}

// Choice builds a runtime choice for an enabled external driver.
func Choice(d extagents.ExternalAgentDriver, hasProject bool) mainchat.RuntimeChoice {
	backend := BackendID(d.ID)
	c := mainchat.RuntimeChoice{
		ID:              backend,
		Available:       d.Enabled,
		RequiresProject: d.Protocol == extagents.ProtocolACP || d.Protocol == extagents.ProtocolExec || d.Protocol == extagents.ProtocolStreamJSON,
		Login:           "not-applicable",
		PermissionModes: []string{"ask"},
		Detail:          strings.TrimSpace(d.Description),
		Degraded:        []string{"External driver contributed by " + d.Source},
	}
	if c.Detail == "" {
		c.Detail = d.Name
	}
	switch d.Protocol {
	case extagents.ProtocolStreamJSON:
		c.Status, c.Detail = "unsupported-protocol", "stream-json external drivers are not wired into managed chat yet; use an ACP wrapper"
		c.Available = false
		return c
	case extagents.ProtocolACP, extagents.ProtocolExec:
		if !hasProject {
			c.Status, c.Detail = "no-project", "Attach a project folder before chatting through this external agent"
			return c
		}
		if strings.TrimSpace(d.Command) == "" {
			c.Status, c.Detail = "missing-executable", "External agent command is empty"
			c.Available = false
			return c
		}
		c.Status = "ready"
		return c
	case extagents.ProtocolHTTPOpenAI, extagents.ProtocolHTTPSSE:
		if strings.TrimSpace(d.Endpoint) == "" {
			c.Status, c.Detail = "missing-endpoint", "External HTTP agent endpoint is empty"
			c.Available = false
			return c
		}
		c.Status = "ready"
		c.RequiresProject = false
		return c
	default:
		c.Status, c.Detail = "unsupported-protocol", "Unknown external agent protocol"
		c.Available = false
		return c
	}
}
