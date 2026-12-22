package extagents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
)

var (
	// ErrInvalidDriver is returned when driver fields violate schema invariants.
	ErrInvalidDriver = errors.New("extagents: invalid driver definition")
	// ErrNotFound is returned when the requested driver does not exist.
	ErrNotFound = errors.New("extagents: driver not found")
	// ErrPluginManaged prevents direct user deletion of plugin-contributed drivers.
	ErrPluginManaged = errors.New("extagents: plugin-managed driver cannot be deleted directly")
	// ErrTooManyDrivers is returned when user-defined driver storage hits MaxDrivers.
	ErrTooManyDrivers = errors.New("extagents: driver limit reached")
	// ErrLoopbackBlocked is returned when probing/calling a loopback endpoint without AllowLoopback.
	ErrLoopbackBlocked = errors.New("extagents: loopback endpoint blocked by driver policy")
)

type persistedDrivers struct {
	Drivers []ExternalAgentDriver `json:"drivers"`
}

// Service manages user- and plugin-contributed external agent drivers.
type Service struct {
	mu            sync.RWMutex
	filePath      string
	userDrivers   map[string]ExternalAgentDriver
	pluginDrivers map[string]ExternalAgentDriver
	onChange      func([]ExternalAgentDriver)
}

// New initializes a Service backed by filepath.Join(userData, "ext-agents.json").
func New(userData string, onChange func([]ExternalAgentDriver)) *Service {
	s := &Service{
		filePath:      filepath.Join(userData, "ext-agents.json"),
		userDrivers:   make(map[string]ExternalAgentDriver),
		pluginDrivers: make(map[string]ExternalAgentDriver),
		onChange:      onChange,
	}
	s.load()
	return s
}

func (s *Service) load() {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return
	}
	var store persistedDrivers
	if err := json.Unmarshal(raw, &store); err != nil {
		return
	}
	for i := range store.Drivers {
		d := store.Drivers[i]
		d.Source = "user"
		if Sanitize(&d) {
			s.userDrivers[d.ID] = d
		}
	}
}

