package pending

// 灵动岛上「等你处理的事」（HITL）：把各处在等用户拍板的事汇成一份列表推给灵动岛，岛上的按钮接回各自原来的处理接口
// （与对话里、任务页里的按钮是同一个入口，处理完各处一起消失）：
//   - agent 标签的权限请求（含批准计划）：harness ReplyPermission / ReplyApprovePlan；
//   - agent 被沙箱拦下：harness SandboxReply（受保护的文件夹只能拒绝）；
//   - 持续任务：等批准 / 预算 / 配置 / 被接手（tasks decide）、等验收（accept）、要核对（reconcile）；
//     要写字的（补充信息、退回意见）与重新授权只给「打开」；
//   - Nomi 自己的工具确认（桌面、命令、MCP、委派交接）：desktop AnswerConfirm；强制弹窗的只给「打开」。
// 任务派出的标签上的权限请求同时是任务的「等批准」：只列一次，走任务（否则任务一直卡在等你）；批准计划除外。
// 刷新：标签事件、任务变化、确认请求出现 / 收起时合并刷新一次；另外每 5 秒兜底（超时自动拒绝等没有事件的情况，
// 也跟上窗口切到前台 / 后台：你正看着的会话里的条目不上岛，离开后再上）。

import (
	"errors"
	"fmt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"strings"
	"sync"
		"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/askuser"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// islandBackendName：agent 的显示名（品牌名，不翻译；内置的取注册表的完整名称）
func islandBackendName(b string) string {
	if n := builtin.FullName(b); n != "" {
		return n
	}
	if b == "" || b == "nomi" {
		return "Nomi"
	}
	return b
}

// PermOption mirrors harness.PermOption so island/pending stays decoupled from coding/cli/harness.
type PermOption struct {
	ID   string
	Kind string
	Name string
}

// PendingPerm mirrors harness.PendingPerm so island/pending stays decoupled from coding/cli/harness.
type PendingPerm struct {
	TabID   string
	ID      string
	Kind    string
	Summary string
	Agent   string
	At      float64
	Options []PermOption
}

// HarnessSource is the narrow port island/pending needs from the CLI tab orchestrator.
type HarnessSource interface {
	OnTabsChanged(fn func())
	OnHarnessEvent(fn func(any))
	ListTabs() *util.Obj
	PendingPermissionList() []PendingPerm
	ReplyPermission(tabID, reqID string, allow bool, mode, reason string) bool
	ReplyPermissionOption(tabID, reqID string, allow bool, mode, reason, optionID string) bool
	ReplyApprovePlan(tabID, reqID, choice string) bool
	SandboxReply(tabID, reqID, choice string) bool
	IsExecutePlanID(reqID string) bool
}

// Sources：汇总用到的来源（缺的跳过）
type Sources struct {
	Orch      HarnessSource
	Tasks     *tasks.Service
	Bots      *bots.Service
	BotsEvents interface {
		OnBotEvent(func(event string, payload any)) func()
	}
	Desktop   *desktop.Service
	AskBroker *askuser.Broker
	OnWire    func()
	// Open：「打开」= 打开对话窗口并跳到这一条（target：task / tab / nomi / bot，见 NavOf）
	Open func(target, id string)
	// Screen：工作台此刻的状态（你正看着的会话里的条目不上岛）
	Screen func() island.Screen
}

// Hub 汇集待处理条目并推给灵动岛。
type Hub struct {
	isl *island.Service
	src Sources

	refreshMu sync.Mutex
	mu        sync.Mutex
	actions   map[string]map[string]func() error // 条目 id → 按钮 id → 处理
	timer     *time.Timer
	stopTick  chan struct{}
}

// Wire：接上来源与灵动岛；返回 Hub 与释放函数
func Wire(isl *island.Service, src Sources) (*Hub, func()) {
	h := &Hub{isl: isl, src: src, actions: map[string]map[string]func() error{}, stopTick: make(chan struct{})}
	isl.SetResolver(h.act)
	isl.SetOpener(h.openItem)
	if src.OnWire != nil {
		src.OnWire()
	}
	if src.Screen != nil {
		isl.SetScreen(src.Screen)
	}
	var offs []func()
	if src.Orch != nil {
		o := src.Orch
		o.OnTabsChanged(func() { h.Schedule() })
		o.OnHarnessEvent(func(v any) {
			ev, _ := v.(*util.Obj)
			if ev == nil {
				return
			}
			inner, _ := ev.Get("event").(*util.Obj)
			if inner == nil {
				return
			}
			switch inner.Get("type") {
			case "permission", "permission-resolved", "done", "error":
				h.Schedule()
			}
		})
	}
	if src.Tasks != nil {
		// 任务变化的回调可能在运行时持锁时触发：只排一次刷新，不在这里读
		offs = append(offs, src.Tasks.OnChange(func(string) { h.Schedule() }))
	}
	if src.BotsEvents != nil {
		if off := src.BotsEvents.OnBotEvent(func(ev string, _ any) {
			switch ev {
			case "bots.inboxChanged", "bots.runUpdated", "bots.changed":
				h.Schedule()
			}
		}); off != nil {
			offs = append(offs, off)
		}
	}
	if src.Desktop != nil {
		src.Desktop.OnConfirmChange(h.Schedule)
	}
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				h.refresh()
			case <-h.stopTick:
				return
			}
		}
	}()
	h.Schedule()
	return h, func() {
		close(h.stopTick)
		for _, off := range offs {
			off()
		}
	}
}

