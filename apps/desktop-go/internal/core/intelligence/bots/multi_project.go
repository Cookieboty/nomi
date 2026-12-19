package bots

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// ProjectWorktreeTx tracks per-repo isolation, precheck, and landing status
// under a single unified Bot approval gate (bot.multi_project_review).
type ProjectWorktreeTx struct {
	ProjectID    string   `json:"projectId"`
	ProjectName  string   `json:"projectName,omitempty"`
	GitRoot      string   `json:"gitRoot,omitempty"`
	SourceCwd    string   `json:"sourceCwd,omitempty"`
	BaseBranch   string   `json:"baseBranch,omitempty"`
	BaseHead     string   `json:"baseHead,omitempty"`
	WorktreePath string   `json:"worktreePath,omitempty"`
	BranchName   string   `json:"branchName,omitempty"`
	Isolated     bool     `json:"isolated,omitempty"`
	ChangedFiles     []string `json:"changedFiles,omitempty"`
	ChangedFileCount int      `json:"changedFileCount,omitempty"`
	TestSummary      string   `json:"testSummary,omitempty"`
	ConflictMsg  string   `json:"conflictMsg,omitempty"`
	Status       string   `json:"status"` // isolated | prechecked | applied | conflict_preserved | aborted
}

// DelegatedSessionRef links a BotRun/Node to a visible Assistant conversation or coding CLI tab.
type DelegatedSessionRef struct {
	TaskID         string `json:"taskId"`
	ConversationID string `json:"conversationId,omitempty"`
	TabID          string `json:"tabId,omitempty"`
	ProjectID      string `json:"projectId,omitempty"`
	Driver         string `json:"driver,omitempty"` // nomi | claude | codex | gemini | builtin
	Status         string `json:"status,omitempty"`
}

// ProjectRunScopeContextKey carries optional resolved Bot project scope metadata
// from nodes_exec / nodes_agent to the bootstrap runner without changing function signatures.
type projectRunScopeKey struct{}

// ProjectRunScope holds project routing context for a Bot node invocation.
type ProjectRunScope struct {
	Projects []ProjectSummary
	Bound    bool
	Cwd      string
}

// WithProjectRunScope attaches resolved project scope metadata to ctx.
func WithProjectRunScope(ctx context.Context, scope ProjectRunScope) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, projectRunScopeKey{}, scope)
}

// ProjectRunScopeFrom extracts ProjectRunScope from ctx if present.
func ProjectRunScopeFrom(ctx context.Context) (ProjectRunScope, bool) {
	if ctx == nil {
		return ProjectRunScope{}, false
	}
	s, ok := ctx.Value(projectRunScopeKey{}).(ProjectRunScope)
	return s, ok
}

// ParseWorkProgress decodes persisted WorkProgress JSON safely for Run inspection.
func ParseWorkProgress(raw string) (WorkProgress, bool) {
	if strings.TrimSpace(raw) == "" {
		return WorkProgress{}, false
	}
	var wp WorkProgress
	if json.Unmarshal([]byte(raw), &wp) != nil {
		return WorkProgress{}, false
	}
	return wp, true
}

// AppendUniqueString adds v to slice if non-empty and not already present.
func AppendUniqueString(slice []string, v string) []string {
	v = strings.TrimSpace(v)
	if v == "" || slices.Contains(slice, v) {
		return slice
	}
	return append(slice, v)
}
