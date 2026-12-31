package hostadapter

// mobilecp_sessions.go：手机控制面（internal/core/app/mobilecp）的会话适配器。
//
// 门面（mobilecp.SessionSource）只认两种会话，适配器把它们接到电脑上已有的真相源上，不另建存储：
//   - 对话「c:<convstore id>」：bundle.Conversations（索引 + messages/*.jsonl）+ bundle.ConversationRuntime
//     （发送 / 中断 / 批准，参数与 conversations.runtimeSend / runtimeCancel / runtimeApprove 完全相同）；
//   - CLI 标签「t:<tabId>」：harness.Orchestrator 的标签表 / 标签消息 / SendTab / CancelTab / ReplyPermission。
//     main 标签属于对话那一侧（它跑的就是 Nomi 对话），不在这里出现。
//
// 实时事件：不轮询文件。主会话运行时经由 shellhandlers.RuntimeListeners（InstallConversationRuntime 里
// 与推给对话窗口的 conversations.runtimeChanged 同一条链）推 id，编排器经由 Events().On("event" /
// "tabs" / "tab-finished") 推标签事件与状态；两者都在这里翻成 mobilecp.SourceEvent，交给
// phoneCtl.SourceEvent（toSession = 门面的会话 id）记进水位、推给手机。
//
// 门面没写进 SessionSource 的两件事（工具审批的选择 / 中断的 turnId）走本文件的窄端口
// （mobilecpApprovalExtensions / mobilecpCancelExtensions）：门面按接口断言调用，没实现的真相源不受影响。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/askuser"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/accounts"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/fleet"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/knowledge"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/memory"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/media/voice"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// 会话适配器的口径（与门面一致：手机只看得到有界的一份）。
const (
	// mobilecpHistoryLimit：history 最多带这么多条消息（门面自己还留 200 条）
	mobilecpHistoryLimit = 200
	// mobilecpTextLimit：单条消息的字符上限（一帧 256KB；更长的截断）
	mobilecpTextLimit = 16 << 10
	// mobilecpListLimit：列表最多这么多项（按最近更新排）
	mobilecpListLimit = 100
	// mobilecpPendingApproval：恢复失败时手机上那张「回不去原会话」的提示卡（approvalId）。
	// 它没有可以回答的东西：approve / reject 都回 BAD_INPUT，说明要在电脑上开新会话 / 回滚 / 放弃。
	mobilecpPendingApproval = "pending-plan"
	// mobilecpDefaultTitle：没起名、也没有预览时的标题（不写死角色名）。
	mobilecpDefaultTitle = "Untitled"
)

const mobilecpConvPrefix = "c:"
const mobilecpTabPrefix = "t:"

// mobilecpApprovalExtensions：批准卡带种类 / 工具名（门面只给 ID / Kind / Summary / Tool）。
type mobilecpApprovalExtensions interface {
	// ApprovalKind：tool | plan；approvalID 不存在时返回 "none"（历史里不再给这张卡）
	ApprovalKind(sessionID, approvalID string) string
}

// mobilecpCancelExtensions：对话的中断要带 turnId 与发起时的 generation（同 conversations.runtimeCancel）。
type mobilecpCancelExtensions interface {
	// CancelTurn：cancel 一个还没被取消的回合；返回 false = 没有在跑的回合，适配器退到普通 Cancel
	CancelTurn(ctx context.Context, sessionID, turnID string, beforeGeneration uint64) (bool, error)
}

// mobilecpRuntimeExtensions：底座查询、切换与新建会话。
type mobilecpRuntimeExtensions interface {
	Runtimes(ctx context.Context, sessionID string) (mobilecp.SessionRuntimes, error)
	SwitchRuntime(ctx context.Context, sessionID, backend, projectID string) (mobilecp.SessionSummary, error)
	CreateSession(ctx context.Context, backend, projectID, title string) (mobilecp.SessionSummary, error)
}