// schedule：合并 150ms 内的多次变化，刷新一次
func (h *Hub) Schedule() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.timer != nil {
		h.timer.Stop()
	}
	h.timer = time.AfterFunc(150*time.Millisecond, h.refresh)
}

func (h *Hub) refresh() {
	h.refreshMu.Lock()
	defer h.refreshMu.Unlock()
	list, acts := h.collect()
	for i := range list {
		list[i].Session = islandSessionOf(list[i].ID)
	}
	h.mu.Lock()
	h.actions = acts
	h.mu.Unlock()
	h.isl.SetPending(list)
}

// openItem：打开对话窗口并跳到这一条所在的地方（「打开」按钮、点这一行）
func (h *Hub) openItem(id string) {
	if h.src.Open == nil {
		return
	}
	target, ref := NavOf(id)
	h.src.Open(target, ref)
}

// NavOf：条目 id → 对话窗口里的去处。agent 的请求在它的标签里，任务在任务详情，Nomi 的确认在主对话
func NavOf(id string) (target, ref string) {
	parts := strings.Split(id, "\x1f")
	switch parts[0] {
	case "perm", "sbx", "tab":
		if len(parts) > 1 {
			return "tab", parts[1]
		}
	case "nomi":
		if len(parts) > 1 {
			return "nomi", parts[1]
		}
		return "nomi", ""
	case "ask":
		if len(parts) >= 3 && parts[1] == "tab" {
			return "tab", parts[2]
		}
		if len(parts) >= 3 && parts[1] == "nomi" {
			return "nomi", parts[2]
		}
		return "nomi", ""
	case "task":
		if len(parts) > 1 {
			return "task", parts[1]
		}
	case "bot":
		if len(parts) > 1 {
			return "bot", parts[1]
		}
		return "bot", ""
	case "confirm":
		if len(parts) >= 3 && parts[1] == "bot" {
			return "bot", parts[2]
		}
	}
	return "nomi", ""
}

// islandSessionOf：条目在哪个会话里能处理（你正看着那个会话时它不上岛，见 island.ShouldShow）。
// agent 的请求在它的标签里；Nomi 的确认、提问在主对话；持续任务不属于某个会话
func islandSessionOf(id string) string {
	switch target, ref := NavOf(id); target {
	case "tab":
		return ref
	case "nomi":
		return island.MainSession
	}
	return ""
}

// act：岛上点了按钮（island.Service.Act → resolver）
func (h *Hub) act(id, action string) error {
	h.mu.Lock()
	fn := h.actions[id][action]
	h.mu.Unlock()
	if fn == nil {
		return island.ErrUnknownPending
	}
	err := fn()
	h.Schedule()
	return err
}

// 文案
var (
	islandAllow = func() island.Action {
		return island.Action{ID: "allow", Label: i18n.T("ui.chat-settings.allow"), Primary: true}
	}
	islandDeny = func() island.Action { return island.Action{ID: "deny", Label: i18n.T("ui.chat-settings.deny")} }
	islandOpen = func() island.Action { return island.Action{ID: "open", Label: i18n.T("ui.mascot-theme.island-open")} }
)

