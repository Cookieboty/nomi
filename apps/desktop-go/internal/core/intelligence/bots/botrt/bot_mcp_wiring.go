package botrt

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/google/uuid"
)

func buildBotMcpTools(d botMcpDeps) []tools.Definition {
	needBots := func() (*bots.Service, error) {
		if d.Bots == nil {
			return nil, errors.New("bot service unavailable")
		}
		svc := d.Bots()
		if svc == nil || svc.Store == nil {
			return nil, errors.New("bot service not ready")
		}
		return svc, nil
	}
	guardMutate := func(ctx context.Context) error {
		if d.IsDelegatedTab != nil && d.IsDelegatedTab(ctx) {
			return errors.New("delegated child tasks and bot runs cannot create, modify, or trigger bots")
		}
		return nil
	}
	fail := func(code, msg string) *util.Obj {
		return util.NewObj("ok", false, "error", util.NewObj("code", code, "message", msg))
	}

	defs := []tools.Definition{
		{
			Name:        "bot_list",
			Description: "List Nomi Bots with their runtime, triggers, schedule mode, enabled state, and active run/approval counts.",
			ReadOnly:    true,
			Input: schemaProps(
				"enabledOnly", boolProp("Only return enabled bots."),
				"query", strProp("Optional case-insensitive substring filter over id, name, or description."),
			),
			Execute: func(_ context.Context, in any, _ tools.ExecContext) (any, error) {
				svc, err := needBots()
				if err != nil {
					return fail("unavailable", err.Error()), nil
				}
				o := util.AsObj(in)
				enabledOnly, _ := objBool(o, "enabledOnly")
				q := strings.ToLower(objStr(o, "query"))
				all, err := svc.ListBots()
				if err != nil {
					return fail("internal_error", err.Error()), nil
				}
				activeRuns, _ := svc.Store.ActiveRuns()
				pendingInbox, _ := svc.ListInbox("", bots.HITLPending)
				activeByBot := map[string]int{}
				for _, r := range activeRuns {
					activeByBot[r.BotID]++
				}
				inboxByBot := map[string]int{}
				for _, it := range pendingInbox {
					inboxByBot[it.BotID]++
				}
				items := make([]any, 0, len(all))
				for _, b := range all {
					if enabledOnly && !b.Enabled {
						continue
					}
					if q != "" && !strings.Contains(strings.ToLower(b.ID+" "+b.Name+" "+b.Description), q) {
						continue
					}
					items = append(items, toUtilObj(map[string]any{
						"id":                b.ID,
						"name":              b.Name,
						"description":       b.Description,
						"enabled":           b.Enabled,
						"runtime":           b.EffectiveRuntime(),
						"triggers":          b.Triggers,
						"scheduleMode":      b.SchedulePolicy.Mode,
						"workflows":         b.Workflows,
						"activeRunCount":    activeByBot[b.ID],
						"pendingInboxCount": inboxByBot[b.ID],
					}))
				}
				return util.NewObj("ok", true, "bots", items), nil
			},
		},
		{
			Name:        "bot_get",
			Description: "Inspect a Nomi Bot by ID or unique name, including its DAG playbook, recent runs, and pending approvals.",
			ReadOnly:    true,
			Input:       schemaProps("botId", strProp("Bot ID or unique Bot name.")),
			Execute: func(_ context.Context, in any, _ tools.ExecContext) (any, error) {
				svc, err := needBots()
				if err != nil {
					return fail("unavailable", err.Error()), nil
				}
				o := util.AsObj(in)
				bot, err := resolveBotByIDOrName(svc, objStr(o, "botId"))
				if err != nil {
					return fail("not_found", err.Error()), nil
				}
				runs, _ := svc.ListRuns(bot.ID, 5)
				inbox, _ := svc.ListInbox(bot.ID, bots.HITLPending)
				return toUtilObj(map[string]any{
					"ok":           true,
					"bot":          bot,
					"recentRuns":   runs,
					"pendingInbox": inbox,
				}), nil
			},
		},
		{
			Name:        "bot_generate",
			Description: "Compile a natural-language description into a validated Nomi Bot DAG draft without saving it.",
			ReadOnly:    true,
			Input: schemaProps(
				"prompt", strProp("Natural-language description of what the Bot should do and when it should run."),
				"name", strProp("Optional Bot name override."),
				"cli", strProp("Optional CLI runtime id (e.g. claude, codex, gemini, grok)."),
				"source", strProp("Optional CLI source: official, local, or thirdParty."),
				"accountId", strProp("Optional official account ID."),
				"model", strProp("Optional CLI model override."),
				"reasoningEffort", strProp("Optional CLI reasoning effort."),
				"modelRef", strProp("Optional Nomi gateway model reference (provider/model)."),
				"cron", strProp("Optional 5-field local cron expression."),
				"everyMinutes", intProp("Optional schedule interval in minutes."),
			),
			Execute: func(ctx context.Context, in any, _ tools.ExecContext) (any, error) {
				o := util.AsObj(in)
				prompt := objStr(o, "prompt")
				if prompt == "" {
					return fail("bad_input", "prompt is required"), nil
				}
				reqRT, err := parseRuntimeFromObj(o, nil)
				if err != nil {
					return fail("bad_input", err.Error()), nil
				}
				spec, val, _, err := compileBotWithDeps(ctx, prompt, reqRT, d)
				if err != nil {
					return fail("compile_failed", err.Error()), nil
				}
				if name := objStr(o, "name"); name != "" {
					spec.Name = name
				}
				everyMin, hasEvery := objInt(o, "everyMinutes")
				spec.Triggers = applySchedulePatch(spec.Triggers, "", objStr(o, "cron"), everyMin, hasEvery)
				return toUtilObj(map[string]any{"ok": true, "bot": spec, "validation": val}), nil
			},
		},
		{
			Name:        "bot_runs",
			Description: "List recent execution runs for a specific Bot or all Bots.",
			ReadOnly:    true,
			Input: schemaProps(
				"botId", strProp("Optional Bot ID or unique name filter."),
				"limit", intProp("Maximum runs to return (default 20, max 100)."),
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
				limit, ok := objInt(o, "limit")
				if !ok || limit <= 0 {
					limit = 20
				}
				if limit > 100 {
					limit = 100
				}
				runs, err := svc.ListRuns(botID, limit)
				if err != nil {
					return fail("internal_error", err.Error()), nil
				}
				out := make([]any, 0, len(runs))
				for _, r := range runs {
					var dur int64
					if r.FinishedAt != nil && *r.FinishedAt >= r.StartedAt {
						dur = *r.FinishedAt - r.StartedAt
					}
					reply := ""
					if det, derr := svc.GetRunDetail(r.ID); derr == nil {
						reply = extractBotRunReply(det)
					}
					out = append(out, toUtilObj(map[string]any{
						"id":          r.ID,
						"botId":       r.BotID,
						"status":      r.Status,
						"triggerKind": r.TriggerKind,
						"startedAt":   r.StartedAt,
						"finishedAt":  r.FinishedAt,
						"durationMs":  dur,
						"usage":       r.Usage,
						"reply":       reply,
						"error":       r.Error,
					}))
				}
				return util.NewObj("ok", true, "runs", out), nil
			},
		},
		{
			Name:        "bot_run_detail",
			Description: "Get step-by-step checkpoints, output, and pending approvals for a Bot run.",
			ReadOnly:    true,
			Input:       schemaProps("runId", strProp("Bot run ID.")),
			Execute: func(_ context.Context, in any, _ tools.ExecContext) (any, error) {
				svc, err := needBots()
				if err != nil {
					return fail("unavailable", err.Error()), nil
				}
				runID := objStr(util.AsObj(in), "runId")
				if runID == "" {
					return fail("bad_input", "runId is required"), nil
				}
				det, err := svc.GetRunDetail(runID)
				if err != nil {
					return fail("not_found", err.Error()), nil
				}
				inbox, _ := svc.ListInbox(det.Run.BotID, bots.HITLPending)
				var runInbox []bots.HITLInboxItem
				for _, it := range inbox {
					if it.RunID == runID {
						runInbox = append(runInbox, it)
					}
				}
				return toUtilObj(map[string]any{
					"ok":           true,
					"run":          det.Run,
					"reply":        extractBotRunReply(det),
					"checkpoints":  det.Checkpoints,
					"pendingInbox": runInbox,
				}), nil
			},
		},
		{
			Name:        "bot_create",
			Description: "Create a Nomi Bot from a natural-language prompt, role text, or explicit PlaybookDAG. Dangerous capabilities are stripped automatically.",
			Input: schemaProps(
				"name", strProp("Optional Bot display name."),
				"prompt", strProp("Natural-language workflow description to compile into a DAG."),
				"role", strProp("Persona/system instruction for a simple 2-node starter Bot."),
				"playbook", objProp("Optional explicit PlaybookDAG object."),
				"triggerKind", strProp("manual (default) or schedule."),
				"cron", strProp("Optional 5-field local cron expression (implies schedule trigger)."),
				"everyMinutes", intProp("Optional interval in minutes (implies schedule trigger)."),
				"scheduleMode", strProp("Optional mode: serial, concurrent, batch, reactive."),
				"cli", strProp("Optional CLI runtime id (claude, codex, gemini, grok, etc.)."),
				"source", strProp("Optional CLI source: official, local, or thirdParty."),
				"accountId", strProp("Optional official account ID."),
				"model", strProp("Optional CLI model override."),
				"reasoningEffort", strProp("Optional CLI reasoning effort."),
				"modelRef", strProp("Optional Nomi gateway model reference."),
				"projectId", strProp("Optional registered workspace project ID."),
				"enable", boolProp("Enable the Bot after creation (refused if external triggers lack connectors)."),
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
				reqRT, err := parseRuntimeFromObj(o, nil)
				if err != nil {
					return fail("bad_input", err.Error()), nil
				}
				projectID := objStr(o, "projectId")
				if err := validateBotProjectID(svc, projectID); err != nil {
					return fail("bad_input", err.Error()), nil
				}
				prompt := objStr(o, "prompt")
				role := objStr(o, "role")
				name := objStr(o, "name")
				triggerKind := objStr(o, "triggerKind")
				cron := objStr(o, "cron")
				everyMin, hasEvery := objInt(o, "everyMinutes")
				rawPlaybook := o.Get("playbook")

				var spec bots.BotSpec
				var val bots.ValidationResult
				hasCompiled := false
				if prompt != "" && rawPlaybook == nil {
					compiled, cval, _, cerr := compileBotWithDeps(ctx, prompt, reqRT, d)
					if cerr != nil {
						return fail("compile_failed", cerr.Error()), nil
					}
					spec = compiled
					val = cval
					hasCompiled = true
				} else if rawPlaybook != nil {
					pbBytes, merr := json.Marshal(rawPlaybook)
					if merr != nil || json.Unmarshal(pbBytes, &spec.Playbook) != nil {
						return fail("bad_input", "invalid playbook object"), nil
					}
					spec.ID = "bot-" + uuid.NewString()[:8]
					spec.Runtime = reqRT
					spec.Triggers = applySchedulePatch(nil, nonEmptyStr(triggerKind, "manual"), cron, everyMin, hasEvery)
				} else {
					tk := nonEmptyStr(triggerKind, "manual")
					if cron != "" || (hasEvery && everyMin > 0) {
						tk = "schedule"
					}
					effRT := reqRT
					if effRT == nil && (d.HasGatewayModel == nil || !d.HasGatewayModel()) && d.DefaultCLI != nil {
						effRT = d.DefaultCLI()
					}
					spec.ID = "bot-" + uuid.NewString()[:8]
					spec.Description = role
					spec.Runtime = effRT
					spec.Triggers = applySchedulePatch(nil, tk, cron, everyMin, hasEvery)
					spec.Playbook = buildStarterBotPlaybook(role, tk, effRT)
				}
				if name != "" {
					spec.Name = name
				}
				if spec.Name == "" {
					spec.Name = "Bot " + uuid.NewString()[:4]
				}
				if sm := objStr(o, "scheduleMode"); sm != "" {
					spec.SchedulePolicy.Mode = sm
				}
				spec.Triggers = applySchedulePatch(spec.Triggers, triggerKind, cron, everyMin, hasEvery)
				// Security sanitization: never accept caller-supplied paths, computer, safeOutputs, or connections.
				delEnabled := false
				pOps := projectID != ""
				spec.Capabilities = bots.CapabilityGrant{
					Delegation: &delEnabled,
					ProjectOps: &pOps,
				}
				if projectID != "" {
					spec.Capabilities.ProjectID = projectID
				}
				if spec.Runtime != nil && spec.Runtime.Kind == "cli" && spec.Runtime.Cli != "" {
					delEnabled = true
					spec.Capabilities.AllowedCustomAgents = []string{spec.Runtime.Cli}
				}
				wantEnable, hasEnable := objBool(o, "enable")
				if !hasEnable {
					wantEnable = !hasCompiled && !hasUnboundExternalTrigger(spec.Triggers) && len(spec.Triggers) > 0 && spec.Triggers[0].Kind == "manual"
				}
				if wantEnable && hasUnboundExternalTrigger(spec.Triggers) {
					wantEnable = false
				}
				spec.Enabled = wantEnable
				saved, err := svc.CreateBot(spec)
				if err != nil {
					return fail("create_failed", err.Error()), nil
				}
				return toUtilObj(map[string]any{"ok": true, "bot": saved, "validation": val}), nil
			},
		},
		{
			Name:        "bot_update",
			Description: "Update an existing Bot's name, description, runtime, schedule, playbook prompt, project binding, or enabled state while preserving existing capability grants.",
			Input: schemaProps(
				"botId", strProp("Bot ID or unique name."),
				"name", strProp("New display name."),
				"description", strProp("New description."),
				"prompt", strProp("Optional natural-language workflow description to recompile the playbook."),
				"enabled", boolProp("Enable or disable the Bot."),
				"cron", strProp("Optional 5-field local cron expression."),
				"everyMinutes", intProp("Optional schedule interval in minutes."),
				"scheduleMode", strProp("Optional mode: serial, concurrent, batch, reactive."),
				"cli", strProp("Optional CLI runtime id."),
				"source", strProp("Optional CLI source: official, local, or thirdParty."),
				"accountId", strProp("Optional official account ID."),
				"model", strProp("Optional CLI model override."),
				"reasoningEffort", strProp("Optional CLI reasoning effort."),
				"modelRef", strProp("Optional Nomi gateway model reference."),
				"projectId", strProp("Optional registered workspace project ID (empty string unbinds)."),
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
				bot, err := resolveBotByIDOrName(svc, objStr(o, "botId"))
				if err != nil {
					return fail("not_found", err.Error()), nil
				}
				reqRT, err := parseRuntimeFromObj(o, bot.Runtime)
				if err != nil {
					return fail("bad_input", err.Error()), nil
				}
				if o.Has("name") {
					if v := objStr(o, "name"); v != "" {
						bot.Name = v
					}
				}
				if o.Has("description") {
					bot.Description = objStr(o, "description")
				}
				if prompt := objStr(o, "prompt"); prompt != "" {
					compiled, _, _, cerr := compileBotWithDeps(ctx, prompt, reqRT, d)
					if cerr != nil {
						return fail("compile_failed", cerr.Error()), nil
					}
					bot.Playbook = compiled.Playbook
					bot.Triggers = compiled.Triggers
					bot.SchedulePolicy = compiled.SchedulePolicy
				}
				if reqRT != nil {
					bot.Runtime = reqRT
					if reqRT.Kind == "cli" && reqRT.Cli != "" && !slices.Contains(bot.Capabilities.AllowedCustomAgents, reqRT.Cli) {
						bot.Capabilities.AllowedCustomAgents = append(bot.Capabilities.AllowedCustomAgents, reqRT.Cli)
					}
				}
				if sm := objStr(o, "scheduleMode"); sm != "" {
					bot.SchedulePolicy.Mode = sm
				}
				everyMin, hasEvery := objInt(o, "everyMinutes")
				cron := objStr(o, "cron")
				if cron != "" || hasEvery {
					bot.Triggers = applySchedulePatch(bot.Triggers, "", cron, everyMin, hasEvery)
				}
				if o.Has("projectId") {
					pid := objStr(o, "projectId")
					if err := validateBotProjectID(svc, pid); err != nil {
						return fail("bad_input", err.Error()), nil
					}
					bot.Capabilities.ProjectID = pid
				}
				if en, hasEn := objBool(o, "enabled"); hasEn {
					if en && hasUnboundExternalTrigger(bot.Triggers) {
						return fail("bad_input", "cannot enable bot with unbound external triggers"), nil
					}
					bot.Enabled = en
				}
				saved, err := svc.UpdateBot(bot)
				if err != nil {
					return fail("update_failed", err.Error()), nil
				}
				return toUtilObj(map[string]any{"ok": true, "bot": saved}), nil
			},
		},
		{
			Name:        "bot_trigger",
			Description: "Manually trigger a Nomi Bot run. Set wait=true to wait for completion or HITL approval.",
			Input: schemaProps(
				"botId", strProp("Bot ID or unique name."),
				"message", strProp("Optional message text to send to the Bot."),
				"payload", objProp("Optional structured JSON payload."),
				"workflowId", strProp("Optional attached workflow ID."),
				"wait", boolProp("Wait for completion or waiting_approval status."),
				"timeoutSec", intProp("Timeout in seconds when wait=true (default 60, max 1800)."),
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
				bot, err := resolveBotByIDOrName(svc, objStr(o, "botId"))
				if err != nil {
					return fail("not_found", err.Error()), nil
				}
				payload := map[string]any{}
				if rawPayload := o.Get("payload"); rawPayload != nil {
					if b, merr := json.Marshal(rawPayload); merr == nil {
						_ = json.Unmarshal(b, &payload)
					}
				}
				if msg := objStr(o, "message"); msg != "" {
					payload["message"] = msg
					payload["text"] = msg
				}
				run, err := svc.EnqueueTrigger(bots.TriggerEvent{
					BotID:       bot.ID,
					TriggerKind: "manual",
					WorkflowID:  objStr(o, "workflowId"),
					Payload:     payload,
				})
				if err != nil {
					return fail("trigger_failed", err.Error()), nil
				}
				wait, _ := objBool(o, "wait")
				if !wait || run == nil {
					return toUtilObj(map[string]any{"ok": true, "run": run}), nil
				}
				timeoutSec, ok := objInt(o, "timeoutSec")
				if !ok || timeoutSec <= 0 {
					timeoutSec = 60
				}
				if timeoutSec > 1800 {
					timeoutSec = 1800
				}
				deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)
				ticker := time.NewTicker(120 * time.Millisecond)
				defer ticker.Stop()
				for {
					det, derr := svc.GetRunDetail(run.ID)
					if derr == nil {
						st := det.Run.Status
						if st == bots.RunCompleted || st == bots.RunFailed || st == bots.RunCancelled || st == bots.RunDeadLettered || st == bots.RunWaitingApproval {
							return toUtilObj(map[string]any{
								"ok":              st == bots.RunCompleted || st == bots.RunWaitingApproval,
								"run":             det.Run,
								"reply":           extractBotRunReply(det),
								"checkpoints":     det.Checkpoints,
								"waitingApproval": st == bots.RunWaitingApproval,
							}), nil
						}
					}
					if time.Now().After(deadline) {
						return toUtilObj(map[string]any{
							"ok":       false,
							"timedOut": true,
							"run":      run,
						}), nil
					}
					select {
					case <-ctx.Done():
						return fail("cancelled", ctx.Err().Error()), nil
					case <-ticker.C:
					}
				}
			},
		},
		{
			Name:        "bot_cancel_run",
			Description: "Cancel an active or queued Bot run.",
			Input:       schemaProps("runId", strProp("Bot run ID to cancel.")),
			Execute: func(ctx context.Context, in any, _ tools.ExecContext) (any, error) {
				if err := guardMutate(ctx); err != nil {
					return fail("forbidden", err.Error()), nil
				}
				svc, err := needBots()
				if err != nil {
					return fail("unavailable", err.Error()), nil
				}
				runID := objStr(util.AsObj(in), "runId")
				if runID == "" {
					return fail("bad_input", "runId is required"), nil
				}
				run, err := svc.CancelSelectedRun(runID, true)
				if err != nil {
					return fail("cancel_failed", err.Error()), nil
				}
				return toUtilObj(map[string]any{"ok": true, "run": run}), nil
			},
		},
		{
			Name:        "bot_delete",
			Description: "Delete a Nomi Bot and its run history/ledger.",
			Input:       schemaProps("botId", strProp("Bot ID or unique name.")),
			Execute: func(ctx context.Context, in any, _ tools.ExecContext) (any, error) {
				if err := guardMutate(ctx); err != nil {
					return fail("forbidden", err.Error()), nil
				}
				svc, err := needBots()
				if err != nil {
					return fail("unavailable", err.Error()), nil
				}
				bot, err := resolveBotByIDOrName(svc, objStr(util.AsObj(in), "botId"))
				if err != nil {
					return fail("not_found", err.Error()), nil
				}
				if err := svc.DeleteBot(bot.ID); err != nil {
					return fail("delete_failed", err.Error()), nil
				}
				return util.NewObj("ok", true, "deleted", bot.ID), nil
			},
		},
	}
	return append(defs, buildBotInboxMcpTools(needBots, guardMutate, fail)...)
}

