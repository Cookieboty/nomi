package desktop

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	tr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

// CanSendQuietly：发给这个模型要不要先问用户（云端首次发送）；不弹窗，本地 / 已同意过的返回 true
func (b *PermissionBroker) CanSendQuietly(p *Provider) bool {
	if p == nil {
		return false
	}
	if p.Local {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.settings.LocalOnly {
		return false
	}
	return slices.Contains(b.settings.CloudAcked, p.ID)
}

// RequestScope：请用户授权一个文件夹（对话窗口里的卡片，不受权限模式与「全部自动」影响）。
// 建议的文件夹先按工作区根的规则校验（绝对路径、存在、是文件夹、不过宽、不在黑名单），不过的不给
// 「授权这个」，只能另选。allowed 时 path 为校验后的真实路径；没有界面时按拒绝处理。
func (b *PermissionBroker) RequestScope(suggested, mode, reason string, signal context.Context) (ScopeDecision, string) {
	if (b.UI == nil && managedConfirmFrom(signal) == nil) || (signal != nil && signal.Err() != nil) {
		return "denied", ""
	}
	real := ""
	if suggested != "" {
		real = b.scopeCandidate(suggested)
	}
	if real != "" && !b.reviewTainted(signal) {
		need := "read"
		if mode == "read-write" {
			need = "write"
		}
		if b.Guard(real, need, false).OK && b.WithinTaskPaths(signal, real) {
			return "allowed", real
		}
	}
	var path any
	if suggested != "" {
		path = suggested
	}
	req := ConfirmRequest{Tool: "desktop_request_scope", Danger: "read", Summary: tr.T("electron.common.grant-nomi-access-to-this-folder"),
		ArgsJSON: prettyJSON(map[string]any{"path": path, "mode": mode}), Reason: "policy", Kind: "scope", ScopePath: real, ScopeMode: mode}
	if reason != "" {
		p := u16slice(reason, 0, 200)
		req.Preview = &p
	}
	d, _, _, _ := b.ask(req, signal)
	switch d {
	case "allowed":
		if real == "" {
			return "denied", ""
		}
		return "allowed", real
	case "pick", "timeout":
		return d, ""
	}
	return "denied", ""
}

// scopeCandidate：模型建议授权的文件夹能不能一键授权（工作区根的规则 + 必须是文件夹）
func (b *PermissionBroker) scopeCandidate(p string) string {
	r := CheckWorkspaceRoot(p, b.workspaceEnv())
	if !r.OK {
		return ""
	}
	if st, err := os.Stat(r.Real); err != nil || !st.IsDir() {
		return ""
	}
	return r.Real
}

// ask：发出确认请求并等答复（超时 / 发起方取消都会收起界面上的请求）；返回 decision、remember 与发出的请求
func (b *PermissionBroker) ask(req ConfirmRequest, signal context.Context) (string, bool, bool, ConfirmRequest) {
	// 发起方在登记之前就取消了（例如停止发生在 RequestScope 的目录校验期间）：不发卡片，直接拒绝（#203）
	if signal != nil && signal.Err() != nil {
		return "denied", false, false, req
	}
	req.ID = randomUUID()
	noAutoExpire := false
	if bg := BackgroundFrom(signal); bg != nil && bg.Autonomous && b.timeout >= time.Duration(ConfirmTimeoutMs)*time.Millisecond {
		noAutoExpire = true
	}
	if noAutoExpire {
		req.ExpiresAt = 0
	} else {
		req.ExpiresAt = b.nowFn() + float64(b.timeout.Milliseconds())
	}
	if req.ConversationID == "" {
		req.ConversationID = tools.ConversationFrom(signal)
	}
	if fn := managedConfirmFrom(signal); fn != nil {
		return fn(signal, req)
	}
	pc := &pendingConfirm{req: req, done: make(chan [2]any, 1)}
	b.mu.Lock()
	b.pending[req.ID] = pc
	b.mu.Unlock()
	b.UI.Request(req)
	var abort <-chan struct{}
	if signal != nil {
		abort = signal.Done()
	}
	var timerC <-chan time.Time
	if !noAutoExpire {
		timer := time.NewTimer(b.timeout)
		defer timer.Stop()
		timerC = timer.C
	}
	var decision Decision
	var mark any = false
	select {
	case r := <-pc.done:
		decision, mark = r[0].(string), r[1]
	case <-timerC:
		if b.takePending(req.ID) {
			b.UI.Cancel(req.ID)
			decision = "timeout"
		} else {
			r := <-pc.done
			decision, mark = r[0].(string), r[1]
		}
	case <-abort:
		if b.takePending(req.ID) {
			b.UI.Cancel(req.ID)
			decision = "denied"
		} else {
			r := <-pc.done
			decision, mark = r[0].(string), r[1]
		}
	}
	return decision, mark == true, mark == "session", req
}

// CancelPendingWhere：撤掉还在等的确认（按拒绝处理），返回撤掉的个数（桌面操作紧急停止）
func (b *PermissionBroker) CancelPendingWhere(match func(ConfirmRequest) bool) int {
	b.mu.Lock()
	var hit []*pendingConfirm
	for id, p := range b.pending {
		if match(p.req) {
			hit = append(hit, p)
			delete(b.pending, id)
		}
	}
	b.mu.Unlock()
	for _, p := range hit {
		if b.UI != nil {
			b.UI.Cancel(p.req.ID)
		}
		p.done <- [2]any{"denied", false}
	}
	return len(hit)
}

func (b *PermissionBroker) takePending(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.pending[id]; !ok {
		return false
	}
	delete(b.pending, id)
	return true
}

// Answer：用户答复（桌面角色窗口与对话窗口，见 Service.AnswerConfirm）
func (b *PermissionBroker) Answer(id string, allow, remember bool) bool {
	return b.AnswerPick(id, allow, remember, false)
}

// AnswerPick：pick 只对请求文件夹有效（用户要自己另选一个文件夹）
func (b *PermissionBroker) AnswerPick(id string, allow, remember, pick bool) bool {
	return b.AnswerFull(id, allow, remember, pick, false)
}

// AnswerFull：session = 「本会话始终执行」当前工作目录中的普通命令（只对带 SessionCommand 的确认有效）
func (b *PermissionBroker) AnswerFull(id string, allow, remember, pick, session bool) bool {
	b.mu.Lock()
	p, ok := b.pending[id]
	if ok {
		delete(b.pending, id)
	}
	b.mu.Unlock()
	if !ok {
		return false
	}
	d := "denied"
	if pick && p.req.Kind == "scope" {
		d = "pick"
	} else if allow {
		d = "allowed"
	}
	var mark any = remember && p.req.Rememberable
	if session && allow && p.req.SessionCommand != "" {
		mark = "session"
	}
	p.done <- [2]any{d, mark}
	return true
}

// HasPending：这条确认请求还在等（没被答复、超时、取消）
func (b *PermissionBroker) HasPending(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.pending[id]
	return ok
}

func (b *PermissionBroker) PendingRequests() []ConfirmRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []ConfirmRequest{}
	for _, p := range b.pending {
		out = append(out, p.req)
	}
	slices.SortFunc(out, func(a, c ConfirmRequest) int { return int(a.ExpiresAt - c.ExpiresAt) })
	return out
}