var errIslandRejected = errors.New("rejected")

// ok：处理接口返回 false / 不 ok = 这条已经不在了（别处处理过、过期）
func ok(b bool) error {
	if !b {
		return errIslandRejected
	}
	return nil
}

func (h *Hub) collect() ([]island.Pending, map[string]map[string]func() error) {
	var out []island.Pending
	acts := map[string]map[string]func() error{}
	add := func(p island.Pending, fns map[string]func() error) {
		if h.src.Open != nil {
			if _, has := fns["open"]; has {
				id := p.ID
				fns["open"] = func() error { h.openItem(id); return nil }
			}
		}
		out = append(out, p)
		acts[p.ID] = fns
	}
	taskPerms := h.collectTabs(add)
	h.collectTasks(add, taskPerms)
	h.collectBots(add)
	h.collectConfirms(add)
	h.collectQuestions(add)
	return out, acts
}

// collectQuestions：Nomi / Claude / Codex / ACP 还在等用户回答的问题。岛上只给「打开」，选项在对话里答。
func (h *Hub) collectQuestions(add func(island.Pending, map[string]func() error)) {
	if h.src.AskBroker == nil {
		return
	}
	names := map[string]string{}
	if o := h.src.Orch; o != nil {
		arr, _ := o.ListTabs().Get("tabs").([]any)
		for _, x := range arr {
			t, _ := x.(*util.Obj)
			if t == nil {
				continue
			}
			names[util.Str(t.Get("id"))] = util.Str(t.Get("backend"))
		}
	}
	for _, item := range h.src.AskBroker.Items() {
		name := "Nomi"
		if item.TabID != "" {
			name = islandBackendName(names[item.TabID])
		}
		body := ""
		if len(item.Questions) > 0 {
			body = item.Questions[0].Prompt
		}
		id := askItemID(item.Event)
		add(island.Pending{
			ID: id, Kind: "question", Title: i18n.T("ui.mascot-theme.island-question-title", name),
			Body: body, At: item.At, Actions: []island.Action{islandOpen()},
		}, map[string]func() error{"open": nil})
	}
}

func askItemID(ev askuser.Event) string {
	if ev.TabID != "" {
		return "ask\x1ftab\x1f" + ev.TabID + "\x1f" + ev.ID
	}
	if ev.ConversationID != "" {
		return "ask\x1fnomi\x1f" + ev.ConversationID + "\x1f" + ev.ID
	}
	return "ask\x1fnomi\x1f" + ev.ID
}

