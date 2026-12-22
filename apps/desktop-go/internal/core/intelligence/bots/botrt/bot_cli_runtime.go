package botrt

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	mainchathost "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/host"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	dparse "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// HeadlessCLIFn is a test seam wrapping mainchathost.GenerateWorkflowStream.
type HeadlessCLIFn func(ctx context.Context, cliID string, pref mainchat.RuntimeConfig, prompt string, onDelta func(string)) (string, error)

func (a *Runtime) hasConfiguredGatewayModel(role string) bool {
	if a == nil {
		return false
	}
	if a.providerSvc != nil {
		if id, _ := a.providerSvc.State().Get("overrideId").(string); strings.TrimSpace(id) != "" {
			return true
		}
	}
	if a.gatewaySvc == nil {
		return false
	}
	r := strings.TrimSpace(role)
	if r == "" {
		r = "chat"
	}
	if ref, ok := strings.CutPrefix(r, "model:"); ok {
		ref = strings.TrimSpace(ref)
		provID, _, hasSlash := strings.Cut(ref, "/")
		if !hasSlash || provID == "" || a.gatewaySvc.Store == nil {
			return false
		}
		for _, raw := range a.gatewaySvc.Store.View().Providers() {
			p, _ := raw.(*util.Obj)
			if p == nil {
				continue
			}
			if util.Str(p.Get("id")) == provID {
				if en, ok := p.Get("enabled").(bool); ok && !en {
					return false
				}
				return true
			}
		}
		return false
	}
	return a.gatewaySvc.NomiProvider(r) != nil
}

func (a *Runtime) defaultAuthenticatedCliRunner() *bots.BotRuntimeSpec {
	if svc := a.getDelegateSvc(); svc != nil {
		if r := svc.DefaultAuthenticatedRunner(); r != nil {
			return &bots.BotRuntimeSpec{
				Kind:            "cli",
				Cli:             r.Cli,
				Source:          r.Source,
				AccountID:       r.AccountID,
				Model:           r.Model,
				ReasoningEffort: r.ReasoningEffort,
			}
		}
	}
	for _, id := range builtin.AllOrdered() {
		if builtin.InteractiveOnly(id) {
			continue
		}
		if cli.ResolveCliBinAsync(id) == "" {
			continue
		}
		if builtin.WithAccounts(id) && a.getHarnessAccounts() != nil && a.getHarnessAccounts().HasSignedInAccount(id) {
			accID := ""
			if resolved, err := a.getHarnessAccounts().Resolve(id, nil); err == nil {
				accID = resolved
			}
			return &bots.BotRuntimeSpec{
				Kind:      "cli",
				Cli:       id,
				Source:    "official",
				AccountID: accID,
			}
		}
		if (builtin.WithAccounts(id) || builtin.LocalOnly(id)) && cli.DetectLocalLogin(id, "") {
			return &bots.BotRuntimeSpec{
				Kind:   "cli",
				Cli:    id,
				Source: "local",
			}
		}
	}
	return nil
}

func runtimeSpecToGenRunner(rt *bots.BotRuntimeSpec) *gen.BotsGenerateFromPromptInputRunner {
	if rt == nil || rt.Kind != "cli" || strings.TrimSpace(rt.Cli) == "" {
		return nil
	}
	src := strings.TrimSpace(rt.Source)
	if src == "" {
		src = "official"
	}
	out := &gen.BotsGenerateFromPromptInputRunner{
		Cli:    strings.TrimSpace(rt.Cli),
		Source: src,
	}
	if rt.AccountID != "" {
		v := rt.AccountID
		out.AccountId = &v
	}
	if rt.Model != "" {
		v := rt.Model
		out.Model = &v
	}
	if rt.ReasoningEffort != "" {
		v := rt.ReasoningEffort
		out.ReasoningEffort = &v
	}
	return out
}

func (a *Runtime) defaultBotCLIRunner() *gen.BotsGenerateFromPromptInputRunner {
	if a.hasConfiguredGatewayModel("chat") {
		return nil
	}
	return runtimeSpecToGenRunner(a.defaultAuthenticatedCliRunner())
}

func (a *Runtime) shouldFallbackToBotCLI(role string) bool {
	if a == nil {
		return false
	}
	if a.gatewaySvc == nil && a.providerSvc == nil && a.botHeadlessCLI == nil {
		return false
	}
	return !a.hasConfiguredGatewayModel(role)
}

