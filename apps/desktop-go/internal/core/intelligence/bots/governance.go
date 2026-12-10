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

func isReadOnlyAction(action string) bool {
	a := strings.ToLower(strings.TrimSpace(action))
	return strings.HasSuffix(a, ".read") ||
		strings.HasSuffix(a, ".list") ||
		strings.HasSuffix(a, ".get") ||
		strings.HasSuffix(a, ".query") ||
		a == "email.draft.create"
}

// CheckActionPolicy enforces NeverCapabilities, SafeOutputs rules, and taint-based escalation.
func CheckActionPolicy(action string, caps CapabilityGrant, tainted bool) (string, error) {
	return CheckActionPolicyWithConn(action, "", caps, tainted)
}

// CheckActionPolicyWithConn also enforces explicit CapabilityGrant.Connections allowlisting.
func CheckActionPolicyWithConn(action, connectionID string, caps CapabilityGrant, tainted bool) (string, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return SafeModeDeny, fmt.Errorf("%w: empty action", ErrActionDenied)
	}
	for _, nev := range connections.NeverCapabilities {
		if strings.EqualFold(nev, action) {
			return SafeModeDeny, fmt.Errorf("%w: %s", ErrNeverCapability, action)
		}
	}
	effectiveConnID := strings.TrimSpace(connectionID)
	if effectiveConnID == "" && strings.HasPrefix(strings.ToLower(action), "mcp.") && len(caps.Connections) > 0 {
		effectiveConnID = "mcp"
	}
	if effectiveConnID != "" {
		if !hasConnectionGrant(effectiveConnID, action, caps) {
			return SafeModeDeny, fmt.Errorf("%w: connection %q action %q not granted", ErrActionDenied, effectiveConnID, action)
		}
	}

	mode := SafeModeRequireApproval
	if isReadOnlyAction(action) {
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
	// Spec §3.4: write operations under external taint CANNOT bypass require_approval.
	if tainted && !isReadOnlyAction(action) {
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
