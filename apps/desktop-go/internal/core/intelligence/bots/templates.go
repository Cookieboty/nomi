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
			Description: "Triages GitHub issues/PRs, runs an isolated coding agent, requests human approval, opens a draft PR, and updates its records.",
			Category:    "engineering",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "GitHub Collab Bot",
					Description: "Triage incoming issues and prepare draft PRs with HITL safety gates",
					Icon:        "git-pull-request",
					Enabled:     false,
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
										map[string]any{
											"port":      "actionable",
											"label":     "Actionable",
											"condition": "exists(trigger.payload.item.title) || exists(trigger.payload.data.issue.title) || exists(trigger.payload.data.pull_request.title)",
										},
									},
									"defaultPort": "ignore",
								},
							},
							{
								ID:       "n_norm",
								Type:     NodeTransform,
								Label:    "Normalize Payload",
								Position: NodePosition{X: 540, Y: 120},
								Config: map[string]any{
									"template": map[string]any{
										"id":    "{{ trigger.payload.item.id }}{{ trigger.payload.data.issue.id }}{{ trigger.payload.data.pull_request.id }}",
										"repo":  "{{ trigger.payload.repo }}{{ trigger.payload.data.repository.full_name }}",
										"title": "{{ trigger.payload.item.title }}{{ trigger.payload.data.issue.title }}{{ trigger.payload.data.pull_request.title }}",
										"head":  "nomi/fix-{{ run.id }}",
										"base":  "main",
									},
								},
							},
							{
								ID:       "n_agent",
								Type:     NodeAgent,
								Label:    "Investigate Issue",
								Position: NodePosition{X: 800, Y: 120},
								Config: map[string]any{
									"brief": "Analyze issue '{{ steps.n_norm.output.title }}' and prepare a concise fix plan.",
								},
							},
							{
								ID:       "n_pr",
								Type:     NodeConnectorAction,
								Label:    "Approve & Open Draft PR",
								Position: NodePosition{X: 1080, Y: 120},
								Config: map[string]any{
									"action": "github.pr.create",
									"params": map[string]any{
										"repo":  "{{ steps.n_norm.output.repo }}",
										"title": "Fix: {{ steps.n_norm.output.title }}",
										"body":  "{{ steps.n_agent.output.summary }}",
										"head":  "{{ steps.n_norm.output.head }}",
										"base":  "{{ steps.n_norm.output.base }}",
									},
								},
							},
							{
								ID:       "n_ledger",
								Type:     NodeLedgerOp,
								Label:    "Save to Records",
								Position: NodePosition{X: 1360, Y: 120},
								Config: map[string]any{
									"op":        "upsert",
									"entityKey": "gh-{{ steps.n_norm.output.id }}",
									"status":    "pr_opened",
									"title":     "{{ steps.n_norm.output.title }}",
								},
							},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_route"},
							{ID: "e2", Source: "n_route", SourceHandle: "actionable", Target: "n_norm"},
							{ID: "e3", Source: "n_norm", Target: "n_agent"},
							{ID: "e4", Source: "n_agent", Target: "n_pr"},
							{ID: "e5", Source: "n_pr", Target: "n_ledger"},
						},
					},
				},
			},
		},
		{
			ID:          "inbox-webhook-triage",
			Name:        "Email & Webhook Triage Bot",
			Description: "Listens for incoming emails or webhooks, routes intent, drafts a reply or escalates outbound send via HITL Inbox, and tracks status in Records.",
			Category:    "inbox",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "Inbox Triage Bot",
					Description: "Classify inbound emails/webhooks and prepare safe draft replies",
					Icon:        "mail",
					Enabled:     false,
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
								ID:       "n_norm",
								Type:     NodeTransform,
								Label:    "Extract Fields",
								Position: NodePosition{X: 280, Y: 160},
								Config: map[string]any{
									"template": map[string]any{
										"from":    "{{ trigger.payload.from }}{{ trigger.payload.data.from }}",
										"subject": "{{ trigger.payload.subject }}{{ trigger.payload.data.subject }}{{ trigger.payload.event }}",
										"body":    "{{ trigger.payload.body }}{{ trigger.payload.data.body }}{{ trigger.payload.rawBody }}",
									},
								},
							},
							{
								ID:       "n_route",
								Type:     NodeRouter,
								Label:    "Route Triage",
								Position: NodePosition{X: 500, Y: 160},
								Config: map[string]any{
									"mode": "expr",
									"routes": []any{
										map[string]any{"port": "reply", "label": "Needs Reply", "condition": "exists(steps.n_norm.output.body)"},
									},
									"defaultPort": "archive",
								},
							},
							{
								ID:       "n_llm",
								Type:     NodeLLM,
								Label:    "Summarize & Draft",
								Position: NodePosition{X: 740, Y: 120},
								Config: map[string]any{
									"prompt": "Summarize this message and draft a polite response:\nSubject: {{ steps.n_norm.output.subject }}\nBody: {{ steps.n_norm.output.body }}",
								},
							},
							{
								ID:       "n_gate",
								Type:     NodeHITLGate,
								Label:    "Approve Draft",
								Position: NodePosition{X: 980, Y: 120},
								Config: map[string]any{
									"title":   "Review reply to {{ steps.n_norm.output.subject }}",
									"summary": "{{ steps.n_llm.output }}",
								},
							},
							{
								ID:       "n_draft",
								Type:     NodeConnectorAction,
								Label:    "Save Email Draft",
								Position: NodePosition{X: 1220, Y: 120},
								Config: map[string]any{
									"action": "email.draft.create",
									"params": map[string]any{
										"to":      "{{ steps.n_norm.output.from }}",
										"subject": "Re: {{ steps.n_norm.output.subject }}",
										"body":    "{{ steps.n_llm.output }}",
									},
								},
							},
							{
								ID:       "n_ledger",
								Type:     NodeLedgerOp,
								Label:    "Track Follow-up",
								Position: NodePosition{X: 1460, Y: 120},
								Config: map[string]any{
									"op":        "upsert",
									"entityKey": "msg-{{ run.id }}",
									"status":    "drafted",
									"title":     "{{ steps.n_norm.output.subject }}",
								},
							},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_norm"},
							{ID: "e2", Source: "n_norm", Target: "n_route"},
							{ID: "e3", Source: "n_route", SourceHandle: "reply", Target: "n_llm"},
							{ID: "e4", Source: "n_llm", Target: "n_gate"},
							{ID: "e5", Source: "n_gate", SourceHandle: "approved", Target: "n_draft"},
							{ID: "e6", Source: "n_draft", Target: "n_ledger"},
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
					Enabled:     false,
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
					Enabled:     false,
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
							{
								ID:       "n_release",
								Type:     NodeBlackboardOp,
								Label:    "Release Entry Lease",
								Position: NodePosition{X: 1060, Y: 140},
								Config: map[string]any{
									"op":      "release",
									"boardId": "intel-board",
									"key":     "{{ trigger.payload.key }}",
									"value":   map[string]any{"token": "{{ steps.n_claim.output.token }}"},
								},
							},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_claim"},
							{ID: "e2", Source: "n_claim", Target: "n_llm"},
							{ID: "e3", Source: "n_llm", Target: "n_write"},
							{ID: "e4", Source: "n_write", Target: "n_release"},
						},
					},
				},
				{
					ID:          "intel-digest",
					Name:        "Intel Digest Bot",
					Description: "Batches analyzed/ Blackboard entries into a consolidated briefing",
					Icon:        "notebook",
					Enabled:     false,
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
	s.pluginTemplates = append([]BotTemplate(nil), templates...)
	s.mu.Unlock()
	s.emit("bots.changed", map[string]any{"pluginTemplatesCount": len(templates)})
}

