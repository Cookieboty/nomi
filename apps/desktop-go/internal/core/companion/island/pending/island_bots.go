package pending

import (
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

// resolveBotConversation 解析 Bot 会话归属（bot:manual:<botID> 或 bot:run:<runID>）。
func (h *Hub) resolveBotConversation(convID string) (botID, botName string, isBot bool) {
	if id, ok := strings.CutPrefix(convID, "bot:manual:"); ok && id != "" {
		botID, isBot = id, true
		if h.src.Bots != nil && h.src.Bots.Store != nil {
			if bot, err := h.src.Bots.GetBot(botID); err == nil {
				botName = bot.Name
			}
		}
		return botID, botName, true
	}
	if raw, ok := strings.CutPrefix(convID, "bot:run:"); ok && raw != "" {
		isBot = true
		if h.src.Bots != nil && h.src.Bots.Store != nil {
			if run, err := h.src.Bots.Store.GetRun(raw); err == nil && run.BotID != "" {
				botID = run.BotID
				if bot, berr := h.src.Bots.GetBot(botID); berr == nil {
					botName = bot.Name
				}
				return botID, botName, true
			}
			if bot, err := h.src.Bots.GetBot(raw); err == nil {
				return bot.ID, bot.Name, true
			}
		}
		return raw, "", true
	}
	return "", "", false
}

func isBotIdentityItem(it bots.HITLInboxItem) bool {
	if it.TargetAction == "bot.identity" {
		return true
	}
	if recovery, ok := it.ImpactDiff["browserRecovery"].(map[string]any); ok {
		required, _ := recovery["required"].(bool)
		reason, _ := recovery["reason"].(string)
		return required && reason == "identity"
	}
	return false
}

// collectBots：把 Bot 原生 HITL 收件箱里的待审批项汇入灵动岛
func (h *Hub) collectBots(add func(island.Pending, map[string]func() error)) {
	bs := h.src.Bots
	if bs == nil || bs.Store == nil {
		return
	}
	items, err := bs.ListInbox("", bots.HITLPending)
	if err != nil {
		return
	}
	botNames := map[string]string{}
	for _, it := range items {
		botName, cached := botNames[it.BotID]
		if !cached && it.BotID != "" {
			if bot, berr := bs.GetBot(it.BotID); berr == nil {
				botName = bot.Name
			}
			botNames[it.BotID] = botName
		}
		title := strings.TrimSpace(it.Title)
		switch {
		case botName != "" && title != "":
			title = botName + " · " + title
		case botName != "":
			title = i18n.T("ui.mascot-theme.island-perm-title", botName)
		case title == "":
			title = i18n.T("ui.mascot-theme.island-confirm-title")
		}
		item := island.Pending{
			ID:       "bot\x1f" + it.BotID + "\x1f" + it.ID,
			Kind:     "bot",
			Endpoint: "nomi",
			Title:    title,
			Body:     strings.TrimSpace(it.Provenance.Summary),
			At:       it.CreatedAt,
		}
		inboxID := it.ID
		resolve := func(action string) func() error {
			return func() error {
				_, rerr := bs.ResolveInboxAsync(inboxID, bots.HITLResolution{Action: action})
				return rerr
			}
		}
		canApprove := len(it.AllowedActions) == 0 || slices.Contains(it.AllowedActions, bots.HITLActionApprove)
		canAbort := len(it.AllowedActions) == 0 || slices.Contains(it.AllowedActions, bots.HITLActionAbort)
		fns := map[string]func() error{}
		if isBotIdentityItem(it) {
			open := islandOpen()
			open.Primary = true
			item.Actions = []island.Action{open}
			fns["open"] = nil
		} else if canApprove {
			item.Actions = []island.Action{{ID: "approve", Label: i18n.T("ui.providers-schedule.task-approve"), Primary: true}}
			fns["approve"] = resolve(bots.HITLActionApprove)
		} else {
			item.Actions = []island.Action{islandOpen()}
			fns["open"] = nil
		}
		if canAbort {
			item.Actions = append(item.Actions, islandDeny())
			fns["deny"] = resolve(bots.HITLActionAbort)
		}
		add(item, fns)
	}
}