// mainchatRegistryView：只包适配器用到的主会话运行时方法（*mainchat.Registry 直接满足，测试可以换掉）。
type mainchatRegistryView interface {
	State(id string) (cr.SessionState, error)
	Send(ctx context.Context, id string, request cr.Request, expected uint64) (cr.AttemptToken, error)
	Cancel(ctx context.Context, id string) (cr.CancelResult, error)
	CancelTurn(ctx context.Context, id, turn string, before uint64) (cr.CancelResult, error)
	Approve(ctx context.Context, id string, token cr.AttemptToken, approval string, allow bool) error
	ApproveOption(ctx context.Context, id string, token cr.AttemptToken, approval string, allow bool, optionID string) error
	Choices(id string) []mainchat.RuntimeChoice
	AdoptWithOptions(id, name string, confirm bool, opts mainchat.SwitchOptions) error
	Switch(ctx context.Context, id string, opts mainchat.SwitchOptions) (cr.SwitchOutcome, error)
	Resolve(id, decision string, confirm bool, expected *uint64) error
	BindProjectIfUnset(id, projectID string) error
	SetProject(ctx context.Context, id, projectID string) error
}

// mobilecpSessionSource：手机控制面的会话适配器（对话 + CLI 标签）。
type mobilecpSessionSource struct {
	store              *convstore.Store
	runtimes           mainchatRegistryView
	projects           *projects.Store
	chatAssets         *chatassets.Library
	chatImagesDir      string
	gatewaySvc         *gwstore.Service
	usageSvc           func() *usage.UsageService
	accountsSvc        func() *accounts.AccountService
	tasksSvc           *tasks.Service
	botsSvc            *bots.Service
	memSvc             *memory.Service
	kbSvc              *knowledge.Service
	userDataDir        string
	startedAt          time.Time
	botsComplete       deps.CompleteFunc
	botsCompleteFor    func(*bots.BotSpec) deps.CompleteFunc
	voiceSvc           *voice.Service
	fleetOverride      func() *fleet.Service
	swarmOverride      func() *swarm.Service
	askBroker          *askuser.Broker
	checkProtectedDir  func(string) string
	checkProjectFolder func(string) (string, string)
	// harness 由 编排器自带互斥，这里直接读标签表（不再经已删除的 jsrt GIL）
	harness func() *harness.Orchestrator
	// fleetOverride / swarmOverride：测试注入用的覆盖钩子（nil = 读全局状态）。
	// onEvent / onConvChanged / abortUnmanagedChat：由 bootstrap 注入。
	// onEvent：门面的 SourceEvent（main 里在 mobilecp.New 之后接成 phoneCtl.SourceEvent）
	onEvent            func(toSession string, ev mobilecp.SourceEvent)
	isActive           func() bool
	onConvChanged      func(ids []string)
	abortUnmanagedChat func(convID string)

	mu sync.Mutex
	// pendingFlush：「c:<id>」→ 等着合并推送的运行时会话（同一条 50ms 一拍）
	pendingFlush   map[string]bool
	flushScheduled bool
	flushTimer     *time.Timer
	closed         bool
	wg             sync.WaitGroup
	// snapshotBusy / snapshotDirty：按会话串行化 emitConvSnapshot，防止慢 I/O 旧快照覆盖新快照
	snapshotBusy  map[string]bool
	snapshotDirty map[string]bool
	// approvals：会话 id + capSep + approvalId → 推给过手机的卡片种类（解决时补一条 approvalResolved）
	approvals map[string]string
	// questions：会话 id + capSep + questionId → 已推给手机的问题卡
	questions map[string]bool
	// states：会话 id → 上次推过的状态摘要（status / title / backend 没变不重复推）
	states map[string]string
	// seen：会话 id → 已经出现在水位里的消息 / 批准卡 id（只推新的）
	seen     map[string]map[string]bool
	seenInit map[string]bool
	// lastPartial：对话最后一次推过的半截文本与结构化轨迹指纹（避免每次 50ms 节拍重复推送）
	lastPartial map[string]string
	// unmanagedStreams：非托管 Nomi 对话（ai.chat.*）当前正在进行的流式状态
	unmanagedStreams map[string]*unmanagedConvStream
	// lastMessages：对话 id → 缓存的最后一条消息摘要（按 updatedAt + count 失效）
	lastMessages map[string]cachedLastMessage
	// tabPartial / tabLiveTraces：CLI 标签实时流式拼出来的当前半截回答与工具轨迹
	tabPartial      map[string]string
	tabLiveTraces   map[string][]mobilecp.TraceItem
	tabDeltaTimers  map[string]*time.Timer
	lastMsgSyncedAt map[string]int64
	// sessionToolGrants：用户在手机上勾选「本会话允许同类工具」的缓存表
	sessionToolGrants map[string]map[string]bool
	// legacyTabs / tabMirrors：CLI 侧栏镜像对话 id ↔ 活跃编排器标签 id 的映射
	legacyTabs map[string]string
	tabMirrors map[string]string
	// CPU 差分采样缓存
	hasCPUSample bool
	lastCPUBusy  float64
	lastCPUTotal float64
}

