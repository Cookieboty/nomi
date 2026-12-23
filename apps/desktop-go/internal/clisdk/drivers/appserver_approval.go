package drivers

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// codexElicitationKind：请求体在 params.request 上。工具审批（codex_approval_kind）走允许 / 拒绝。
func codexElicitationKind(params Json) (mode string, approval bool) {
	body := params
	if req, ok := params.Get("request").(*util.Obj); ok && req != nil &&
		(req.Has("mode") || req.Has("requestedSchema") || req.Has("message")) {
		body = req
	}
	mode, _ = body.Get("mode").(string)
	meta, _ := body.Get("_meta").(*util.Obj)
	if meta == nil {
		meta, _ = body.Get("meta").(*util.Obj)
	}
	if meta != nil && meta.Get("codex_approval_kind") == "mcp_tool_call" {
		approval = true
	}
	return mode, approval
}

func elicitationBodyObj(params Json) *util.Obj {
	if params == nil {
		return nil
	}
	if req, ok := params.Get("request").(*util.Obj); ok && req != nil &&
		(req.Has("mode") || req.Has("requestedSchema") || req.Has("message")) {
		return req
	}
	return params
}

func elicitationPersistAllowsAlways(params Json) bool {
	body := elicitationBodyObj(params)
	if body == nil {
		return false
	}
	meta, _ := body.Get("_meta").(*util.Obj)
	if meta == nil {
		meta, _ = body.Get("meta").(*util.Obj)
	}
	if meta == nil {
		return false
	}
	switch v := meta.Get("persist").(type) {
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "always")
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && strings.EqualFold(strings.TrimSpace(s), "always") {
				return true
			}
		}
	}
	return false
}

func firstAllowNetworkAmendment(params Json) Json {
	if params == nil {
		return nil
	}
	list, _ := params.Get("proposedNetworkPolicyAmendments").([]any)
	for _, raw := range list {
		o := util.AsObj(raw)
		if o != nil && strings.EqualFold(util.Str(o.Get("action")), "allow") {
			return o.Clone()
		}
	}
	return nil
}

func buildCodexApprovalOptions(method string, params Json, elicitation bool) []any {
	if elicitation {
		opts := []any{
			O("id", "accept", "kind", "allow_once", "name", "Allow once"),
			O("id", "accept_session", "kind", "allow_always", "name", "Allow for this session"),
		}
		if elicitationPersistAllowsAlways(params) {
			opts = append(opts, O("id", "accept_always", "kind", "allow_always", "name", "Always allow"))
		}
		return append(opts, O("id", "decline", "kind", "reject_once", "name", "Deny"))
	}
	switch method {
	case "item/commandExecution/requestApproval":
		opts := []any{
			O("id", "accept", "kind", "allow_once", "name", "Allow once"),
			O("id", "acceptForSession", "kind", "allow_always", "name", "Allow for this session"),
		}
		if params != nil && params.Get("proposedExecpolicyAmendment") != nil {
			opts = append(opts, O("id", "acceptWithExecpolicyAmendment", "kind", "allow_always", "name", "Always allow similar commands"))
		}
		if firstAllowNetworkAmendment(params) != nil {
			opts = append(opts, O("id", "applyNetworkPolicyAmendment", "kind", "allow_always", "name", "Always allow network host"))
		}
		return append(opts, O("id", "decline", "kind", "reject_once", "name", "Deny"))
	case "item/fileChange/requestApproval":
		return []any{
			O("id", "accept", "kind", "allow_once", "name", "Allow once"),
			O("id", "acceptForSession", "kind", "allow_always", "name", "Allow for this session"),
			O("id", "decline", "kind", "reject_once", "name", "Deny"),
		}
	case "item/permissions/requestApproval":
		return []any{
			O("id", "scope_turn", "kind", "allow_once", "name", "Allow for this turn"),
			O("id", "scope_session", "kind", "allow_always", "name", "Allow for this session"),
			O("id", "decline", "kind", "reject_once", "name", "Deny"),
		}
	default:
		return []any{
			O("id", "accept", "kind", "allow_once", "name", "Allow once"),
			O("id", "decline", "kind", "reject_once", "name", "Deny"),
		}
	}
}

// Cache only equivalent consent requests. Display text is clipped, and persist
// describes the available choices rather than the operation being authorized.
func elicitationScope(params Json) string {
	server, _ := params.Get("serverName").(string)
	body := elicitationBodyObj(params)
	if strings.TrimSpace(server) == "" || body == nil {
		return ""
	}
	scope := body.Clone()
	for _, name := range []string{"_meta", "meta"} {
		if meta, ok := scope.Get(name).(*util.Obj); ok {
			fields := meta.Clone()
			fields.Delete("persist")
			scope.Set(name, fields)
		}
	}
	return util.Stringify([]any{server, params.Get("threadId"), scope})
}

func offeredAllowOption(options []any, id string) bool {
	for _, raw := range options {
		opt := util.AsObj(raw)
		if opt.Get("id") == id {
			return opt.Get("kind") == "allow_once" || opt.Get("kind") == "allow_always"
		}
	}
	return false
}

// A supplied option only narrows an affirmative decision. It can never
// override cancellation or denial from desktop or mobile clients.
func permissionDecision(answer Json) string {
	switch answer.Get("decision") {
	case "cancel":
		return "cancel"
	case "allow":
		return "accept"
	default:
		return "decline"
	}
}
