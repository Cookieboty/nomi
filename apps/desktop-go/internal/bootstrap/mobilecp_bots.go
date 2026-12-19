package bootstrap

// mobilecp_bots.go：手机控制面的 Bot 平台适配器、纯对话轻量创建、HITL 审批与事件桥接。
// 遵循分层隔离：mobilecp 只声明脱敏 DTO 与 botsExtensions 接口，本文件负责将 intelligence/bots
// 与 knowledgehandlers 的桌面真相源安全投影至手机控制面。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
)

const (
	mobileBotReplyMaxRunes      = 4000
	mobileBotCheckpointMaxRunes = 8000
)

func (m *mobilecpSessionSource) requireBots() (*bots.Service, error) {
	if m == nil || m.botsSvc == nil || m.botsSvc.Store == nil {
		return nil, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端 Bot 服务未就绪")
	}
	return m.botsSvc, nil
}

func mapMobileBotErr(err error) error {
	if err == nil {
		return nil
	}
	var ce *contract.Error
	if errors.As(err, &ce) {
		switch ce.Code {
		case "UNAVAILABLE":
			return mobilecp.NewError(mobilecp.CodeUnavailable, ce.Message)
		case "BOTS_NOT_FOUND", "NOT_FOUND":
			return mobilecp.NewError(mobilecp.CodeNotFound, ce.Message)
		default:
			return mobilecp.NewError(mobilecp.CodeBadInput, ce.Message)
		}
	}
	switch {
	case errors.Is(err, bots.ErrNotFound):
		return mobilecp.NewError(mobilecp.CodeNotFound, err.Error())
	case errors.Is(err, bots.ErrValidation), errors.Is(err, bots.ErrDisabled), errors.Is(err, bots.ErrInvalidResolution),
		errors.Is(err, bots.ErrCircuitOpen), errors.Is(err, bots.ErrLoopLimitExceeded), errors.Is(err, bots.ErrBudgetExceeded),
		errors.Is(err, bots.ErrVersionConflict), errors.Is(err, bots.ErrLeaseHeld):
		return mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	default:
		return mobilecp.NewError(mobilecp.CodeInternal, err.Error())
	}
}

func sanitizeBotIcon(icon string) string {
	icon = strings.TrimSpace(icon)
	if strings.HasPrefix(icon, "data:") {
		return "custom"
	}
	return icon
}