// collectTabs：agent 标签的权限请求与沙箱拦截；返回归属持续任务的普通权限详情（供 collectTasks 复用选项）
func (h *Hub) collectTabs(add func(island.Pending, map[string]func() error)) map[string]PendingPerm {
	taskPerms := map[string]PendingPerm{}
	o := h.src.Orch
	if o == nil {
		return taskPerms
	}
	type tabInfo struct{ title, backend, taskID string }
	var perms []PendingPerm
	tabs := map[string]tabInfo{}
	type sbx struct {
		tab                string
		id, kind, path, op string
		value              string
		at                 float64
	}
	var sandbox []sbx
	arr, _ := o.ListTabs().Get("tabs").([]any)
	for _, x := range arr {
		t, _ := x.(*util.Obj)
		if t == nil {
			continue
		}
		id := util.JSString(t.Get("id"))
		info := tabInfo{title: util.Str(t.Get("title")), backend: util.Str(t.Get("backend"))}
		if d, _ := t.Get("delegation").(*util.Obj); d != nil && !util.Truthy(d.Get("takenOver")) {
			info.taskID = util.Str(d.Get("taskId"))
		}
		tabs[id] = info
		sp, _ := t.Get("sandboxPending").([]any)
		for _, y := range sp {
			p, _ := y.(*util.Obj)
			if p == nil {
				continue
			}
			at, _ := p.Get("at").(float64)
			sandbox = append(sandbox, sbx{tab: id, id: util.Str(p.Get("id")), kind: util.Str(p.Get("kind")),
				path: util.Str(p.Get("path")), op: util.Str(p.Get("op")), value: util.Str(p.Get("value")), at: at})
		}
	}
	perms = o.PendingPermissionList()
	for _, p := range perms {
		tab := tabs[p.TabID]
		plan := p.Kind == "approve-plan"
		// 任务派出的标签：普通权限请求就是任务的「等批准」，在任务那边列（走 tasks decide）
		if tab.taskID != "" && !plan {
			taskPerms[tab.taskID+"\x1f"+p.ID] = p
			continue
		}
		tabID, reqID := p.TabID, p.ID
		name := islandBackendName(tab.backend)
		item := island.Pending{ID: "perm\x1f" + tabID + "\x1f" + reqID, Kind: "permission", Endpoint: tab.backend,
			Title: i18n.T("ui.mascot-theme.island-perm-title", name), Body: p.Summary, At: int64(p.At)}
		var fns map[string]func() error
		item.Actions, fns = islandPermActions(p.Options, func(allow bool, optID string) func() error {
			return func() error {
				return ok(o.ReplyPermissionOption(tabID, reqID, allow, "", "", optID))
			}
		})
		if plan {
			item.Kind = "approve-plan"
			item.Title = i18n.T("ui.mascot-theme.island-plan-title", name)
			planReply := func(choice string) func() error {
				return func() error {
					return ok(o.ReplyApprovePlan(tabID, reqID, choice))
				}
			}
			label := i18n.T("ui.chat-settings.approve-and-auto-edit")
			if o.IsExecutePlanID(reqID) {
				label = i18n.T("ui.chat-settings.execute-this-plan")
			}
			item.Actions = []island.Action{
				{ID: "acceptEdits", Label: label, Primary: true},
				{ID: "manual", Label: i18n.T("ui.chat-settings.ask-each-time")},
				{ID: "deny", Label: i18n.T("ui.chat-settings.keep-editing")},
			}
			fns = map[string]func() error{"acceptEdits": planReply("acceptEdits"), "manual": planReply("manual"),
				"deny": planReply("deny")}
		}
		if p.Agent != "" {
			item.Body = p.Agent + " · " + item.Body
		}
		add(item, fns)
	}
	for _, s := range sandbox {
		tab := tabs[s.tab]
		tabID, reqID := s.tab, s.id
		item := island.Pending{ID: "sbx\x1f" + tabID + "\x1f" + reqID, Kind: "sandbox", Endpoint: tab.backend,
			Title: i18n.T("ui.mascot-theme.island-sandbox-title", islandBackendName(tab.backend)),
			Body:  strings.TrimSpace(s.op + " " + s.path), At: int64(s.at)}
		reply := func(choice string) func() error {
			return func() error {
				return ok(o.SandboxReply(tabID, reqID, choice))
			}
		}
		fns := map[string]func() error{"deny": reply("deny")}
		if s.kind == "protected" {
			// 受保护的文件夹只能在设置里取消保护：岛上只能拒绝，或者打开去处理
			item.Actions = []island.Action{islandOpen(), {ID: "deny", Label: i18n.T("ui.chat-settings.sandbox-deny")}}
			fns["open"] = nil
		} else {
			item.Actions = []island.Action{
				{ID: "session", Label: i18n.T("ui.chat-settings.sandbox-allow-session"), Primary: true},
				{ID: "always", Label: i18n.T("ui.chat-settings.sandbox-allow-always")},
				{ID: "deny", Label: i18n.T("ui.chat-settings.sandbox-deny")},
			}
			fns["session"], fns["always"] = reply("session"), reply("always")
		}
		add(item, fns)
	}
	return taskPerms
}

