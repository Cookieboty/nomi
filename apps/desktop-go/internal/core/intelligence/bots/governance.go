package bots

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
)

var (
	ErrBudgetExceeded    = errors.New("bot run budget exceeded")
	ErrNeverCapability   = errors.New("capability is permanently denied")
	ErrActionDenied      = errors.New("action denied by safe output policy")
	ErrInvalidResolution = errors.New("invalid HITL resolution")
	ErrLoopLimitExceeded = errors.New("cross-bot hop limit exceeded")
)

var builtinReadOnlyActions = map[string]bool{
	"email.read":           true,
	"email.list":           true,
	"email.get":            true,
	"github.read":          true,
	"github.list":          true,
	"github.get":           true,
	"github.query":         true,
	"github.issue.get":     true,
	"github.issues.list":   true,
	"github.pr.get":        true,
	"github.prs.list":      true,
	"webhook.ping":         true,
}

func isMCPAction(action string) bool {
	low := strings.ToLower(strings.TrimSpace(action))
	return strings.HasPrefix(low, "mcp.") || strings.HasPrefix(low, "mcp:")
}

// ParseMCPActionTool extracts the canonical MCP tool name and (server, tool) pair from action.
// Supported forms: "mcp.<toolName>", "mcp.<server>.<tool>", "mcp:<server>/<tool>".
func ParseMCPActionTool(action string) (toolName, server, tool string, ok bool) {
	trimmed := strings.TrimSpace(action)
	low := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(low, "mcp."):
		rest := trimmed[4:]
		if rest == "" {
			return "", "", "", false
		}
		if srv, t, has := connections.SplitMcpTool(rest); has {
			return rest, srv, t, true
		}
		if idx := strings.IndexAny(rest, ".:/"); idx > 0 && idx < len(rest)-1 {
			return rest, rest[:idx], rest[idx+1:], true
		}
		return rest, "", rest, true
	case strings.HasPrefix(low, "mcp:"):
		rest := trimmed[4:]
		if idx := strings.IndexByte(rest, '/'); idx > 0 && idx < len(rest)-1 {
			srv := strings.TrimSpace(rest[:idx])
			t := strings.TrimSpace(rest[idx+1:])
			return srv + "." + t, srv, t, true
		}
		return "", "", "", false
	default:
		return "", "", "", false
	}
}

func hasMCPConnectionGrant(action string, caps CapabilityGrant) bool {
	if len(caps.Connections) == 0 {
		return false
	}
	_, srv, tool, ok := ParseMCPActionTool(action)
	if !ok {
		return false
	}
	canonical := ""
	if srv != "" {
		canonical = "mcp:" + srv + "/" + tool
	}
	srvConnID := connections.McpConnectionID(srv)
	for _, cg := range caps.Connections {
		if cg.ConnectionID == "*" {
			continue
		}
		if cg.ConnectionID == "mcp" || (srv != "" && (cg.ConnectionID == srvConnID || cg.ConnectionID == "mcp:"+srv)) {
			for _, capAct := range cg.Capabilities {
				c := strings.TrimSpace(capAct)
				if c == "*" || c == "" {
					continue
				}
				if strings.EqualFold(c, action) ||
					(canonical != "" && strings.EqualFold(c, canonical)) ||
					(srv != "" && strings.EqualFold(c, "mcp:"+srv+"/*")) ||
					(srv != "" && strings.EqualFold(c, "mcp."+srv+".*")) ||
					(strings.EqualFold(c, "mcp.call") && containsExactCaseFold(cg.Resources, tool)) {
					return true
				}
			}
		}
	}
	return false
}

func containsExactCaseFold(items []string, target string) bool {
	for _, item := range items {
		t := strings.TrimSpace(item)
		if t == "*" || t == "" {
			continue
		}
		if strings.EqualFold(t, target) {
			return true
		}
	}
	return false
}

// CheckActionPolicy enforces NeverCapabilities, SafeOutputs rules, and taint-based escalation.
func CheckActionPolicy(action string, caps CapabilityGrant, tainted bool) (string, error) {
	return CheckActionPolicyWithDeps(action, "", nil, caps, tainted, nil)
}

// CheckActionPolicyWithConn also enforces explicit CapabilityGrant.Connections allowlisting.
func CheckActionPolicyWithConn(action, connectionID string, caps CapabilityGrant, tainted bool) (string, error) {
	return CheckActionPolicyWithDeps(action, connectionID, nil, caps, tainted, nil)
}

