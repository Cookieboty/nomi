package bots

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

// ValidateDAG statically validates structure, acyclicity, node configuration,
// capability safety, and budget invariants for a PlaybookDAG.
func ValidateDAG(dag PlaybookDAG, budget BudgetPolicy, caps CapabilityGrant) ValidationResult {
	issues := make([]ValidationIssue, 0)
	addErr := func(nodeID, edgeID, code, msg string) {
		issues = append(issues, ValidationIssue{
			Severity: "error",
			NodeID:   nodeID,
			EdgeID:   edgeID,
			Code:     code,
			Message:  msg,
		})
	}
	addWarn := func(nodeID, code, msg string) {
		issues = append(issues, ValidationIssue{
			Severity: "warning",
			NodeID:   nodeID,
			Code:     code,
			Message:  msg,
		})
	}

	if len(dag.Nodes) == 0 {
		addErr("", "", "empty_dag", "playbook must contain at least one node")
		return ValidationResult{Valid: false, Issues: issues}
	}

	if raw := caps.ScheduledPage; raw != "" {
		p, err := url.Parse(raw)
		if err != nil || p.Scheme != "https" || p.Hostname() == "" || p.User != nil || strings.ContainsAny(raw, "?#") || len(raw) > 2000 || gwnet.IsPrivateHost(strings.ToLower(p.Hostname())) {
			addErr("", "", "invalid_scheduled_page", "scheduled page must be a public HTTPS URL without credentials, query or fragment")
		}
	}
	for _, c := range caps.Connections {
		if strings.TrimSpace(c.ConnectionID) == "*" || hasWildcardStr(c.Capabilities) || hasWildcardStr(c.Resources) {
			addErr("", "", "wildcard_connection_grant", "wildcard '*' is forbidden in capabilities.connections")
		}
	}
	if hasWildcardStr(caps.AllowedTools) || hasWildcardStr(caps.AllowedPaths) || hasWildcardStr(caps.AllowedCustomAgents) {
		addErr("", "", "wildcard_capability_grant", "wildcard '*' is forbidden in capabilities allowlists")
	}
	if caps.Computer != nil && caps.Computer.MaxActionsPerStep < 0 {
		addErr("", "", "invalid_computer_policy", "computer.maxActionsPerStep must be >= 0")
	}

	if budget.MaxStepsPerRun <= 0 {
		addErr("", "", "invalid_budget", "maxStepsPerRun must be > 0")
	}
	if budget.MaxHops <= 0 {
		addErr("", "", "invalid_budget", "maxHops must be > 0")
	}

	nodeMap := make(map[string]DAGNode, len(dag.Nodes))
	triggerIDs := make([]string, 0, 1)
	inDegree := make(map[string]int, len(dag.Nodes))
	adj := make(map[string][]string, len(dag.Nodes))

	for _, n := range dag.Nodes {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			addErr("", "", "empty_node_id", "node id cannot be empty")
			continue
		}
		if _, dup := nodeMap[id]; dup {
			addErr(id, "", "duplicate_node_id", "duplicate node id: "+id)
			continue
		}
		if !slices.Contains(AllNodeTypes, n.Type) {
			addErr(id, "", "unknown_node_type", "unsupported node type: "+n.Type)
		}
		nodeMap[id] = n
		inDegree[id] = 0
		if n.Type == NodeTrigger {
			triggerIDs = append(triggerIDs, id)
		}
		validateNodeConfig(n, caps, addErr)
	}

	if len(triggerIDs) == 0 {
		addErr("", "", "missing_trigger", "playbook must include at least one trigger node")
	}

	edgeIDs := make(map[string]struct{}, len(dag.Edges))
	for _, e := range dag.Edges {
		eid := strings.TrimSpace(e.ID)
		if eid == "" {
			addErr("", "", "empty_edge_id", "edge id cannot be empty")
		} else {
			if _, dup := edgeIDs[eid]; dup {
				addErr("", eid, "duplicate_edge_id", "duplicate edge id: "+eid)
			}
			edgeIDs[eid] = struct{}{}
		}
		src, okSrc := nodeMap[e.Source]
		_, okDst := nodeMap[e.Target]
		if !okSrc {
			addErr("", e.ID, "missing_edge_source", "edge source not found: "+e.Source)
		}
		if !okDst {
			addErr("", e.ID, "missing_edge_target", "edge target not found: "+e.Target)
		}
		if okSrc && okDst {
			if e.Source == e.Target {
				addErr(e.Source, e.ID, "self_loop", "self-loop edge is not allowed on node "+e.Source)
			} else {
				adj[src.ID] = append(adj[src.ID], e.Target)
				inDegree[e.Target]++
			}
		}
	}

	for _, tid := range triggerIDs {
		if inDegree[tid] > 0 {
			addErr(tid, "", "trigger_has_incoming", "trigger node cannot have incoming edges")
		}
	}

	// Kahn's algorithm for cycle detection.
	remDeg := make(map[string]int, len(inDegree))
	queue := make([]string, 0, len(inDegree))
	for id, deg := range inDegree {
		remDeg[id] = deg
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	visited := 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		visited++
		for _, nxt := range adj[cur] {
			remDeg[nxt]--
			if remDeg[nxt] == 0 {
				queue = append(queue, nxt)
			}
		}
	}
	if visited < len(nodeMap) {
		for id, deg := range remDeg {
			if deg > 0 {
				addErr(id, "", "dag_cycle", "cycle detected involving node "+id)
				break
			}
		}
	}

	// Reachability from trigger nodes.
	if len(triggerIDs) > 0 {
		seen := make(map[string]bool, len(nodeMap))
		bfs := append([]string{}, triggerIDs...)
		for _, tid := range tidSlice(bfs) {
			seen[tid] = true
		}
		for len(bfs) > 0 {
			cur := bfs[0]
			bfs = bfs[1:]
			for _, nxt := range adj[cur] {
				if !seen[nxt] {
					seen[nxt] = true
					bfs = append(bfs, nxt)
				}
			}
		}
		hasExecutable := false
		for _, n := range dag.Nodes {
			if n.ID != "" && !seen[n.ID] {
				addWarn(n.ID, "unreachable_node", "node is unreachable from trigger nodes")
			} else if n.ID != "" && n.Type != NodeTrigger {
				hasExecutable = true
			}
		}
		if !hasExecutable {
			addWarn(triggerIDs[0], "no_executable_steps", "playbook has no executable step connected after trigger")
		}
	}

	valid := true
	for _, iss := range issues {
		if iss.Severity == "error" {
			valid = false
			break
		}
	}
	return ValidationResult{Valid: valid, Issues: issues}
}

