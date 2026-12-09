// Package customagents manages user- and plugin-defined workbench agents,
// including persona prompts, model routing, tool/knowledge scopes, and multi-agent squads.
package customagents

import (
	"regexp"
	"strings"
	"time"
)

const (
	// MaxAgents caps stored user agents to keep config payloads bounded.
	MaxAgents = 200
	// MaxSystemPromptLen caps the persona system prompt length.
	MaxSystemPromptLen = 32 * 1024
	// MemoryPolicyShared reuses the global workbench memory store.
	MemoryPolicyShared = "shared"
	// MemoryPolicyIsolated isolates memory reads/writes under the agent's namespace.
	MemoryPolicyIsolated = "isolated"
	// MemoryPolicyReadOnly allows reading memory without writing new facts.
	MemoryPolicyReadOnly = "readonly"
	// MemoryPolicyNone disables memory injection for the agent.
	MemoryPolicyNone = "none"
	// OutputStyleConcise prefers short direct responses.
	OutputStyleConcise = "concise"
	// OutputStyleBalanced keeps default response verbosity.
	OutputStyleBalanced = "balanced"
	// OutputStyleDetailed encourages step-by-step explanations.
	OutputStyleDetailed = "detailed"
)

var validIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ModelRoute defines primary and fallback model targets for an agent.
type ModelRoute struct {
	ProviderID      string  `json:"providerId"`
	ModelID         string  `json:"modelId"`
	Temperature     float64 `json:"temperature"`
	MaxTokens       int     `json:"maxTokens,omitempty"`
	FallbackChainID string  `json:"fallbackChainId,omitempty"`
}

// ToolScope defines which MCP servers, skills, and knowledge bases an agent can access.
type ToolScope struct {
	MCPServerIDs []string `json:"mcpServerIds,omitempty"`
	SkillIDs     []string `json:"skillIds,omitempty"`
	KBCollection string   `json:"kbCollection,omitempty"`
	MemoryPolicy string   `json:"memoryPolicy"`
}

// AppearanceLink binds an agent to a visual character pack and workbench preset.
type AppearanceLink struct {
	CharacterPackID string `json:"characterPackId,omitempty"`
	PresetID        string `json:"presetId,omitempty"`
	BadgeColor      string `json:"badgeColor,omitempty"`
}

// SquadMember references a sub-agent when an orchestrator delegates work.
type SquadMember struct {
	AgentID string `json:"agentId"`
	Role    string `json:"role"`
}

// CustomAgent represents a user-authored or plugin-contributed workbench agent.
type CustomAgent struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Description   string         `json:"description,omitempty"`
	Avatar        string         `json:"avatar,omitempty"`
	Source        string         `json:"source"` // "user" | "plugin:<id>"
	Enabled       bool           `json:"enabled"`
	SystemPrompt  string         `json:"systemPrompt"`
	OutputStyle   string         `json:"outputStyle"`
	Variables     []string       `json:"variables,omitempty"`
	Model         ModelRoute     `json:"model"`
	Tools         ToolScope      `json:"tools"`
	Appearance    AppearanceLink `json:"appearance"`
	Squad         []SquadMember  `json:"squad,omitempty"`
	TriggerPrefix string         `json:"triggerPrefix,omitempty"`
	UpdatedAt     int64          `json:"updatedAt"`
}

// RenderPromptInput passes variable bindings for previewing/rendering an agent prompt.
type RenderPromptInput struct {
	ID        string            `json:"id"`
	Variables map[string]string `json:"variables,omitempty"`
}

// NormalizeID lowercases and checks an agent ID. Returns "" if invalid.
func NormalizeID(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if !validIDPattern.MatchString(id) {
		return ""
	}
	return id
}

