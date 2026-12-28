package extrt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/acprt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

var errExtNoProject = errors.New("external agent requires an existing selected project; no implicit home-directory access")

type registeredEntry struct {
	fp      string
	release func()
}

// Registrar keeps managed mainchat factories aligned with enabled external drivers.
type Registrar struct {
	mu         sync.Mutex
	registry   *mainchat.Registry
	cwd        func(convID string) (string, error)
	checkCwd   CheckWorkspaceFn
	launch     func(id, prompt, cwd string) (extagents.LaunchSpec, error)
	userData   string
	imageStore *cli.MessageImageStore
	active     map[string]registeredEntry
}

// SetImageStore configures the image store used by external ACP runtimes.
func (reg *Registrar) SetImageStore(store *cli.MessageImageStore) {
	if reg == nil {
		return
	}
	reg.mu.Lock()
	reg.imageStore = store
	reg.mu.Unlock()
}

// NewRegistrar binds external drivers into a managed registry.
// Base config directory for ACP external agents is <userData>/ext-agents/<driverId> (created lazily on use).
func NewRegistrar(
	r *mainchat.Registry,
	userData string,
	cwd func(string) (string, error),
	check CheckWorkspaceFn,
	launch func(string, string, string) (extagents.LaunchSpec, error),
) *Registrar {
	base := strings.TrimSpace(userData)
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			base = filepath.Join(home, ".nomi-ext-data")
		} else {
			base = os.TempDir()
		}
	}
	return &Registrar{
		registry: r,
		cwd:      cwd,
		checkCwd: check,
		launch:   launch,
		userData: base,
		active:   map[string]registeredEntry{},
	}
}

func driverFingerprint(d extagents.ExternalAgentDriver) string {
	raw, _ := json.Marshal(struct {
		Protocol      string
		Command       string
		Args          []string
		Endpoint      string
		Headers       map[string]string
		Env           map[string]string
		AllowLoopback bool
		TimeoutMs     int
		Source        string
	}{
		Protocol:      d.Protocol,
		Command:       d.Command,
		Args:          d.Args,
		Endpoint:      d.Endpoint,
		Headers:       d.Headers,
		Env:           d.Env,
		AllowLoopback: d.AllowLoopback,
		TimeoutMs:     d.TimeoutMs,
		Source:        d.Source,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Sync reconciles registered external backends with the current enabled driver set,
// skipping unchanged drivers and tearing down replaced or removed factories outside registry locks.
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
	for backend, prev := range reg.active {
		if _, ok := wanted[backend]; !ok {
			reg.registry.Unregister(backend)
			if prev.release != nil {
				prev.release()
			}
			delete(reg.active, backend)
		}
	}
	for backend, d := range wanted {
		fp := driverFingerprint(d)
		if prev, ok := reg.active[backend]; ok {
			if prev.fp == fp {
				continue
			}
			reg.registry.Unregister(backend)
			if prev.release != nil {
				prev.release()
			}
			delete(reg.active, backend)
		}
		if entry, ok := reg.registerLocked(backend, d, fp); ok {
			reg.active[backend] = entry
		}
	}
}

func (reg *Registrar) registerLocked(backend string, d extagents.ExternalAgentDriver, fp string) (registeredEntry, bool) {
	switch d.Protocol {
	case extagents.ProtocolACP:
		return reg.registerACP(backend, d, fp)
	case extagents.ProtocolExec, extagents.ProtocolHTTPOpenAI, extagents.ProtocolHTTPSSE, extagents.ProtocolStreamJSON:
		f := NewFactory(d, reg.cwd, reg.checkCwd, reg.launch)
		reg.registry.RegisterOwned(backend, f.Target, func(string) {})
		return registeredEntry{fp: fp}, true
	default:
		return registeredEntry{}, false
	}
}

func (reg *Registrar) registerACP(backend string, d extagents.ExternalAgentDriver, fp string) (registeredEntry, bool) {
	exe := AbsExecutable(d.Command)
	if exe == "" {
		return registeredEntry{}, false
	}
	cfgDir := filepath.Join(reg.userData, "ext-agents", d.ID)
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
		// Lazy creation only when an ACP session is actually started.
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			return acprt.Config{}, err
		}
		env := extagents.ScrubEnvMap(d.Env)
		reg.mu.Lock()
		baseStore := reg.imageStore
		reg.mu.Unlock()
		var imgStore *cli.MessageImageStore
		if baseStore != nil {
			s := *baseStore
			s.Cwd = cwd
			imgStore = &s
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
			ImageStore:     imgStore,
		}, nil
	})
	reg.registry.RegisterStaged(backend, factory.Target, factory.Release, factory.Begin, factory.KeepWarm)
	return registeredEntry{fp: fp, release: factory.ReleaseAll}, true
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
		Degraded:        []string{i18n.T("electron.common.ext-agent-contributed-by", d.Source)},
	}
	if c.Detail == "" {
		c.Detail = d.Name
	}
	switch d.Protocol {
	case extagents.ProtocolACP, extagents.ProtocolExec, extagents.ProtocolStreamJSON:
		if !hasProject {
			c.Status, c.Detail = "no-project", i18n.T("electron.common.ext-agent-attach-project")
			return c
		}
		if AbsExecutable(d.Command) == "" {
			c.Status, c.Detail = "missing-executable", i18n.T("electron.common.ext-agent-missing-executable")
			c.Available = false
			return c
		}
		c.Status = "ready"
		return c
	case extagents.ProtocolHTTPOpenAI, extagents.ProtocolHTTPSSE:
		if strings.TrimSpace(d.Endpoint) == "" {
			c.Status, c.Detail = "missing-endpoint", i18n.T("electron.common.ext-agent-missing-endpoint")
			c.Available = false
			return c
		}
		c.Status = "ready"
		c.RequiresProject = false
		return c
	default:
		c.Status, c.Detail = "unsupported-protocol", i18n.T("electron.common.ext-agent-unsupported-protocol")
		c.Available = false
		return c
	}
}