func (a *Runtime) botMcpDeps() botMcpDeps {
	return botMcpDeps{
		Bots: func() *bots.Service {
			return a.botsSvc
		},
		GenerateCLI: func(ctx context.Context, rt bots.BotRuntimeSpec, prompt string) (string, error) {
			return a.invokeHeadlessCLI(ctx, &rt, prompt, nil)
		},
		Complete: func(ctx context.Context, msgs []deps.Msg) (string, error) {
			if a.completeFn != nil {
				return a.completeFn(ctx, msgs)
			}
			return "", errors.New("chat model unavailable")
		},
		DefaultCLI:      a.defaultAuthenticatedCliRunner,
		HasGatewayModel: func() bool { return a.hasConfiguredGatewayModel("chat") },
		IsDelegatedTab:  a.isDelegatedCliContext,
	}
}

// wireBotCliMcp starts the dedicated loopback MCP endpoint used by `nomi bot ...` and `nomi bot mcp`,
// and attaches the same bot_* tool definitions to the managed nomi-context MCP server.
func (a *Runtime) wireBotCliMcp() func() {
	botTools := buildBotMcpTools(a.botMcpDeps())
	if a.appendContextFn != nil {
		a.appendContextFn(botTools)
	}

	srv := mcpserve.New(mcpserve.Options{
		Dir:          filepath.Join(a.userData, "harness", botCliMcpDir),
		ServerName:   botCliServerName,
		Instructions: "Manage, generate, schedule, and trigger Nomi Bots. Delegated child runs cannot mutate bots.",
		IsReadTool:   isBotReadTool,
		Tools:        botTools,
		Version:      hostports.AppVersion,
	})
	if err := srv.Start(); err != nil {
		log.Printf("[bot-cli-mcp] endpoint start failed: %v", err)
		return func() {}
	}
	if _, err := srv.Launch(botCliSessionID, "nomi-cli", false); err != nil {
		log.Printf("[bot-cli-mcp] session launch failed: %v", err)
		srv.Close()
		return func() {}
	}
	url, tok, ok := srv.SessionCredentials(botCliSessionID)
	tokenPath := botCliTokenPath(a.userData)
	if ok {
		if err := writeBotCliTokenAtomic(tokenPath, url, tok); err != nil {
			log.Printf("[bot-cli-mcp] write %s failed: %v", tokenPath, err)
		}
	}
	a.mcpSrv = srv
	return func() {
		_ = os.Remove(tokenPath)
		srv.Close()
		if a.mcpSrv == srv {
			a.mcpSrv = nil
		}
	}
}
