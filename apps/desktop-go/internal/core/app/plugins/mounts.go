package plugins

import (
	"fmt"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

type BridgeMount = pluginport.BridgeMount

// SetRequireRegisteredMount controls whether Dispatch requires a prior OpenMount registration.
func (r *BridgeRouter) SetRequireRegisteredMount(require bool) {
	if r == nil {
		return
	}
	r.requireRegisteredMount.Store(require)
}

// OpenMount registers or updates an active mount context for a plugin iframe.
func (r *BridgeRouter) OpenMount(m BridgeMount) error {
	if r == nil || r.svc == nil {
		return fmt.Errorf("%w: bridge router unavailable", ErrInvalid)
	}
	mountID := strings.TrimSpace(m.MountID)
	pluginID := strings.TrimSpace(m.PluginID)
	slot := strings.TrimSpace(m.Slot)
	slotID := strings.TrimSpace(m.SlotID)
	if mountID == "" || len(mountID) > maxBridgeMountIDLen {
		return fmt.Errorf("%w: invalid mountId", ErrInvalid)
	}
	if pluginID == "" || !IsValidID(pluginID) {
		return fmt.Errorf("%w: invalid pluginId", ErrInvalid)
	}
	if slot == "" || len(slot) > 64 || slotID == "" || len(slotID) > 128 {
		return fmt.Errorf("%w: invalid slot binding", ErrInvalid)
	}
	// Serialize registration with activation and mount invalidation (service -> mount).
	r.svc.mu.Lock()
	defer r.svc.mu.Unlock()
	if r.svc.IsSafeMode() {
		return fmt.Errorf("%w: bridge disabled while Safe Mode is active", ErrInvalid)
	}
	p, ok := r.svc.plugins[pluginID]
	if !ok {
		return ErrNotFound
	}
	if !p.Enabled || p.Error != "" {
		return fmt.Errorf("%w: plugin is disabled or has load errors", ErrInvalid)
	}

	if (r.svc.marketplaceOnly || m.RuntimeRevision != "") && m.RuntimeRevision != p.RuntimeRevision {
		return fmt.Errorf("%w: plugin runtime changed", ErrInvalid)
	}
	norm := BridgeMount{
		RuntimeRevision: p.RuntimeRevision,
		MountID:         mountID,
		PluginID:        pluginID,
		Slot:            slot,
		SlotID:          slotID,
		DocID:           strings.TrimSpace(m.DocID),
		ProjectID:       strings.TrimSpace(m.ProjectID),
		SessionID:       strings.TrimSpace(m.SessionID),
		StudioType:      strings.TrimSpace(m.StudioType),
		OpenedAt:        r.now().UnixMilli(),
	}

	r.mountMu.Lock()
	defer r.mountMu.Unlock()
	if r.mounts == nil {
		r.mounts = make(map[string]BridgeMount)
	}
	if existing, exists := r.mounts[mountID]; exists {
		if existing.PluginID != pluginID {
			return fmt.Errorf("%w: mountId belongs to another plugin", ErrInvalid)
		}
		if existing.OpenedAt > 0 {
			norm.OpenedAt = existing.OpenedAt
		}
	}
	r.mounts[mountID] = norm
	return nil
}

// CloseMount unregisters an active mount when its host iframe unmounts or navigates.
func (r *BridgeRouter) CloseMount(mountID string) {
	if r == nil {
		return
	}
	id := strings.TrimSpace(mountID)
	if id == "" {
		return
	}
	r.mountMu.Lock()
	delete(r.mounts, id)
	r.mountMu.Unlock()
}

// ClosePluginMounts removes all registered mounts owned by pluginID.
func (r *BridgeRouter) ClosePluginMounts(pluginID string) {
	if r == nil {
		return
	}
	pid := strings.TrimSpace(pluginID)
	if pid == "" {
		return
	}
	r.mountMu.Lock()
	for id, m := range r.mounts {
		if m.PluginID == pid {
			delete(r.mounts, id)
		}
	}
	r.mountMu.Unlock()
}

// CloseAllMounts clears all active mounts (e.g., when entering Safe Mode).
func (r *BridgeRouter) CloseAllMounts() {
	if r == nil {
		return
	}
	r.mountMu.Lock()
	clear(r.mounts)
	r.mountMu.Unlock()
}

func (r *BridgeRouter) resolveMount(mountID, pluginID, expectedRevision string) (*BridgeMount, bool, string) {
	r.mountMu.RLock()
	m, exists := r.mounts[mountID]
	r.mountMu.RUnlock()

	if exists {
		if m.PluginID != pluginID {
			return nil, false, "bridge mount does not belong to plugin"
		}
		if m.RuntimeRevision != "" && m.RuntimeRevision != expectedRevision {
			return nil, false, "bridge mount runtime revision expired"
		}
		cp := m
		return &cp, true, ""
	}
	if r.requireRegisteredMount.Load() {
		return nil, false, "bridge mount is not registered"
	}
	return nil, true, ""
}
