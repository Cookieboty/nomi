package botrt

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

// buildBotTurnUserText combines the latest user request with up to 2 recent prior
// user requests so the command reviewer retains intent during short follow-ups
// such as "继续" or "2026年".
func buildBotTurnUserText(current string, history []bots.DialogueTurnSummary) string {
	cur := strings.TrimSpace(current)
	if len(history) == 0 {
		return cur
	}
	var priors []string
	for i := len(history) - 1; i >= 0 && len(priors) < 2; i-- {
		u := strings.TrimSpace(history[i].User)
		if u == "" || u == cur {
			continue
		}
		priors = append(priors, u)
	}
	if len(priors) == 0 {
		return cur
	}
	// Reverse to chronological order.
	for i, j := 0, len(priors)-1; i < j; i, j = i+1, j-1 {
		priors[i], priors[j] = priors[j], priors[i]
	}
	out := "Prior user requests: " + strings.Join(priors, " | ")
	if cur != "" {
		out += " | Current request: " + cur
	}
	if r := []rune(out); len(r) > 1600 {
		out = string(r[len(r)-1600:])
	}
	return out
}
