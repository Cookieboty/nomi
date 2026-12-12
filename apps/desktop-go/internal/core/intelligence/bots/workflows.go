package bots

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// The original DAG remains the primary workflow. Additional DAGs share the bot's
// budget, ledger and identity, but never inherit another workflow's grants.
type Workflow struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	Playbook     PlaybookDAG     `json:"playbook"`
	Triggers     []TriggerSpec   `json:"triggers"`
	Capabilities CapabilityGrant `json:"capabilities"`
}

func (b BotSpec) AllWorkflows() []Workflow {
	return append([]Workflow{{Name: b.Name, Description: b.Description, Playbook: b.Playbook, Triggers: b.Triggers, Capabilities: b.Capabilities}}, b.Workflows...)
}

func (b BotSpec) SelectWorkflow(id string) (BotSpec, error) {
	if id == "" || id == "primary" {
		return b, nil
	}
	for _, w := range b.Workflows {
		if w.ID == id {
			b.Name, b.Description, b.Playbook, b.Triggers, b.Capabilities = w.Name, w.Description, w.Playbook, w.Triggers, w.Capabilities
			return b, nil
		}
	}
	return BotSpec{}, fmt.Errorf("%w: workflow not found", ErrNotFound)
}

func (b BotSpec) validateWorkflows() []ValidationIssue {
	invalid := func(msg string) []ValidationIssue {
		return []ValidationIssue{{Severity: "error", Code: "invalid_workflow", Message: msg}}
	}
	names := map[string]bool{strings.ToLower(strings.TrimSpace(b.Name)): true}
	seen := map[string]bool{"primary": true, "auto": true, "chat": true}
	for _, w := range b.Workflows {
		if strings.TrimSpace(w.ID) == "" || strings.Contains(w.ID, ":") || seen[w.ID] || strings.TrimSpace(w.Name) == "" {
			return invalid("invalid or duplicate workflow ID or missing name")
		}
		name := strings.ToLower(strings.TrimSpace(w.Name))
		if names[name] {
			return invalid("duplicate workflow name")
		}
		names[name] = true
		seen[w.ID] = true
		for _, tr := range w.Triggers {
			if tr.Enabled && tr.Kind != "manual" && tr.Kind != "schedule" {
				return invalid("additional workflows support manual and schedule triggers")
			}
		}
		if res := ValidateDAG(w.Playbook, b.Budget, w.Capabilities); !res.Valid {
			return res.Issues
		}
	}
	return nil
}

// General dialogue is deliberately not a run: it cannot be replayed as a task.
type DialogueTurn struct {
	ID         string `json:"id"`
	Message    string `json:"message"`
	Reply      string `json:"reply"`
	WorkflowID string `json:"workflowId,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
}

func (s *Store) SaveDialogue(botID string, turn DialogueTurn) (DialogueTurn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	turn.ID, turn.CreatedAt = uuid.NewString(), s.now()
	_, err := s.db.Exec("INSERT INTO bot_dialogue(id,bot_id,message,reply,workflow_id,created_at) VALUES(?,?,?,?,?,?)", turn.ID, botID, turn.Message, turn.Reply, turn.WorkflowID, turn.CreatedAt)
	return turn, err
}
func (s *Store) Dialogue(botID string, limit int) ([]DialogueTurn, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query("SELECT id,message,reply,workflow_id,created_at FROM bot_dialogue WHERE bot_id=? ORDER BY created_at DESC,rowid DESC LIMIT ?", botID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	turns := []DialogueTurn{}
	for rows.Next() {
		var turn DialogueTurn
		if err := rows.Scan(&turn.ID, &turn.Message, &turn.Reply, &turn.WorkflowID, &turn.CreatedAt); err != nil {
			return nil, err
		}
		turns = append(turns, turn)
	}
	return turns, rows.Err()
}