type unmanagedConvStream struct {
	reqID     string
	text      strings.Builder
	thinking  strings.Builder
	traces    []mobilecp.TraceItem
	toolByIdx map[int]string
	startedAt int64
}

type cachedLastMessage struct {
	updatedAt int64
	count     int
	text      string
	role      string
}

// newMobilecpSessionSource：适配器（store / 运行时 / 编排器都只按窄接口读）。出口与实时事件在
// wireMobilecpSessions 里接上（phoneCtl 之后才存在）。
func newMobilecpSessionSource(store *convstore.Store, runtimes mainchatRegistryView, orch func() *harness.Orchestrator) *mobilecpSessionSource {
	return &mobilecpSessionSource{
		store:             store,
		runtimes:          runtimes,
		harness:           orch,
		pendingFlush:      map[string]bool{},
		snapshotBusy:      map[string]bool{},
		snapshotDirty:     map[string]bool{},
		approvals:         map[string]string{},
		questions:         map[string]bool{},
		states:            map[string]string{},
		seen:              map[string]map[string]bool{},
		seenInit:          map[string]bool{},
		lastPartial:       map[string]string{},
		unmanagedStreams:  map[string]*unmanagedConvStream{},
		lastMessages:      map[string]cachedLastMessage{},
		tabPartial:        map[string]string{},
		tabLiveTraces:     map[string][]mobilecp.TraceItem{},
		sessionToolGrants: map[string]map[string]bool{},
		legacyTabs:        map[string]string{},
		tabMirrors:        map[string]string{},
		startedAt:         time.Now(),
	}
}

// SetWorkspace：注入项目存储与桌面侧会话变更通知（新建/接管/改项目后通知桌面端刷新）。
func (m *mobilecpSessionSource) SetWorkspace(projs *projects.Store, onConvChanged func(ids []string)) {
	m.projects = projs
	m.onConvChanged = onConvChanged
}

// SessionSource is the exported alias for mobilecpSessionSource.
type SessionSource = mobilecpSessionSource

// NewSessionSource creates a SessionSource adapter for mobilecp.
func NewSessionSource(store *convstore.Store, runtimes mainchatRegistryView, orch func() *harness.Orchestrator) *SessionSource {
	return newMobilecpSessionSource(store, runtimes, orch)
}

// WireSessions connects the session adapter to mobilecp.
func WireSessions(src *SessionSource, phoneCtl *mobilecp.Service, runtimeListeners *convstore.RuntimeListeners, harnessOrch *harness.Orchestrator, setAskListener func(func())) {
	wireMobilecpSessions(src, phoneCtl, runtimeListeners, harnessOrch, setAskListener)
}

// catchErr converts recovered jsutil.JSError panics into normal Go errors.
func catchErr[T any](fn func() T) (v T, err error) {
	defer func() {
		if x := recover(); x != nil {
			var zero T
			switch e := x.(type) {
			case util.JSError:
				v, err = zero, e
			case *util.JSError:
				if e != nil {
					v, err = zero, *e
				} else {
					v, err = zero, errors.New("js error")
				}
			default:
				panic(x)
			}
		}
	}()
	return fn(), nil
}

// WireBots connects bot platform events to mobilecp.
func WireBots(b BotEventSource, phoneCtl *mobilecp.Service) func() {
	return wireMobilecpBots(b, phoneCtl)
}

// Close stops pending timers and waits for in-flight snapshot flushes to finish.
func (m *mobilecpSessionSource) Close() {
	m.mu.Lock()
	m.closed = true
	if m.flushTimer != nil {
		m.flushTimer.Stop()
		m.flushTimer = nil
	}
	m.flushScheduled = false
	for sid, tm := range m.tabDeltaTimers {
		if tm != nil {
			tm.Stop()
		}
		delete(m.tabDeltaTimers, sid)
	}
	m.mu.Unlock()
	m.wg.Wait()
}

