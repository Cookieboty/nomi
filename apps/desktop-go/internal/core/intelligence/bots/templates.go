package bots

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// BotTemplate describes an instantiable Bot (or coordinated Blackboard team) starter template.
type BotTemplate struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Category    string      `json:"category"` // engineering | inbox | research | custom
	Source      string      `json:"source"`   // builtin | plugin:<pluginId>
	PluginID    string      `json:"pluginId,omitempty"`
	Board       *Blackboard `json:"board,omitempty"`
	Bots        []BotSpec   `json:"bots"`
}

func builtinTemplates() []BotTemplate {
	return []BotTemplate{
		{
			ID:          "github-repo-collab",
			Name:        "GitHub Collaboration Bot",
			Description: "Triages GitHub issues/PRs, runs an isolated coding agent, requests human approval, opens a draft PR, and updates its entity ledger.",
			Category:    "engineering",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "GitHub Collab Bot",
					Description: "Triage incoming issues and prepare draft PRs with HITL safety gates",
					Icon:        "git-pull-request",
					Enabled:     true,
					Source:      "template:github-repo-collab",
					Triggers: []TriggerSpec{
						{ID: "tr_gh", Kind: "github", Enabled: true, Config: map[string]any{"watch": "issues"}},
					},
					SchedulePolicy: SchedulePolicy{
						Mode:           ScheduleConcurrent,
						MaxConcurrency: 2,
						DedupeKeyExpr:  "trigger.payload.item.id",
					},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "GitHub Event", Position: NodePosition{X: 60, Y: 160}},
							{
								ID:       "n_route",
								Type:     NodeRouter,
								Label:    "Classify Event",
								Position: NodePosition{X: 300, Y: 160},
								Config: map[string]any{
									"mode": "expr",
									"routes": []any{
										map[string]any{"port": "actionable", "label": "Actionable", "condition": "exists(trigger.payload.item.title)"},
									},
									"defaultPort": "ignore",
								},
							},
							{
								ID:       "n_agent",
								Type:     NodeAgent,
								Label:    "Investigate in Worktree",
								Position: NodePosition{X: 560, Y: 120},
								Config: map[string]any{
									"brief":    "Analyze issue '{{ trigger.payload.item.title }}' and prepare a concise fix plan.",
									"worktree": true,
								},
							},
							{
								ID:       "n_gate",
								Type:     NodeHITLGate,
								Label:    "Approve Draft PR",
								Position: NodePosition{X: 820, Y: 120},
								Config: map[string]any{
									"title":   "Approve Draft PR for {{ trigger.payload.item.title }}",
									"summary": "{{ steps.n_agent.output.summary }}",
								},
							},
							{
								ID:       "n_pr",
								Type:     NodeConnectorAction,
								Label:    "Open Draft PR",
								Position: NodePosition{X: 1080, Y: 80},
								Config: map[string]any{
									"action": "github.pr.create",
									"params": map[string]any{
										"title": "Fix: {{ trigger.payload.item.title }}",
										"body":  "{{ steps.n_agent.output.summary }}",
									},
								},
							},
							{
								ID:       "n_ledger",
								Type:     NodeLedgerOp,
								Label:    "Record in Ledger",
								Position: NodePosition{X: 1340, Y: 80},
								Config: map[string]any{
									"op":        "upsert",
									"entityKey": "gh-{{ trigger.payload.item.id }}",
									"status":    "pr_opened",
									"title":     "{{ trigger.payload.item.title }}",
								},
							},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_route"},
							{ID: "e2", Source: "n_route", SourceHandle: "actionable", Target: "n_agent"},
							{ID: "e3", Source: "n_agent", Target: "n_gate"},
							{ID: "e4", Source: "n_gate", SourceHandle: "approved", Target: "n_pr"},
							{ID: "e5", Source: "n_pr", Target: "n_ledger"},
						},
					},
				},
			},
		},
		{
			ID:          "inbox-webhook-triage",
			Name:        "Email & Webhook Triage Bot",
			Description: "Listens for incoming emails or webhooks, routes intent, drafts a reply or escalates outbound send via HITL Inbox, and tracks status in Ledger.",
			Category:    "inbox",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "Inbox Triage Bot",
					Description: "Classify inbound emails/webhooks and prepare safe draft replies",
					Icon:        "mail",
					Enabled:     true,
					Source:      "template:inbox-webhook-triage",
					Triggers: []TriggerSpec{
						{ID: "tr_mail", Kind: "email", Enabled: true},
						{ID: "tr_wh", Kind: "webhook", Enabled: true},
					},
					SchedulePolicy: SchedulePolicy{Mode: ScheduleConcurrent, MaxConcurrency: 3},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "Inbound Message", Position: NodePosition{X: 60, Y: 160}},
							{
								ID:       "n_llm",
								Type:     NodeLLM,
								Label:    "Summarize & Draft",
								Position: NodePosition{X: 320, Y: 160},
								Config: map[string]any{
									"prompt": "Summarize this message and draft a polite response:\nSubject: {{ trigger.payload.subject }}\nBody: {{ trigger.payload.body }}",
								},
							},
							{
								ID:       "n_draft",
								Type:     NodeConnectorAction,
								Label:    "Save Email Draft",
								Position: NodePosition{X: 600, Y: 160},
								Config: map[string]any{
									"action": "email.draft.create",
									"params": map[string]any{
										"to":      "{{ trigger.payload.from }}",
										"subject": "Re: {{ trigger.payload.subject }}",
										"body":    "{{ steps.n_llm.output }}",
									},
								},
							},
							{
								ID:       "n_ledger",
								Type:     NodeLedgerOp,
								Label:    "Track Follow-up",
								Position: NodePosition{X: 860, Y: 160},
								Config: map[string]any{
									"op":        "upsert",
									"entityKey": "msg-{{ run.id }}",
									"status":    "drafted",
									"title":     "{{ trigger.payload.subject }}",
								},
							},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_llm"},
							{ID: "e2", Source: "n_llm", Target: "n_draft"},
							{ID: "e3", Source: "n_draft", Target: "n_ledger"},
						},
					},
				},
			},
		},
		{
			ID:          "intel-blackboard-team",
			Name:        "Multi-Bot Intel Blackboard Team",
			Description: "Three collaborating Bots sharing intel-board: Collector ingests sources, Analyst claims & analyzes via Blackboard Lease, Digest aggregates periodic briefings.",
			Category:    "research",
			Source:      "builtin",
			Board: &Blackboard{
				ID:          "intel-board",
				Name:        "Intel Shared Blackboard",
				Description: "Shared research discoveries and analysis findings",
				Scope:       "global",
				ACL:         BlackboardACL{Readers: []string{"*"}, Writers: []string{"*"}},
			},
			Bots: []BotSpec{
				{
					ID:          "intel-collector",
					Name:        "Intel Collector Bot",
					Description: "Collects incoming sources and writes findings to intel-board",
					Icon:        "radar",
					Enabled:     true,
					Source:      "template:intel-blackboard-team",
					Triggers:    []TriggerSpec{{ID: "tr1", Kind: "manual", Enabled: true}},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "Source Ingest", Position: NodePosition{X: 60, Y: 140}},
							{
								ID:       "n_bb_write",
								Type:     NodeBlackboardOp,
								Label:    "Post to Intel Board",
								Position: NodePosition{X: 340, Y: 140},
								Config: map[string]any{
									"op":      "write",
									"boardId": "intel-board",
									"key":     "raw/{{ run.id }}",
									"kind":    BlackboardKindFinding,
									"value":   map[string]any{"payload": "{{ trigger.payload }}"},
								},
							},
						},
						Edges: []DAGEdge{{ID: "e1", Source: "n_trigger", Target: "n_bb_write"}},
					},
				},
				{
					ID:          "intel-analyst",
					Name:        "Intel Analyst Bot",
					Description: "Watches raw/ entries, claims lease, synthesizes insights into analyzed/",
					Icon:        "brain",
					Enabled:     true,
					Source:      "template:intel-blackboard-team",
					Triggers: []TriggerSpec{
						{ID: "tr1", Kind: "blackboard_watch", Enabled: true, Config: map[string]any{"boardId": "intel-board", "keyPrefix": "raw/"}},
					},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "Watch raw/*", Position: NodePosition{X: 60, Y: 140}},
							{
								ID:       "n_claim",
								Type:     NodeBlackboardOp,
								Label:    "Claim Entry Lease",
								Position: NodePosition{X: 300, Y: 140},
								Config:   map[string]any{"op": "claim", "boardId": "intel-board", "key": "{{ trigger.payload.key }}", "ttlMs": 60000},
							},
							{
								ID:       "n_llm",
								Type:     NodeLLM,
								Label:    "Analyze Finding",
								Position: NodePosition{X: 540, Y: 140},
								Config:   map[string]any{"prompt": "Analyze entry {{ trigger.payload.key }}: {{ trigger.payload.entry }}"},
							},
							{
								ID:       "n_write",
								Type:     NodeBlackboardOp,
								Label:    "Write Analyzed Finding",
								Position: NodePosition{X: 800, Y: 140},
								Config: map[string]any{
									"op":      "write",
									"boardId": "intel-board",
									"key":     "analyzed/{{ trigger.payload.key }}",
									"kind":    BlackboardKindProposal,
									"value":   map[string]any{"analysis": "{{ steps.n_llm.output }}"},
								},
							},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_claim"},
							{ID: "e2", Source: "n_claim", Target: "n_llm"},
							{ID: "e3", Source: "n_llm", Target: "n_write"},
						},
					},
				},
				{
					ID:          "intel-digest",
					Name:        "Intel Digest Bot",
					Description: "Batches analyzed/ Blackboard entries into a consolidated briefing",
					Icon:        "notebook",
					Enabled:     true,
					Source:      "template:intel-blackboard-team",
					Triggers: []TriggerSpec{
						{ID: "tr1", Kind: "blackboard_watch", Enabled: true, Config: map[string]any{"boardId": "intel-board", "keyPrefix": "analyzed/"}},
					},
					SchedulePolicy: SchedulePolicy{Mode: ScheduleBatch, BatchMaxItems: 5, BatchWindowMs: 60000},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "Batch Trigger", Position: NodePosition{X: 60, Y: 140}},
							{
								ID:       "n_query",
								Type:     NodeBlackboardOp,
								Label:    "Query Analyzed Pool",
								Position: NodePosition{X: 320, Y: 140},
								Config:   map[string]any{"op": "query", "boardId": "intel-board", "prefix": "analyzed/"},
							},
							{
								ID:       "n_llm",
								Type:     NodeLLM,
								Label:    "Synthesize Digest",
								Position: NodePosition{X: 580, Y: 140},
								Config:   map[string]any{"prompt": "Create a concise briefing from these findings:\n{{ steps.n_query.output.entries }}"},
							},
							{
								ID:       "n_ledger",
								Type:     NodeLedgerOp,
								Label:    "Store Briefing",
								Position: NodePosition{X: 840, Y: 140},
								Config: map[string]any{
									"op":        "upsert",
									"entityKey": "digest-{{ run.id }}",
									"status":    "published",
									"title":     "Intel Digest",
									"data":      map[string]any{"briefing": "{{ steps.n_llm.output }}"},
								},
							},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_query"},
							{ID: "e2", Source: "n_query", Target: "n_llm"},
							{ID: "e3", Source: "n_llm", Target: "n_ledger"},
						},
					},
				},
			},
		},
	}
}

