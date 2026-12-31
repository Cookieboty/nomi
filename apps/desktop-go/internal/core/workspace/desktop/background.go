package desktop

// 后台任务的审批（docs/features/scheduling-calendar.md）：PermissionBroker 的 registerBackground /
// authorizeBackground。Go 用 context 携带：派生的 context（工具执行时拿到的）自然继承。

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/extjournal"
	tr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

// BackgroundRun：一次后台任务执行；Ask 让任务停到「等你批准」并阻塞到用户回答
type BackgroundRun struct {
	Level int
	Ask   func(tool, summary, detail string) bool
	// AskConfirm：完整交互确认回调（保留 Args / Review / Delegate / SessionCommand / RememberRule）；nil 时回退到 Ask
	AskConfirm func(in AuthorizeInput, review *CommandReview) Decision
	// Connections：任务授权里的连接（docs/features/scheduling-calendar.md）；经连接的工具据此收窄
	Connections []ConnGrant
	// Tainted：这次执行读过外部内容（事件触发）：写入与命令都问人，不按审核放行（docs/features/scheduling-calendar.md）
	Tainted bool
	// IgnoreLocalTaint：忽略自身本地工具调用触发的 MarkRead，只认外部事件污染（r.Tainted）；
	// 保持 Trusted=false 以继续严格执行 taskPaths() 目录边界。
	IgnoreLocalTaint bool
	// Autonomous：已授权的 Bot 自主运行：干净上下文中在授权目录与能力范围内自动放行普通命令、文件操作、委派与非敏感桌面操作。
	Autonomous bool
	// External：对外动作的副作用日志（docs/features/scheduling-calendar.md）：对外工具执行前写 intent、成功后写 done；可为 nil
	External extjournal.ExternalJournal
	// Trusted：高级权限（派给 Nomi 的后台执行，docs/features/scheduling-calendar.md）：读过外部内容后的写入仍按写入策略放行、
	// 授权里的 MCP 对外工具直接跑；破坏性动作、凭据 / 永不放行的命令、审核不放行的命令照旧问人
	Trusted bool
	// AutoJudge：按风险自动判断（默认开，L3 及以上生效；用户在授权卡片上取消勾选才是 false）：命令交给已有的命令审核判定，
	// 放行就直接跑，只有高风险（破坏性、凭据 / 永不放行类、审核不放行、事件触发读过外部内容）才问人；不看「命令自动审核」开关
	AutoJudge bool
	// AutoAll：读前台的「全部自动」（nil = 关）；开着时后台的写入与命令不再逐项问人，
	// 但凭据 / 永不放行类、高风险命令、破坏性动作、读过外部内容后的操作照旧问人
	AutoAll func() bool
	// Paths：任务授权的文件夹：文件工具的路径（realpath 后）还必须落在其中之一（#231）。
	// nil = 不额外收窄（高级权限的委派执行）；空切片 = 不许碰任何文件
	Paths []string
	// ProjectIDs：仅手动 Bot 交互轮次携带的已登记项目 id，供文件工具实时解析工作区（tasks 保持 nil）。
	ProjectIDs []string
	// ScratchDir：Bot 独立的临时工作区目录，非工程任务与临时脚本可在此运行而不触碰代码仓库。
	ScratchDir string
	// Live：任务「当前」的授权（运行中收窄立即生效，#232）；nil 时用上面的快照。
	// ok=false：任务已换代 / 撤销 / 不在跑，一律不放行
	Live func() (g LiveGrant, ok bool)
	// OnScopeGranted：手动 Bot 交互轮次通过 desktop_request_scope 成功授权文件夹后回调，
	// 用于在保留已有项目目录的同时将该目录纳入当前及后续手动轮次的可用范围。
	OnScopeGranted func(scope Scope) error
	// OnActivity：同步子委派等长工具产生真实活动（如子标签输出、工具进展或权限状态变化）时回调，
	// 用于刷新父后台任务的真实心跳看守；可为 nil。
	OnActivity func()
}

// LiveGrant：任务当前的授权
type LiveGrant struct {
	Level       int
	Connections []ConnGrant
	Paths       []string
	// ProjectIDs is the live project scope for manual Bot runs.
	ProjectIDs []string
	// ScratchDir is the isolated Bot scratch directory for non-repo work.
	ScratchDir string
	// AutoJudge：任务当前授权里的「按风险自动判断」开关
	AutoJudge bool
}

