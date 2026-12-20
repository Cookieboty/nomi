package hostadapter

// mobilecp_bots_ops.go：手机控制面的 Bot 运维排障（P1：重放/死信/账本/示例）与共享黑板（P2）适配器。

import (
	"context"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
)

func (m *mobilecpSessionSource) BotsReplayStep(ctx context.Context, runID, nodeID string) (mobilecp.BotRunSummaryView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotRunSummaryView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotRunSummaryView{}, err
	}
	run, err := svc.ReplayFromStepAsync(runID, nodeID)
	if err != nil {
		return mobilecp.BotRunSummaryView{}, mapMobileBotErr(err)
	}
	return toBotRunSummaryView(svc, run, false), nil
}

func (m *mobilecpSessionSource) BotsDLQList(ctx context.Context, botID string) ([]mobilecp.BotDLQItemView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return nil, err
	}
	items, err := svc.ListDLQ(botID, bots.DLQOpen)
	if err != nil {
		return nil, mapMobileBotErr(err)
	}
	names := map[string]string{}
	if allBots, err := svc.ListBots(); err == nil {
		for _, b := range allBots {
			names[b.ID] = b.Name
		}
	}
	out := make([]mobilecp.BotDLQItemView, 0, len(items))
	for _, it := range items {
		out = append(out, mobilecp.BotDLQItemView{
			ID:             it.ID,
			BotID:          it.BotID,
			BotName:        names[it.BotID],
			RunID:          it.RunID,
			FailedNodeID:   it.FailedNodeID,
			ErrorCode:      it.ErrorCode,
			ErrorMessage:   truncateRunes(it.ErrorMessage, 1500),
			TriggerKind:    it.TriggerKind,
			RetryCount:     it.RetryCount,
			Status:         it.Status,
			TriggerPayload: marshalBoundedJSON(it.TriggerPayload, mobileBotCheckpointMaxRunes),
			CreatedAt:      it.CreatedAt,
		})
	}
	return out, nil
}

func (m *mobilecpSessionSource) BotsReplayDLQ(ctx context.Context, id string, payload map[string]any) (mobilecp.BotRunSummaryView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotRunSummaryView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotRunSummaryView{}, err
	}
	run, err := svc.ReplayDLQ(id, payload)
	if err != nil {
		return mobilecp.BotRunSummaryView{}, mapMobileBotErr(err)
	}
	if run == nil {
		return mobilecp.BotRunSummaryView{}, mobilecp.NewError(mobilecp.CodeInternal, "replayed run unavailable")
	}
	return toBotRunSummaryView(svc, *run, false), nil
}

func (m *mobilecpSessionSource) BotsDismissDLQ(ctx context.Context, id string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return false, err
	}
	if err := svc.DismissDLQ(id); err != nil {
		return false, mapMobileBotErr(err)
	}
	return true, nil
}

