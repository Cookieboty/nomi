package bots

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// WorkflowOutcomeSpec declares one outgoing transition from a workflow step.
type WorkflowOutcomeSpec struct {
	Name string `json:"name"`
	To   any    `json:"to"` // string or []string
}

// WorkflowStepSpec mirrors the declarative Kettu-style workflow.yaml step schema.
type WorkflowStepSpec struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Driver          string                `json:"driver,omitempty"`
	Model           string                `json:"model,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	Prompt          string                `json:"prompt,omitempty"`
	Worktree        bool                  `json:"worktree,omitempty"`
	AllowedPaths    []string              `json:"allowed_paths,omitempty"`
	YouReview       bool                  `json:"you_review,omitempty"`
	ReviewOf        []string              `json:"review_of,omitempty"`
	MaxSendBacks    int                   `json:"max_send_backs,omitempty"`
	DependsOn       []string              `json:"depends_on,omitempty"`
	Outcomes        []WorkflowOutcomeSpec `json:"outcomes,omitempty"`
}

// WorkflowFileSpec represents a standalone format: 1 workflow.yaml / JSON package.
type WorkflowFileSpec struct {
	Format      int                `json:"format"`
	ID          string             `json:"id,omitempty"`
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Category    string             `json:"category,omitempty"`
	Steps       []WorkflowStepSpec `json:"steps"`
}

// ParseWorkflowTemplate parses a declarative workflow.yaml or JSON file and compiles
// it into a validated BotTemplate (PlaybookDAG) ready for the Bot engine.
func ParseWorkflowTemplate(pluginID, entry, rawData string) (BotTemplate, bool) {
	payload := []byte(rawData)
	ext := strings.ToLower(filepath.Ext(entry))
	if ext == ".yaml" || ext == ".yml" {
		converted, ok := decodeYAMLToJSON(rawData)
		if !ok {
			return BotTemplate{}, false
		}
		payload = converted
	}
	var wf WorkflowFileSpec
	if err := json.Unmarshal(payload, &wf); err != nil {
		return BotTemplate{}, false
	}
	if wf.Format != 0 && wf.Format != 1 {
		return BotTemplate{}, false
	}
	if len(wf.Steps) == 0 || strings.TrimSpace(wf.Name) == "" {
		return BotTemplate{}, false
	}
	baseName := strings.TrimSuffix(filepath.Base(entry), filepath.Ext(entry))
	rawID := strings.TrimSpace(wf.ID)
	if rawID == "" {
		rawID = baseName
	}
	if strings.TrimSpace(wf.Category) == "" {
		wf.Category = "engineering"
	}

	nodes := make([]DAGNode, 0, len(wf.Steps)*2+1)
	edges := make([]DAGEdge, 0, len(wf.Steps)*2+2)
	seenStep := map[string]bool{}
	tailByStep := map[string]string{}
	hasIncoming := map[string]bool{}

	triggerID := "n_trigger"
	nodes = append(nodes, DAGNode{
		ID:       triggerID,
		Type:     NodeTrigger,
		Label:    "Start Workflow",
		Position: NodePosition{X: 40, Y: 160},
	})

	for i, st := range wf.Steps {
		sid := strings.TrimSpace(st.ID)
		if sid == "" || seenStep[sid] {
			return BotTemplate{}, false
		}
		seenStep[sid] = true
		label := strings.TrimSpace(st.Name)
		if label == "" {
			label = sid
		}
		cfg := map[string]any{
			"brief": strings.TrimSpace(st.Prompt),
		}
		if d := strings.TrimSpace(st.Driver); d != "" {
			cfg["driver"] = d
		}
		if m := strings.TrimSpace(st.Model); m != "" {
			cfg["model"] = m
		}
		if eff := strings.TrimSpace(st.ReasoningEffort); eff != "" {
			cfg["reasoningEffort"] = eff
		}
		if st.Worktree {
			cfg["worktree"] = true
		}
		if len(st.AllowedPaths) > 0 {
			cfg["allowedPaths"] = append([]string(nil), st.AllowedPaths...)
		}
		if len(st.ReviewOf) > 0 {
			cfg["reviewOf"] = append([]string(nil), st.ReviewOf...)
		}
		if st.MaxSendBacks > 0 {
			sb := st.MaxSendBacks
			if sb > 5 {
				sb = 5
			}
			cfg["maxSendBacks"] = sb
		}
		x := float64(280 + i*280)
		nodes = append(nodes, DAGNode{
			ID:       sid,
			Type:     NodeAgent,
			Label:    label,
			Position: NodePosition{X: x, Y: 160},
			Config:   cfg,
		})
		tailID := sid
		if st.YouReview {
			gateID := sid + "_review_gate"
			gateCfg := map[string]any{
				"title":   fmt.Sprintf("Review step: %s", label),
				"summary": fmt.Sprintf("{{ steps.%s.output.summary }}", sid),
			}
			if st.MaxSendBacks > 0 {
				sb := st.MaxSendBacks
				if sb > 5 {
					sb = 5
				}
				gateCfg["maxSendBacks"] = sb
			}
			nodes = append(nodes, DAGNode{
				ID:       gateID,
				Type:     NodeHITLGate,
				Label:    label + " Review",
				Position: NodePosition{X: x + 130, Y: 280},
				Config:   gateCfg,
			})
			edges = append(edges, DAGEdge{
				ID:     fmt.Sprintf("e_%s_gate", sid),
				Source: sid,
				Target: gateID,
			})
			tailID = gateID
		}
		tailByStep[sid] = tailID
	}

	edgeIdx := 0
	addEdge := func(src, srcHandle, dst string) {
		edgeIdx++
		edges = append(edges, DAGEdge{
			ID:           fmt.Sprintf("e_wf_%d", edgeIdx),
			Source:       src,
			SourceHandle: srcHandle,
			Target:       dst,
		})
		hasIncoming[dst] = true
	}

	for _, st := range wf.Steps {
		sid := strings.TrimSpace(st.ID)
		for _, dep := range st.DependsOn {
			dep = strings.TrimSpace(dep)
			if tail, ok := tailByStep[dep]; ok {
				addEdge(tail, outcomeHandle(tail, sid, dep), sid)
			}
		}
		for _, out := range st.Outcomes {
			targets := parseOutcomeTargets(out.To)
			for _, dst := range targets {
				if seenStep[dst] {
					addEdge(tailByStep[sid], outcomeHandle(tailByStep[sid], dst, sid), dst)
				}
			}
		}
	}

	// Sequential fallback when neither depends_on nor outcomes connects step i.
	if edgeIdx == 0 && len(wf.Steps) > 1 {
		for i := 1; i < len(wf.Steps); i++ {
			prev := strings.TrimSpace(wf.Steps[i-1].ID)
			cur := strings.TrimSpace(wf.Steps[i].ID)
			addEdge(tailByStep[prev], outcomeHandle(tailByStep[prev], cur, prev), cur)
		}
	}

	for _, st := range wf.Steps {
		sid := strings.TrimSpace(st.ID)
		if !hasIncoming[sid] {
			addEdge(triggerID, "", sid)
		}
	}

	spec := BotSpec{
		Name:        strings.TrimSpace(wf.Name),
		Description: strings.TrimSpace(wf.Description),
		Icon:        "git-pull-request",
		Enabled:     false,
		Source:      "plugin:" + pluginID,
		Triggers:    []TriggerSpec{{ID: "tr_manual", Kind: "manual", Enabled: true}},
		Playbook: PlaybookDAG{
			SchemaVersion: 1,
			Nodes:         nodes,
			Edges:         edges,
		},
	}
	if !sanitizePluginBot(&spec) {
		return BotTemplate{}, false
	}
	spec.NormalizeDefaults()
	if res := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities); !res.Valid {
		return BotTemplate{}, false
	}
	return BotTemplate{
		ID:          "plugin:" + pluginID + ":wf:" + rawID,
		Name:        spec.Name,
		Description: spec.Description,
		Category:    wf.Category,
		Source:      "plugin:" + pluginID,
		PluginID:    pluginID,
		Bots:        []BotSpec{spec},
	}, true
}

func outcomeHandle(tailID, _, stepID string) string {
	if strings.HasSuffix(tailID, "_review_gate") && tailID == stepID+"_review_gate" {
		return "approved"
	}
	return ""
}

func parseOutcomeTargets(raw any) []string {
	switch v := raw.(type) {
	case string:
		t := strings.TrimSpace(v)
		if t == "" {
			return nil
		}
		return []string{t}
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
		return out
	case []string:
		out := make([]string, 0, len(v))
		for _, s := range v {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	default:
		return nil
	}
}