// Sanitize clamps and fills defaults on a CustomAgent. Returns false if invalid.
func Sanitize(a *CustomAgent) bool {
	if a == nil {
		return false
	}
	id := NormalizeID(a.ID)
	if id == "" {
		return false
	}
	a.ID = id
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		a.Name = id
	}
	a.Description = strings.TrimSpace(a.Description)
	a.Avatar = strings.TrimSpace(a.Avatar)
	if a.Source == "" {
		a.Source = "user"
	}
	if len(a.SystemPrompt) > MaxSystemPromptLen {
		a.SystemPrompt = a.SystemPrompt[:MaxSystemPromptLen]
	}
	switch a.OutputStyle {
	case OutputStyleConcise, OutputStyleBalanced, OutputStyleDetailed:
	default:
		a.OutputStyle = OutputStyleBalanced
	}
	if a.Model.Temperature < 0 {
		a.Model.Temperature = 0
	}
	if a.Model.Temperature > 2 {
		a.Model.Temperature = 2
	}
	if a.Model.MaxTokens < 0 {
		a.Model.MaxTokens = 0
	}
	switch a.Tools.MemoryPolicy {
	case MemoryPolicyShared, MemoryPolicyIsolated, MemoryPolicyReadOnly, MemoryPolicyNone:
	default:
		a.Tools.MemoryPolicy = MemoryPolicyShared
	}
	a.Tools.MCPServerIDs = dedupeTrimmed(a.Tools.MCPServerIDs)
	a.Tools.SkillIDs = dedupeTrimmed(a.Tools.SkillIDs)
	a.Variables = dedupeTrimmed(a.Variables)
	a.TriggerPrefix = strings.TrimSpace(a.TriggerPrefix)

	if len(a.Squad) > 0 {
		cleanSquad := make([]SquadMember, 0, len(a.Squad))
		for _, m := range a.Squad {
			mid := NormalizeID(m.AgentID)
			if mid == "" || mid == id {
				continue
			}
			role := strings.TrimSpace(m.Role)
			if role == "" {
				role = mid
			}
			cleanSquad = append(cleanSquad, SquadMember{AgentID: mid, Role: role})
		}
		a.Squad = cleanSquad
	}

	if a.UpdatedAt <= 0 {
		a.UpdatedAt = time.Now().UnixMilli()
	}
	return true
}

func dedupeTrimmed(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// DefaultTemplates returns built-in starter templates for Workbench Studio.
func DefaultTemplates() []CustomAgent {
	return []CustomAgent{
		{
			ID:           "architect",
			Name:         "Systems Architect",
			Description:  "Reviews module boundaries, API contracts, and migration trade-offs.",
			Avatar:       "architect",
			Source:       "user",
			Enabled:      true,
			SystemPrompt: "You are a senior systems architect working in {{workspace}}. Propose minimal, well-layered designs with explicit invariants and failure modes.",
			OutputStyle:  OutputStyleDetailed,
			Variables:    []string{"workspace", "language"},
			Model: ModelRoute{
				Temperature: 0.3,
			},
			Tools: ToolScope{
				MemoryPolicy: MemoryPolicyShared,
			},
			TriggerPrefix: "@arch",
		},
		{
			ID:           "researcher",
			Name:         "Deep Researcher",
			Description:  "Synthesizes citations, primary sources, and contrasting hypotheses.",
			Avatar:       "researcher",
			Source:       "user",
			Enabled:      true,
			SystemPrompt: "You are a thorough technical researcher studying {{topic}}. Separate verified facts from inferences and cite exact sources.",
			OutputStyle:  OutputStyleBalanced,
			Variables:    []string{"topic"},
			Model: ModelRoute{
				Temperature: 0.4,
			},
			Tools: ToolScope{
				MemoryPolicy: MemoryPolicyReadOnly,
			},
			TriggerPrefix: "@research",
		},
		{
			ID:           "writer",
			Name:         "Technical Writer",
			Description:  "Drafts crisp documentation, changelogs, and user-facing release notes.",
			Avatar:       "writer",
			Source:       "user",
			Enabled:      true,
			SystemPrompt: "You are a technical editor writing for {{audience}}. Keep sentences concise, active, and verified against observed behavior.",
			OutputStyle:  OutputStyleConcise,
			Variables:    []string{"audience"},
			Model: ModelRoute{
				Temperature: 0.5,
			},
			Tools: ToolScope{
				MemoryPolicy: MemoryPolicyNone,
			},
			TriggerPrefix: "@write",
		},
	}
}