// level / conns / paths：读任务当前授权（有 Live 时），否则用登记时的快照
func (r *BackgroundRun) level() int {
	if r.Live == nil {
		return r.Level
	}
	if g, ok := r.Live(); ok {
		return g.Level
	}
	return 0
}

func (r *BackgroundRun) conns() []ConnGrant {
	if r.Live == nil {
		return r.Connections
	}
	if g, ok := r.Live(); ok {
		return g.Connections
	}
	return nil
}

// autoJudge：有 Live 时读任务当前授权里的开关（撤销 / 换代后一律关），否则用登记时的快照
func (r *BackgroundRun) autoJudge() bool {
	if r.Live == nil {
		return r.AutoJudge
	}
	if g, ok := r.Live(); ok {
		return g.AutoJudge
	}
	return false
}

func (r *BackgroundRun) autoAll() bool { return r.AutoAll != nil && r.AutoAll() }

// effectiveTainted：外部事件触发（r.Tainted）始终视为受污染；
// Trusted / IgnoreLocalTaint 只受外部事件污染，不被自身运行本地工具触发的 MarkRead 废掉自动放行与白名单。
func (r *BackgroundRun) effectiveTainted(b *PermissionBroker, sig context.Context) bool {
	if r.Tainted {
		return true
	}
	if r.Trusted || r.IgnoreLocalTaint {
		return false
	}
	return b.IsTainted(sig)
}

// reviewTainted：审查时用的污染判定；在有后台任务时按后台任务的规则算，否则直接看 IsTainted。
func (b *PermissionBroker) reviewTainted(sig context.Context) bool {
	if run := BackgroundFrom(sig); run != nil {
		return run.effectiveTainted(b, sig)
	}
	return b.IsTainted(sig)
}

