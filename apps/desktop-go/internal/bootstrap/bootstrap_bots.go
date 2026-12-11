package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aisdk/mcpbridge"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

// mcpLogger：mcpbridge.Logger（ConsoleRuntimeLogger 的 [mcp] 前缀）
type mcpLogger struct{}

func (mcpLogger) Info(m string, kv ...any)  { log.Println(append([]any{"[mcp]", m}, kv...)...) }
func (mcpLogger) Warn(m string, kv ...any)  { log.Println(append([]any{"[mcp] WARN", m}, kv...)...) }
func (mcpLogger) Error(m string, kv ...any) { log.Println(append([]any{"[mcp] ERROR", m}, kv...)...) }

func buildBotAgentBackgroundRun(req bots.AgentRequest) *desktop.BackgroundRun {
	var paths []string
	if strings.TrimSpace(req.Cwd) != "" {
		paths = []string{req.Cwd}
	} else if len(req.AllowedPaths) > 0 {
		paths = slices.Clone(req.AllowedPaths)
	} else {
		paths = []string{}
	}
	pathsCopy := slices.Clone(paths)
	return &desktop.BackgroundRun{
		Level:     2,
		Ask:       func(string, string, string) bool { return false },
		Tainted:   req.Tainted,
		Trusted:   false,
		AutoJudge: false,
		AutoAll:   func() bool { return false },
		Paths:     pathsCopy,
		Live: func() (desktop.LiveGrant, bool) {
			return desktop.LiveGrant{
				Level:     2,
				Paths:     pathsCopy,
				AutoJudge: false,
			}, true
		},
	}
}

func isConnectedMCPTool(mcpSvc *mcpbridge.Service, toolName string) bool {
	if mcpSvc == nil || strings.TrimSpace(toolName) == "" {
		return false
	}
	for _, srv := range mcpSvc.ListServers() {
		if slices.Contains(srv.ToolNames, toolName) {
			return true
		}
	}
	return false
}

func buildBotMCPBackgroundRun(toolName string, req bots.ConnectorRequest) *desktop.BackgroundRun {
	bgRun := &desktop.BackgroundRun{
		Level:     4,
		Ask:       func(string, string, string) bool { return false },
		Tainted:   req.Tainted && !req.HITLApproved,
		Trusted:   false,
		AutoJudge: false,
		AutoAll:   func() bool { return false },
		Paths:     []string{},
	}
	if server, tool, ok := connections.SplitMcpTool(toolName); ok {
		bgRun.Connections = []desktop.ConnGrant{{
			ConnectionID: connections.McpConnectionID(server),
			Capabilities: []string{"mcp.call"},
			Resources:    []string{tool},
		}}
	}
	return bgRun
}