func truncateRunes(s string, max int) string {
	if max <= 0 || s == "" {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func marshalBoundedJSON(v any, maxRunes int) string {
	if v == nil {
		return ""
	}
	if str, ok := v.(string); ok {
		return truncateRunes(str, maxRunes)
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return truncateRunes(fmt.Sprint(v), maxRunes)
	}
	return truncateRunes(string(raw), maxRunes)
}

func isSimpleStarterBot(bot bots.BotSpec) bool {
	if len(bot.Playbook.Nodes) > 2 {
		return false
	}
	hasEdgeToReply := false
	for _, e := range bot.Playbook.Edges {
		if e.ID == "e_starter_1" && e.Target == "n_reply" {
			hasEdgeToReply = true
			break
		}
	}
	for _, n := range bot.Playbook.Nodes {
		if n.Type == bots.NodeTrigger {
			continue
		}
		if n.ID == "n_reply" && (n.Type == bots.NodeAgent || n.Type == bots.NodeLLM) && hasEdgeToReply {
			continue
		}
		return false
	}
	return true
}

func botNeedsRouting(bot bots.BotSpec) bool {
	return !isSimpleStarterBot(bot) || len(bot.Workflows) > 0
}

func triggerSummaryText(tr bots.TriggerSpec) string {
	switch tr.Kind {
	case "schedule":
		if m, ok := tr.Config["everyMinutes"].(float64); ok && m > 0 {
			return fmt.Sprintf("every %dm", int(m))
		}
		if expr, ok := tr.Config["cron"].(string); ok && strings.TrimSpace(expr) != "" {
			return strings.TrimSpace(expr)
		}
		return "schedule"
	case "github":
		if repo, ok := tr.Config["repo"].(string); ok && strings.TrimSpace(repo) != "" {
			return strings.TrimSpace(repo)
		}
	case "email":
		if folder, ok := tr.Config["folder"].(string); ok && strings.TrimSpace(folder) != "" {
			return strings.TrimSpace(folder)
		}
	case "blackboard_watch", "blackboard":
		if board, ok := tr.Config["boardId"].(string); ok && strings.TrimSpace(board) != "" {
			return strings.TrimSpace(board)
		}
	}
	return tr.Kind
}

func extractTriggerPrompt(payload any) string {
	m, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, k := range []string{"message", "text"} {
		if v, exists := m[k].(string); exists && strings.TrimSpace(v) != "" {
			return truncateRunes(strings.TrimSpace(v), mobileBotReplyMaxRunes)
		}
	}
	return ""
}

func extractOutputText(out any) string {
	if out == nil {
		return ""
	}
	if s, ok := out.(string); ok {
		return strings.TrimSpace(s)
	}
	if m, ok := out.(map[string]any); ok {
		for _, k := range []string{"output", "reply", "text", "summary", "message"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return marshalBoundedJSON(out, mobileBotReplyMaxRunes)
}

func extractRunReplyAndStats(svc *bots.Service, run bots.BotRun, withDetail bool) (reply string, steps int, durationMs int64) {
	if run.Status == bots.RunFailed || run.Status == bots.RunCancelled || run.Status == bots.RunDeadLettered {
		if strings.TrimSpace(run.Error) != "" {
			return truncateRunes(strings.TrimSpace(run.Error), mobileBotReplyMaxRunes), 0, 0
		}
	}
	if !withDetail || svc == nil {
		return "", 0, 0
	}
	cps, err := svc.Store.ListCheckpoints(run.ID)
	if err != nil {
		return "", 0, 0
	}
	steps = len(cps)
	for _, cp := range cps {
		durationMs += cp.DurationMs
	}
	for i := len(cps) - 1; i >= 0; i-- {
		if cps[i].Status == bots.StepFailed && strings.TrimSpace(cps[i].Error) != "" && reply == "" {
			reply = truncateRunes(strings.TrimSpace(cps[i].Error), mobileBotReplyMaxRunes)
		}
		if cps[i].Status == bots.StepCompleted && cps[i].Output != nil {
			if txt := extractOutputText(cps[i].Output); txt != "" {
				reply = truncateRunes(txt, mobileBotReplyMaxRunes)
				break
			}
		}
	}
	return reply, steps, durationMs
}

func toBotSummaryView(bot bots.BotSpec, pendingInbox, openDLQ, running int, lastPreview string, lastActivity int64) mobilecp.BotSummaryView {
	triggers := make([]mobilecp.BotTriggerSummary, 0, len(bot.Triggers))
	for _, tr := range bot.Triggers {
		triggers = append(triggers, mobilecp.BotTriggerSummary{
			Kind:    tr.Kind,
			Enabled: tr.Enabled,
			Summary: triggerSummaryText(tr),
		})
	}
	workflows := make([]mobilecp.BotWorkflowSummary, 0, len(bot.Workflows))
	for _, w := range bot.Workflows {
		workflows = append(workflows, mobilecp.BotWorkflowSummary{
			ID:          w.ID,
			Name:        w.Name,
			Description: w.Description,
		})
	}
	updatedAt := bot.UpdatedAt
	if lastActivity > updatedAt {
		updatedAt = lastActivity
	}
	return mobilecp.BotSummaryView{
		ID:                bot.ID,
		Name:              bot.Name,
		Description:       bot.Description,
		Icon:              sanitizeBotIcon(bot.Icon),
		Enabled:           bot.Enabled,
		ScheduleMode:      bot.SchedulePolicy.Mode,
		Routing:           botNeedsRouting(bot),
		Triggers:          triggers,
		Workflows:         workflows,
		PendingInboxCount: pendingInbox,
		OpenDLQCount:      openDLQ,
		RunningCount:      running,
		LastPreview:       truncateRunes(lastPreview, 160),
		UpdatedAt:         updatedAt,
	}
}

func toBotRunSummaryView(svc *bots.Service, run bots.BotRun, withDetail bool) mobilecp.BotRunSummaryView {
	reply, steps, dur := extractRunReplyAndStats(svc, run, withDetail)
	return mobilecp.BotRunSummaryView{
		ID:                  run.ID,
		BotID:               run.BotID,
		WorkflowID:          run.WorkflowID,
		WorkflowName:        run.WorkflowName,
		Status:              run.Status,
		TriggerKind:         run.TriggerKind,
		TriggerText:         extractTriggerPrompt(run.TriggerPayload),
		TaintedFromExternal: run.TaintedFromExternal,
		ReplyText:           reply,
		StepCount:           steps,
		DurationMs:          dur,
		TotalTokens:         run.Usage.TotalTokens,
		StartedAt:           run.StartedAt,
		FinishedAt:          run.FinishedAt,
		Error:               truncateRunes(run.Error, 1000),
	}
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
			out["plan"] = plan
		}
		return out
	}
	if targetAction != "bot.multi_project_review" || len(diff) == 0 {
		return diff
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
			entry := map[string]any{
				"projectId":        pm["projectId"],
				"projectName":      pm["projectName"],
				"baseBranch":       pm["baseBranch"],
				"branchName":       pm["branchName"],
				"status":           pm["status"],
				"changedFileCount": len(files),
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

func toBotInboxItemView(item bots.HITLInboxItem, botName string) mobilecp.BotInboxItemView {
	allowed := append([]string{}, item.AllowedActions...)
	if len(allowed) == 0 {
		allowed = []string{bots.HITLActionApprove, bots.HITLActionEditPayload, bots.HITLActionRejectWithFeedback, bots.HITLActionAbort}
	}
	return mobilecp.BotInboxItemView{
		ID:             item.ID,
		BotID:          item.BotID,
		BotName:        botName,
		RunID:          item.RunID,
		NodeID:         item.NodeID,
		Title:          item.Title,
		TargetAction:   item.TargetAction,
		Status:         item.Status,
		TriggerKind:    item.Provenance.TriggerKind,
		CausationID:    item.Provenance.CausationID,
		Summary:        truncateRunes(item.Provenance.Summary, 1000),
		Tainted:        item.Provenance.Tainted,
		ImpactDiff:     sanitizeMobileImpactDiff(item.TargetAction, item.ImpactDiff),
		AllowedActions: allowed,
		CreatedAt:      item.CreatedAt,
	}
}

// ───────────────────────── P0 方法实现 ─────────────────────────

func (m *mobilecpSessionSource) BotsList(ctx context.Context) (mobilecp.BotsListView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotsListView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotsListView{}, err
	}
	allBots, err := svc.ListBots()
	if err != nil {
		return mobilecp.BotsListView{}, mapMobileBotErr(err)
	}
	inbox, _ := svc.ListInbox("", bots.HITLPending)
	dlq, _ := svc.ListDLQ("", bots.DLQOpen)
	recentRuns, _ := svc.ListRuns("", 100)

	inboxByBot := map[string]int{}
	for _, it := range inbox {
		inboxByBot[it.BotID]++
	}
	dlqByBot := map[string]int{}
	for _, d := range dlq {
		dlqByBot[d.BotID]++
	}
	runningByBot := map[string]int{}
	latestRunByBot := map[string]bots.BotRun{}
	for _, r := range recentRuns {
		if r.Status == bots.RunQueued || r.Status == bots.RunRunning {
			runningByBot[r.BotID]++
		}
		if prev, exists := latestRunByBot[r.BotID]; !exists || r.StartedAt > prev.StartedAt {
			latestRunByBot[r.BotID] = r
		}
	}

	out := make([]mobilecp.BotSummaryView, 0, len(allBots))
	for _, b := range allBots {
		var preview string
		var lastAt int64
		if lr, ok := latestRunByBot[b.ID]; ok {
			lastAt = lr.StartedAt
			if lr.FinishedAt != nil && *lr.FinishedAt > lastAt {
				lastAt = *lr.FinishedAt
			}
			preview, _, _ = extractRunReplyAndStats(svc, lr, true)
			if preview == "" {
				preview = extractTriggerPrompt(lr.TriggerPayload)
			}
		}
		if turns, err := svc.Store.Dialogue(b.ID, 1); err == nil && len(turns) > 0 && turns[0].CreatedAt >= lastAt {
			lastAt = turns[0].CreatedAt
			preview = turns[0].Reply
		}
		out = append(out, toBotSummaryView(b, inboxByBot[b.ID], dlqByBot[b.ID], runningByBot[b.ID], preview, lastAt))
	}
	return mobilecp.BotsListView{
		Bots:              out,
		PendingInboxCount: len(inbox),
		OpenDLQCount:      len(dlq),
	}, nil
}

func (m *mobilecpSessionSource) BotsTimeline(ctx context.Context, botID string, limit int) (mobilecp.BotTimelineView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotTimelineView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotTimelineView{}, err
	}
	bot, err := svc.GetBot(botID)
	if err != nil {
		return mobilecp.BotTimelineView{}, mapMobileBotErr(err)
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	turns, err := svc.Store.Dialogue(botID, limit)
	if err != nil {
		return mobilecp.BotTimelineView{}, mapMobileBotErr(err)
	}
	runs, err := svc.ListRuns(botID, limit)
	if err != nil {
		return mobilecp.BotTimelineView{}, mapMobileBotErr(err)
	}
	inbox, err := svc.ListInbox(botID, bots.HITLPending)
	if err != nil {
		return mobilecp.BotTimelineView{}, mapMobileBotErr(err)
	}
	dlq, _ := svc.ListDLQ(botID, bots.DLQOpen)

	dialogueViews := make([]mobilecp.BotDialogueTurnView, 0, len(turns))
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		dialogueViews = append(dialogueViews, mobilecp.BotDialogueTurnView{
			ID:         t.ID,
			Message:    truncateRunes(t.Message, mobileBotReplyMaxRunes),
			Reply:      truncateRunes(t.Reply, mobileBotReplyMaxRunes),
			WorkflowID: t.WorkflowID,
			CreatedAt:  t.CreatedAt,
		})
	}

	runViews := make([]mobilecp.BotRunSummaryView, 0, len(runs))
	runningCount := 0
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Status == bots.RunQueued || r.Status == bots.RunRunning {
			runningCount++
		}
		withDetail := len(runs)-1-i < 16
		runViews = append(runViews, toBotRunSummaryView(svc, r, withDetail))
	}

	inboxViews := make([]mobilecp.BotInboxItemView, 0, len(inbox))
	for _, it := range inbox {
		inboxViews = append(inboxViews, toBotInboxItemView(it, bot.Name))
	}

	botSummary := toBotSummaryView(bot, len(inboxViews), len(dlq), runningCount, "", bot.UpdatedAt)
	return mobilecp.BotTimelineView{
		Bot:      botSummary,
		Routing:  botSummary.Routing,
		Dialogue: dialogueViews,
		Runs:     runViews,
		Inbox:    inboxViews,
	}, nil
}

func (m *mobilecpSessionSource) BotsChat(ctx context.Context, botID, message string, chatOnly bool) (mobilecp.BotDialogueTurnView, error) {
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotDialogueTurnView{}, err
	}
	turn, err := knowledgehandlers.AnswerBot(ctx, svc, m.botsComplete, botID, message, chatOnly)
	if err != nil {
		return mobilecp.BotDialogueTurnView{}, mapMobileBotErr(err)
	}
	return mobilecp.BotDialogueTurnView{
		ID:         turn.ID,
		Message:    turn.Message,
		Reply:      truncateRunes(turn.Reply, mobileBotReplyMaxRunes),
		WorkflowID: turn.WorkflowID,
		CreatedAt:  turn.CreatedAt,
	}, nil
}

func (m *mobilecpSessionSource) BotsTrigger(ctx context.Context, botID, message, workflowID string) (mobilecp.BotTriggerResult, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotTriggerResult{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotTriggerResult{}, err
	}
	payload := map[string]any{}
	if message != "" {
		payload["message"] = message
		payload["text"] = message
	}
	run, err := svc.EnqueueTrigger(bots.TriggerEvent{
		BotID:       botID,
		TriggerKind: "manual",
		WorkflowID:  workflowID,
		Payload:     payload,
	})
	if err != nil {
		return mobilecp.BotTriggerResult{}, mapMobileBotErr(err)
	}
	if run == nil {
		return mobilecp.BotTriggerResult{Buffered: true}, nil
	}
	v := toBotRunSummaryView(svc, *run, false)
	return mobilecp.BotTriggerResult{Run: &v}, nil
}

func (m *mobilecpSessionSource) BotsCancelRun(ctx context.Context, runID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return false, err
	}
	if _, err := svc.CancelRun(runID); err != nil {
		return false, mapMobileBotErr(err)
	}
	return true, nil
}