// Provider 外发接收者
type Provider struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Local bool   `json:"local"`
}

// CheckSend："" | local_only | user_denied；what 为空时用「文件内容」
func (b *PermissionBroker) CheckSend(p *Provider, signal context.Context, what string) string {
	if p == nil || p.Local {
		return ""
	}
	if what == "" {
		what = tr.T("electron.common.file-contents")
	}
	b.mu.Lock()
	lo, acked := b.settings.LocalOnly, slices.Contains(b.settings.CloudAcked, p.ID)
	b.mu.Unlock()
	if lo {
		return "local_only"
	}
	if acked {
		return ""
	}
	if run := BackgroundFrom(signal); run != nil {
		return b.checkSendBackground(run, p, signal, what)
	}
	preview := tr.T("electron.common.this-is-the-first-time-local-will-be", what, p.Name, what)
	args := NewOMap()
	args.Set("provider", p.Name)
	d := b.Authorize(AuthorizeInput{Tool: "cloud_send_notice", Danger: "write", Summary: tr.T("electron.common.will-be-sent-to-for-processing-ok", what, p.Name), Args: args, Preview: &preview, Signal: signal, IgnoreMode: true, Force: &struct{ Dialog bool }{true}})
	if d != "allowed" {
		return "user_denied"
	}
	b.markCloudAcked(p.ID)
	return ""
}
