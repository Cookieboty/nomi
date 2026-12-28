package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

const cliSharingFileName = "cli-sharing.json"

// CliSharingConfig stores per-plugin opt-out lists controlling which Coding CLI agents
// receive a plugin's MCP servers, skills, slash commands, roles, and sandboxed tools.
type CliSharingConfig struct {
	GlobalEnabled    bool                `json:"globalEnabled"`
	DisabledByPlugin map[string][]string `json:"disabledByPlugin"`
}

func (s *Service) cliSharingPath() string {
	return filepath.Join(s.root, cliSharingFileName)
}

func (s *Service) loadCliSharingLocked() CliSharingConfig {
	if s.cliSharingLoaded {
		return cloneCliSharing(s.cliSharing)
	}
	s.cliSharingLoaded = true
	cfg := CliSharingConfig{
		GlobalEnabled:    true,
		DisabledByPlugin: map[string][]string{},
	}
	if raw, err := os.ReadFile(s.cliSharingPath()); err == nil {
		var disk CliSharingConfig
		if json.Unmarshal(raw, &disk) == nil {
			cfg.GlobalEnabled = disk.GlobalEnabled
			if disk.DisabledByPlugin != nil {
				cfg.DisabledByPlugin = disk.DisabledByPlugin
			}
			// Treat legacy empty file lacking globalEnabled key as enabled.
			if !strings.Contains(string(raw), `"globalEnabled"`) {
				cfg.GlobalEnabled = true
			}
		}
	}
	s.cliSharing = cfg
	return cloneCliSharing(cfg)
}

func cloneCliSharing(c CliSharingConfig) CliSharingConfig {
	out := CliSharingConfig{
		GlobalEnabled:    c.GlobalEnabled,
		DisabledByPlugin: make(map[string][]string, len(c.DisabledByPlugin)),
	}
	for k, v := range c.DisabledByPlugin {
		if len(v) == 0 {
			continue
		}
		out.DisabledByPlugin[k] = append([]string(nil), v...)
	}
	return out
}

func (s *Service) saveCliSharingLocked(cfg CliSharingConfig) error {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.cliSharingPath(), append(b, '\n'))
}

// GetCliSharing returns a snapshot of the CLI plugin sharing configuration.
func (s *Service) GetCliSharing() CliSharingConfig {
	if s == nil {
		return CliSharingConfig{GlobalEnabled: true, DisabledByPlugin: map[string][]string{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadCliSharingLocked()
}

// SetGlobalCliSharing toggles sharing plugin capabilities across all Coding CLIs globally.
func (s *Service) SetGlobalCliSharing(enabled bool) (CliSharingConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.loadCliSharingLocked()
	cfg.GlobalEnabled = enabled
	if err := s.saveCliSharingLocked(cfg); err != nil {
		return CliSharingConfig{}, err
	}
	s.cliSharing = cfg
	return cloneCliSharing(cfg), nil
}

// SetPluginCliEnabled enables or disables sharing one plugin's capabilities with one CLI agent.
func (s *Service) SetPluginCliEnabled(pluginID, cliID string, enabled bool) (CliSharingConfig, error) {
	pid := strings.TrimSpace(pluginID)
	cid := strings.ToLower(strings.TrimSpace(cliID))
	if !IsValidID(pid) || cid == "" {
		return CliSharingConfig{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.loadCliSharingLocked()
	list := append([]string(nil), cfg.DisabledByPlugin[pid]...)
	if enabled {
		list = slices.DeleteFunc(list, func(x string) bool { return x == cid })
	} else if !slices.Contains(list, cid) {
		list = append(list, cid)
		sort.Strings(list)
	}
	if len(list) == 0 {
		delete(cfg.DisabledByPlugin, pid)
	} else {
		cfg.DisabledByPlugin[pid] = list
	}
	if err := s.saveCliSharingLocked(cfg); err != nil {
		return CliSharingConfig{}, err
	}
	s.cliSharing = cfg
	return cloneCliSharing(cfg), nil
}

// IsSharedWithCli reports whether capabilities from pluginID should be exposed to cliID.
func (s *Service) IsSharedWithCli(pluginID, cliID string) bool {
	if s == nil {
		return false
	}
	pid := strings.TrimSpace(pluginID)
	cid := strings.ToLower(strings.TrimSpace(cliID))
	if pid == "" || cid == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.loadCliSharingLocked()
	if !cfg.GlobalEnabled {
		return false
	}
	return !slices.Contains(cfg.DisabledByPlugin[pid], cid)
}
