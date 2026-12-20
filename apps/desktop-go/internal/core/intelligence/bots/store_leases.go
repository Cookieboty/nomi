package bots

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// Canonical external resource kinds tracked in bot_resource_leases.
const (
	LeaseKindWebView         = "webview"
	LeaseKindWorktree        = "worktree"
	LeaseKindDelegatedTask   = "delegated_task"
	LeaseKindCliTab          = "cli_tab"
	LeaseKindComputerSession = "computer_session"
)

// ResourceLease tracks an external host resource acquired by a BotRun/Node so it
// can be deterministically reclaimed on cancellation, abort, timeout, or startup recovery.
type ResourceLease struct {
	LeaseID      string         `json:"leaseId"`
	RunID        string         `json:"runId"`
	NodeID       string         `json:"nodeId,omitempty"`
	ResourceKind string         `json:"resourceKind"`
	ResourceID   string         `json:"resourceId"`
	Meta         map[string]any `json:"meta,omitempty"`
	AcquiredAt   int64          `json:"acquiredAt"`
	ReleasedAt   *int64         `json:"releasedAt,omitempty"`
}

// AcquireResourceLease records or updates an active resource lease for a BotRun.
func (s *Store) AcquireResourceLease(runID, nodeID, kind, resourceID string, meta map[string]any) (ResourceLease, error) {
	if s == nil || s.db == nil {
		return ResourceLease{}, ErrValidation
	}
	runID = strings.TrimSpace(runID)
	kind = strings.TrimSpace(kind)
	resourceID = strings.TrimSpace(resourceID)
	if runID == "" || kind == "" || resourceID == "" {
		return ResourceLease{}, ErrValidation
	}
	metaBytes, err := json.Marshal(nonNilMap(meta))
	if err != nil {
		return ResourceLease{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var existingID string
	err = s.db.QueryRow(
		`SELECT lease_id FROM bot_resource_leases WHERE run_id=? AND resource_kind=? AND resource_id=? AND released_at IS NULL`,
		runID, kind, resourceID,
	).Scan(&existingID)
	if err == nil && existingID != "" {
		if _, uerr := s.db.Exec(`UPDATE bot_resource_leases SET node_id=?, meta_json=? WHERE lease_id=?`, nodeID, string(metaBytes), existingID); uerr != nil {
			return ResourceLease{}, uerr
		}
		return ResourceLease{
			LeaseID:      existingID,
			RunID:        runID,
			NodeID:       nodeID,
			ResourceKind: kind,
			ResourceID:   resourceID,
			Meta:         meta,
			AcquiredAt:   now,
		}, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ResourceLease{}, err
	}
	leaseID := uuid.NewString()
	_, err = s.db.Exec(
		`INSERT INTO bot_resource_leases(lease_id, run_id, node_id, resource_kind, resource_id, meta_json, acquired_at) VALUES(?,?,?,?,?,?,?)`,
		leaseID, runID, nodeID, kind, resourceID, string(metaBytes), now,
	)
	if err != nil {
		return ResourceLease{}, err
	}
	return ResourceLease{
		LeaseID:      leaseID,
		RunID:        runID,
		NodeID:       nodeID,
		ResourceKind: kind,
		ResourceID:   resourceID,
		Meta:         meta,
		AcquiredAt:   now,
	}, nil
}

// UpdateResourceLeaseMeta updates metadata (such as preserved=true on conflict_preserved worktrees)
// for an active lease without releasing it.
func (s *Store) UpdateResourceLeaseMeta(runID, kind, resourceID string, meta map[string]any) error {
	if s == nil || s.db == nil {
		return nil
	}
	metaBytes, err := json.Marshal(nonNilMap(meta))
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.Exec(
		`UPDATE bot_resource_leases SET meta_json=? WHERE run_id=? AND resource_kind=? AND resource_id=? AND released_at IS NULL`,
		string(metaBytes), runID, kind, resourceID,
	)
	return err
}

// ReleaseResourceLease marks an active lease as released.
func (s *Store) ReleaseResourceLease(runID, kind, resourceID string) error {
	if s == nil || s.db == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	_, err := s.db.Exec(
		`UPDATE bot_resource_leases SET released_at=? WHERE run_id=? AND resource_kind=? AND resource_id=? AND released_at IS NULL`,
		now, runID, kind, resourceID,
	)
	return err
}

// ListActiveResourceLeases returns all unreleased leases for runID (or all runs when runID == "").
func (s *Store) ListActiveResourceLeases(runID string) ([]ResourceLease, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(runID) == "" {
		rows, err = s.db.Query(
			`SELECT lease_id, run_id, node_id, resource_kind, resource_id, meta_json, acquired_at FROM bot_resource_leases WHERE released_at IS NULL ORDER BY acquired_at ASC`,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT lease_id, run_id, node_id, resource_kind, resource_id, meta_json, acquired_at FROM bot_resource_leases WHERE run_id=? AND released_at IS NULL ORDER BY acquired_at ASC`,
			runID,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResourceLease{}
	for rows.Next() {
		var item ResourceLease
		var metaJSON string
		if err := rows.Scan(&item.LeaseID, &item.RunID, &item.NodeID, &item.ResourceKind, &item.ResourceID, &metaJSON, &item.AcquiredAt); err != nil {
			return nil, err
		}
		if metaJSON != "" {
			_ = json.Unmarshal([]byte(metaJSON), &item.Meta)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// LeasePreserved reports whether a lease was intentionally preserved (e.g. a
// worktree kept on disk for manual resolution after conflict_preserved).
func LeasePreserved(l ResourceLease) bool {
	if l.Meta == nil {
		return false
	}
	preserved, _ := l.Meta["preserved"].(bool)
	return preserved
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// SetResourceLeaseReclaimer registers a host callback used to release external
// resources (delegated tasks, CLI tabs, worktrees, webviews) when runs finish or abort.
func (e *Engine) SetResourceLeaseReclaimer(fn func(ResourceLease) error) {
	if e == nil {
		return
	}
	e.dMu.Lock()
	e.d.ReclaimResourceLease = fn
	e.dMu.Unlock()
}

// SetResourceLeaseReclaimer registers the external resource reclaimer on the Service engine.
func (s *Service) SetResourceLeaseReclaimer(fn func(ResourceLease) error) {
	if s != nil && s.Engine != nil {
		s.Engine.SetResourceLeaseReclaimer(fn)
	}
}

func (e *Engine) resourceLeaseReclaimer() func(ResourceLease) error {
	e.dMu.RLock()
	fn := e.d.ReclaimResourceLease
	e.dMu.RUnlock()
	return fn
}

func isEphemeralLeaseKind(kind string) bool {
	return kind == LeaseKindComputerSession || kind == LeaseKindCliTab || kind == LeaseKindWebView
}

// reclaimEphemeralRunLeases releases only in-process ephemeral leases on graceful
// shutdown so on-disk worktrees and durable delegated tasks remain recoverable.
func (e *Engine) reclaimEphemeralRunLeases(runID string) {
	if e == nil || e.d.Store == nil || strings.TrimSpace(runID) == "" {
		return
	}
	leases, err := e.d.Store.ListActiveResourceLeases(runID)
	if err != nil || len(leases) == 0 {
		return
	}
	reclaim := e.resourceLeaseReclaimer()
	for _, lease := range leases {
		if !isEphemeralLeaseKind(lease.ResourceKind) {
			continue
		}
		if reclaim != nil {
			_ = reclaim(lease)
		}
		_ = e.d.Store.ReleaseResourceLease(lease.RunID, lease.ResourceKind, lease.ResourceID)
	}
}

// reclaimRunLeases releases all non-preserved active leases held by runID.
func (e *Engine) reclaimRunLeases(runID string, includePreserved bool) {
	if e == nil || e.d.Store == nil || strings.TrimSpace(runID) == "" {
		return
	}
	leases, err := e.d.Store.ListActiveResourceLeases(runID)
	if err != nil || len(leases) == 0 {
		return
	}
	reclaim := e.resourceLeaseReclaimer()
	for _, lease := range leases {
		if !includePreserved && LeasePreserved(lease) {
			continue
		}
		if reclaim != nil {
			_ = reclaim(lease)
		}
		_ = e.d.Store.ReleaseResourceLease(lease.RunID, lease.ResourceKind, lease.ResourceID)
	}
}

// reclaimOrphanedLeases releases leases belonging to terminal runs or orphaned
// non-running runs after restart (preserving waiting_approval, queued, recoverable
// running runs, and preserved leases).
func (e *Engine) reclaimOrphanedLeases() {
	if e == nil || e.d.Store == nil {
		return
	}
	leases, err := e.d.Store.ListActiveResourceLeases("")
	if err != nil || len(leases) == 0 {
		return
	}
	reclaim := e.resourceLeaseReclaimer()
	for _, lease := range leases {
		if LeasePreserved(lease) {
			continue
		}
		run, rerr := e.d.Store.GetRun(lease.RunID)
		if rerr == nil && (run.Status == RunWaitingApproval || run.Status == RunQueued) {
			continue
		}
		if rerr == nil && run.Status == RunRunning && !isEphemeralLeaseKind(lease.ResourceKind) {
			if bot, berr := e.d.Store.GetBot(run.BotID); berr == nil && bot.Enabled {
				continue
			}
		}
		if reclaim != nil {
			_ = reclaim(lease)
		}
		_ = e.d.Store.ReleaseResourceLease(lease.RunID, lease.ResourceKind, lease.ResourceID)
	}
}