// collectTasks：持续任务里在等你的
func (h *Hub) collectTasks(add func(island.Pending, map[string]func() error), taskPerms map[string]PendingPerm) {
	ts := h.src.Tasks
	if ts == nil {
		return
	}
	for _, t := range ts.Inbox() {
		if ts.ConversationOwns(t) {
			continue
		}
		id, gen := t.ID, t.Gen
		endpoint := "nomi"
		if t.Executor.Kind == "cli" && t.Executor.Cli != nil {
			endpoint = *t.Executor.Cli
		}
		item := island.Pending{ID: islandTaskItemID(t), Kind: "task", Endpoint: endpoint, Title: t.Title, At: t.UpdatedAt}
		cmd := func(c tasks.Command) func() error {
			return func() error {
				r, err := ts.Command(id, c)
				if err != nil {
					return err
				}
				if !r.OK {
					return fmt.Errorf("%w: %s", errIslandRejected, r.Reason)
				}
				return nil
			}
		}
		decide := func(approve bool) func() error {
			g := gen
			c := tasks.Command{Type: "decide", Gen: &g, Approve: approve}
			if t.Wait != nil && t.Wait.RequestID != nil {
				rid := *t.Wait.RequestID
				c.RequestID = &rid
			}
			return cmd(c)
		}
		detail := ""
		if t.Wait != nil && t.Wait.Detail != nil {
			detail = *t.Wait.Detail
		}
		fns := map[string]func() error{}
		switch t.Status {
		case "waiting_user":
			kind := ""
			if t.Wait != nil {
				kind = t.Wait.Kind
			}
			item.Body = islandJoin(i18n.T(islandWaitLabel(kind)), detail)
			switch kind {
			case "approval":
				if t.Wait != nil && t.Wait.RequestID != nil {
					if p, exists := taskPerms[id+"\x1f"+*t.Wait.RequestID]; exists && len(p.Options) > 0 {
						rid := *t.Wait.RequestID
						item.Actions, fns = islandPermActions(p.Options, func(allow bool, optID string) func() error {
							g := gen
							r := rid
							var optPtr *string
							if optID != "" {
								v := optID
								optPtr = &v
							}
							return cmd(tasks.Command{Type: "decide", Gen: &g, RequestID: &r, Approve: allow, OptionID: optPtr})
						})
						break
					}
				}
				item.Actions = []island.Action{{ID: "approve", Label: i18n.T("ui.providers-schedule.task-approve"), Primary: true}, islandDeny()}
				fns["approve"], fns["deny"] = decide(true), decide(false)
			case "budget":
				item.Actions = []island.Action{{ID: "approve", Label: i18n.T("ui.providers-schedule.task-approve"), Primary: true}, islandDeny()}
				fns["approve"], fns["deny"] = decide(true), decide(false)
			case "config":
				item.Actions = []island.Action{
					{ID: "approve", Label: i18n.T("ui.providers-schedule.task-config-retry"), Primary: true},
					{ID: "deny", Label: i18n.T("ui.mascot-theme.island-give-up")},
				}
				fns["approve"], fns["deny"] = decide(true), decide(false)
			case "taken_over":
				item.Actions = []island.Action{
					{ID: "approve", Label: i18n.T("ui.providers-schedule.task-mark-done"), Primary: true},
					{ID: "deny", Label: i18n.T("ui.providers-schedule.task-hand-back")},
				}
				fns["approve"], fns["deny"] = decide(true), decide(false)
			default:
				// 要补充信息、重新授权：要写字或再确认一次，去任务页处理
				item.Actions = []island.Action{islandOpen()}
				fns["open"] = nil
			}
		case "awaiting_accept":
			// 退回要写意见：岛上只能通过，退回去任务页
			item.Body = islandJoin(i18n.T("ui.providers-schedule.task-awaiting-accept"), detail)
			item.Actions = []island.Action{{ID: "accept", Label: i18n.T("ui.mascot-theme.island-accept"), Primary: true}, islandOpen()}
			g := gen
			fns["accept"], fns["open"] = cmd(tasks.Command{Type: "accept", Gen: &g}), nil
		case "needs_reconcile":
			item.Body = i18n.T("ui.providers-schedule.task-needs-reconcile")
			item.Actions = []island.Action{
				{ID: "applied", Label: i18n.T("ui.mascot-theme.island-reconcile-applied"), Primary: true},
				{ID: "not_applied", Label: i18n.T("ui.mascot-theme.island-reconcile-not-applied")},
				islandOpen(),
			}
			g := gen
			fns["applied"] = cmd(tasks.Command{Type: "reconcile", Gen: &g, Outcome: "applied"})
			fns["not_applied"] = cmd(tasks.Command{Type: "reconcile", Gen: &g, Outcome: "not_applied"})
			fns["open"] = nil
		default:
			// 出错、过期：不是等你拍板的事，不上岛
			continue
		}
		add(item, fns)
	}
}