// DAGHasExecutableSteps reports whether at least one non-trigger node is reachable
// from any trigger node along valid non-self-loop edges.
func DAGHasExecutableSteps(dag PlaybookDAG) bool {
	nodeMap := make(map[string]DAGNode, len(dag.Nodes))
	adj := make(map[string][]string, len(dag.Nodes))
	queue := make([]string, 0, 1)
	seen := make(map[string]bool, len(dag.Nodes))
	for _, n := range dag.Nodes {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			continue
		}
		if _, dup := nodeMap[id]; dup {
			continue
		}
		nodeMap[id] = n
		if n.Type == NodeTrigger {
			queue = append(queue, id)
			seen[id] = true
		}
	}
	if len(queue) == 0 {
		return false
	}
	for _, e := range dag.Edges {
		if e.Source == e.Target {
			continue
		}
		if _, okSrc := nodeMap[e.Source]; !okSrc {
			continue
		}
		if _, okDst := nodeMap[e.Target]; !okDst {
			continue
		}
		adj[e.Source] = append(adj[e.Source], e.Target)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range adj[cur] {
			if seen[nxt] {
				continue
			}
			if nodeMap[nxt].Type != NodeTrigger {
				return true
			}
			seen[nxt] = true
			queue = append(queue, nxt)
		}
	}
	return false
}

func tidSlice(in []string) []string { return in }

