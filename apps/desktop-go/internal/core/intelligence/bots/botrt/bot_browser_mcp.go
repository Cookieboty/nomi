package botrt

import (
	"context"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// WrapBrowserContextMcpTools wraps Nomi's cross-platform built-in browser tools
// from reg for exposure over nomi-context MCP so CLI-based chats and delegated manual
// Bot runs can drive pages directly on macOS/Windows/Linux without requiring Chrome.
func WrapBrowserContextMcpTools(
	reg tools.Registry,
	botsSvc *bots.Service,
	d *desktop.Service,
	resolveScope func(context.Context) (convID, projectID string, err error),
) []tools.Definition {
	if reg == nil {
		return nil
	}
	var extra []tools.Definition
	for _, name := range bots.BuiltinBrowserToolNames {
		if def, ok := reg.Get(name); ok {
			extra = append(extra, def)
		}
	}
	if len(extra) == 0 {
		return nil
	}
	var broker *desktop.PermissionBroker
	if d != nil {
		broker = d.Broker
	}
	out := make([]tools.Definition, 0, len(extra))
	for _, def := range extra {
		if !bots.IsBrowserTool(def.Name) {
			continue
		}
		def := def
		inner := def.Execute
		if inner != nil {
			def.Execute = func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
				convID, projectID, err := resolveScope(ctx)
				if err != nil {
					return nil, err
				}
				ec.ConversationID = convID
				ec.ProjectID = projectID
				if req := igtools.RequesterOf(ctx); req != "" {
					ec.Provider = &tools.ToolCallProvider{ID: "cli:" + req}
				}
				if strings.HasPrefix(convID, "bot:") {
					if !strings.HasPrefix(convID, "bot:manual:") || botsSvc == nil {
						return util.NewObj("ok", false, "error", util.NewObj("code", "not_granted", "message", "built-in browser is only available to clean manual bot runs")), nil
					}
					botID := strings.TrimPrefix(convID, "bot:manual:")
					bot, berr := botsSvc.GetBot(botID)
					if berr != nil || !bot.Enabled || !bot.Capabilities.BrowserToolGranted(def.Name) {
						return util.NewObj("ok", false, "error", util.NewObj("code", "not_granted", "message", "bot does not have built-in browser permission")), nil
					}
					ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{
						Level:            3,
						IgnoreLocalTaint: true,
						Autonomous:       true,
						AutoJudge:        true,
						AskConfirm: func(in desktop.AuthorizeInput, review *desktop.CommandReview) desktop.Decision {
							if broker == nil {
								return "denied"
							}
							if in.Signal == nil {
								in.Signal = ctx
							}
							return broker.PromptConfirm(in, review)
						},
						Paths: []string{},
					})
					var grants []string
					for _, name := range bots.BuiltinBrowserToolNames {
						if bot.Capabilities.BrowserToolGranted(name) {
							grants = append(grants, name)
						}
					}
					ctx = igtools.WithBotBrowser(ctx, bot.ID, bot.Name, "cli-"+bot.ID, "cli", grants, nil, nil)
				}
				ctx = tools.WithConversation(ctx, convID)
				return inner(ctx, in, ec)
			}
		}
		out = append(out, def)
	}
	return out
}
