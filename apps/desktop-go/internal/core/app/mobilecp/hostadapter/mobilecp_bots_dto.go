package hostadapter

import (
	"encoding/json"
	"reflect"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

func boundMobileValue(v any, depth int) any {
	if depth > 4 {
		return truncateRunes(toStringValue(v), 200)
	}
	switch x := v.(type) {
	case string:
		return truncateRunes(x, 600)
	case []any:
		limit := len(x)
		if limit > 20 {
			limit = 20
		}
		out := make([]any, 0, limit)
		for _, item := range x[:limit] {
			out = append(out, boundMobileValue(item, depth+1))
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		count := 0
		for k, val := range x {
			if count >= 24 {
				break
			}
			out[k] = boundMobileValue(val, depth+1)
			count++
		}
		return out
	default:
		return v
	}
}

func toStringValue(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func sanitizeMobileImpactDiff(targetAction string, diff map[string]any) map[string]any {
	if targetAction == "bot.desktop_handoff" && len(diff) > 0 {
		out := map[string]any{}
		if app, ok := diff["app"].(string); ok && app != "" {
			out["app"] = truncateRunes(app, 80)
		}
		if reason, ok := diff["reason"].(string); ok && reason != "" {
			out["reason"] = truncateRunes(reason, 400)
		}
		if op, ok := diff["operation"].(string); ok && op != "" {
			out["operation"] = truncateRunes(op, 120)
		}
		if completed, ok := diff["completed"]; ok {
			out["completed"] = completed
		}
		if plan, ok := diff["plan"]; ok {
			out["plan"] = boundMobileValue(plan, 1)
		}
		return out
	}
	if targetAction != "bot.multi_project_review" || len(diff) == 0 {
		if len(diff) == 0 {
			return diff
		}
		return boundMobileValue(diff, 0).(map[string]any)
	}
	out := map[string]any{}
	if s, ok := diff["summary"].(string); ok {
		out["summary"] = truncateRunes(s, 800)
	}
	if agg, ok := diff["aggregateStatus"].(string); ok {
		out["aggregateStatus"] = agg
	}
	var rawProjs []map[string]any
	if raw, ok := diff["projects"]; ok {
		if data, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(data, &rawProjs)
		}
	}
	if len(rawProjs) > 0 {
		projs := make([]map[string]any, 0, len(rawProjs))
		for _, pm := range rawProjs {
			var files []any
			if rawFiles, ok := pm["changedFiles"]; ok {
				if data, err := json.Marshal(rawFiles); err == nil {
					_ = json.Unmarshal(data, &files)
				}
			}
			limit := len(files)
			if limit > 20 {
				limit = 20
			}
			total := len(files)
			if c, ok := pm["changedFileCount"].(float64); ok && int(c) > total {
				total = int(c)
			}
			entry := map[string]any{
				"projectId":        pm["projectId"],
				"projectName":      pm["projectName"],
				"baseBranch":       pm["baseBranch"],
				"branchName":       pm["branchName"],
				"status":           pm["status"],
				"changedFileCount": total,
				"changedFiles":     files[:limit],
			}
			if ts, ok := pm["testSummary"].(string); ok && ts != "" {
				entry["testSummary"] = truncateRunes(ts, 400)
			}
			if cm, ok := pm["conflictMsg"].(string); ok && cm != "" {
				entry["conflictMsg"] = truncateRunes(cm, 400)
			}
			projs = append(projs, entry)
		}
		out["projects"] = projs
	}
	return out
}

// ToBotInboxItemView converts a HITL inbox item into a mobilecp view DTO.
func ToBotInboxItemView(item bots.HITLInboxItem, botName string) mobilecp.BotInboxItemView {
	return toBotInboxItemView(item, botName)
}

func toBotInboxItemView(item bots.HITLInboxItem, botName string) mobilecp.BotInboxItemView {
	allowed := append([]string{}, item.AllowedActions...)
	if len(allowed) == 0 {
		allowed = []string{bots.HITLActionApprove, bots.HITLActionEditPayload, bots.HITLActionRejectWithFeedback, bots.HITLActionAbort}
	}
	sanitized := sanitizeMobileImpactDiff(item.TargetAction, item.ImpactDiff)
	return mobilecp.BotInboxItemView{
		ID:                item.ID,
		BotID:             item.BotID,
		BotName:           botName,
		RunID:             item.RunID,
		NodeID:            item.NodeID,
		Title:             item.Title,
		TargetAction:      item.TargetAction,
		Status:            item.Status,
		TriggerKind:       item.Provenance.TriggerKind,
		CausationID:       item.Provenance.CausationID,
		Summary:           truncateRunes(item.Provenance.Summary, 1000),
		Tainted:           item.Provenance.Tainted,
		ImpactDiff:        sanitized,
		ImpactDiffClipped: !reflect.DeepEqual(item.ImpactDiff, sanitized),
		AllowedActions:    allowed,
		CreatedAt:         item.CreatedAt,
	}
}

func fallbackInboxStatusForAction(action string) string {
	switch action {
	case bots.HITLActionRejectWithFeedback, bots.HITLActionAbort:
		return bots.HITLRejected
	case bots.HITLActionEditPayload:
		return bots.HITLEdited
	default:
		return bots.HITLApproved
	}
}