// SetBoardServices：注入持续任务、看板与蜂群的读取函数。
func (m *mobilecpSessionSource) SetBoardServices(tasksSvc *tasks.Service, fleetFn ...func() *fleet.Service) {
	m.tasksSvc = tasksSvc
	if len(fleetFn) > 0 && fleetFn[0] != nil {
		m.fleetOverride = fleetFn[0]
	}
}

// SetSwarmService：注入蜂群服务读取函数。
func (m *mobilecpSessionSource) SetSwarmService(fn func() *swarm.Service) {
	m.swarmOverride = fn
}

// SetBots：注入 Bot 平台服务与轻量对话补全函数。
func (m *mobilecpSessionSource) SetBots(svc *bots.Service, complete deps.CompleteFunc) {
	m.botsSvc = svc
	m.botsComplete = complete
}

// SetBotsCompleteFor 注入按 Bot 解析运行基座（支持零 API Key CLI 回退）的补全工厂。
func (m *mobilecpSessionSource) SetBotsCompleteFor(fn func(*bots.BotSpec) deps.CompleteFunc) {
	m.botsCompleteFor = fn
}

func (m *mobilecpSessionSource) botComplete(bot *bots.BotSpec) deps.CompleteFunc {
	if m.botsCompleteFor != nil {
		if fn := m.botsCompleteFor(bot); fn != nil {
			return fn
		}
	}
	return m.botsComplete
}

// SetVoice：注入桌面端语音转写服务，供手机端无系统语音识别时回退转写使用。
func (m *mobilecpSessionSource) SetVoice(v *voice.Service) {
	m.voiceSvc = v
}

// TranscribeVoice：将手机端录制的 WAV 语音转发给桌面端 voice.Service 进行识别。
func (m *mobilecpSessionSource) TranscribeVoice(ctx context.Context, wav []byte) (string, error) {
	if m.voiceSvc == nil {
		return "", mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端语音识别服务未就绪")
	}
	text, err := m.voiceSvc.Transcribe(ctx, wav, "mobile", "command")
	if err != nil {
		var verr *voice.Error
		if errors.As(err, &verr) {
			if verr.Code == "empty" || verr.Code == "failed" {
				return "", mobilecp.NewError(mobilecp.CodeBadInput, verr.Message)
			}
			return "", mobilecp.NewError(mobilecp.CodeUnavailable, verr.Message)
		}
		return "", mobilecp.NewError(mobilecp.CodeUnavailable, err.Error())
	}
	return text, nil
}

func (m *mobilecpSessionSource) notifyConvChanged(ids ...string) {
	if m.onConvChanged == nil || len(ids) == 0 {
		return
	}
	m.onConvChanged(ids)
}

// wireMobilecpSessions：把会话适配器接到手机控制面上（main 里 phoneCtl 构造好之后调用）。
//
//   - onEvent：适配器推给门面的唯一出口（门面按会话记水位、推给订阅的手机）；
//   - runtimeListeners：InstallConversationRuntime 留给「运行时装好之后才挂」的订阅表——对话的变化
//     与推给对话窗口的 conversations.runtimeChanged 是同一条链，不另起轮询；
//   - harnessOrch：编排器的标签事件（同岛 / 委派等已经在用的同一份 Events，不新增轮询）。
//
// runtimeListeners 可以为 nil（没有 Bundle 的测试 / 宿主），那时只有编排器的标签事件。
func wireMobilecpSessions(src *mobilecpSessionSource, phoneCtl *mobilecp.Service, runtimeListeners *convstore.RuntimeListeners, harnessOrch *harness.Orchestrator, setAskListener ...func(func())) {
	if src == nil || phoneCtl == nil {
		return
	}
	src.onEvent = phoneCtl.SourceEvent
	src.isActive = phoneCtl.Enabled
	if runtimeListeners != nil {
		src.AddRuntimeListeners(runtimeListeners)
	}
	if harnessOrch != nil {
		wireMobilecpHarnessEvents(src, harnessOrch)
	}
	if len(setAskListener) > 0 && setAskListener[0] != nil {
		setAskListener[0](src.syncAskQuestions)
	}
}