// ListTemplates returns built-in templates plus active plugin-contributed templates.
func (s *Service) ListTemplates() []BotTemplate {
	base := append(builtinTemplates(), builtinEngineeringWorkflowTemplates()...)
	s.mu.RLock()
	plugs := append([]BotTemplate(nil), s.pluginTemplates...)
	s.mu.RUnlock()
	all := append(base, plugs...)
	for ti := range all {
		botsCopy := make([]BotSpec, len(all[ti].Bots))
		for bi, b := range all[ti].Bots {
			b.NormalizeDefaults()
			botsCopy[bi] = b
		}
		all[ti].Bots = botsCopy
	}
	return all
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
	origBoardID := ""
	targetBoardID := ""
	if found.Board != nil {
		bCopy := *found.Board
		origBoardID = bCopy.ID
		if _, err := s.Blackboards.GetBoard(bCopy.ID); err == nil {
			// Avoid cross-team collisions when the shared board ID already exists.
			bCopy.ID = origBoardID + "-" + uuid.NewString()[:4]
			if _, err := s.Blackboards.CreateBoard(bCopy); err != nil {
				return nil, err
			}
		} else {
			if _, err := s.Blackboards.CreateBoard(bCopy); err != nil {
				return nil, err
			}
		}
		targetBoardID = bCopy.ID
	}
	created := make([]BotSpec, 0, len(found.Bots))
	for i, b := range found.Bots {
		if origBoardID != "" && targetBoardID != origBoardID {
			b = rewriteBoardRefs(b, origBoardID, targetBoardID)
		}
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
		// S7: Instantiated templates (built-in or plugin) always start disabled until reviewed.
		b.Enabled = false
		saved, err := s.CreateBot(b)
		if err != nil {
			return created, err
		}
		created = append(created, saved)
	}
	return created, nil
}

func rewriteBoardRefs(b BotSpec, oldID, newID string) BotSpec {
	trigs := make([]TriggerSpec, len(b.Triggers))
	for i, tr := range b.Triggers {
		if tr.Config != nil {
			nc := make(map[string]any, len(tr.Config))
			for k, v := range tr.Config {
				if k == "boardId" && v == oldID {
					nc[k] = newID
				} else {
					nc[k] = v
				}
			}
			tr.Config = nc
		}
		trigs[i] = tr
	}
	b.Triggers = trigs
	nodes := make([]DAGNode, len(b.Playbook.Nodes))
	for i, n := range b.Playbook.Nodes {
		if n.Config != nil {
			nc := make(map[string]any, len(n.Config))
			for k, v := range n.Config {
				if k == "boardId" && v == oldID {
					nc[k] = newID
				} else {
					nc[k] = v
				}
			}
			n.Config = nc
		}
		nodes[i] = n
	}
	b.Playbook.Nodes = nodes
	return b
}
