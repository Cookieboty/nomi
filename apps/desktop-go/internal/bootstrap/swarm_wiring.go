package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/shadowgit"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/codinghandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

var (
	swarmMcpSrv *mcpserve.Server
	swarmSvcRef atomic.Pointer[swarm.Service]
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
	sw := swarmSvcRef.Load()
	if sw == nil || swarmMcpSrv == nil || tabID == "" {
		return nil
	}
	_, workerName, ok := sw.ScopeForTab(tabID)
	if !ok {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	if r, e := filepath.EvalSymlinks(exe); e == nil {
		exe = r
	}
	file, err := swarmMcpSrv.Launch(tabID, workerName, readOnly)
	if err != nil {
		log.Printf("[swarm-mcp] launch failed: %v", err)
		return nil
	}
	url, tok, _ := swarmMcpSrv.SessionCredentials(tabID)
	return &harness.McpLaunch{
		Name:        mcpserve.SwarmServerName,
		Command:     exe,
		Args:        []string{mcpserve.SwarmBridgeFlag, file},
		File:        file,
		URL:         url,
		BearerToken: tok,
	}
}

type swarmHarnessAdapter struct{ o *harness.Orchestrator }

func (a swarmHarnessAdapter) CreateTab(opts harness.CreateTabOpts) (*util.Obj, error) {
	return catchErr(func() *util.Obj { return a.o.CreateTabWithOpts(opts) })
}

func (a swarmHarnessAdapter) SendTab(id, prompt string) (*util.Obj, error) {
	f, err := catchErr(func() *util.Future[*util.Obj] { return a.o.SendTab(id, prompt, nil, false) })
	if err != nil {
		return nil, err
	}
	return f.Wait()
}

func (a swarmHarnessAdapter) CancelTab(id string) { a.o.CancelTab(id) }

func (a swarmHarnessAdapter) FreezeTab(id string, pids []int, by string) bool {
	return a.o.FreezeTab(id, pids, by)
}

func (a swarmHarnessAdapter) ThawTab(id string) bool { return a.o.ThawTab(id) }

func (a swarmHarnessAdapter) TabPids(id string) []int { return a.o.TabPids(id) }

func (a swarmHarnessAdapter) ListTabs() *util.Obj { return a.o.ListTabs() }

func (a swarmHarnessAdapter) RecentCwds() []string { return a.o.RecentCwds() }

func (a swarmHarnessAdapter) LastTabUsage(id string) *swarm.Usage {
	return resolveSwarmTabUsage(a.o, id, "", 0, 0)
}

func resolveSwarmTabUsage(o *harness.Orchestrator, tabID, model string, fromMs, toMs int64) *swarm.Usage {
	if tabID == "" {
		return nil
	}
	if q := qualityRef.Load(); q != nil {
		if gw := q.TabGatewayUsage(tabID, float64(fromMs), float64(toMs)); gw != nil && gw.Calls > 0 {
			cost := gw.CostUsd
			if cost == 0 && model != "" {
				if c, ok := usageCostTokens(model, usage.CostInput{
					Input:      gw.InputTokens,
					Output:     gw.OutputTokens,
					CacheRead:  gw.CacheReadTokens,
					CacheWrite: gw.CacheWriteTokens,
				}); ok {
					cost = c
				}
			}
			return &swarm.Usage{
				InputTokens:      gw.InputTokens,
				OutputTokens:     gw.OutputTokens,
				CacheReadTokens:  gw.CacheReadTokens,
				CacheWriteTokens: gw.CacheWriteTokens,
				CostUsd:          cost,
			}
		}
	}
	if o == nil {
		return nil
	}
	u := o.TabTotalUsage(tabID)
	if u == nil {
		return nil
	}
	out := &swarm.Usage{}
	if v, ok := u.Get("inputTokens").(float64); ok {
		out.InputTokens = v
	}
	if v, ok := u.Get("outputTokens").(float64); ok {
		out.OutputTokens = v
	}
	if v, ok := u.Get("cacheReadTokens").(float64); ok {
		out.CacheReadTokens = v
	}
	if v, ok := u.Get("cacheWriteTokens").(float64); ok {
		out.CacheWriteTokens = v
	}
	if v, ok := u.Get("costUsd").(float64); ok {
		out.CostUsd = v
	}
	m := strings.TrimSpace(model)
	if m == "" {
		msgs := o.TabMessages(tabID)
		for i := len(msgs) - 1; i >= 0; i-- {
			msg := msgs[i]
			if msg == nil || msg.Get("role") != "assistant" {
				continue
			}
			if mm, _ := msg.Get("model").(string); strings.TrimSpace(mm) != "" {
				m = strings.TrimSpace(mm)
				break
			}
		}
	}
	if m != "" {
		if c, ok := usageCostTokens(m, usage.CostInput{
			Input:      out.InputTokens,
			Output:     out.OutputTokens,
			CacheRead:  out.CacheReadTokens,
			CacheWrite: out.CacheWriteTokens,
		}); ok {
			out.CostUsd = c
		} else if strings.HasPrefix(m, "provider/") || strings.HasPrefix(m, "proxy/") || !strings.HasPrefix(usage.NormalizeModel(m), "claude-") {
			out.CostUsd = 0
		}
	}
	return out
}

type swarmDesktopAdapter struct{ s *desktop.Service }

func (a swarmDesktopAdapter) WorkspaceOf(projectID any) desktop.Workspace {
	if a.s == nil || a.s.Broker == nil {
		return desktop.Workspace{}
	}
	return a.s.Broker.WorkspaceOf(projectID)
}

func (a swarmDesktopAdapter) Guard(p any, need string, allowMissing bool) desktop.GuardResult {
	if a.s == nil || a.s.Broker == nil {
		return desktop.GuardResult{OK: true}
	}
	return a.s.Broker.Guard(p, need, allowMissing)
}

func (a swarmDesktopAdapter) GuardIn(ws desktop.Workspace, p any, need string, allowMissing bool) desktop.GuardResult {
	if a.s == nil || a.s.Broker == nil {
		return desktop.GuardResult{OK: true}
	}
	return a.s.Broker.GuardIn(ws, p, need, allowMissing)
}

type swarmCheckpointAdapter struct{ store *shadowgit.Store }

func (a swarmCheckpointAdapter) Capture(ctx context.Context, scopeID, turnID, cwd string) (string, error) {
	if a.store == nil {
		return "", nil
	}
	return a.store.Capture(ctx, scopeID, turnID, cwd)
}

type swarmEventsAdapter struct{ router *contract.Router }

func (a swarmEventsAdapter) Publish(channel string, payload any) {
	if a.router == nil {
		return
	}
	a.router.EmitTo(channel, payload, "chat")
}

type swarmMcpAdapter struct{ srv *mcpserve.Server }

func (a swarmMcpAdapter) Revoke(tabID string) {
	if a.srv != nil && tabID != "" {
		a.srv.Revoke(tabID)
	}
}

func wireSwarm(
	router *contract.Router,
	userData string,
	d *desktop.Service,
	reg tools.Registry,
	convs *convstore.Store,
	consultComplete func(ctx context.Context, sysPrompt, userPrompt string) (string, error),
) func() {
	var mcpSrv *mcpserve.Server
	mcpSrv = mcpserve.New(mcpserve.Options{
		Dir:        filepath.Join(userData, "harness", harness.SwarmMcpDir),
		ServerName: mcpserve.SwarmServerName,
		Instructions: "Nomi 蜂群共享消息板（Swarm Bridge）：" +
			"使用 swarm_read_board 读取总目标与队友动态；" +
			"使用 swarm_post_message 发消息并用 @队友名 / @coordinator 协作或打回审查；" +
			"完成后务必调用 swarm_report_done 汇报结果。",
		IsReadTool: func(name string) bool { return name == "swarm_read_board" },
		Wrap: func(ctx context.Context, _ string, tabID string) context.Context {
			// 把所属标签 id 注入 ctx，保证 WorkerMCPTools 严格按标签身份隔离，不可伪造跨蜂群发帖。
			return igtools.WithRequester(ctx, tabID)
		},
		Version: hostports.AppVersion,
	})
	if err := mcpSrv.Start(); err != nil {
		log.Printf("[swarm-mcp] endpoint start failed: %v", err)
	} else {
		swarmMcpSrv = mcpSrv
	}

	installedFn := func() []string {
		if dlg := delegateSvc.Load(); dlg != nil {
			return dlg.Installed()
		}
		return nil
	}
	routeFn := func(kind, complexity string) *swarm.RunnerSpec {
		dlg := delegateSvc.Load()
		if dlg == nil {
			return nil
		}
		r := dlg.ResolveRunnerFor(kind, complexity)
		if r == nil {
			return nil
		}
		return &swarm.RunnerSpec{
			ID:              r.PresetID,
			CLI:             r.Cli,
			Source:          r.Source,
			AccountID:       r.AccountID,
			Model:           r.Model,
			ReasoningEffort: r.ReasoningEffort,
		}
	}
	listConvsFn := func() []swarm.PeerConversation {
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
				ConversationID: m.ID,
				Title:          title,
				ProjectID:      m.ProjectID,
				Preview:        strings.TrimSpace(st.Previews[m.ID]),
			})
		}
		return out
	}

	consultConvFn := func(ctx context.Context, targetConvID, fromTitle, question string) (string, error) {
		if convs == nil || consultComplete == nil {
			return "", fmt.Errorf("consult runtime unavailable")
		}
		msgs, err := convs.Messages(targetConvID, 16)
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
		if sw := swarmSvcRef.Load(); sw != nil {
			if rp := sw.JoinableRolePrompt(targetConvID); rp != "" {
				sysPrompt += "\n\n【本会话蜂群角色提示词】\n" + rp + "\n请严格结合上述角色定位与目标对话上下文回答来源蜂群的问题。"
			}
		}
		userPrompt := fmt.Sprintf(
			"【来源协作蜂群】%s\n【目标对话上下文】\n%s\n\n【问询问题】\n%s",
			fromTitle, historyText, question,
		)
		return consultComplete(cctx, sysPrompt, userPrompt)
	}

	svc := swarm.New(swarm.Deps{
		Root:                filepath.Join(userData, "swarm"),
		Harness:             swarmHarnessAdapter{o: harnessOrch},
		Desktop:             swarmDesktopAdapter{s: d},
		Events:              swarmEventsAdapter{router: router},
		Checkpoint:          swarmCheckpointAdapter{store: checkpointStore},
		Mcp:                 swarmMcpAdapter{srv: mcpSrv},
		InstalledCLIs:       installedFn,
		RouteRunner:         routeFn,
		ListConversations:   listConvsFn,
		ConsultConversation: consultConvFn,
		TabUsageInWindow: func(tabID, model string, fromMs, toMs int64) *swarm.Usage {
			return resolveSwarmTabUsage(harnessOrch, tabID, model, fromMs, toMs)
		},
		DefaultCwd: func() string {
			if harnessOrch != nil {
				return harnessOrch.EnsureDefaultDir("")
			}
			return ""
		},
	})
	if mcpSrv != nil {
		mcpSrv.SetTools(svc.WorkerMCPTools())
	}
	swarmSvcRef.Store(svc)

	if harnessOrch != nil {
		harnessOrch.Events().On("tab-finished", func(v any) {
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
			harnessOrch.Events().On("tabs", func(any) {
				arr, _ := harnessOrch.ListTabs().Get("tabs").([]any)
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

	if reg != nil {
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

	codinghandlers.RegisterSwarm(router, func() codinghandlers.Swarm { return svc })

	return func() {
		swarmSvcRef.Store(nil)
		swarmMcpSrv = nil
		if mcpSrv != nil {
			mcpSrv.Close()
		}
	}
}

func appendSystemBlock(options map[string]any, marker, block string) {
	if options == nil || block == "" {
		return
	}
	msgs, ok := options["messages"].([]any)
	if !ok {
		return
	}
	for _, x := range msgs {
		m, _ := x.(map[string]any)
		if m == nil || m["role"] != "system" {
			continue
		}
		if c, ok := m["content"].(string); ok {
			if marker == "" || !strings.Contains(c, marker) {
				m["content"] = c + "\n\n" + block
			}
			return
		}
	}
	options["messages"] = append([]any{map[string]any{"role": "system", "content": block}}, msgs...)
}

const (
	swarmRoleMarker  = "【可被蜂群角色提示词】"
	swarmCoordMarker = "【蜂群主控模式已启用】"
)

func buildSwarmHints(convID string) (roleHint, coordHint string) {
	if convID == "" {
		return "", ""
	}
	svc := swarmSvcRef.Load()
	if svc == nil {
		return "", ""
	}
	if rp := svc.JoinableRolePrompt(convID); rp != "" {
		roleHint = fmt.Sprintf(
			swarmRoleMarker+"\n%s\n\n"+
				"当本对话作为同工作区专职/待命角色被其他主 Nomi 蜂群通过交接（handoff）或通知唤醒时，"+
				"请严格遵循上述角色定位、专注范围与交付标准推进工作；完成后如需回传结论或继续下游移交，可调用 `swarm_notify_nomi` 或 `swarm_handoff_nomi`。",
			rp,
		)
	}
	if !svc.HasActiveForConversation(convID) {
		return roleHint, ""
	}
	sess := svc.GetByConversation(convID)
	if sess == nil {
		return roleHint, ""
	}
	pref := "无需手工挑选 CLI：请根据子任务 `kind`（coding/review/research/prd）与 `complexity`（complex/simple）调用 `swarm_add_worker`，由 Nomi 自动按任务复杂度路由最佳 CLI 与模型。"
	if len(sess.PreferredRunners) > 0 {
		var runnerDesc []string
		for _, r := range sess.PreferredRunners {
			desc := r.CLI
			if r.Model != "" {
				desc += "/" + r.Model
			}
			var meta []string
			if r.Source != "" {
				meta = append(meta, r.Source)
			}
			if r.ReasoningEffort != "" {
				meta = append(meta, "effort="+r.ReasoningEffort)
			}
			if r.Label != "" {
				meta = append(meta, r.Label)
			}
			if len(meta) > 0 {
				desc += " (" + strings.Join(meta, ", ") + ")"
			}
			runnerDesc = append(runnerDesc, desc)
		}
		pref = "用户指定 CLI × 模型池：" + strings.Join(runnerDesc, "、")
	} else if len(sess.PreferredCLIs) > 0 {
		pref = "用户指定偏好 CLI：" + strings.Join(sess.PreferredCLIs, "、")
	}
	discoverable := svc.DiscoverablePeers(convID, sess.ProjectID)
	var peerLines []string
	for _, p := range discoverable {
		tag := "已联结"
		if p.Relation == "joinable" {
			tag = "同工作区·可被蜂群待命"
		} else if p.Relation == "inbound" {
			tag = "上游来源"
		}
		desc := fmt.Sprintf("- %s (conversationId=%s, %s)", p.Title, p.ConversationID, tag)
		if p.RolePrompt != "" {
			desc += " · 蜂群角色提示词：" + p.RolePrompt
		} else if p.Preview != "" {
			desc += " · 职责摘要：" + p.Preview
		}
		peerLines = append(peerLines, desc)
	}
	peerSection := ""
	if len(peerLines) > 0 {
		peerSection = "\n- 同组已授权及同工作区「可被蜂群」的主 Nomi 对话：\n" +
			strings.Join(peerLines, "\n") +
			"\n  （协作指引：若对端职责涉及背景答疑，动工前先调用 `swarm_consult_nomi` 只读问询；若某项收口工作如全局回归测试/文档同步等已有对应职责待命对话承担，请让当前子代理聚焦自身改造并跳过重复耗时步骤，待本蜂群所有任务收口后调用 `swarm_handoff_nomi` 正式移交对方续接！）"
	}
	var workerLines []string
	for _, w := range sess.Workers {
		modelPart := ""
		if w.Model != "" {
			modelPart = "，模型=" + w.Model
		}
		workerLines = append(workerLines, fmt.Sprintf("- @%s（%s，CLI=%s%s，隔离=%s，状态=%s，轮次=%d）",
			w.Name, w.Role, w.CLI, modelPart, w.WorkspaceMode, w.Status, w.Turns))
	}
	workerSection := "尚无成员（请先拆解并立即调用 swarm_add_worker 拉起各角色成员）"
	if len(workerLines) > 0 {
		workerSection = strings.Join(workerLines, "\n")
	}
	coordHint = fmt.Sprintf(
		swarmCoordMarker+"\n"+
			"- 蜂群 ID：%s · 标题：%s\n"+
			"- 总目标：%s\n"+
			"- 成员路由策略：%s%s\n"+
			"- 当前成员：\n%s\n\n"+
			"主控规则：\n"+
			"1. 先拆解出清晰的职责分工，立即并行调用 `swarm_add_worker` 拉起多个具名成员（写入/改代码用 `worktree`，只读审查用 `inherit`；传清晰 `kind` 与 `complexity` 由 Nomi 自动路由 CLI 与模型）。\n"+
			"2. 各成员会通过 `nomi-swarm` 共享消息板直接横向 `@` 协作与互审，无需你逐轮人工转述。\n"+
			"3. 通过 `swarm_status` 跟踪进度，通过 `swarm_board_post` 协调或 `@` 空闲成员返工；涉及跨主 Nomi 联调或同工作区「可被蜂群」待命对话协作时，只读查现状用 `swarm_consult_nomi`，阶段完成移交后续流程用 `swarm_handoff_nomi`。\n"+
			"4. 所有 worktree 成员完成并通过审查后，调用 `swarm_merge` 收口合并回主工作区，再向用户汇总最终结论。",
		sess.ID, sess.Title, sess.Goal, pref, peerSection, workerSection,
	)
	return roleHint, coordHint
}

// applySwarmCoordinatorHint 在对话存在活跃蜂群或启用「可被蜂群角色提示词」时向 system prompt 追加对应协作指令（不修改既有 dispatch-hint.golden）。
func applySwarmCoordinatorHint(options map[string]any, convID string) {
	roleHint, coordHint := buildSwarmHints(convID)
	if roleHint != "" {
		appendSystemBlock(options, swarmRoleMarker, roleHint)
	}
	if coordHint != "" {
		appendSystemBlock(options, swarmCoordMarker, coordHint)
	}
}

func appendMessageSystemBlock(msgs []llm.ChatMessage, marker, block string) []llm.ChatMessage {
	if block == "" {
		return msgs
	}
	for i := range msgs {
		if msgs[i].Role != "system" {
			continue
		}
		if marker == "" || !strings.Contains(msgs[i].Content, marker) {
			if msgs[i].Content != "" {
				msgs[i].Content += "\n\n" + block
			} else {
				msgs[i].Content = block
			}
		}
		return msgs
	}
	return append([]llm.ChatMessage{{Role: "system", Content: block}}, msgs...)
}

// applySwarmCoordinatorHintToMessages 为后台 Nomi 执行器消息列表注入蜂群主控上下文提示。
func applySwarmCoordinatorHintToMessages(msgs []llm.ChatMessage, convID string) []llm.ChatMessage {
	roleHint, coordHint := buildSwarmHints(convID)
	if roleHint == "" && coordHint == "" {
		return msgs
	}
	out := append([]llm.ChatMessage(nil), msgs...)
	if roleHint != "" {
		out = appendMessageSystemBlock(out, swarmRoleMarker, roleHint)
	}
	if coordHint != "" {
		out = appendMessageSystemBlock(out, swarmCoordMarker, coordHint)
	}
	return out
}