func (m *mobilecpSessionSource) BotsLedgerList(ctx context.Context, botID, query string, limit int) ([]mobilecp.BotLedgerRecordView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return nil, err
	}
	recs, err := svc.ListLedger(botID, "", "", limit)
	if err != nil {
		return nil, mapMobileBotErr(err)
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]mobilecp.BotLedgerRecordView, 0, len(recs))
	for _, r := range recs {
		if q != "" {
			matched := strings.Contains(strings.ToLower(r.EntityKey), q) ||
				strings.Contains(strings.ToLower(r.Title), q) ||
				strings.Contains(strings.ToLower(r.Status), q)
			if !matched {
				for _, tag := range r.Tags {
					if strings.Contains(strings.ToLower(tag), q) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, mobilecp.BotLedgerRecordView{
			BotID:     r.BotID,
			EntityKey: r.EntityKey,
			Status:    r.Status,
			Title:     r.Title,
			Data:      r.Data,
			Tags:      r.Tags,
			LastRunID: r.LastRunID,
			Version:   r.Version,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}

func (m *mobilecpSessionSource) BotsExample(ctx context.Context, botID, workflowID, language string) (mobilecp.BotExampleView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BotExampleView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BotExampleView{}, err
	}
	bot, err := svc.GetBot(botID)
	if err != nil {
		return mobilecp.BotExampleView{}, mapMobileBotErr(err)
	}
	selected, err := bot.SelectWorkflow(workflowID)
	if err != nil {
		return mobilecp.BotExampleView{}, mapMobileBotErr(err)
	}
	inp, res, err := knowledgehandlers.GenerateBotExample(ctx, selected, language, m.botComplete(&selected))
	if err != nil {
		return mobilecp.BotExampleView{}, mapMobileBotErr(err)
	}
	return mobilecp.BotExampleView{Input: inp, Result: res}, nil
}

func (m *mobilecpSessionSource) BlackboardsList(ctx context.Context) ([]mobilecp.BlackboardSummaryView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return nil, err
	}
	boards, err := svc.Blackboards.ListBoards()
	if err != nil {
		return nil, mapMobileBotErr(err)
	}
	out := make([]mobilecp.BlackboardSummaryView, 0, len(boards))
	for _, b := range boards {
		entries, _ := svc.Blackboards.ListEntries(b.ID, "", "", 500)
		leases, _ := svc.Blackboards.ListLeases(b.ID)
		out = append(out, mobilecp.BlackboardSummaryView{
			ID:          b.ID,
			Name:        b.Name,
			Description: b.Description,
			Scope:       b.Scope,
			EntryCount:  len(entries),
			LeaseCount:  len(leases),
			UpdatedAt:   b.UpdatedAt,
		})
	}
	return out, nil
}

func (m *mobilecpSessionSource) BlackboardsEntries(ctx context.Context, boardID string) (mobilecp.BlackboardEntriesView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.BlackboardEntriesView{}, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return mobilecp.BlackboardEntriesView{}, err
	}
	board, err := svc.Blackboards.GetBoard(boardID)
	if err != nil {
		return mobilecp.BlackboardEntriesView{}, mapMobileBotErr(err)
	}
	entries, err := svc.Blackboards.ListEntries(boardID, "", "", 100)
	if err != nil {
		return mobilecp.BlackboardEntriesView{}, mapMobileBotErr(err)
	}
	leases, err := svc.Blackboards.ListLeases(boardID)
	if err != nil {
		return mobilecp.BlackboardEntriesView{}, mapMobileBotErr(err)
	}
	entryViews := make([]mobilecp.BlackboardEntryView, 0, len(entries))
	for _, e := range entries {
		authorType := "user"
		authorID := "user"
		if e.AuthorBotID != "" {
			authorType = "bot"
			authorID = e.AuthorBotID
		}
		entryViews = append(entryViews, mobilecp.BlackboardEntryView{
			BoardID:    e.BoardID,
			Key:        e.Key,
			Kind:       e.Kind,
			Value:      marshalBoundedJSON(e.Value, mobileBotCheckpointMaxRunes),
			Version:    e.Version,
			AuthorType: authorType,
			AuthorID:   authorID,
			HopCount:   e.HopCount,
			Tainted:    e.Tainted,
			Tags:       e.Tags,
			UpdatedAt:  e.UpdatedAt,
		})
	}
	leaseViews := make([]mobilecp.BlackboardLeaseView, 0, len(leases))
	for _, l := range leases {
		leaseViews = append(leaseViews, mobilecp.BlackboardLeaseView{
			BoardID:   l.BoardID,
			Key:       l.Key,
			BotID:     l.BotID,
			RunID:     l.RunID,
			ExpiresAt: l.ExpiresAt,
		})
	}
	return mobilecp.BlackboardEntriesView{
		Board: mobilecp.BlackboardSummaryView{
			ID:          board.ID,
			Name:        board.Name,
			Description: board.Description,
			Scope:       board.Scope,
			EntryCount:  len(entryViews),
			LeaseCount:  len(leaseViews),
			UpdatedAt:   board.UpdatedAt,
		},
		Entries: entryViews,
		Leases:  leaseViews,
	}, nil
}

func (m *mobilecpSessionSource) BlackboardsReleaseLease(ctx context.Context, boardID, key string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	svc, err := m.requireBots()
	if err != nil {
		return false, err
	}
	if err := svc.Blackboards.ReleaseLeaseForce(boardID, key); err != nil {
		return false, mapMobileBotErr(err)
	}
	return true, nil
}