func (a *Runtime) resolveBotHeadlessCLI(rt *bots.BotRuntimeSpec, explicitModel, role string) (*bots.BotRuntimeSpec, bool) {
	if strings.TrimSpace(explicitModel) == "" && rt != nil && rt.Kind == "cli" && strings.TrimSpace(rt.Cli) != "" {
		cp := *rt
		if cp.Source == "" {
			cp.Source = "official"
		}
		return &cp, true
	}
	checkRole := strings.TrimSpace(role)
	if strings.TrimSpace(explicitModel) != "" {
		checkRole = "model:" + strings.TrimSpace(explicitModel)
	}
	if a.shouldFallbackToBotCLI(checkRole) {
		if fb := a.defaultAuthenticatedCliRunner(); fb != nil {
			return fb, true
		}
	}
	return nil, false
}

func buildHeadlessCLIPrompt(msgs []blm.ChatMessage, schema map[string]any) string {
	var sysParts, histParts, userParts []string
	for _, m := range msgs {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(m.Role)) {
		case "system":
			sysParts = append(sysParts, content)
		case "assistant":
			histParts = append(histParts, "Assistant: "+content)
		default:
			userParts = append(userParts, content)
		}
	}
	var sb strings.Builder
	if len(sysParts) > 0 {
		sb.WriteString("System instructions:\n")
		sb.WriteString(strings.Join(sysParts, "\n\n"))
		sb.WriteString("\n\n")
	}
	if len(userParts) > 1 || len(histParts) > 0 {
		sb.WriteString("Conversation history:\n")
		if len(histParts) > 0 {
			for i := 0; i < len(userParts)-1; i++ {
				sb.WriteString("User: ")
				sb.WriteString(userParts[i])
				sb.WriteString("\n")
				if i < len(histParts) {
					sb.WriteString(histParts[i])
					sb.WriteString("\n")
				}
			}
			for i := max(0, len(userParts)-1); i < len(histParts); i++ {
				sb.WriteString(histParts[i])
				sb.WriteString("\n")
			}
		} else {
			for i := 0; i < len(userParts)-1; i++ {
				sb.WriteString("User: ")
				sb.WriteString(userParts[i])
				sb.WriteString("\n")
			}
		}
		sb.WriteString("\n")
	}
	if len(userParts) > 0 {
		sb.WriteString("Current request:\n")
		sb.WriteString(userParts[len(userParts)-1])
		sb.WriteString("\n\n")
	}
	sb.WriteString("Do not call tools or access files. Reply directly.")
	if len(schema) > 0 {
		if b, err := json.Marshal(schema); err == nil {
			sb.WriteString("\nRespond ONLY with valid JSON matching schema:\n")
			sb.Write(b)
		}
	}
	return sb.String()
}

func (a *Runtime) invokeHeadlessCLI(ctx context.Context, rt *bots.BotRuntimeSpec, prompt string, onDelta func(string)) (string, error) {
	if a != nil && a.botHeadlessCLI != nil {
		return a.botHeadlessCLI(ctx, rt.Cli, mainchat.RuntimeConfig{
			Source:    rt.Source,
			Model:     rt.Model,
			AccountID: rt.AccountID,
			Effort:    rt.ReasoningEffort,
		}, prompt, onDelta)
	}
	return mainchathost.GenerateWorkflowStream(ctx, rt.Cli, mainchat.RuntimeConfig{
		Source:    rt.Source,
		Model:     rt.Model,
		AccountID: rt.AccountID,
		Effort:    rt.ReasoningEffort,
	}, mainchathost.Deps{Gateway: a.gatewaySvc, Accounts: a.getHarnessAccounts()}, prompt, onDelta)
}

var botHeadlessAttachmentRe = regexp.MustCompile(`path="attachment:([A-Za-z0-9_-]{1,200})"`)

const (
	headlessAttachmentFileMaxChars  = 24000
	headlessAttachmentTotalMaxChars = 48000
)

func (a *Runtime) inlineBotAttachmentsWithBudget(botID, content string, seen map[string]bool, remaining *int) (string, bool) {
	if a == nil || a.convStore == nil || strings.TrimSpace(botID) == "" || *remaining <= 0 || !strings.Contains(content, `path="attachment:`) {
		return content, false
	}
	assets := a.convStore.Assets()
	if assets == nil {
		return content, false
	}
	matches := botHeadlessAttachmentRe.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return content, false
	}
	owner := convassets.BotAttachmentOwnerID(botID)
	var extras []string
	for _, match := range matches {
		if *remaining <= 0 {
			break
		}
		id := match[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		att, path, handled, err := assets.FilePath(owner, "attachment:"+id)
		if err != nil || !handled {
			continue
		}
		res := dparse.ParseFile(path, dparse.ParseOptions{})
		if !res.OK {
			continue
		}
		if err := assets.VerifyFile(owner, att.ID, path); err != nil {
			continue
		}
		text := res.Text
		if text == "" {
			continue
		}
		limit := min(headlessAttachmentFileMaxChars, *remaining)
		runes := []rune(text)
		if len(runes) > limit {
			text = string(runes[:limit]) + "\n…(truncated)"
			*remaining = 0
		} else {
			*remaining -= len(runes)
		}
		extras = append(extras, desktop.WrapUntrusted("attachment:"+att.ID, text))
	}
	if len(extras) == 0 {
		return content, false
	}
	return content + "\n\n" + strings.Join(extras, "\n\n"), true
}