func (m *mobilecpSessionSource) BotsRunDetail(ctx context.Context, runID string) (mobilecp.BotRunDetailView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotRunDetailView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotRunDetailView{}, err
	}
	detail, err := svc.GetRunDetail(runID)
	if err != nil {
		return mobilecp.BotRunDetailView{}, mapMobileBotErr(err)
	}
	nodeMeta := map[string]bots.DAGNode{}
	if detail.Run.PlaybookSnapshot != nil {
		for _, n := range detail.Run.PlaybookSnapshot.Playbook.Nodes {
			nodeMeta[n.ID] = n
		}
	} else if b, err := svc.GetBot(detail.Run.BotID); err == nil {
		selected, selErr := b.SelectWorkflow(detail.Run.WorkflowID)
		if selErr != nil {
			selected = b
		}
		for _, n := range selected.Playbook.Nodes {
			nodeMeta[n.ID] = n
		}
	}

	cps := make([]mobilecp.BotStepCheckpointView, 0, len(detail.Checkpoints))
	for _, cp := range detail.Checkpoints {
		n := nodeMeta[cp.NodeID]
		cps = append(cps, mobilecp.BotStepCheckpointView{
			RunID:         cp.RunID,
			NodeID:        cp.NodeID,
			NodeType:      n.Type,
			NodeLabel:     n.Label,
			Attempt:       cp.Attempt,
			Status:        cp.Status,
			Input:         marshalBoundedJSON(cp.Input, mobileBotCheckpointMaxRunes),
			Output:        marshalBoundedJSON(cp.Output, mobileBotCheckpointMaxRunes),
			SelectedPorts: cp.SelectedPorts,
			StartedAt:     cp.StartedAt,
			FinishedAt:    cp.FinishedAt,
			DurationMs:    cp.DurationMs,
			TokensUsed:    cp.TokensUsed,
			Error:         truncateRunes(cp.Error, 1500),
		})
	}
	return mobilecp.BotRunDetailView{
		Run:         toBotRunSummaryView(svc, detail.Run, true),
		Checkpoints: cps,
	}, nil
}