func validateNodeConfig(n DAGNode, caps CapabilityGrant, addErr func(nodeID, edgeID, code, msg string)) {
	cfg := n.Config
	switch n.Type {
	case NodeEvaluatorLoop:
		maxIter, hasMax := configInt(cfg, "maxIterations")
		if !hasMax || maxIter < 1 || maxIter > 10 {
			addErr(n.ID, "", "invalid_evaluator_loop", "evaluator_loop maxIterations must be between 1 and 10")
		}
	case NodeParallelMap:
		itemsExpr, _ := configString(cfg, "itemsExpr")
		if strings.TrimSpace(itemsExpr) == "" {
			addErr(n.ID, "", "missing_items_expr", "parallel_map requires itemsExpr")
		}
		if mc, ok := configInt(cfg, "maxConcurrency"); ok && (mc < 1 || mc > 16) {
			addErr(n.ID, "", "invalid_concurrency", "parallel_map maxConcurrency must be between 1 and 16")
		}
		if subType, ok := configString(cfg, "subNodeType"); ok && strings.TrimSpace(subType) != "" {
			if !slices.Contains(AllNodeTypes, subType) {
				addErr(n.ID, "", "unknown_sub_node_type", "unsupported parallel_map subNodeType: "+subType)
			} else {
				subCfg, _ := cfg["subConfig"].(map[string]any)
				switch subType {
				case NodeAgent, NodeHITLGate, NodeParallelMap:
					addErr(n.ID, "", "unsafe_parallel_subnode", "parallel_map cannot contain "+subType+" sub-nodes")
				case NodeConnectorAction:
					act, _ := configString(subCfg, "action")
					connID, _ := configString(subCfg, "connectionId")
					// Check the strictest runtime case: external data turns auto writes into approvals.
					mode, err := CheckActionPolicyWithDeps(act, connID, nil, caps, true, nil)
					if err != nil || mode != SafeModeAuto {
						addErr(n.ID, "", "unsafe_parallel_subnode", fmt.Sprintf("parallel_map connector_action %q must be read-only and not require approval", act))
					}
				}
				validateNodeConfig(DAGNode{ID: n.ID, Type: subType, Config: subCfg}, caps, addErr)
			}
		}
	case NodeRouter:
		routes, _ := cfg["routes"].([]any)
		defaultPort, _ := configString(cfg, "defaultPort")
		if len(routes) == 0 && strings.TrimSpace(defaultPort) == "" {
			addErr(n.ID, "", "empty_router", "router must define routes or defaultPort")
		}
	case NodeConnectorAction:
		action, _ := configString(cfg, "action")
		action = strings.TrimSpace(action)
		if action == "" {
			addErr(n.ID, "", "missing_action", "connector_action requires action")
			return
		}
		for _, nev := range connections.NeverCapabilities {
			if strings.EqualFold(nev, action) {
				addErr(n.ID, "", "never_capability", fmt.Sprintf("capability %s is permanently forbidden for autonomous bots", action))
			}
		}
		connID, _ := configString(cfg, "connectionId")
		connID = strings.TrimSpace(connID)
		if isMCPAction(action) {
			if params, ok := cfg["params"].(map[string]any); ok {
				if _, hasTool := params["tool"]; hasTool {
					addErr(n.ID, "", "forbidden_mcp_tool_override", "params.tool override is forbidden for MCP actions")
				}
			}
			if !hasMCPConnectionGrant(action, caps) && (connID == "" || !hasConnectionGrant(connID, action, caps)) {
				addErr(n.ID, "", "ungranted_connection", fmt.Sprintf("MCP action %q is not granted in capabilities.connections", action))
			}
		} else if connID != "" && len(caps.Connections) > 0 && !hasConnectionGrant(connID, action, caps) {
			addErr(n.ID, "", "ungranted_connection", fmt.Sprintf("connectionId %q / action %q is not granted in capabilities.connections", connID, action))
		}
	case NodeLedgerOp:
		op, _ := configString(cfg, "op")
		if !slices.Contains([]string{"get", "query", "upsert", "delete"}, op) {
			addErr(n.ID, "", "invalid_ledger_op", "ledger_op requires op in get|query|upsert|delete")
		}
	case NodeBlackboardOp:
		op, _ := configString(cfg, "op")
		if !slices.Contains([]string{"read", "write", "claim", "renew", "release", "query"}, op) {
			addErr(n.ID, "", "invalid_blackboard_op", "blackboard_op requires op in read|write|claim|renew|release|query")
		}
		boardID, _ := configString(cfg, "boardId")
		if strings.TrimSpace(boardID) == "" {
			addErr(n.ID, "", "missing_board_id", "blackboard_op requires boardId")
		}
	}
}

func hasWildcardStr(items []string) bool {
	for _, s := range items {
		if strings.TrimSpace(s) == "*" {
			return true
		}
	}
	return false
}

func hasConnectionGrant(connID, action string, caps CapabilityGrant) bool {
	for _, cg := range caps.Connections {
		if cg.ConnectionID == "*" || cg.ConnectionID != connID {
			continue
		}
		for _, capAct := range cg.Capabilities {
			if capAct != "*" && strings.EqualFold(capAct, action) {
				return true
			}
		}
	}
	return false
}

// ValidateBotTriggers verifies external inbound triggers (webhook/github/email) explicitly bind connectorId.
func ValidateBotTriggers(triggers []TriggerSpec) []ValidationIssue {
	var issues []ValidationIssue
	for _, tr := range triggers {
		if !tr.Enabled {
			continue
		}
		switch tr.Kind {
		case "webhook", "github", "email":
			cid, _ := configString(tr.Config, "connectorId")
			if strings.TrimSpace(cid) == "" {
				issues = append(issues, ValidationIssue{
					Severity: "error",
					NodeID:   tr.ID,
					Code:     "missing_connector_id",
					Message:  fmt.Sprintf("%s trigger %q requires explicit connectorId binding", tr.Kind, tr.ID),
				})
			}
		}
	}
	return issues
}

func configString(cfg map[string]any, key string) (string, bool) {
	if cfg == nil {
		return "", false
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func configInt(cfg map[string]any, key string) (int, bool) {
	if cfg == nil {
		return 0, false
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}