func (a *Runtime) inlineBotAttachmentsInText(botID, text string) string {
	remaining := headlessAttachmentTotalMaxChars
	out, changed := a.inlineBotAttachmentsWithBudget(botID, text, map[string]bool{}, &remaining)
	if changed {
		return out
	}
	return text
}

func (a *Runtime) inlineBotAttachmentsForHeadless(botID string, msgs []blm.ChatMessage) []blm.ChatMessage {
	if a == nil || a.convStore == nil || strings.TrimSpace(botID) == "" || len(msgs) == 0 {
		return msgs
	}
	if a.convStore.Assets() == nil {
		return msgs
	}
	remaining := headlessAttachmentTotalMaxChars
	var out []blm.ChatMessage
	seen := map[string]bool{}
	for i, m := range msgs {
		next, changed := a.inlineBotAttachmentsWithBudget(botID, m.Content, seen, &remaining)
		if !changed {
			continue
		}
		if out == nil {
			out = make([]blm.ChatMessage, len(msgs))
			copy(out, msgs)
		}
		out[i].Content = next
	}
	if out != nil {
		return out
	}
	return msgs
}

func (a *Runtime) runBotHeadlessCLI(
	ctx context.Context,
	rt *bots.BotRuntimeSpec,
	msgs []blm.ChatMessage,
	botID, runID, nodeID string,
	attempt int,
	priorTrace []map[string]any,
	schema map[string]any,
) (bots.LLMResponse, error) {
	msgs = a.inlineBotAttachmentsForHeadless(botID, msgs)
	prompt := buildHeadlessCLIPrompt(msgs, schema)
	if ctx.Err() == nil {
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
		}
	}
	col := newBotStreamCollectorWithPrior(a, botID, runID, nodeID, attempt, bots.StepLease(ctx), priorTrace)
	defer col.finish()
	col.emitReset()
	text, err := a.invokeHeadlessCLI(ctx, rt, prompt, func(delta string) {
		if col.touch != nil {
			col.touch()
		}
		col.appendDelta(delta)
	})
	inTok := int64(math.Round(facade.EstimateTokens(prompt)))
	outTok := int64(math.Round(facade.EstimateTokens(text)))
	usage := bots.RunUsage{
		InputTokens:  inTok,
		OutputTokens: outTok,
		TotalTokens:  inTok + outTok,
	}
	if err != nil {
		var partial any
		if strings.TrimSpace(text) != "" {
			partial = text
		}
		return bots.LLMResponse{Output: partial, Trace: col.trace, Usage: usage}, err
	}
	outVal := any(text)
	if len(schema) > 0 {
		trimmed := strings.TrimSpace(text)
		trimmed = strings.TrimPrefix(trimmed, "```json")
		trimmed = strings.TrimPrefix(trimmed, "```")
		trimmed = strings.TrimSuffix(trimmed, "```")
		trimmed = strings.TrimSpace(trimmed)
		var parsed any
		if json.Unmarshal([]byte(trimmed), &parsed) == nil {
			outVal = parsed
		}
	}
	return bots.LLMResponse{
		Output: outVal,
		Trace:  col.trace,
		Usage:  usage,
	}, nil
}

func (a *Runtime) completeForBotSpec(bot *bots.BotSpec, fallback deps.CompleteFunc) deps.CompleteFunc {
	var rt *bots.BotRuntimeSpec
	if bot != nil {
		rt = bot.EffectiveRuntime()
	}
	if rt == nil || rt.Kind != "cli" {
		if a.hasConfiguredGatewayModel("chat") && fallback != nil {
			return fallback
		}
		rt = a.defaultAuthenticatedCliRunner()
	}
	if rt == nil || rt.Kind != "cli" {
		return fallback
	}
	rCopy := *rt
	if rCopy.Source == "" {
		rCopy.Source = "official"
	}
	return func(ctx context.Context, msgs []deps.Msg) (string, error) {
		cm := make([]blm.ChatMessage, 0, len(msgs))
		for _, m := range msgs {
			cm = append(cm, blm.ChatMessage{Role: m.Role, Content: m.Content})
		}
		if bot != nil && bot.ID != "" {
			cm = a.inlineBotAttachmentsForHeadless(bot.ID, cm)
		}
		prompt := buildHeadlessCLIPrompt(cm, nil)
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
		}
		return a.invokeHeadlessCLI(ctx, &rCopy, prompt, nil)
	}
}