// islandTaskItemID：任务条目的 id 带上这一次等待的身份（代次、等的是哪个请求）。同一个任务换了一次等待（批准完 p1
// 又来 p2、验收退回后又来一次）就是另一条：岛上晚到的旧按钮查不到新等待的处理函数，不会被当成对新请求的决定
func islandTaskItemID(t tasks.Task) string {
	id := "task\x1f" + t.ID + "\x1f" + fmt.Sprint(t.Gen)
	if t.Wait != nil {
		id += "\x1f" + t.Wait.Kind
		if t.Wait.RequestID != nil {
			id += "\x1f" + *t.Wait.RequestID
		}
	}
	return id
}

// collectConfirms：Nomi 自己的工具确认（桌面、命令、MCP、委派交接、文件夹授权）
func (h *Hub) collectConfirms(add func(island.Pending, map[string]func() error)) {
	d := h.src.Desktop
	if d == nil || d.Broker == nil {
		return
	}
	for _, r := range d.Broker.PendingRequests() {
		id := r.ID
		botID, botName, isBot := h.resolveBotConversation(r.ConversationID)
		itemID := "confirm\x1f" + id
		if isBot {
			itemID = "confirm\x1fbot\x1f" + botID + "\x1f" + id
		}
		item := island.Pending{ID: itemID, Kind: "confirm", Endpoint: "nomi",
			Title: i18n.T("ui.mascot-theme.island-confirm-title"), Body: r.Summary, At: int64(r.ExpiresAt)}
		if r.Kind == "scope" {
			item.Title = i18n.T("ui.mascot-theme.island-scope-title")
			if r.ScopePath != "" {
				item.Body = r.ScopePath
			}
		}
		if isBot && botName != "" {
			item.Title = i18n.T("ui.mascot-theme.island-perm-title", botName)
		}
		answerFull := func(allow, remember, session bool) func() error {
			return func() error {
				if !d.Broker.HasPending(id) {
					return errIslandRejected
				}
				d.AnswerConfirmFull("chat", id, allow, remember, false, session)
				return nil
			}
		}
		fns := map[string]func() error{}
		mustOpen := (!isBot && r.Dialog) || (isBot && (r.Tool == "cloud_send_notice" || (r.Kind == "scope" && r.ScopePath == "")))
		if mustOpen {
			// 必须看清楚再定的（如非 Bot 强弹窗、发到云端、空路径文件夹授权）：去对话窗口里处理
			item.Actions = []island.Action{islandOpen()}
			fns["open"] = nil
		} else {
			allow := islandAllow()
			deny := islandDeny()
			if r.Danger == "destructive" {
				allow.Primary, allow.Danger = false, true
			}
			item.Actions = []island.Action{allow, deny}
			fns["allow"], fns["deny"] = answerFull(true, false, false), answerFull(false, false, false)
			// 能记住的（这个对话里的这类操作 / 命令前缀 / 这次运行里这个工具）：多一个「始终允许」，排在「拒绝」前面
			if r.Rememberable {
				item.Actions = []island.Action{allow, {ID: "always", Label: i18n.T("ui.chat-settings.sandbox-allow-always")}, deny}
				fns["always"] = answerFull(true, true, false)
			} else if isBot && r.SessionCommand != "" {
				item.Actions = []island.Action{allow, {ID: "session", Label: i18n.T("ui.chat-settings.sandbox-allow-session")}, deny}
				fns["session"] = answerFull(true, false, true)
			}
		}
		add(item, fns)
	}
}

// islandWaitLabel：任务等你的原因（与任务页同一套文案）
func islandWaitLabel(kind string) string {
	switch kind {
	case "budget":
		return "ui.providers-schedule.task-waiting-budget"
	case "config":
		return "ui.providers-schedule.task-waiting-config"
	case "taken_over":
		return "ui.providers-schedule.task-taken-over"
	case "grant":
		return "ui.providers-schedule.task-waiting-grant"
	case "input":
		return "ui.providers-schedule.task-waiting-input"
	}
	return "ui.providers-schedule.task-waiting-approval"
}

func islandJoin(a, b string) string {
	b = strings.Join(strings.Fields(b), " ")
	if b == "" {
		return a
	}
	return a + " · " + b
}