// CheckActionPolicyWithDeps enforces MCP parameter anti-override, fail-closed MCP grants,
// tool-declaration-based read-only resolution, SafeOutputs rules, and taint escalation.
func CheckActionPolicyWithDeps(
	action, connectionID string,
	params map[string]any,
	caps CapabilityGrant,
	tainted bool,
	isMCPReadOnly func(action string) bool,
) (string, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return SafeModeDeny, fmt.Errorf("%w: empty action", ErrActionDenied)
	}
	for _, nev := range connections.NeverCapabilities {
		if strings.EqualFold(nev, action) {
			return SafeModeDeny, fmt.Errorf("%w: %s", ErrNeverCapability, action)
		}
	}

	mcpAct := isMCPAction(action)
	if mcpAct && params != nil {
		if _, hasToolOverride := params["tool"]; hasToolOverride {
			return SafeModeDeny, fmt.Errorf("%w: params.tool override is forbidden for MCP actions", ErrActionDenied)
		}
	}

	effectiveConnID := strings.TrimSpace(connectionID)
	if mcpAct {
		if len(caps.Connections) == 0 {
			return SafeModeDeny, fmt.Errorf("%w: MCP action %q requires explicit capabilities.connections grant", ErrActionDenied, action)
		}
		if effectiveConnID != "" {
			if !hasConnectionGrant(effectiveConnID, action, caps) && !hasMCPConnectionGrant(action, caps) {
				return SafeModeDeny, fmt.Errorf("%w: connection %q MCP action %q not granted", ErrActionDenied, effectiveConnID, action)
			}
		} else if !hasMCPConnectionGrant(action, caps) {
			return SafeModeDeny, fmt.Errorf("%w: MCP action %q not granted in capabilities.connections", ErrActionDenied, action)
		}
	} else if effectiveConnID != "" {
		if !hasConnectionGrant(effectiveConnID, action, caps) {
			return SafeModeDeny, fmt.Errorf("%w: connection %q action %q not granted", ErrActionDenied, effectiveConnID, action)
		}
	}

	readOnly := false
	if mcpAct {
		if isMCPReadOnly != nil {
			readOnly = isMCPReadOnly(action)
		}
	} else {
		readOnly = builtinReadOnlyActions[strings.ToLower(action)]
	}

	mode := SafeModeRequireApproval
	if readOnly {
		mode = SafeModeAuto
	}

	for _, rule := range caps.SafeOutputs {
		if strings.EqualFold(rule.Action, action) || rule.Action == "*" {
			if rule.Mode != "" {
				mode = rule.Mode
			}
			if strings.EqualFold(rule.Action, action) {
				break
			}
		}
	}

	if mode == SafeModeDeny {
		return SafeModeDeny, fmt.Errorf("%w: %s", ErrActionDenied, action)
	}
	// Spec §3.4 security invariant: tainted runs always require approval for
	// non-read-only actions; SafeOutputRule.AllowWhenTainted is intentionally ignored.
	if tainted && !readOnly {
		mode = SafeModeRequireApproval
	}
	return mode, nil
}

// ValidateHITLResolution ensures only bounded, structured HITL actions are accepted.
func ValidateHITLResolution(res HITLResolution) error {
	switch res.Action {
	case HITLActionApprove, HITLActionAbort:
		return nil
	case HITLActionRejectWithFeedback:
		if strings.TrimSpace(res.Feedback) == "" {
			return fmt.Errorf("%w: feedback required for reject_with_feedback", ErrInvalidResolution)
		}
		return nil
	case HITLActionEditPayload:
		if res.Payload == nil {
			return fmt.Errorf("%w: payload required for edit_payload", ErrInvalidResolution)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported action %q", ErrInvalidResolution, res.Action)
	}
}

// CheckBudget verifies step count, hop count, per-run tokens, and daily token/cost limits.
func CheckBudget(run *BotRun, budget BudgetPolicy, executedSteps int, dailyUsage RunUsage) error {
	if budget.MaxHops > 0 && run.HopCount > budget.MaxHops {
		return fmt.Errorf("%w: hopCount %d > maxHops %d", ErrLoopLimitExceeded, run.HopCount, budget.MaxHops)
	}
	if budget.MaxStepsPerRun > 0 && executedSteps > budget.MaxStepsPerRun {
		return fmt.Errorf("%w: executed steps %d > maxStepsPerRun %d", ErrBudgetExceeded, executedSteps, budget.MaxStepsPerRun)
	}
	if budget.MaxTokensPerRun > 0 && run.Usage.TotalTokens > budget.MaxTokensPerRun {
		return fmt.Errorf("%w: run tokens %d > maxTokensPerRun %d", ErrBudgetExceeded, run.Usage.TotalTokens, budget.MaxTokensPerRun)
	}
	if budget.DailyTokenLimit > 0 && dailyUsage.TotalTokens+run.Usage.TotalTokens > budget.DailyTokenLimit {
		return fmt.Errorf("%w: daily tokens %d > dailyTokenLimit %d", ErrBudgetExceeded, dailyUsage.TotalTokens+run.Usage.TotalTokens, budget.DailyTokenLimit)
	}
	if budget.DailyCostUsdLimit > 0 && dailyUsage.CostUsd+run.Usage.CostUsd > budget.DailyCostUsdLimit {
		return fmt.Errorf("%w: daily cost %.4f > dailyCostUsdLimit %.4f", ErrBudgetExceeded, dailyUsage.CostUsd+run.Usage.CostUsd, budget.DailyCostUsdLimit)
	}
	return nil
}