func (m *mobilecpSessionSource) BotsInboxList(ctx context.Context, botID string) ([]mobilecp.BotInboxItemView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return nil, err
	}
	items, err := svc.ListInbox(botID, bots.HITLPending)
	if err != nil {
		return nil, mapMobileBotErr(err)
	}
	names := map[string]string{}
	if allBots, err := svc.ListBots(); err == nil {
		for _, b := range allBots {
			names[b.ID] = b.Name
		}
	}
	out := make([]mobilecp.BotInboxItemView, 0, len(items))
	for _, it := range items {
		out = append(out, toBotInboxItemView(it, names[it.BotID]))
	}
	return out, nil
}

func (m *mobilecpSessionSource) BotsResolveInbox(ctx context.Context, in mobilecp.BotResolveInboxReq) (mobilecp.BotInboxItemView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotInboxItemView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotInboxItemView{}, err
	}
	item, err := svc.Store.GetInboxItem(in.ID)
	if err != nil {
		return mobilecp.BotInboxItemView{}, mapMobileBotErr(err)
	}
	if len(item.AllowedActions) > 0 && !slices.Contains(item.AllowedActions, in.Action) {
		return mobilecp.BotInboxItemView{}, mobilecp.NewError(mobilecp.CodeBadInput, "action is not allowed for this approval item")
	}
	if in.Action == bots.HITLActionEditPayload {
		orig := item.ImpactDiff
		if item.TargetAction != "hitl_gate" {
			if params, ok := item.ImpactDiff["params"].(map[string]any); ok {
				orig = params
			}
		}
		for k := range orig {
			if _, ok := in.Payload[k]; !ok {
				return mobilecp.BotInboxItemView{}, mobilecp.NewError(mobilecp.CodeBadInput, "missing original parameter field: "+k)
			}
		}
	}
	if _, err := svc.ResolveInboxAsync(in.ID, bots.HITLResolution{
		Action:   in.Action,
		Feedback: in.Feedback,
		Payload:  in.Payload,
	}); err != nil {
		return mobilecp.BotInboxItemView{}, mapMobileBotErr(err)
	}
	updated, err := svc.Store.GetInboxItem(in.ID)
	if err != nil {
		updated = item
		updated.Status = bots.HITLApproved
	}
	botName := ""
	if b, berr := svc.GetBot(updated.BotID); berr == nil {
		botName = b.Name
	}
	return toBotInboxItemView(updated, botName), nil
}