func (a *bootstrapApp) wireBotRunners(chatFacade *facade.Chat, mcpSvc *mcpbridge.Service) {
	if a.b8 == nil || chatFacade == nil {
		return
	}
	extractMCPToolName := func(action string) string {
		act := strings.TrimSpace(action)
		lower := strings.ToLower(act)
		switch {
		case strings.HasPrefix(lower, "mcp."):
			return act[4:]
		case strings.HasPrefix(lower, "mcp:"):
			return act[4:]
		default:
			return act
		}
	}
	isMCPReadOnly := func(action string) bool {
		if a.toolRegistry == nil {
			return false
		}
		def, ok := a.toolRegistry.Get(extractMCPToolName(action))
		return ok && def.ReadOnly
	}
	if a.b8.Bots != nil {
		a.b8.Bots.SetActionHelpers(isMCPReadOnly, nil)
	}
	if a.b8.BotConnectors != nil {
		a.b8.BotConnectors.SetMCPToolReadOnly(isMCPReadOnly)
	}
	if a.b8.Bots == nil {
		return
	}
	usageCost := func(model string, u *blm.ChatUsage) bots.RunUsage {
		if u == nil {
			return bots.RunUsage{}
		}
		inTok := int64(u.PromptTokens)
		outTok := int64(u.CompletionTokens)
		totTok := int64(u.TotalTokens)
		if totTok == 0 {
			totTok = inTok + outTok
		}
		var cost float64
		if s := usageSvcRef.Load(); s != nil && model != "" {
			if c, ok := s.CostOfTokens(model, usage.CostInput{Input: float64(inTok), Output: float64(outTok)}); ok {
				cost = c
			}
		}
		return bots.RunUsage{
			InputTokens:  inTok,
			OutputTokens: outTok,
			TotalTokens:  totTok,
			CostUsd:      cost,
		}
	}

	a.b8.SetBotRunners(
		func(ctx context.Context, req bots.LLMRequest) (bots.LLMResponse, error) {
			var msgs []blm.ChatMessage
			if req.System != "" {
				msgs = append(msgs, blm.ChatMessage{Role: "system", Content: req.System})
			}
			prompt := req.Prompt
			if len(req.Schema) > 0 {
				if sb, err := json.Marshal(req.Schema); err == nil {
					prompt += "\n\nRespond ONLY with valid JSON matching schema:\n" + string(sb)
				}
			}
			msgs = append(msgs, blm.ChatMessage{Role: "user", Content: prompt})
			role := "chat"
			opts := &facade.ChatStreamOptions{
				Role:     &role,
				Messages: msgs,
				Quiet:    true,
				Signal:   ctx.Done(),
			}
			if req.Model != "" {
				m := req.Model
				opts.Model = &m
			}
			resp, err := chatFacade.SendMessage(ctx, opts)
			if err != nil {
				return bots.LLMResponse{}, err
			}
			outVal := any(resp.Content)
			if len(req.Schema) > 0 {
				var parsed any
				if json.Unmarshal([]byte(strings.TrimSpace(resp.Content)), &parsed) == nil {
					outVal = parsed
				}
			}
			return bots.LLMResponse{
				Output: outVal,
				Usage:  usageCost(resp.Model, resp.Usage),
			}, nil
		},
		func(ctx context.Context, req bots.AgentRequest) (bots.AgentResponse, error) {
			role := "agent-tools"
			var msgs []blm.ChatMessage
			var sysParts []string
			if caID := req.AgentID; caID != "" && a.bundle != nil && a.bundle.CustomAgents != nil {
				if ca, ok := a.bundle.CustomAgents.Get(caID); ok && strings.TrimSpace(ca.SystemPrompt) != "" {
					sysParts = append(sysParts, ca.SystemPrompt)
				}
			}
			if len(sysParts) > 0 {
				msgs = append(msgs, blm.ChatMessage{Role: "system", Content: strings.Join(sysParts, "\n\n")})
			}
			prompt := req.Brief
			if req.Cwd != "" {
				prompt = fmt.Sprintf("Working directory: %s\n\n%s", req.Cwd, req.Brief)
			}
			msgs = append(msgs, blm.ChatMessage{Role: "user", Content: prompt})

			bgRun := buildBotAgentBackgroundRun(req)
			bgCtx := desktop.WithBackground(ctx, bgRun)
			resp, err := chatFacade.Agent(bgCtx, &facade.ChatStreamOptions{
				Role:     &role,
				Messages: msgs,
				Tools:    req.Tools,
				Quiet:    true,
				Signal:   bgCtx.Done(),
			})
			if err != nil {
				return bots.AgentResponse{}, err
			}
			return bots.AgentResponse{
				Summary: resp.Content,
				Usage:   usageCost(resp.Model, resp.Usage),
			}, nil
		},
		func(ctx context.Context, hookID string, input any) (any, error) {
			payload := map[string]string{}
			if m, ok := input.(map[string]any); ok {
				for k, v := range m {
					payload[k] = fmt.Sprint(v)
				}
			}
			trace := hooks.Fire(ctx, a.bundle.Hooks, hookID, payload)
			return map[string]any{
				"event":       trace.Event,
				"blocked":     trace.Blocked,
				"blockReason": trace.BlockReason,
				"payload":     trace.Payload,
			}, nil
		},
		func(ctx context.Context, req bots.ConnectorRequest) (bots.ConnectorResponse, error) {
			if a.toolRegistry == nil {
				return bots.ConnectorResponse{}, fmt.Errorf("tool registry unavailable for %q", req.Action)
			}
			if req.Params != nil {
				if rawTool, exists := req.Params["tool"]; exists && strings.TrimSpace(fmt.Sprint(rawTool)) != "" {
					return bots.ConnectorResponse{}, fmt.Errorf("%w: params.tool override is forbidden for MCP actions", bots.ErrActionDenied)
				}
			}
			toolName := extractMCPToolName(req.Action)
			if !isConnectedMCPTool(mcpSvc, toolName) {
				return bots.ConnectorResponse{}, fmt.Errorf("%w: tool %q is not a connected MCP bridge tool", bots.ErrActionDenied, toolName)
			}
			def, ok := a.toolRegistry.Get(toolName)
			if !ok || def.Execute == nil {
				return bots.ConnectorResponse{}, fmt.Errorf("mcp tool %q not found", toolName)
			}
			args := any(req.Params)
			if nested, exists := req.Params["arguments"]; exists {
				args = nested
			}
			bgCtx := desktop.WithBackground(ctx, buildBotMCPBackgroundRun(toolName, req))
			out, err := def.Execute(bgCtx, args, tools.ExecContext{
				ConversationID: "bot:" + req.BotID,
				ReqID:          req.RunID,
			})
			if err != nil {
				return bots.ConnectorResponse{}, err
			}
			return bots.ConnectorResponse{Output: out, Tainted: true}, nil
		},
	)
}
