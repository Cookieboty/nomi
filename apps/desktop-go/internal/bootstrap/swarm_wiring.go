package bootstrap

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm/swarmhost"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/codinghandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
)

var (
	swarmRuntime atomic.Pointer[swarmhost.Runtime]
	swarmSvcRef  atomic.Pointer[swarm.Service]
)

// runSwarmBridge forwards stdio MCP JSON-RPC traffic for swarm worker CLIs invoked with `--swarm-mcp <token-file>`.
func runSwarmBridge() bool {
	if len(os.Args) < 3 || os.Args[1] != mcpserve.SwarmBridgeFlag {
		return false
	}
	os.Exit(mcpserve.Bridge(os.Args[2], os.Stdin, os.Stdout, os.Stderr))
	return true
}

// swarmMcpLaunch 仅对归属于蜂群的标签发放 nomi-swarm MCP 启动项；普通标签返回 nil，零开销。
func swarmMcpLaunch(tabID, _ string, readOnly bool) *harness.McpLaunch {
	return swarmRuntime.Load().McpLaunch(tabID, readOnly)
}

func wireSwarm(
	router *contract.Router,
	userData string,
	d *desktop.Service,
	reg tools.Registry,
	convs *convstore.Store,
	consultComplete func(ctx context.Context, sysPrompt, userPrompt string) (string, error),
) func() {
	rt := swarmhost.Wire(swarmhost.Options{
		UserData:   userData,
		Version:    hostports.AppVersion,
		Harness:    harnessOrch,
		Desktop:    d,
		Checkpoint: checkpointStore,
		Registry:   reg,
		Publish: func(channel string, payload any) {
			if router != nil {
				router.EmitTo(channel, payload, "chat")
			}
		},
		Usage: swarmhost.UsageResolver{
			TabGatewayUsage: func(tabID string, fromMs, toMs float64) *swarmhost.GatewayUsage {
				q := qualityRef.Load()
				if q == nil {
					return nil
				}
				gw := q.TabGatewayUsage(tabID, fromMs, toMs)
				if gw == nil {
					return nil
				}
				return &swarmhost.GatewayUsage{
					Calls:            int64(gw.Calls),
					InputTokens:      gw.InputTokens,
					OutputTokens:     gw.OutputTokens,
					CacheReadTokens:  gw.CacheReadTokens,
					CacheWriteTokens: gw.CacheWriteTokens,
					CostUsd:          gw.CostUsd,
				}
			},
			CostTokens: func(model string, in usage.CostInput) (float64, bool) {
				return usageCostTokens(model, in)
			},
		},
		InstalledCLIs: func() []string {
			if dlg := delegateSvc.Load(); dlg != nil {
				return dlg.Installed()
			}
			return nil
		},
		RouteRunner: func(kind, complexity string) *swarm.RunnerSpec {
			dlg := delegateSvc.Load()
			if dlg == nil {
				return nil
			}
			r := dlg.ResolveRunnerFor(kind, complexity)
			if r == nil {
				return nil
			}
			return &swarm.RunnerSpec{
				ID: r.PresetID, CLI: r.Cli, Source: r.Source,
				AccountID: r.AccountID, Model: r.Model, ReasoningEffort: r.ReasoningEffort,
			}
		},
		Convs: swarmhost.ConvReader{
			List: func() []swarm.PeerConversation {
				if convs == nil {
					return nil
				}
				st, err := convs.State()
				if err != nil {
					return nil
				}
				out := make([]swarm.PeerConversation, 0, len(st.Conversations))
				for _, raw := range st.Conversations {
					var m struct {
						ID         string `json:"id"`
						Name       string `json:"name"`
						Title      string `json:"title"`
						Backend    string `json:"backend"`
						ProjectID  string `json:"projectId"`
						Archived   bool   `json:"archived"`
						ArchivedAt any    `json:"archivedAt"`
					}
					if json.Unmarshal(raw, &m) != nil || m.ID == "" || m.Archived || m.ArchivedAt != nil {
						continue
					}
					if m.Backend != "" && m.Backend != "nomi" {
						continue
					}
					title := strings.TrimSpace(m.Name)
					if title == "" {
						title = strings.TrimSpace(m.Title)
					}
					if title == "" {
						title = m.ID
					}
					out = append(out, swarm.PeerConversation{
						ConversationID: m.ID, Title: title, ProjectID: m.ProjectID,
						Preview: strings.TrimSpace(st.Previews[m.ID]),
					})
				}
				return out
			},
			Messages: func(convID string, limit int) ([]json.RawMessage, error) {
				if convs == nil {
					return nil, nil
				}
				return convs.Messages(convID, limit)
			},
		},
		ConsultComplete: consultComplete,
	})
	swarmRuntime.Store(rt)
	swarmSvcRef.Store(rt.Service)
	codinghandlers.RegisterSwarm(router, func() codinghandlers.Swarm { return rt.Service })
	return func() {
		swarmSvcRef.Store(nil)
		swarmRuntime.Store(nil)
		rt.Close()
	}
}

const swarmCoordMarker = swarmhost.CoordMarker

// applySwarmCoordinatorHint 在对话存在活跃蜂群或启用「可被蜂群角色提示词」时向 system prompt 追加对应协作指令。
func applySwarmCoordinatorHint(options map[string]any, convID string) {
	swarmhost.ApplyCoordinatorHint(swarmSvcRef.Load(), options, convID)
}

// applySwarmCoordinatorHintToMessages 为后台 Nomi 执行器消息列表注入蜂群主控上下文提示。
func applySwarmCoordinatorHintToMessages(msgs []llm.ChatMessage, convID string) []llm.ChatMessage {
	return swarmhost.ApplyCoordinatorHintToMessages(swarmSvcRef.Load(), msgs, convID)
}