// AddRuntimeListeners：订阅主会话运行时的变化与流式增量（shellhandlers.InstallConversationRuntime 里留的后挂口）。
func (m *mobilecpSessionSource) AddRuntimeListeners(l *convstore.RuntimeListeners) {
	if l == nil {
		return
	}
	l.AddChanged(m.runtimeChanged)
	l.AddStream(m.runtimeChanged, nil)
}

// SetUnmanagedChatAborter：注入中止非托管 Nomi 对话流的方法（airouter.Handlers.AbortConversation）。
func (m *mobilecpSessionSource) SetUnmanagedChatAborter(fn func(string)) {
	m.abortUnmanagedChat = fn
}

// AddConversationListeners：订阅 convstore 写入事件，让非托管 Nomi 对话的用户消息与定稿回复实时推到手机。
func (m *mobilecpSessionSource) AddConversationListeners(l *convstore.ConversationListeners) func() {
	if l == nil {
		return func() {}
	}
	return l.AddChanged(func(ids []string) {
		for _, cid := range ids {
			if !convstore.ValidID(cid) {
				continue
			}
			if m.store != nil && m.store.IsManaged(cid) {
				continue
			}
			m.runtimeChanged(cid)
		}
	})
}

// wireMobilecpHarnessEvents：订阅编排器的标签事件。回调里只读事件带进来的值，
// 返回取消函数。
func wireMobilecpHarnessEvents(src *mobilecpSessionSource, orch *harness.Orchestrator) func() {
	if src == nil || orch == nil {
		return func() {}
	}
	ev := orch.Events()
	offs := make([]func(), 0, 3)
	for _, name := range []string{"event", "tabs", "tab-finished"} {
		name := name
		offs = append(offs, ev.OnOff(name, func(v any) { src.harnessEvent(name, v) }))
	}
	return func() {
		for _, off := range offs {
			off()
		}
	}
}

// ---- SessionSource ----