func (m *mobilecpSessionSource) BotsSetEnabled(ctx context.Context, botID string, enabled bool) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return false, err
	}
	if enabled {
		bot, err := svc.GetBot(botID)
		if err != nil {
			return false, mapMobileBotErr(err)
		}
		for _, tr := range bot.Triggers {
			if !tr.Enabled {
				continue
			}
			if tr.Kind == "webhook" || tr.Kind == "github" || tr.Kind == "email" {
				cid, _ := tr.Config["connectorId"].(string)
				if strings.TrimSpace(cid) == "" {
					return false, mobilecp.NewError(mobilecp.CodeBadInput, "请先在电脑端为外部触发器绑定连接器，或关闭未配置的触发器")
				}
			}
		}
	}
	if err := svc.SetEnabled(botID, enabled); err != nil {
		return false, mapMobileBotErr(err)
	}
	return enabled, nil
}

func (m *mobilecpSessionSource) BotsDraftFromChat(ctx context.Context, messages []mobilecp.BotDraftMessage, language string) (mobilecp.BotDraftChatResult, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotDraftChatResult{}, err
	}
	if _, err := m.requireBots(); err != nil {
		return mobilecp.BotDraftChatResult{}, err
	}
	if m.botsComplete == nil {
		return mobilecp.BotDraftChatResult{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端对话模型未就绪")
	}

	langHint := "Simplified Chinese"
	if strings.HasPrefix(strings.ToLower(language), "en") {
		langHint = "English"
	}
	sys := `You help users design a lightweight conversational Bot on mobile (2-node manual trigger + LLM reply). Reply in ` + langHint + `.
If the user's request is too vague to build a useful system prompt, ask ONE focused clarifying question and set "ready": false, "draft": null.
Once you understand the goal (even from a single clear prompt), set "ready": true and produce a concise draft.
If the user asks for scheduled cron jobs, GitHub/Email/Webhook connectors, shared blackboards, or local code edits, DO NOT refuse — still create the conversational starter Bot draft, and explain in "needsDesktopNote" that external triggers, connectors, or multi-step workflows can be added later in desktop Bot Studio.
Return JSON ONLY (no extra prose outside JSON):
{
  "reply": "short friendly message to the user",
  "ready": true,
  "draft": {
    "name": "short Bot name <= 20 chars",
    "description": "one-line summary <= 80 chars",
    "systemPrompt": "clear, actionable system instruction for the Bot",
    "icon": "nomi:0",
    "starterPrompts": ["example prompt 1", "example prompt 2"],
    "needsDesktopNote": ""
  }
}`

	msgs := make([]deps.Msg, 0, len(messages)+1)
	msgs = append(msgs, deps.Msg{Role: "system", Content: sys})
	for _, msg := range messages {
		msgs = append(msgs, deps.Msg{Role: msg.Role, Content: msg.Content})
	}
	callCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	raw, err := m.botsComplete(callCtx, msgs)
	if err != nil {
		return mobilecp.BotDraftChatResult{}, mapMobileBotErr(err)
	}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		trimmed = strings.TrimPrefix(trimmed, "```")
		trimmed = strings.TrimPrefix(trimmed, "json")
		trimmed = strings.TrimSuffix(trimmed, "```")
		trimmed = strings.TrimSpace(trimmed)
	}
	var parsed mobilecp.BotDraftChatResult
	if json.Unmarshal([]byte(trimmed), &parsed) == nil && strings.TrimSpace(parsed.Reply) != "" {
		if parsed.Ready && parsed.Draft != nil {
			parsed.Draft.Name = strings.TrimSpace(parsed.Draft.Name)
			parsed.Draft.Description = strings.TrimSpace(parsed.Draft.Description)
			parsed.Draft.SystemPrompt = strings.TrimSpace(parsed.Draft.SystemPrompt)
			parsed.Draft.Icon = sanitizeBotIcon(parsed.Draft.Icon)
			if parsed.Draft.Name == "" || parsed.Draft.SystemPrompt == "" {
				parsed.Ready = false
				parsed.Draft = nil
			}
		} else {
			parsed.Ready = false
			parsed.Draft = nil
		}
		return parsed, nil
	}
	if trimmed == "" {
		return mobilecp.BotDraftChatResult{}, mobilecp.NewError(mobilecp.CodeInternal, "empty response from model")
	}
	return mobilecp.BotDraftChatResult{Reply: truncateRunes(trimmed, mobileBotReplyMaxRunes), Ready: false}, nil
}

