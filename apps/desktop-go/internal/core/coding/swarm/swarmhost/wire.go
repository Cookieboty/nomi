package swarmhost

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/shadowgit"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ConvReader decouples swarmhost from core/chat/convstore to preserve acyclic core dependencies.
type ConvReader struct {
	List     func() []swarm.PeerConversation
	Messages func(convID string, limit int) ([]json.RawMessage, error)
}

// Options configures a wired swarm host runtime.
type Options struct {
	UserData        string
	Version         string
	Harness         *harness.Orchestrator
	Desktop         *desktop.Service
	Checkpoint      *shadowgit.Store
	Registry        tools.Registry
	Publish         func(channel string, payload any)
	Usage           UsageResolver
	InstalledCLIs   func() []string
	RouteRunner     func(kind, complexity string) *swarm.RunnerSpec
	Convs           ConvReader
	ConsultComplete func(ctx context.Context, sysPrompt, userPrompt string) (string, error)
}

// Runtime holds the live swarm service and MCP server bridge.
type Runtime struct {
	Service *swarm.Service
	Mcp     *mcpserve.Server
}

// Close tears down the MCP server endpoint.
func (r *Runtime) Close() {
	if r != nil && r.Mcp != nil {
		r.Mcp.Close()
	}
}

// McpLaunch issues a nomi-swarm MCP launch entry only for tabs belonging to a swarm.
func (r *Runtime) McpLaunch(tabID string, readOnly bool) *harness.McpLaunch {
	if r == nil || r.Service == nil || r.Mcp == nil || tabID == "" {
		return nil
	}
	_, workerName, ok := r.Service.ScopeForTab(tabID)
	if !ok {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	file, err := r.Mcp.Launch(tabID, workerName, readOnly)
	if err != nil {
		log.Printf("[swarm-mcp] launch failed: %v", err)
		return nil
	}
	url, tok, _ := r.Mcp.SessionCredentials(tabID)
	return &harness.McpLaunch{
		Name:        mcpserve.SwarmServerName,
		Command:     exe,
		Args:        []string{mcpserve.SwarmBridgeFlag, file},
		File:        file,
		URL:         url,
		BearerToken: tok,
	}
}

// Wire starts the swarm MCP server, constructs swarm.Service, hooks harness events, and registers coordinator tools.
func Wire(opts Options) *Runtime {
	mcpSrv := mcpserve.New(mcpserve.Options{
		Dir:        filepath.Join(opts.UserData, "harness", harness.SwarmMcpDir),
		ServerName: mcpserve.SwarmServerName,
		Instructions: "Nomi 蜂群共享消息板（Swarm Bridge）：" +
			"使用 swarm_read_board 读取总目标与队友动态；" +
			"使用 swarm_post_message 发消息并用 @队友名 / @coordinator 协作或打回审查；" +
			"完成后务必调用 swarm_report_done 汇报结果。",
		IsReadTool: func(name string) bool { return name == "swarm_read_board" },
		Wrap: func(ctx context.Context, _ string, tabID string) context.Context {
			return igtools.WithRequester(ctx, tabID)
		},
		Version: opts.Version,
	})
	if err := mcpSrv.Start(); err != nil {
		log.Printf("[swarm-mcp] endpoint start failed: %v", err)
		mcpSrv = nil
	}

	var svc *swarm.Service
	consultConvFn := func(ctx context.Context, targetConvID, fromTitle, question string) (string, error) {
		if opts.Convs.Messages == nil || opts.ConsultComplete == nil {
			return "", fmt.Errorf("consult runtime unavailable")
		}
		msgs, err := opts.Convs.Messages(targetConvID, 16)
		if err != nil {
			return "", err
		}
		var sb strings.Builder
		for _, raw := range msgs {
			var m struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			}
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			text := strings.TrimSpace(fmt.Sprint(m.Content))
			if text == "" || text == "<nil>" {
				continue
			}
			if len([]rune(text)) > 1200 {
				text = string([]rune(text)[:1200]) + "…"
			}
			sb.WriteString(m.Role)
			sb.WriteString(": ")
			sb.WriteString(text)
			sb.WriteString("\n\n")
		}
		historyText := strings.TrimSpace(sb.String())
		if historyText == "" {
			historyText = "（该对话暂无历史消息）"
		}
		cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		sysPrompt := "你是 Nomi 的跨对话只读协作者。请严格基于下方「目标对话上下文摘要」直接、简练地回答来源蜂群提出的问题。" +
			"你处于严格只读模式：禁止编造上下文里没有的事实，若目标对话未涉及该信息请如实说明。"
		if svc != nil {
			if rp := svc.JoinableRolePrompt(targetConvID); rp != "" {
				sysPrompt += "\n\n【本会话蜂群角色提示词】\n" + rp + "\n请严格结合上述角色定位与目标对话上下文回答来源蜂群的问题。"
			}
		}
		userPrompt := fmt.Sprintf(
			"【来源协作蜂群】%s\n【目标对话上下文】\n%s\n\n【问询问题】\n%s",
			fromTitle, historyText, question,
		)
		return opts.ConsultComplete(cctx, sysPrompt, userPrompt)
	}

	svc = swarm.New(swarm.Deps{
		Root:                filepath.Join(opts.UserData, "swarm"),
		Harness:             HarnessAdapter{Orch: opts.Harness, Usage: opts.Usage},
		Desktop:             DesktopAdapter{Service: opts.Desktop},
		Events:              EventsAdapter{PublishFn: opts.Publish},
		Checkpoint:          CheckpointAdapter{Store: opts.Checkpoint},
		Mcp:                 McpAdapter{Server: mcpSrv},
		InstalledCLIs:       opts.InstalledCLIs,
		RouteRunner:         opts.RouteRunner,
		ListConversations:   opts.Convs.List,
		ConsultConversation: consultConvFn,
		TabUsageInWindow: func(tabID, model string, fromMs, toMs int64) *swarm.Usage {
			return ResolveTabUsage(opts.Harness, tabID, model, fromMs, toMs, opts.Usage)
		},
		DefaultCwd: func() string {
			if opts.Harness != nil {
				return opts.Harness.EnsureDefaultDir("")
			}
			return ""
		},
	})
	if mcpSrv != nil {
		mcpSrv.SetTools(svc.WorkerMCPTools())
	}

	if opts.Harness != nil {
		opts.Harness.Events().On("tab-finished", func(v any) {
			e, ok := v.(harness.TabFinished)
			if !ok {
				return
			}
			errText := ""
			if e.Error != nil {
				errText = *e.Error
			}
			go svc.OnTabFinished(e.TabID, e.Ok, e.Text, errText)
		})
		if mcpSrv != nil {
			opts.Harness.Events().On("tabs", func(any) {
				arr, _ := opts.Harness.ListTabs().Get("tabs").([]any)
				alive := map[string]bool{}
				for _, x := range arr {
					if t, ok := x.(*util.Obj); ok && t != nil {
						if id := util.JSString(t.Get("id")); id != "" {
							alive[id] = true
						}
					}
				}
				mcpSrv.RevokeWhere(func(tabID string) bool {
					return !alive[tabID]
				})
			})
		}
	}

	if opts.Registry != nil {
		registerCoordinatorTools(opts.Registry, svc)
	}

	return &Runtime{Service: svc, Mcp: mcpSrv}
}

