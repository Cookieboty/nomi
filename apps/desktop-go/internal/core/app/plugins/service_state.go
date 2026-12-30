package plugins

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
)

// Grant persists user-confirmed permission grants for a plugin (grant ∩ declared).
func (s *Service) Grant(id string, permissions []string) (InstalledPlugin, error) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrNotFound
	}
	p := s.plugins[id]
	if p.RequiresMarketplaceInstall {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrMarketplaceRequired
	}
	if p.Error != "" {
		s.mu.Unlock()
		return InstalledPlugin{}, fmt.Errorf("%w: %s", ErrInvalid, p.Error)
	}
	prevEntry := entry
	prevPlug := p
	granted := intersectPermissions(permissions, p.Manifest.Permissions)
	entry.GrantedPermissions = granted
	entry.GrantedAt = time.Now().UnixMilli()
	s.entries[id] = entry
	p.GrantedPermissions = granted
	p.GrantedAt = entry.GrantedAt
	s.plugins[id] = p
	if err := s.persistLocked(); err != nil {
		s.entries[id] = prevEntry
		s.plugins[id] = prevPlug
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	s.mu.Unlock()
	s.emitList()
	return cloneInstalled(p), nil
}

func (s *Service) SetEnabled(id string, enabled bool) (InstalledPlugin, error) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrNotFound
	}
	p := s.plugins[id]
	if enabled && p.RequiresMarketplaceInstall {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrMarketplaceRequired
	}
	if enabled && p.Error != "" {
		s.mu.Unlock()
		return InstalledPlugin{}, fmt.Errorf("%w: %s", ErrInvalid, p.Error)
	}
	if enabled && p.Tier != TierSafe && entry.GrantedAt <= 0 {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrPermissionRequired
	}
	prevEntry := entry
	prevPlug := p
	changedEnabled := enabled != entry.Enabled
	if changedEnabled {
		p.RuntimeRevision = uuid.NewString()
	}
	entry.Enabled = enabled
	if entry.Builtin {
		entry.BuiltinDisabled = !enabled
		entry.BuiltinChoice = &enabled
	}
	s.entries[id] = entry
	p.Enabled = enabled
	s.plugins[id] = p
	if err := s.persistLocked(); err != nil {
		s.entries[id] = prevEntry
		s.plugins[id] = prevPlug
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	if !enabled || changedEnabled {
		s.bridge.ClosePluginMounts(id)
	}
	s.mu.Unlock()
	if !enabled {
		s.cancelPluginPkce(id)
		s.clearPluginPresignTickets(id)
		_ = s.cleanupPluginManagedProviders(id, false)
	}
	s.emitList()
	return cloneInstalled(p), nil
}

func (s *Service) SetSettings(id string, settings map[string]any) (InstalledPlugin, error) {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return InstalledPlugin{}, ErrNotFound
	}
	prevEntry := entry
	p := s.plugins[id]
	prevPlug := p
	entry.Settings = cloneSettings(settings)
	s.entries[id] = entry
	p.Settings = cloneSettings(settings)
	s.plugins[id] = p
	if err := s.persistLocked(); err != nil {
		s.entries[id] = prevEntry
		s.plugins[id] = prevPlug
		s.mu.Unlock()
		return InstalledPlugin{}, err
	}
	s.mu.Unlock()
	s.emitList()
	return cloneInstalled(p), nil
}

// ClearPluginData clears all credentials, managed gateway providers, and KV data for a plugin.
// Errors are aggregated and returned so callers can surface failures and allow retry.
func (s *Service) ClearPluginData(id string) error {
	if s == nil {
		return nil
	}
	s.cancelPluginPkce(id)
	s.clearPluginPresignTickets(id)
	var errs []error
	if err := s.cleanupPluginManagedProviders(id, true); err != nil {
		errs = append(errs, err)
	}
	if s.secrets != nil {
		if err := s.secrets.ClearPlugin(id); err != nil {
			errs = append(errs, fmt.Errorf("clear secrets: %w", err))
		}
	}
	if s.kv != nil {
		if err := s.kv.ClearPlugin(id); err != nil {
			errs = append(errs, fmt.Errorf("clear kv: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) Uninstall(id string) error {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return ErrNotFound
	}
	if entry.Builtin {
		s.mu.Unlock()
		return fmt.Errorf("%w: builtin plugin cannot be uninstalled", ErrInvalid)
	}
	// 先停用并关闭挂载，避免卸载清理期间继续发起调用
	if entry.Enabled {
		entry.Enabled = false
		s.entries[id] = entry
		if p, exists := s.plugins[id]; exists {
			p.Enabled = false
			p.RuntimeRevision = uuid.NewString()
			s.plugins[id] = p
		}
		_ = s.persistLocked()
	}
	s.bridge.ClosePluginMounts(id)
	s.mu.Unlock()

	if err := s.ClearPluginData(id); err != nil {
		s.emitList()
		return err
	}

	s.mu.Lock()
	entry, ok = s.entries[id]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	delete(s.entries, id)
	if err := s.persistLocked(); err != nil {
		s.entries[id] = entry
		s.mu.Unlock()
		return err
	}
	s.uninstallGen[id]++
	delete(s.plugins, id)
	oldDir := ""
	if entry.DevPath == "" {
		oldDir = s.dirForEntry(entry)
	}
	s.mu.Unlock()
	s.emitList()
	if oldDir != "" {
		_ = os.RemoveAll(oldDir)
	}
	return nil
}

// RootDir returns the plugins service root directory (userData/plugins).
func (s *Service) RootDir() string { return s.root }

// ResolveRoot 返回已启用插件在磁盘上的根目录，供 plugin:// 资产网关校验与读取。
func (s *Service) ResolveRoot(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || !entry.Enabled || s.plugins[id].Error != "" || s.plugins[id].RequiresMarketplaceInstall || s.IsSafeMode() {
		return ""
	}
	return s.dirForEntry(entry)
}

func cloneSettings(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneInstalled(in InstalledPlugin) InstalledPlugin {
	out := in
	out.Settings = cloneSettings(in.Settings)
	if len(in.GrantedPermissions) > 0 {
		out.GrantedPermissions = append([]string(nil), in.GrantedPermissions...)
	}
	if len(in.ResolvedStyles) > 0 {
		out.ResolvedStyles = append([]PluginStyleAsset(nil), in.ResolvedStyles...)
	}
	if len(in.ResolvedUISlots) > 0 {
		out.ResolvedUISlots = append([]PluginUISlotAsset(nil), in.ResolvedUISlots...)
	}
	if len(in.ResolvedStudios) > 0 {
		out.ResolvedStudios = make([]PluginStudioAsset, len(in.ResolvedStudios))
		for i, st := range in.ResolvedStudios {
			cp := st
			if st.Title != nil {
				cp.Title = make(map[string]string, len(st.Title))
				for k, v := range st.Title {
					cp.Title[k] = v
				}
			}
			cp.FileExtensions = append([]string(nil), st.FileExtensions...)
			cp.Capabilities = append([]string(nil), st.Capabilities...)
			out.ResolvedStudios[i] = cp
		}
	}
	return out
}