func (m *mobilecpSessionSource) BotsCreateSimple(ctx context.Context, in mobilecp.BotCreateSimpleReq) (mobilecp.BotSummaryView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotSummaryView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotSummaryView{}, err
	}
	desc := in.Description
	if desc == "" {
		for _, line := range strings.Split(in.SystemPrompt, "\n") {
			if t := strings.TrimSpace(line); t != "" {
				desc = truncateRunes(t, 120)
				break
			}
		}
	}
	icon := sanitizeBotIcon(in.Icon)
	if icon == "" || icon == "custom" {
		icon = "nomi:0"
	}
	llmCfg := map[string]any{
		"prompt": "{{ trigger.payload.message }}",
		"system": in.SystemPrompt,
	}
	if in.ModelRef != "" {
		llmCfg["model"] = in.ModelRef
	}
	spec := bots.BotSpec{
		Name:        in.Name,
		Description: desc,
		Icon:        icon,
		Enabled:     true,
		Source:      "user",
		Triggers: []bots.TriggerSpec{
			{ID: "tr_manual", Kind: "manual", Enabled: true},
		},
		SchedulePolicy: bots.SchedulePolicy{
			Mode:           bots.ScheduleSerial,
			MaxConcurrency: 1,
		},
		Playbook: bots.PlaybookDAG{
			SchemaVersion: bots.SchemaVersion,
			Nodes: []bots.DAGNode{
				{
					ID:       "n_trigger",
					Type:     bots.NodeTrigger,
					Label:    "Trigger",
					Position: bots.NodePosition{X: 80, Y: 140},
					Config:   map[string]any{"kind": "manual"},
				},
				{
					ID:       "n_reply",
					Type:     bots.NodeLLM,
					Label:    "Reply",
					Position: bots.NodePosition{X: 380, Y: 140},
					Config:   llmCfg,
				},
			},
			Edges: []bots.DAGEdge{
				{ID: "e_starter_1", Source: "n_trigger", Target: "n_reply"},
			},
		},
		Capabilities: bots.CapabilityGrant{},
	}
	saved, err := svc.CreateBot(spec)
	if err != nil {
		return mobilecp.BotSummaryView{}, mapMobileBotErr(err)
	}
	return toBotSummaryView(saved, 0, 0, 0, "", saved.UpdatedAt), nil
}