// isSandboxedCodeRun：严格白名单判断 code_run 是否运行在受限沙箱里：
// JavaScript 受 Node 权限模型隔离；Python 仅在 OS 沙箱（sandbox-exec / bwrap）可用时放行，fallback / none 仍需人工确认。
func isSandboxedCodeRun(args any) bool {
	if args == nil {
		return false
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return false
	}
	var a struct {
		Language  string `json:"language"`
		Isolation string `json:"isolation"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return false
	}
	lang := strings.ToLower(strings.TrimSpace(a.Language))
	iso := strings.ToLower(strings.TrimSpace(a.Isolation))
	switch lang {
	case "", "javascript":
		return true
	case "python":
		return iso == "sandbox-exec" || iso == "bwrap"
	default:
		return false
	}
}

// CurrentConnections：经连接的工具按任务当前授权收窄
func (r *BackgroundRun) CurrentConnections() []ConnGrant { return r.conns() }

// TaskProjectIDs：返回该后台运行被授予解析的已登记项目 id 列表；Live 失效时返回 nil。
func (r *BackgroundRun) TaskProjectIDs() []string {
	if r == nil {
		return nil
	}
	if r.Live != nil {
		g, ok := r.Live()
		if !ok {
			return nil
		}
		if g.ProjectIDs != nil {
			return slices.Clone(g.ProjectIDs)
		}
	}
	return slices.Clone(r.ProjectIDs)
}

// TaskScratchDir：返回该后台运行被授予的独立临时目录；Live 失效时返回空串。
func (r *BackgroundRun) TaskScratchDir() string {
	if r == nil {
		return ""
	}
	if r.Live != nil {
		g, ok := r.Live()
		if !ok {
			return ""
		}
		return strings.TrimSpace(g.ScratchDir)
	}
	return strings.TrimSpace(r.ScratchDir)
}

// taskPaths：nil = 不收窄
func (r *BackgroundRun) taskPaths() []string {
	if r.Trusted {
		return nil
	}
	if r.Live == nil {
		return r.Paths
	}
	if g, ok := r.Live(); ok {
		if g.Paths == nil {
			return []string{}
		}
		return g.Paths
	}
	return []string{}
}

// ConnGrant：授权里引用连接的方式
type ConnGrant struct {
	ConnectionID string
	Capabilities []string
	Resources    []string
}

type bgKey struct{}

// WithBackground：把后台执行登记到 ctx 上（之后这条 ctx 及其派生上的审批都走后台规则）
func WithBackground(ctx context.Context, run *BackgroundRun) context.Context {
	return context.WithValue(ctx, bgKey{}, run)
}

func BackgroundFrom(ctx context.Context) *BackgroundRun {
	if ctx == nil {
		return nil
	}
	run, _ := ctx.Value(bgKey{}).(*BackgroundRun)
	return run
}

// BackgroundExternal：后台执行的副作用日志；前台对话返回 nil
func BackgroundExternal(ctx context.Context) extjournal.ExternalJournal {
	if run := BackgroundFrom(ctx); run != nil {
		return run.External
	}
	return nil
}

func (r *BackgroundRun) grants() []extjournal.Grant {
	cs := r.conns()
	out := make([]extjournal.Grant, 0, len(cs))
	for _, g := range cs {
		out = append(out, extjournal.Grant{ConnectionID: g.ConnectionID, Capabilities: g.Capabilities, Resources: g.Resources})
	}
	return out
}

// hasGithubExternal：授权里给了 GitHub 的对外能力（github.comment / github.pr.create）
func (r *BackgroundRun) hasGithubExternal() bool {
	for _, g := range r.conns() {
		for _, c := range g.Capabilities {
			if strings.HasPrefix(c, "github.") && extjournal.IsExternalCapability(c) {
				return true
			}
		}
	}
	return false
}

// 各类动作要求的最低授权等级：写本机 L2，跑命令 L3；对外动作（MCP 非只读工具、对外命令）L4
var backgroundLevel = map[Danger]int{"read": 1, "write": 2, "destructive": 2}

const (
	commandLevel  = 3
	externalLevel = 4
)

func (b *PermissionBroker) authorizeBackground(run *BackgroundRun, i AuthorizeInput) Decision {
	if i.Signal.Err() != nil {
		return "denied"
	}
	tainted := run.effectiveTainted(b, i.Signal)
	// MCP 工具（<服务器>__<工具>）：不继承服务器的前台信任级别，只认任务授权里逐个给出的工具
	// （docs/features/scheduling-calendar.md）；只读工具给了就跑，对外工具还要 L4，读过外部内容时问人
	if server, tool, ok := extjournal.SplitMcpTool(i.Tool); ok {
		granted := extjournal.McpGranted(run.grants(), server, tool, i.McpReadOnly)
		if granted == "" {
			return "denied"
		}
		if granted == "read" {
			return "auto"
		}
		if run.level() < externalLevel {
			return "denied"
		}
		if run.Trusted || !tainted {
			return "auto"
		}
		detail := i.Summary
		if i.Preview != nil {
			detail = *i.Preview
		}
		if r := []rune(detail); len(r) > ConfirmPreviewCap {
			detail = string(r[:ConfirmPreviewCap])
		}
		if i.Signal.Err() != nil {
			return "denied"
		}
		if run.Ask == nil {
			return "denied"
		}
		ok := run.Ask(i.Tool, i.Summary, detail)
		if i.Signal.Err() != nil || !ok {
			return "denied"
		}
		// 等批准期间授权可能被收窄：按当前授权再核一次（#232）
		if run.level() < externalLevel || extjournal.McpGranted(run.grants(), server, tool, i.McpReadOnly) != granted {
			return "denied"
		}
		return "allowed"
	}
	if i.Danger == "read" && i.Force == nil {
		return "auto"
	}
	command := ReviewedTools[i.Tool]
	sandboxCode := i.Tool == "code_run" && isSandboxedCodeRun(i.Args)
	need := backgroundLevel[i.Danger]
	if command || i.Tool == "code_run" {
		need = commandLevel
	}
	if run.level() < need {
		return "denied"
	}
	mode := b.PermissionMode()
	manual := mode == "manual"
	if run.Autonomous {
		if managedMode, ok := managedPermissionModeFrom(i.Signal); ok {
			manual = managedMode == "manual"
		} else {
			manual = false
		}
	}
	conv := tools.ConversationFrom(i.Signal)
	group := ToolGroup(i.Tool)
	asksAlways := b.asksAlways(i)
	if run.Autonomous && !tainted {
		asksAlways = b.explicitAsksAlways(i)
	}
	browserConsent := mandatoryBrowserConsent(i)
	detail := i.Summary
	if i.Preview != nil {
		detail = *i.Preview
	}
	// 确定性分类在审核之前（command_class.go）：读凭据、合并发布等永远问人；对外命令要 L4，
	// 且授权里给了 GitHub 的对外能力（github.comment / github.pr.create）
	cmdText, _, _ := parseCommandArgs(i.Args)
	// 「全部自动」也必须拿到有效的低 / 中风险结论；缺失、失败与未知风险都交给人。
	hard, reviewedSafe := false, false
	cls := ""
	if command {
		cls = ClassifyCommand(cmdText)
	}
	if cls == "credential" || cls == "never" || (cls == "external" && (run.level() < externalLevel || !run.hasGithubExternal())) {
		detail = "[" + cls + "] " + detail
		hard = true
	}
	// 会话级与全局授权（干净上下文、非「逐项确认」、非「每次询问」）
	if !tainted && !manual && !asksAlways && !browserConsent {
		if command && conv != "" && !hard && b.convCommandAllowed(conv, i) {
			return "auto"
		}
		if group == "computer" && (b.ComputerAlways() || (conv != "" && b.convGranted(conv, group))) {
			return "auto"
		}
		if conv != "" && i.Danger == "write" && i.Force == nil && b.convGranted(conv, group) {
			return "auto"
		}
	}
	if !tainted && !manual && conv != "" && !b.explicitAsksAlways(i) && b.convOpApproved(conv, i) {
		return "auto"
	}
	var review *CommandReview
	if !hard && command && !tainted && !manual && !asksAlways && run.Autonomous && IsWeakCommand(cmdText) {
		// 确定性纯只读 / 检查类弱命令：自主 Bot 在干净上下文下零延迟直通放行
		return "auto"
	}
	if !hard && command && !tainted && !manual && !asksAlways && (run.autoJudge() || run.autoAll() || run.Autonomous) && b.commandRuleFor(i) != "" {
		// 命令白名单：与前台一致，读过外部内容时不认
		return "auto"
	} else if !hard && command && !tainted && !manual && !asksAlways && run.Autonomous && run.autoAll() {
		return "auto"
	} else if !hard && command {
		if cmd, cwd, ok := b.reviewableBackground(i, (run.autoJudge() || run.autoAll() || run.Autonomous) && run.level() >= commandLevel); ok {
			review = b.review(i, cmd, cwd)
			if review != nil {
				reviewedSafe = review.Risk == "low" || review.Risk == "medium"
				// 任务关掉自动判断时，全局审核只能补充风险说明，不能替用户批准。
				if reviewedSafe && review.Outcome == "allow" && (run.autoJudge() || run.autoAll()) && !tainted && !manual && !asksAlways {
					return "auto"
				}
				// 自主 Bot 对 AI 审核判为 low，或与任务目标相关的 medium（authorization != "unknown"）的命令直接放行。
				if (review.Risk == "low" || (review.Risk == "medium" && review.Authorization != "unknown")) &&
					run.Autonomous && (run.autoJudge() || run.autoAll()) && !tainted && !manual && !asksAlways {
					return "auto"
				}
				d := string(review.Risk)
				if review.Rationale != "" {
					d += ": " + review.Rationale
				}
				detail = d + "\n" + detail
			}
		}
	} else if !command && sandboxCode && !tainted && !manual && !asksAlways && (run.Trusted || run.Autonomous || run.autoAll() || run.autoJudge()) {
		// 受沙箱隔离的 code_run（JS / 带 OS 沙箱的 Python）：在已授权的后台执行中免重复弹窗
		return "auto"
	} else if !command && run.Autonomous && !tainted && !manual && !asksAlways && !browserConsent {
		if i.Danger == "write" && i.Force == nil {
			return "auto"
		}
		if i.Tool == "fs_trash" && i.Force == nil {
			return "auto"
		}
		if group == "computer" && i.Force == nil {
			return "auto"
		}
	} else if !command && i.Danger == "write" && i.Force == nil && !tainted {
		if b.Policy(i.Tool, i.Danger) != "ask" {
			return "auto"
		}
	}
	if i.Signal.Err() != nil {
		return "denied"
	}
	if r := []rune(detail); len(r) > ConfirmPreviewCap {
		detail = string(r[:ConfirmPreviewCap])
	}
	// 前台「全部自动」对后台任务生效：只放行写入与（审核没判高风险的）命令；
	// 凭据 / 永不放行类、破坏性动作、事件触发读过外部内容后的操作仍问人
	if run.autoAll() && !browserConsent && !hard && !tainted &&
		((command && reviewedSafe) || (!command && i.Danger == "write")) {
		return "auto"
	}
	if run.AskConfirm != nil {
		promptIn := i
		if hard && review == nil {
			p := "[" + cls + "] " + i.Summary
			if i.Preview != nil && *i.Preview != "" {
				p = "[" + cls + "] " + *i.Preview
			}
			p = u16slice(p, 0, ConfirmPreviewCap)
			promptIn.Preview = &p
		}
		dec := run.AskConfirm(promptIn, review)
		if i.Signal.Err() != nil || run.level() < need {
			return "denied"
		}
		return dec
	}
	if run.Ask == nil {
		return "denied"
	}
	ok := run.Ask(i.Tool, i.Summary, detail)
	if i.Signal.Err() != nil {
		return "denied"
	}
	// 等批准期间授权可能被收窄：按当前授权再核一次（#232）
	if run.level() < need {
		return "denied"
	}
	if ok {
		return "allowed"
	}
	return "denied"
}

// WithinTaskPaths：后台执行的路径还要落在任务授权的文件夹里（与全局授权求交集，#231）；
// 前台对话或不收窄的（高级权限）总是 true。real 是 GuardPath 解析过的真实路径
func (b *PermissionBroker) WithinTaskPaths(ctx context.Context, real string) bool {
	run := BackgroundFrom(ctx)
	if run == nil {
		return true
	}
	roots := run.taskPaths()
	if roots == nil {
		return true
	}
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		root := r
		rp := b.envBase.Realpath
		if rp == nil {
			rp = RealpathNative
		}
		if v, err := rp(r); err == nil {
			root = v
		} else if !filepath.IsAbs(r) {
			continue
		}
		if IsInside(real, root, b.envBase.Platform) {
			return true
		}
	}
	return false
}

// reviewableBackground：后台不看前台的「计划」档，其余条件同 reviewable；
// autoJudge（任务开了按风险自动判断或前台开了全部自动）时不看「命令自动审核」开关，只要有审核器就审
func (b *PermissionBroker) reviewableBackground(i AuthorizeInput, autoJudge bool) (cmd, cwd string, ok bool) {
	if !ReviewedTools[i.Tool] || b.Reviewer == nil {
		return "", "", false
	}
	if !autoJudge && (b.AIReview == nil || !b.AIReview()) {
		return "", "", false
	}
	return parseCommandArgs(i.Args)
}

func (b *PermissionBroker) markCloudAcked(providerID string) {
	b.mu.Lock()
	if !slices.Contains(b.settings.CloudAcked, providerID) {
		b.settings.CloudAcked = append(b.settings.CloudAcked, providerID)
		b.saveLocked()
	}
	b.mu.Unlock()
	b.notify()
}

func (b *PermissionBroker) checkSendBackground(run *BackgroundRun, p *Provider, signal context.Context, what string) string {
	if run != nil && run.Autonomous && !run.effectiveTainted(b, signal) && !b.LocalOnly() {
		b.markCloudAcked(p.ID)
		return ""
	}
	if run == nil || run.Ask == nil || (signal != nil && signal.Err() != nil) {
		return "user_denied"
	}
	summary := tr.T("electron.common.will-be-sent-to-for-processing-ok", what, p.Name)
	preview := tr.T("electron.common.this-is-the-first-time-local-will-be", what, p.Name, what)
	ok := run.Ask("cloud_send_notice", summary, preview)
	if !ok || (signal != nil && signal.Err() != nil) {
		return "user_denied"
	}
	b.markCloudAcked(p.ID)
	return ""
}
