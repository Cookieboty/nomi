package swarmhost

import (
	"fmt"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
)

const (
	// RoleMarker identifies injected joinable-role guidance inside system prompts.
	RoleMarker = "【可被蜂群角色提示词】"
	// CoordMarker identifies injected swarm coordinator guidance inside system prompts.
	CoordMarker = "【蜂群主控模式已启用】"
)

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

// BuildHints formats role and coordinator system prompt blocks for convID.
func BuildHints(svc *swarm.Service, convID string) (roleHint, coordHint string) {
	if convID == "" || svc == nil {
		return "", ""
	}
	if rp := svc.JoinableRolePrompt(convID); rp != "" {
		roleHint = fmt.Sprintf(
			RoleMarker+"\n%s\n\n"+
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
		CoordMarker+"\n"+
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

// ApplyCoordinatorHint appends swarm role/coordinator blocks to an options map's system message.
func ApplyCoordinatorHint(svc *swarm.Service, options map[string]any, convID string) {
	roleHint, coordHint := BuildHints(svc, convID)
	if roleHint != "" {
		appendSystemBlock(options, RoleMarker, roleHint)
	}
	if coordHint != "" {
		appendSystemBlock(options, CoordMarker, coordHint)
	}
}

// ApplyCoordinatorHintToMessages returns a copy of msgs with swarm role/coordinator system blocks applied.
func ApplyCoordinatorHintToMessages(svc *swarm.Service, msgs []llm.ChatMessage, convID string) []llm.ChatMessage {
	roleHint, coordHint := BuildHints(svc, convID)
	if roleHint == "" && coordHint == "" {
		return msgs
	}
	out := append([]llm.ChatMessage(nil), msgs...)
	if roleHint != "" {
		out = appendMessageSystemBlock(out, RoleMarker, roleHint)
	}
	if coordHint != "" {
		out = appendMessageSystemBlock(out, CoordMarker, coordHint)
	}
	return out
}