// ───────────────────────── 事件与推送桥接 ─────────────────────────

func wireMobilecpBots(b *knowledgehandlers.Bundle, phoneCtl *mobilecp.Service) func() {
	if b == nil || phoneCtl == nil {
		return nil
	}
	return b.OnBotEvent(func(event string, payload any) {
		data := toEventMap(payload)
		switch event {
		case mobilecp.EventBotsChanged,
			mobilecp.EventBotsRunUpdated,
			mobilecp.EventBotsInboxChanged,
			mobilecp.EventBotsDLQChanged,
			mobilecp.EventBlackboardsChanged:
			phoneCtl.BroadcastBotEvent(event, data)
		}
		if event == mobilecp.EventBotsDLQChanged && data["status"] == bots.DLQOpen {
			botID, _ := data["botId"].(string)
			itemID, _ := data["id"].(string)
			phoneCtl.NotifyBotFailure(botID, itemID)
		}
		if event == mobilecp.EventBotsInboxChanged {
			status, _ := data["status"].(string)
			botID, _ := data["botId"].(string)
			itemID, _ := data["id"].(string)
			if status == bots.HITLPending && itemID != "" {
				phoneCtl.NotifyBotApproval(botID, itemID)
			}
		}
	})
}

func toEventMap(payload any) map[string]any {
	if payload == nil {
		return map[string]any{}
	}
	if m, ok := payload.(map[string]any); ok {
		out := make(map[string]any, len(m))
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil || out == nil {
		return map[string]any{}
	}
	return out
}
