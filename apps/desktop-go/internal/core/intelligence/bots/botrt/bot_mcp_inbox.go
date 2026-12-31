package botrt

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func buildBotInboxMcpTools(
	needBots func() (*bots.Service, error),
	guardMutate func(context.Context) error,
	fail func(code, msg string) *util.Obj,
) []tools.Definition {
	return []tools.Definition{
		{
			Name:        "bot_inbox",
			Description: "List HITL approval items in the Bot inbox (pending by default).",
			ReadOnly:    true,
			Input: schemaProps(
				"botId", strProp("Optional Bot ID or unique name filter."),
				"status", strProp("Optional status filter: pending (default), approved, rejected, aborted, all."),
			),
			Execute: func(_ context.Context, in any, _ tools.ExecContext) (any, error) {
				svc, err := needBots()
				if err != nil {
					return fail("unavailable", err.Error()), nil
				}
				o := util.AsObj(in)
				botID := objStr(o, "botId")
				if botID != "" {
					b, err := resolveBotByIDOrName(svc, botID)
					if err != nil {
						return fail("not_found", err.Error()), nil
					}
					botID = b.ID
				}
				status := objStr(o, "status")
				if status == "" {
					status = bots.HITLPending
				} else if status == "all" {
					status = ""
				}
				items, err := svc.ListInbox(botID, status)
				if err != nil {
					return fail("internal_error", err.Error()), nil
				}
				if items == nil {
					items = []bots.HITLInboxItem{}
				}
				return toUtilObj(map[string]any{"ok": true, "items": items}), nil
			},
		},
		{
			Name:        "bot_resolve_inbox",
			Description: "Approve, reject with feedback, or abort a pending Bot HITL inbox item. Delegated runs cannot self-approve.",
			Input: schemaProps(
				"inboxId", strProp("Pending HITL inbox item ID."),
				"action", strProp("Action: approve, reject_with_feedback, or abort."),
				"feedback", strProp("Optional feedback message when rejecting."),
			),
			Execute: func(ctx context.Context, in any, _ tools.ExecContext) (any, error) {
				if err := guardMutate(ctx); err != nil {
					return fail("forbidden", err.Error()), nil
				}
				svc, err := needBots()
				if err != nil {
					return fail("unavailable", err.Error()), nil
				}
				o := util.AsObj(in)
				inboxID := objStr(o, "inboxId")
				if inboxID == "" {
					return fail("bad_input", "inboxId is required"), nil
				}
				action := objStr(o, "action")
				if action == "" {
					action = bots.HITLActionApprove
				}
				res := bots.HITLResolution{
					Action:   action,
					Feedback: objStr(o, "feedback"),
				}
				item, err := svc.ResolveInbox(ctx, inboxID, res)
				if err != nil {
					return fail("resolve_failed", err.Error()), nil
				}
				return toUtilObj(map[string]any{"ok": true, "item": item}), nil
			},
		},
	}
}