func registerCoordinatorTools(reg tools.Registry, svc *swarm.Service) {
	for _, def := range igtools.WithDangerousUnset(svc.CoordinatorTools()) {
		def := def
		switch def.Name {
		case "swarm_propose":
			def.Relevant = func(t tools.Turn) bool {
				if t.ConversationID != "" && svc.HasActiveForConversation(t.ConversationID) {
					return false
				}
				return igtools.SwarmRelevant(t)
			}
		case "swarm_list_nomi_peers", "swarm_notify_nomi", "swarm_consult_nomi", "swarm_handoff_nomi":
			def.Relevant = func(t tools.Turn) bool {
				if t.ConversationID != "" && (svc.HasActiveForConversation(t.ConversationID) || svc.HasUnreadNotifications(t.ConversationID) || svc.IsJoinable(t.ConversationID)) {
					return true
				}
				if igtools.SwarmRelevant(t) {
					return true
				}
				low := strings.ToLower(t.UserText)
				return strings.Contains(low, "通知") || strings.Contains(low, "对话") || strings.Contains(low, "交接") || strings.Contains(low, "问询") || strings.Contains(low, "notify")
			}
		default:
			baseGate := igtools.WithGate(def)
			def.Relevant = func(t tools.Turn) bool {
				if t.ConversationID != "" && svc.HasActiveForConversation(t.ConversationID) {
					return true
				}
				return tools.IsRelevant(baseGate, t)
			}
		}
		reg.Register(def)
	}
}
