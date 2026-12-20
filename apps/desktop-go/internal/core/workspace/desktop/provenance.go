package desktop

import (
	"context"
	"slices"
	"strings"
)

// RootKind values carried inside CallProvenance.
const (
	ProvenanceUserChat    = "user_chat"
	ProvenanceBotManual   = "bot_manual"
	ProvenanceBotSchedule = "bot_schedule"
	ProvenanceBotExternal = "bot_external"
)

type provenanceKey struct{}

// CallProvenance is an unforgeable context-carried token (private context key)
// that tracks delegation root, monotonic call depth, taint propagation,
// monotonic project allowlists, and M2 pre-write worktree hooks.
type CallProvenance struct {
	RootKind          string
	BotID             string
	BotName           string
	RunID             string
	NodeID            string
	Depth             int
	Tainted           bool
	AllowedProjectIDs []string
	ScratchDir        string

	// Dynamic hooks injected by the Bot runner runtime; never populated from model arguments.
	WorktreeFor      func(projectID string) string
	ActiveWorktrees  func() []string
	EnsureWriteScope func(ctx context.Context, toolName, projectID, targetPath string) (worktreePath string, err error)
	PauseParent      func() func()
	TouchParent      func()
	AcquireLease     func(kind, resourceID string, meta map[string]any)
	ReleaseLease     func(kind, resourceID string)
	RecordDelegation func(taskID, convID, tabID, projectID, driver, status string)
}

// ProvenanceFrom extracts the active CallProvenance from ctx if present.
func ProvenanceFrom(ctx context.Context) (CallProvenance, bool) {
	if ctx == nil {
		return CallProvenance{}, false
	}
	p, ok := ctx.Value(provenanceKey{}).(CallProvenance)
	if !ok {
		return CallProvenance{}, false
	}
	p.AllowedProjectIDs = slices.Clone(p.AllowedProjectIDs)
	return p, true
}

// WithRootProvenance attaches an initial provenance token onto ctx. If ctx already
// carries a provenance token, security invariants (depth >= prev.Depth+1, one-way
// taint propagation, and non-widening AllowedProjectIDs) are strictly enforced.
func WithRootProvenance(ctx context.Context, p CallProvenance) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if p.RootKind == "" {
		p.RootKind = ProvenanceUserChat
	}
	p.AllowedProjectIDs = normalizeUniqueIDs(p.AllowedProjectIDs)
	if prev, ok := ProvenanceFrom(ctx); ok {
		return deriveFrom(ctx, prev, p.AllowedProjectIDs, p.Tainted, false)
	}
	return context.WithValue(ctx, provenanceKey{}, p)
}

// DeriveChildProvenance creates a child context for delegated sub-sessions/tasks:
// Depth monotonically increments, Tainted propagates one-way, AllowedProjectIDs
// can only narrow, and parent-run pause/lease hooks are detached so child turns
// cannot impersonate or control parent Bot steps.
func DeriveChildProvenance(ctx context.Context, narrowedProjectIDs []string, tainted bool) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	prev, ok := ProvenanceFrom(ctx)
	if !ok {
		prev = CallProvenance{
			RootKind: ProvenanceUserChat,
			Depth:    0,
		}
	}
	return deriveFrom(ctx, prev, normalizeUniqueIDs(narrowedProjectIDs), tainted, true)
}

func deriveFrom(ctx context.Context, prev CallProvenance, reqProjects []string, tainted bool, clearHooks bool) context.Context {
	next := prev
	next.Depth = prev.Depth + 1
	next.Tainted = prev.Tainted || tainted
	next.AllowedProjectIDs = narrowProjectIDs(prev.AllowedProjectIDs, reqProjects)
	if clearHooks {
		next.ScratchDir = ""
		next.PauseParent = nil
		next.TouchParent = nil
		next.AcquireLease = nil
		next.ReleaseLease = nil
		next.RecordDelegation = nil
	}
	return context.WithValue(ctx, provenanceKey{}, next)
}

// AllowsProject reports whether projectID is allowed under p.
// A nil AllowedProjectIDs imposes no explicit project restriction; a non-nil
// empty slice denies all projects (including an empty projectID).
func (p CallProvenance) AllowsProject(projectID string) bool {
	if p.AllowedProjectIDs == nil {
		return true
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return false
	}
	return slices.Contains(p.AllowedProjectIDs, projectID)
}

func normalizeUniqueIDs(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []string{}
	}
	return out
}

func narrowProjectIDs(parent, child []string) []string {
	if parent == nil {
		return slices.Clone(child)
	}
	if child == nil {
		return slices.Clone(parent)
	}
	if len(parent) == 0 || len(child) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(child))
	for _, id := range child {
		if slices.Contains(parent, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	// If child requested disjoint projects, return a non-nil empty sentinel slice so
	// subsequent AllowsProject checks deny everything instead of becoming unbounded.
	if len(out) == 0 {
		return []string{}
	}
	return out
}
