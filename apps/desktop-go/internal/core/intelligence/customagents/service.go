package customagents

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

var (
	// ErrInvalidAgent is returned when an agent fails ID or payload validation.
	ErrInvalidAgent = errors.New("customagents: invalid agent definition")
	// ErrNotFound is returned when the requested custom agent does not exist.
	ErrNotFound = errors.New("customagents: agent not found")
	// ErrPluginManaged is returned when attempting to delete a plugin-contributed agent.
	ErrPluginManaged = errors.New("customagents: plugin-managed agent cannot be deleted directly")
	// ErrTooManyAgents is returned when user-defined agent storage reaches MaxAgents.
	ErrTooManyAgents = errors.New("customagents: agent limit reached")
)

type persistedStore struct {
	Agents []CustomAgent `json:"agents"`
}

// Service manages user-defined and plugin-contributed custom agents.
type Service struct {
	mu           sync.RWMutex
	filePath     string
	userAgents   map[string]CustomAgent
	pluginAgents map[string]CustomAgent
	onChange     func([]CustomAgent)
}

// New initializes a Service persisted under filepath.Join(userData, "custom-agents.json").
func New(userData string, onChange func([]CustomAgent)) *Service {
	s := &Service{
		filePath:     filepath.Join(userData, "custom-agents.json"),
		userAgents:   make(map[string]CustomAgent),
		pluginAgents: make(map[string]CustomAgent),
		onChange:     onChange,
	}
	s.load()
	return s
}

func (s *Service) load() {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return
	}
	var store persistedStore
	if err := json.Unmarshal(raw, &store); err != nil {
		return
	}
	for i := range store.Agents {
		agent := store.Agents[i]
		agent.Source = "user"
		if Sanitize(&agent) {
			s.userAgents[agent.ID] = agent
		}
	}
}