func (s *Service) persistLocked() error {
	list := make([]ExternalAgentDriver, 0, len(s.userDrivers))
	for _, d := range s.userDrivers {
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	data, err := json.MarshalIndent(persistedDrivers{Drivers: list}, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.filePath, data)
}

func cloneDriver(d ExternalAgentDriver) ExternalAgentDriver {
	out := d
	if len(d.Args) > 0 {
		out.Args = append([]string(nil), d.Args...)
	}
	if len(d.Headers) > 0 {
		out.Headers = make(map[string]string, len(d.Headers))
		for k, v := range d.Headers {
			out.Headers[k] = v
		}
	}
	if len(d.Env) > 0 {
		out.Env = make(map[string]string, len(d.Env))
		for k, v := range d.Env {
			out.Env[k] = v
		}
	}
	return out
}

func (s *Service) snapshotLocked() []ExternalAgentDriver {
	merged := make(map[string]ExternalAgentDriver, len(s.pluginDrivers)+len(s.userDrivers))
	for id, d := range s.pluginDrivers {
		merged[id] = cloneDriver(d)
	}
	for id, d := range s.userDrivers {
		merged[id] = cloneDriver(d)
	}
	out := make([]ExternalAgentDriver, 0, len(merged))
	for _, d := range merged {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// List returns all active external agent drivers.
func (s *Service) List() []ExternalAgentDriver {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

// Get returns a single driver by ID.
func (s *Service) Get(id string) (ExternalAgentDriver, bool) {
	norm := NormalizeID(id)
	if norm == "" {
		return ExternalAgentDriver{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if d, ok := s.userDrivers[norm]; ok {
		return cloneDriver(d), true
	}
	if d, ok := s.pluginDrivers[norm]; ok {
		return cloneDriver(d), true
	}
	return ExternalAgentDriver{}, false
}

// Save creates or updates a user-managed external driver.
func (s *Service) Save(input ExternalAgentDriver) (ExternalAgentDriver, error) {
	input.Source = "user"
	input.UpdatedAt = time.Now().UnixMilli()
	if !Sanitize(&input) {
		return ExternalAgentDriver{}, ErrInvalidDriver
	}

	s.mu.Lock()
	if _, exists := s.userDrivers[input.ID]; !exists && len(s.userDrivers) >= MaxDrivers {
		s.mu.Unlock()
		return ExternalAgentDriver{}, ErrTooManyDrivers
	}
	s.userDrivers[input.ID] = cloneDriver(input)
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return ExternalAgentDriver{}, err
	}
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()

	if cb != nil {
		cb(snap)
	}
	return cloneDriver(input), nil
}

// Delete removes a user-managed external driver.
func (s *Service) Delete(id string) error {
	norm := NormalizeID(id)
	if norm == "" {
		return ErrInvalidDriver
	}

	s.mu.Lock()
	if _, exists := s.userDrivers[norm]; !exists {
		_, inPlugins := s.pluginDrivers[norm]
		s.mu.Unlock()
		if inPlugins {
			return ErrPluginManaged
		}
		return ErrNotFound
	}
	delete(s.userDrivers, norm)
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()

	if cb != nil {
		cb(snap)
	}
	return nil
}

// SetPluginDrivers replaces the set of plugin-contributed external drivers.
func (s *Service) SetPluginDrivers(drivers []ExternalAgentDriver) {
	s.mu.Lock()
	next := make(map[string]ExternalAgentDriver, len(drivers))
	for i := range drivers {
		d := drivers[i]
		if !strings.HasPrefix(d.Source, "plugin:") {
			d.Source = "plugin:unknown"
		}
		if Sanitize(&d) {
			next[d.ID] = d
		}
	}
	s.pluginDrivers = next
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()

	if cb != nil {
		cb(snap)
	}
}

const maxPromptArgBytes = 32 * 1024

// BuildLaunchSpec safely expands {{cwd}} (and {{prompt}} only after a `--` separator
// within length bounds) without shell interpolation, injects login-shell PATH, and strips secrets.
func (s *Service) BuildLaunchSpec(id, prompt, cwd string) (LaunchSpec, error) {
	d, ok := s.Get(id)
	if !ok {
		return LaunchSpec{}, ErrNotFound
	}
	if IsHTTPProtocol(d.Protocol) {
		return LaunchSpec{}, ErrInvalidDriver
	}
	// Windows 下拒绝直接执行 .bat/.cmd 批处理，防止经 cmd.exe 二次解析注入
	if runtime.GOOS == "windows" {
		lowerCmd := strings.ToLower(strings.TrimSpace(d.Command))
		if strings.HasSuffix(lowerCmd, ".bat") || strings.HasSuffix(lowerCmd, ".cmd") {
			return LaunchSpec{}, fmt.Errorf("%w: batch files (.bat/.cmd) are not allowed", ErrInvalidDriver)
		}
	}
	usesPromptPlaceholder := false
	seenDoubleDash := false
	args := make([]string, len(d.Args))
	for i, arg := range d.Args {
		if arg == "--" {
			seenDoubleDash = true
		}
		if strings.Contains(arg, "{{prompt}}") {
			if !seenDoubleDash {
				return LaunchSpec{}, fmt.Errorf("%w: {{prompt}} argument placeholder must appear after '--'", ErrInvalidDriver)
			}
			if len(prompt) > maxPromptArgBytes {
				return LaunchSpec{}, fmt.Errorf("%w: prompt exceeds %d byte arg limit", ErrInvalidDriver, maxPromptArgBytes)
			}
			usesPromptPlaceholder = true
		}
		replaced := strings.ReplaceAll(arg, "{{prompt}}", prompt)
		replaced = strings.ReplaceAll(replaced, "{{cwd}}", cwd)
		args[i] = replaced
	}
	baseEnvObj := cli.WithCliPath(usage.ProcessEnv())
	if scrubbed, _ := cli.ScrubSecretEnv(baseEnvObj, nil); scrubbed != nil {
		baseEnvObj = scrubbed
	}
	baseEnv := filterSecretHostEnv(usage.EnvSlice(baseEnvObj))
	resolvedCmd := cli.ResolveExecutable(d.Command, baseEnvObj, "")
	if resolvedCmd == "" {
		resolvedCmd = d.Command
	}
	return LaunchSpec{
		Command:  resolvedCmd,
		Args:     args,
		Env:      mergeDriverEnv(baseEnv, d.Env),
		UseStdin: !usesPromptPlaceholder,
	}, nil
}

func filterSecretHostEnv(base []string) []string {
	out := make([]string, 0, len(base))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if !ok || isSecretEnvKey(k) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func mergeDriverEnv(base []string, extra map[string]string) []string {
	out := make([]string, 0, len(base)+len(extra))
	out = append(out, base...)
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" || strings.Contains(trimmed, "=") || isSecretEnvKey(trimmed) {
			continue
		}
		out = append(out, trimmed+"="+extra[k])
	}
	return out
}

// ScrubEnvMap returns a copy of extra with blank keys, invalid keys containing '=',
// and secret-like keys removed, matching BuildLaunchSpec's environment policy.
func ScrubEnvMap(extra map[string]string) map[string]string {
	out := make(map[string]string, len(extra))
	for k, v := range extra {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" || strings.Contains(trimmed, "=") || isSecretEnvKey(trimmed) {
			continue
		}
		out[trimmed] = v
	}
	return out
}

func isSecretEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	secretTokens := []string{"_KEY", "_TOKEN", "_SECRET", "_PASSWORD", "_CREDENTIAL", "API_KEY", "AUTH_TOKEN"}
	for _, tok := range secretTokens {
		if strings.Contains(upper, tok) {
			return true
		}
	}
	return false
}
