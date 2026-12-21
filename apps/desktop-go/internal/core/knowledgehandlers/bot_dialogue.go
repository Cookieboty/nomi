package knowledgehandlers

import (
	"context"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

// AnswerBot delegates to bots.AnswerBot so non-handler consumers avoid importing knowledgehandlers.
func AnswerBot(ctx context.Context, s *bots.Service, complete deps.CompleteFunc, botID, message string, chatOnly bool) (bots.DialogueTurn, error) {
	return bots.AnswerBot(ctx, s, complete, botID, message, chatOnly)
}

func answerBot(ctx context.Context, s *bots.Service, complete deps.CompleteFunc, in gen.BotsChatInput) (bots.DialogueTurn, error) {
	return AnswerBot(ctx, s, complete, in.BotId, in.Message, in.ChatOnly)
}

func completeForBot(sv Services, bot *bots.BotSpec) deps.CompleteFunc {
	if sv.GenerateCLI != nil {
		var runner *gen.BotsGenerateFromPromptInputRunner
		if bot != nil {
			if rt := bot.EffectiveRuntime(); rt != nil && rt.Kind == "cli" && strings.TrimSpace(rt.Cli) != "" {
				src := rt.Source
				if src == "" {
					src = "official"
				}
				r := gen.BotsGenerateFromPromptInputRunner{Cli: rt.Cli, Source: src}
				if rt.AccountID != "" {
					a := rt.AccountID
					r.AccountId = &a
				}
				if rt.Model != "" {
					m := rt.Model
					r.Model = &m
				}
				if rt.ReasoningEffort != "" {
					e := rt.ReasoningEffort
					r.ReasoningEffort = &e
				}
				runner = &r
			}
		}
		if runner == nil && sv.DefaultBotCLI != nil {
			runner = sv.DefaultBotCLI()
		}
		if runner != nil {
			rCopy := *runner
			return func(ctx context.Context, msgs []deps.Msg) (string, error) {
				var sb strings.Builder
				for _, m := range msgs {
					role := strings.ToUpper(strings.TrimSpace(m.Role))
					if role == "" {
						role = "USER"
					}
					sb.WriteString(role)
					sb.WriteString(":\n")
					sb.WriteString(m.Content)
					sb.WriteString("\n\n")
				}
				sb.WriteString("Do not call tools or access files. Respond directly.")
				return sv.GenerateCLI(ctx, rCopy, sb.String())
			}
		}
	}
	return sv.Complete
}

func trimBotJSON(text string) string {
	raw := strings.TrimSpace(text)
	if strings.HasPrefix(raw, "```") {
		raw = strings.TrimPrefix(raw, "```")
		raw = strings.TrimPrefix(raw, "json")
		raw = strings.TrimSuffix(raw, "```")
	}
	return strings.TrimSpace(raw)
}