func (s *Service) persistLocked() error {
	list := make([]CustomAgent, 0, len(s.userAgents))
	for _, a := range s.userAgents {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	data, err := json.MarshalIndent(persistedStore{Agents: list}, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.filePath, data)
}

func (s *Service) snapshotLocked() []CustomAgent {
	merged := make(map[string]CustomAgent, len(s.pluginAgents)+len(s.userAgents))
	for id, a := range s.pluginAgents {
		merged[id] = cloneAgent(a)
	}
	// User agents take precedence if IDs collide or override enabled flags.
	for id, a := range s.userAgents {
		merged[id] = cloneAgent(a)
	}
	out := make([]CustomAgent, 0, len(merged))
	for _, a := range merged {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func cloneAgent(a CustomAgent) CustomAgent {
	out := a
	if len(a.Variables) > 0 {
		out.Variables = append([]string(nil), a.Variables...)
	}
	if len(a.Tools.MCPServerIDs) > 0 {
		out.Tools.MCPServerIDs = append([]string(nil), a.Tools.MCPServerIDs...)
	}
	if len(a.Tools.SkillIDs) > 0 {
		out.Tools.SkillIDs = append([]string(nil), a.Tools.SkillIDs...)
	}
	if len(a.Squad) > 0 {
		out.Squad = append([]SquadMember(nil), a.Squad...)
	}
	return out
}

// List returns all merged user and plugin custom agents in deterministic order.
func (s *Service) List() []CustomAgent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

// Templates returns built-in starter custom agent templates.
func (s *Service) Templates() []CustomAgent {
	return DefaultTemplates()
}

// Get returns a single custom agent by ID.
func (s *Service) Get(id string) (CustomAgent, bool) {
	norm := NormalizeID(id)
	if norm == "" {
		return CustomAgent{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a, ok := s.userAgents[norm]; ok {
		return cloneAgent(a), true
	}
	if a, ok := s.pluginAgents[norm]; ok {
		return cloneAgent(a), true
	}
	return CustomAgent{}, false
}

// Save creates or updates a user-managed custom agent.
func (s *Service) Save(input CustomAgent) (CustomAgent, error) {
	input.Source = "user"
	input.UpdatedAt = time.Now().UnixMilli()
	if !Sanitize(&input) {
		return CustomAgent{}, ErrInvalidAgent
	}

	s.mu.Lock()
	if _, exists := s.userAgents[input.ID]; !exists && len(s.userAgents) >= MaxAgents {
		s.mu.Unlock()
		return CustomAgent{}, ErrTooManyAgents
	}
	s.userAgents[input.ID] = cloneAgent(input)
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return CustomAgent{}, err
	}
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()

	if cb != nil {
		cb(snap)
	}
	return cloneAgent(input), nil
}

// Delete removes a user-managed custom agent.
func (s *Service) Delete(id string) error {
	norm := NormalizeID(id)
	if norm == "" {
		return ErrInvalidAgent
	}

	s.mu.Lock()
	if _, exists := s.userAgents[norm]; !exists {
		_, inPlugins := s.pluginAgents[norm]
		s.mu.Unlock()
		if inPlugins {
			return ErrPluginManaged
		}
		return ErrNotFound
	}
	delete(s.userAgents, norm)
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

// SetPluginAgents replaces the active set of plugin-contributed agents.
func (s *Service) SetPluginAgents(agents []CustomAgent) {
	s.mu.Lock()
	next := make(map[string]CustomAgent, len(agents))
	for i := range agents {
		a := agents[i]
		if !strings.HasPrefix(a.Source, "plugin:") {
			a.Source = "plugin:unknown"
		}
		if Sanitize(&a) {
			next[a.ID] = a
		}
	}
	s.pluginAgents = next
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()

	if cb != nil {
		cb(snap)
	}
}

// RenderPrompt expands {{variable}} placeholders in an agent's system prompt.
func (s *Service) RenderPrompt(in RenderPromptInput) (string, error) {
	agent, ok := s.Get(in.ID)
	if !ok {
		return "", ErrNotFound
	}
	rendered := agent.SystemPrompt
	for k, v := range in.Variables {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		rendered = strings.ReplaceAll(rendered, "{{"+key+"}}", v)
	}
	switch agent.OutputStyle {
	case OutputStyleConcise:
		rendered += "\n\n[Style] Keep answers concise and direct."
	case OutputStyleDetailed:
		rendered += "\n\n[Style] Provide thorough reasoning and edge-case coverage."
	}
	if len(agent.Squad) > 0 {
		var parts []string
		for _, m := range agent.Squad {
			parts = append(parts, m.AgentID+" ("+m.Role+")")
		}
		rendered += "\n\n[Squad Delegates] " + strings.Join(parts, ", ")
	}
	return rendered, nil
}


// TriggerMatch is the result of matching a user message against enabled trigger prefixes.
type TriggerMatch struct {
	Agent CustomAgent
	Rest  string
}

// MatchTrigger finds an enabled agent whose triggerPrefix matches the start of message.
// Longer prefixes win. Rest is the message with the prefix removed (leading space trimmed).
func (s *Service) MatchTrigger(message string) *TriggerMatch {
	if s == nil {
		return nil
	}
	enabled := make([]CustomAgent, 0)
	for _, a := range s.List() {
		if a.Enabled && strings.TrimSpace(a.TriggerPrefix) != "" {
			enabled = append(enabled, a)
		}
	}
	sort.Slice(enabled, func(i, j int) bool {
		return len(enabled[i].TriggerPrefix) > len(enabled[j].TriggerPrefix)
	})
	for _, agent := range enabled {
		prefix := strings.TrimSpace(agent.TriggerPrefix)
		if message == prefix || strings.HasPrefix(message, prefix+" ") || strings.HasPrefix(message, prefix+"\n") {
			rest := strings.TrimPrefix(message, prefix)
			return &TriggerMatch{Agent: agent, Rest: strings.TrimLeft(rest, " \t")}
		}
	}
	return nil
}