// List：最近更新的对话 + 正在跑的 CLI 标签（按更新时间倒序，各留上限）。
func (m *mobilecpSessionSource) List(ctx context.Context) ([]mobilecp.SessionSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := append(m.conversations(), m.tabs()...)
	// 稳定排序：更新时间相同按 id，手机每次拿到的顺序一致
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && betterSession(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	if len(out) > mobilecpListLimit {
		out = out[:mobilecpListLimit]
	}
	return out, nil
}

func betterSession(a, b mobilecp.SessionSummary) bool {
	if a.UpdatedAt != b.UpdatedAt {
		return a.UpdatedAt > b.UpdatedAt
	}
	return a.ID < b.ID
}

// conversations：索引里的对话（归档的不列；已有活跃 CLI 标签代表的历史镜像也去重）。
func (m *mobilecpSessionSource) conversations() []mobilecp.SessionSummary {
	return m.conversationsWithOptions(false)
}

func (m *mobilecpSessionSource) conversationsWithOptions(includeArchived bool) []mobilecp.SessionSummary {
	if m.store == nil {
		return nil
	}
	st, err := m.store.State()
	if err != nil {
		return nil
	}
	activeTabIDs, activeSessionTabs := m.snapshotActiveTabs()
	out := make([]mobilecp.SessionSummary, 0, len(st.Conversations))
	for _, raw := range st.Conversations {
		meta := decodeMeta(raw)
		if meta.ID == "" || (!includeArchived && meta.Archived()) {
			continue
		}
		if isLegacyCLIMirror(meta, m.store.IsManaged(meta.ID)) {
			if meta.TabID != "" && activeTabIDs[meta.TabID] {
				m.bindMirrorTab(meta.ID, meta.TabID)
				continue
			}
			if meta.CliSessionID != "" {
				if tid := activeSessionTabs[meta.Backend+":"+meta.CliSessionID]; tid != "" {
					m.bindMirrorTab(meta.ID, tid)
					continue
				}
			}
		}
		pid, pname := m.resolveProjectName(meta.ProjectID, meta.Cwd)
		sum := mobilecp.SessionSummary{ID: mobilecpConvPrefix + meta.ID, Kind: mobilecp.KindConversation,
			Title: conversationTitle(meta, st.Previews[meta.ID]), Status: mobilecp.StatusIdle,
			Backend: meta.Backend, ProjectID: pid, ProjectName: pname, UpdatedAt: meta.UpdatedAt,
			Pinned: meta.IsPinned(), Archived: meta.Archived()}
		if rt, err := m.runtimeState(meta.ID); err == nil {
			sum.Status = runtimeStatus(rt)
			sum.PendingApprovals = convPendingApprovalCount(rt)
			if rt.Backend != "" {
				sum.Backend = rt.Backend
			}
			sum.Model, sum.ModelLabel, sum.Effort = m.summarizeConvModel(meta, &rt)
			if isStreamingPhase(rt.Phase) && strings.TrimSpace(rt.Partial) != "" {
				sum.LastMessage = formatLastMessagePreview(rt.Partial)
				sum.LastMessageRole = "assistant"
			} else {
				sum.LastMessage, sum.LastMessageRole = m.convLastMessage(meta.ID, meta.UpdatedAt, st.Counts[meta.ID])
			}
		} else {
			running, pmsg, hasPartial := m.unmanagedStreamSnapshot(meta.ID)
			if running {
				sum.Status = mobilecp.StatusRunning
			}
			sum.Model, sum.ModelLabel, sum.Effort = m.summarizeConvModel(meta, nil)
			if running && hasPartial && strings.TrimSpace(pmsg.Text) != "" {
				sum.LastMessage = formatLastMessagePreview(pmsg.Text)
				sum.LastMessageRole = "assistant"
			} else {
				sum.LastMessage, sum.LastMessageRole = m.convLastMessage(meta.ID, meta.UpdatedAt, st.Counts[meta.ID])
			}
		}
		if qCount := len(m.pendingQuestionsForSession(sum.ID)); qCount > 0 {
			sum.PendingApprovals += qCount
			sum.Status = mobilecp.StatusWaitingApproval
		}
		if swSvc := m.swarmService(); swSvc != nil {
			if sw := swSvc.GetByConversation(meta.ID); sw != nil {
				sum.SwarmActive = sw.Status == swarm.StatusActive || sw.Status == swarm.StatusPaused || sw.Status == swarm.StatusMerging || sw.Status == swarm.StatusProposing
				sum.SwarmWorkers = len(sw.Workers)
			}
			sum.Joinable = swSvc.IsJoinable(meta.ID)
			sum.UnreadSwarmNotes = len(swSvc.Inbox(meta.ID, false))
		}
		out = append(out, sum)
	}
	return out
}

func (m *mobilecpSessionSource) snapshotActiveTabs() (map[string]bool, map[string]string) {
	tabIDs := map[string]bool{}
	sessionTabs := map[string]string{}
	orch := m.orchestrator()
	if orch == nil {
		return tabIDs, sessionTabs
	}
	_ = callOrchSafe(func() {
		obj := orch.ListTabs()
		if obj == nil {
			return
		}
		items, _ := obj.Get("tabs").([]any)
		for _, x := range items {
			tab, _ := x.(*util.Obj)
			if tab == nil {
				continue
			}
			tid := util.Str(tab.Get("id"))
			if !mobilecpTabIDOK(tid) {
				continue
			}
			backend := util.Str(tab.Get("backend"))
			if backend == "" || backend == "nomi" {
				continue
			}
			tabIDs[tid] = true
			if csid := util.Str(tab.Get("cliSessionId")); csid != "" {
				sessionTabs[backend+":"+csid] = tid
			}
		}
	})
	return tabIDs, sessionTabs
}

func (m *mobilecpSessionSource) bindMirrorTab(cid, tid string) {
	if cid == "" || tid == "" {
		return
	}
	m.mu.Lock()
	if m.legacyTabs == nil {
		m.legacyTabs = map[string]string{}
	}
	if m.tabMirrors == nil {
		m.tabMirrors = map[string]string{}
	}
	if prev := m.legacyTabs[cid]; prev != "" && prev != tid {
		delete(m.tabMirrors, prev)
	}
	m.legacyTabs[cid] = tid
	m.tabMirrors[tid] = cid
	m.mu.Unlock()
}

func (m *mobilecpSessionSource) lookupMirrorTab(cid string, meta convMetaInfo) string {
	orch := m.orchestrator()
	if orch == nil {
		return ""
	}
	m.mu.Lock()
	tid := m.legacyTabs[cid]
	m.mu.Unlock()
	var ok bool
	if tid != "" {
		_ = callOrchSafe(func() { ok = orch.HasTab(tid) })
		if ok {
			return tid
		}
	}
	if meta.TabID != "" {
		_ = callOrchSafe(func() { ok = orch.HasTab(meta.TabID) })
		if ok {
			m.bindMirrorTab(cid, meta.TabID)
			return meta.TabID
		}
	}
	if meta.CliSessionID != "" {
		_, bySession := m.snapshotActiveTabs()
		if found := bySession[meta.Backend+":"+meta.CliSessionID]; found != "" {
			m.bindMirrorTab(cid, found)
			return found
		}
	}
	return ""
}

func isStreamingPhase(p cr.Phase) bool {
	return p == cr.PhasePreparing || p == cr.PhaseRunning || p == cr.PhaseCanceling
}

func isLegacyCLIMirror(meta convMetaInfo, isManaged bool) bool {
	if isManaged {
		return false
	}
	if meta.TabID != "" || meta.CliSessionID != "" {
		return true
	}
	return meta.Backend != "" && meta.Backend != "nomi" && meta.Backend != "api"
}

func isAutoAbandonable(st cr.SessionState) bool {
	if st.PendingSwitch != nil || len(st.Approvals) > 0 || st.Work.PendingApprovals > 0 {
		return false
	}
	if st.Phase == cr.PhaseFailed && st.Recovery.Kind == "" {
		return true
	}
	if st.Phase == cr.PhaseUncertain && st.Recovery.Kind != cr.RecoveryUnknown {
		return true
	}
	return st.Phase == cr.PhaseCanceled && st.Recovery.Kind == cr.RecoveryUnknown
}

// convMeta：索引里按 id 找对话的元信息与预览（归档的当作不存在：发送 / 历史都看不到它）。
// 索引读不出来时返回 false（调用方按「电脑上没有这个会话」处理，不编造一份空历史）。
func (m *mobilecpSessionSource) convMeta(cid string) (convMetaInfo, string, bool) {
	meta, prev, ok := m.convMetaAllowArchived(cid)
	if !ok || meta.Archived() {
		return convMetaInfo{}, "", false
	}
	return meta, prev, true
}

func (m *mobilecpSessionSource) convMetaAllowArchived(cid string) (convMetaInfo, string, bool) {
	if m.store == nil || !convstore.ValidID(cid) {
		return convMetaInfo{}, "", false
	}
	st, err := m.store.State()
	if err != nil {
		return convMetaInfo{}, "", false
	}
	for _, raw := range st.Conversations {
		meta := decodeMeta(raw)
		if meta.ID != cid {
			continue
		}
		return meta, st.Previews[cid], true
	}
	return convMetaInfo{}, "", false
}

// runtimeState：读运行时状态；运行时没接（nil）时按「还没跑过」处理。
func (m *mobilecpSessionSource) runtimeState(cid string) (cr.SessionState, error) {
	if m.runtimes == nil {
		return cr.SessionState{}, errRuntimeMissing
	}
	return m.runtimes.State(cid)
}

var errRuntimeMissing = errors.New("conversation runtime is not wired")

// tabs：编排器里还在的 CLI 标签（瞬态空标签不算，main 标签不算）。
func (m *mobilecpSessionSource) tabs() []mobilecp.SessionSummary {
	orch := m.orchestrator()
	if orch == nil {
		return nil
	}
	var out []mobilecp.SessionSummary
	_ = callOrchSafe(func() {
		obj := orch.ListTabs()
		if obj == nil {
			return
		}
		items, _ := obj.Get("tabs").([]any)
		out = make([]mobilecp.SessionSummary, 0, len(items))
		for _, x := range items {
			tab, _ := x.(*util.Obj)
			if tab == nil {
				continue
			}
			id := util.Str(tab.Get("id"))
			if !mobilecpTabIDOK(id) || (tabTransientEmpty(tab) && len(orch.TabMessages(id)) == 0) {
				continue
			}
			backend := util.Str(tab.Get("backend"))
			if backend == "" || backend == "nomi" {
				continue // nomi 标签跑的是内置对话，不是 CLI
			}
			updatedAt, _ := util.Num(tab.Get("updatedAt"))
			pid, pname := m.resolveProjectName(util.Str(tab.Get("projectId")), util.Str(tab.Get("cwd")))
			tModel, tModelLabel, tEffort := m.summarizeTabModel(tab)
			tabSID := mobilecpTabPrefix + id
			tabSt := tabStatus(tab, orch)
			pending := orch.PendingPermissions(id)
			if qCount := len(m.pendingQuestionsForSession(tabSID)); qCount > 0 {
				pending += qCount
				tabSt = mobilecp.StatusWaitingApproval
			}
			lastText, lastRole := m.tabLastMessage(id, orch.TabMessages(id))
			out = append(out, mobilecp.SessionSummary{ID: tabSID, Kind: mobilecp.KindAgentTab,
				Title: util.Str(tab.Get("title")), Status: tabSt, Backend: backend,
				Model: tModel, ModelLabel: tModelLabel, Effort: tEffort,
				ProjectID: pid, ProjectName: pname,
				PendingApprovals: pending, UpdatedAt: int64(updatedAt),
				LastMessage: lastText, LastMessageRole: lastRole})
		}
	})
	return out
}

// tabTransientEmpty：编排器自己也会从侧栏藏起来的空标签（从没说过话、没开过会话）。
func tabTransientEmpty(tab *util.Obj) bool {
	if util.Truthy(tab.Get("cliSessionId")) || util.Truthy(tab.Get("delegation")) || util.Truthy(tab.Get("subagentOf")) {
		return false
	}
	switch util.Str(tab.Get("status")) {
	case "running", "queued", "error":
		return false
	}
	return !util.Truthy(tab.Get("finished")) && !util.Truthy(tab.Get("carriedMessages"))
}

func tabStatus(tab *util.Obj, orch *harness.Orchestrator) string {
	switch util.Str(tab.Get("status")) {
	case "running", "queued":
		return mobilecp.StatusRunning
	case "error":
		return mobilecp.StatusError
	}
	if util.Truthy(tab.Get("lastError")) {
		return mobilecp.StatusError
	}
	if n := orch.PendingPermissions(util.Str(tab.Get("id"))); n > 0 {
		return mobilecp.StatusWaitingApproval
	}
	return mobilecp.StatusIdle
}

func runtimeStatus(rt cr.SessionState) string {
	switch {
	case len(rt.Approvals) > 0 || rt.Work.PendingApprovals > 0 || rt.Recovery.Kind == cr.RecoveryError:
		return mobilecp.StatusWaitingApproval
	case rt.Phase == cr.PhaseFailed || rt.Phase == cr.PhaseUncertain:
		return mobilecp.StatusError
	case rt.Phase == cr.PhaseRunning, rt.Phase == cr.PhasePreparing, rt.Phase == cr.PhaseCanceling,
		rt.Phase == cr.PhaseCompleted && rt.Work.Running, rt.Work.Running:
		return mobilecp.StatusRunning
	}
	return mobilecp.StatusIdle
}

// History：会话摘要 + 最新 ≤200 条消息 + 还在等的批准卡。水位由门面填。
func (m *mobilecpSessionSource) History(ctx context.Context, id string) (mobilecp.SessionHistory, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SessionHistory{}, err
	}
	if strings.HasPrefix(id, mobilecpConvPrefix) {
		return m.convHistory(id[len(mobilecpConvPrefix):])
	}
	if strings.HasPrefix(id, mobilecpTabPrefix) {
		return m.tabHistory(id[len(mobilecpTabPrefix):])
	}
	return mobilecp.SessionHistory{}, mobilecp.ErrSessionNotFound
}

func (m *mobilecpSessionSource) convHistory(cid string) (mobilecp.SessionHistory, error) {
	return m.convHistoryPage(cid, 0, "", mobilecpHistoryLimit, false)
}

func (m *mobilecpSessionSource) tabHistory(tid string) (mobilecp.SessionHistory, error) {
	return m.tabHistoryPage(tid, 0, "", mobilecpHistoryLimit, false)
}

// markApprovalsSeen：把批准卡记成已经在列表 / 历史里出现过。
func (m *mobilecpSessionSource) markApprovalsSeen(sid string, apps []mobilecp.PendingApproval) {
	if len(apps) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.approvals == nil {
		m.approvals = map[string]string{}
	}
	for _, a := range apps {
		if k := sid + capSep + a.ID; m.approvals[k] == "" {
			m.approvals[k] = a.Kind
		}
	}
}
