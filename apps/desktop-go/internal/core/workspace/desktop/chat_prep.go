package desktop

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/sidechat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/prompts"
	tr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

// 对话请求发出前的准备：prepareChat + applyConversationWorkspace + receiversFor/checkSendAll

// ReceiversFor = receiversFor(provider, roles)：有 provider 用它；否则取候选角色里的全部 provider（按 id 去重）
func ReceiversFor(provider *Provider, roles []Role, providerFor func(Role) *Provider) []*Provider {
	if provider != nil {
		return []*Provider{provider}
	}
	out := []*Provider{}
	for _, r := range roles {
		p := providerFor(r)
		if p == nil {
			continue
		}
		dup := false
		for _, x := range out {
			if x.ID == p.ID {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, p)
		}
	}
	return out
}

// CheckSendAll = checkSendAll：逐个校验，返回第一个失败码，全通过 ""
func CheckSendAll(receivers []*Provider, signal context.Context, what string, checkSend func(*Provider, context.Context, string) string) string {
	for _, r := range receivers {
		if res := checkSend(r, signal, what); res != "" {
			return res
		}
	}
	return ""
}

// ReceiversFor 方法形式（provider 为 nil = undefined）
func (s *Service) ReceiversFor(provider *Provider, roles []Role) []*Provider {
	return ReceiversFor(provider, roles, s.ProviderFor)
}

// CheckSendAll 方法形式
func (s *Service) CheckSendAll(receivers []*Provider, signal context.Context, what string) string {
	return CheckSendAll(receivers, signal, what, s.Broker.CheckSend)
}

// WorkspaceSystemHint：项目提示（prompts/text/workspace.md，默认本机有可委派的 agent）
func WorkspaceSystemHint(name string, ws Workspace, autoApprove bool) string {
	return WorkspaceSystemHintFor(name, ws, autoApprove, true)
}

// WorkspaceSystemHintFor：项目提示（显式传入本机是否有可委派的 agent）
func WorkspaceSystemHintFor(name string, ws Workspace, autoApprove, hasCLI bool) string {
	return prompts.Render("workspace", map[string]any{"Name": name, "Workspace": ws.Primary, "Extra": ws.Extra, "AutoApprove": autoApprove, "HasCli": hasCLI})
}

// WorkspaceBroker：PrepareChat 用到的 PermissionBroker 能力
type WorkspaceBroker struct {
	WorkspaceOf func(projectID any) Workspace
	ProjectName func(id string) string
	AutoApprove func() bool
	HasCLI      func() bool
}

// ApplyConversationWorkspace：按 extra.projectId 取这一轮的项目目录（就地改写 options）。
// 视图只能带 projectId；extra.cwd 由这里按项目的主文件夹重写（视图带来的一律丢掉），工具的工作目录与门控用它。
func ApplyConversationWorkspace(options map[string]any, b WorkspaceBroker) (Workspace, error) {
	rawExtra := options["extra"]
	if !jsTruthy(rawExtra) {
		return Workspace{}, nil
	}
	extra, isObj := rawExtra.(map[string]any)
	if !isObj {
		if _, isArr := rawExtra.([]any); isArr {
			return Workspace{}, nil
		}
		return Workspace{}, errors.New("Cannot use 'in' operator to search for 'projectId' in " + jsString(rawExtra))
	}
	delete(extra, "cwd")
	pid, has := extra["projectId"]
	if !has {
		return Workspace{}, nil
	}
	ws := b.WorkspaceOf(pid)
	if ws.Empty() {
		delete(extra, "projectId")
		return Workspace{}, nil
	}
	extra["projectId"] = ws.ProjectID
	extra["cwd"] = ws.Primary
	name := ""
	if b.ProjectName != nil {
		name = b.ProjectName(ws.ProjectID)
	}
	hasCLI := true
	if b.HasCLI != nil {
		hasCLI = b.HasCLI()
	}
	hint := WorkspaceSystemHintFor(name, ws, b.AutoApprove(), hasCLI)
	if msgs, ok := options["messages"].([]any); ok {
		for _, x := range msgs {
			if x == nil {
				return Workspace{}, errors.New("Cannot read properties of null (reading 'role')")
			}
			m, _ := x.(map[string]any)
			if m == nil {
				continue
			}
			if m["role"] == "system" {
				if c, ok := m["content"].(string); ok {
					m["content"] = c + "\n\n" + hint
					return ws, nil
				}
			}
		}
		options["messages"] = append([]any{map[string]any{"role": "system", "content": hint}}, msgs...)
	}
	return ws, nil
}

func jsTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0 && x == x
	}
	return true
}

func jsString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// ChatPrep prepareChat 的依赖（services.desktop 的切片）
type ChatPrep struct {
	Broker      WorkspaceBroker
	ProviderFor func(Role) *Provider
	ReceiverOf  func(id, baseURL string) *Provider
	CheckSend   func(*Provider, context.Context, string) string
	// AfterWorkspace：会话工作区之后、外发检查之前的就地改写（main.go 在这里追加派出去的判断规则）
	AfterWorkspace func(options map[string]any, method string) error
}

// ChatPrep 取本服务的依赖
func (s *Service) ChatPrep() ChatPrep {
	return ChatPrep{
		Broker: WorkspaceBroker{WorkspaceOf: s.Broker.WorkspaceOf,
			ProjectName: func(id string) string { return s.Broker.ProjectName(id) },
			AutoApprove: func() bool { return s.Broker.AutoApprove() }},
		ProviderFor: s.ProviderFor,
		ReceiverOf:  s.ReceiverOf,
		CheckSend:   s.Broker.CheckSend,
	}
}

// Managed API history shares one message with the current request. Default to
// the filtered text until the actual receiver is approved. The private value
// cannot be supplied by a JSON client or serialized to the provider.
type managedAgentHistory struct{ full string }

func ManagedUserMessage(payload, safe string) map[string]any {
	msg := map[string]any{"role": "user", "content": safe}
	if safe != payload {
		msg["managedAgentHistory"] = managedAgentHistory{full: payload}
	}
	return msg
}

func resolveOutboundRole(options map[string]any, method string) Role {
	fallback := "chat"
	if strings.HasPrefix(method, "agent") {
		fallback = "agent-tools"
	}
	if r, ok := options["role"].(string); ok && sidechat.KnownRole(r) {
		return r
	}
	return fallback
}

func (c ChatPrep) prepareAgentHistory(ctx context.Context, options map[string]any, method string) {
	messages, _ := options["messages"].([]any)
	for _, raw := range messages {
		m, _ := raw.(map[string]any)
		history, ok := m["managedAgentHistory"].(managedAgentHistory)
		if !ok {
			continue
		}
		delete(m, "managedAgentHistory")
		var receiver *Provider
		if id, _ := options["provider"].(string); id != "" {
			if c.ReceiverOf != nil {
				receiver = c.ReceiverOf(id, "")
			}
		} else if c.ProviderFor != nil {
			role := resolveOutboundRole(options, method)
			if model, _ := options["model"].(string); model != "" {
				if ref, ok := sidechat.ModelRef(sidechat.ModelRolePrefix + model); ok {
					role = sidechat.ModelRolePrefix + ref
				}
			}
			receiver = c.ProviderFor(role)
		}
		if receiver != nil && c.CheckSend != nil && c.CheckSend(receiver, ctx, tr.T("electron.common.coding-assistant-output")) == "" {
			m["content"] = history.full
		}
	}
}

// PrepareChat：AI 路由的 prepareChat 钩子
func (c ChatPrep) PrepareChat(options map[string]any, method string, signal <-chan struct{}) error {
	if _, err := ApplyConversationWorkspace(options, c.Broker); err != nil {
		return err
	}
	if c.AfterWorkspace != nil {
		if err := c.AfterWorkspace(options, method); err != nil {
			return err
		}
	}
	ctx, cancel := chanContext(signal)
	defer cancel()
	c.prepareAgentHistory(ctx, options, method)
	role := resolveOutboundRole(options, method)
	return GuardOutboundMessages(options["messages"], func(what string) SendVerdict {
		return CheckSendAll(ReceiversFor(nil, []Role{role}, c.ProviderFor), ctx, what, c.CheckSend)
	})
}

func chanContext(signal <-chan struct{}) (context.Context, context.CancelFunc) {
	if signal == nil {
		return context.Background(), func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-signal:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}