// SetPluginTemplates registers Bot blueprints contributed by enabled 2.6.0 plugins.
func (s *Service) SetPluginTemplates(templates []BotTemplate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pluginTemplates = append([]BotTemplate(nil), templates...)
}

// ListTemplates returns built-in templates plus active plugin-contributed templates.
func (s *Service) ListTemplates() []BotTemplate {
	base := builtinTemplates()
	s.mu.RLock()
	plugs := append([]BotTemplate(nil), s.pluginTemplates...)
	s.mu.RUnlock()
	return append(base, plugs...)
}

// InstantiateTemplate creates any declared shared Blackboard and all Bots in the template.
func (s *Service) InstantiateTemplate(templateID, nameOverride string) ([]BotSpec, error) {
	var found *BotTemplate
	for _, tpl := range s.ListTemplates() {
		if tpl.ID == templateID {
			cp := tpl
			found = &cp
			break
		}
	}
	if found == nil {
		return nil, fmt.Errorf("%w: template %s", ErrNotFound, templateID)
	}
	if found.Board != nil {
		if _, err := s.Blackboards.GetBoard(found.Board.ID); err != nil {
			if _, err := s.Blackboards.CreateBoard(*found.Board); err != nil {
				return nil, err
			}
		}
	}
	created := make([]BotSpec, 0, len(found.Bots))
	for i, b := range found.Bots {
		if i == 0 && strings.TrimSpace(nameOverride) != "" {
			b.Name = strings.TrimSpace(nameOverride)
		}
		if len(found.Bots) == 1 || b.ID == "" {
			b.ID = "bot-" + uuid.NewString()[:8]
		} else {
			// For team templates, avoid collision if instantiated multiple times.
			if _, err := s.GetBot(b.ID); err == nil {
				b.ID = b.ID + "-" + uuid.NewString()[:4]
			}
		}
		saved, err := s.CreateBot(b)
		if err != nil {
			return created, err
		}
		created = append(created, saved)
	}
	return created, nil
}
