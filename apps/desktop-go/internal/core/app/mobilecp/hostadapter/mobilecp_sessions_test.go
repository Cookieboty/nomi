package hostadapter

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/airouter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/askuser"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/fleet"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type fakeMainchatRegistry struct {
	state      cr.SessionState
	err        error
	choices    []mainchat.RuntimeChoice
	adoptErr   error
	switchErr  error
	resolveErr error
	bindErr    error

	onSend    func(id string, req cr.Request, expected uint64) (cr.AttemptToken, error)
	onAdopt   func(id, name string, confirm bool, opts mainchat.SwitchOptions) error
	onSwitch  func(id string, opts mainchat.SwitchOptions) (cr.SwitchOutcome, error)
	onResolve     func(id, decision string, confirm bool, expected *uint64) error
	onBind        func(id, projectID string) error
	lastMetaModel string
	lastMetaEff   string
}

func (f *fakeMainchatRegistry) State(string) (cr.SessionState, error) {
	return f.state, f.err
}

func (f *fakeMainchatRegistry) Send(_ context.Context, id string, req cr.Request, expected uint64) (cr.AttemptToken, error) {
	if f.onSend != nil {
		return f.onSend(id, req, expected)
	}
	return cr.AttemptToken{}, f.err
}

func (f *fakeMainchatRegistry) Cancel(context.Context, string) (cr.CancelResult, error) {
	return cr.CancelResult{}, nil
}

func (f *fakeMainchatRegistry) CancelTurn(context.Context, string, string, uint64) (cr.CancelResult, error) {
	return cr.CancelResult{}, nil
}

func (f *fakeMainchatRegistry) Approve(context.Context, string, cr.AttemptToken, string, bool) error {
	return nil
}

func (f *fakeMainchatRegistry) ApproveOption(ctx context.Context, id string, token cr.AttemptToken, approval string, allow bool, _ string) error {
	return f.Approve(ctx, id, token, approval, allow)
}

func (f *fakeMainchatRegistry) Choices(string) []mainchat.RuntimeChoice {
	return f.choices
}

func (f *fakeMainchatRegistry) AdoptWithOptions(id, name string, confirm bool, opts mainchat.SwitchOptions) error {
	if f.onAdopt != nil {
		return f.onAdopt(id, name, confirm, opts)
	}
	return f.adoptErr
}

func (f *fakeMainchatRegistry) Switch(_ context.Context, id string, opts mainchat.SwitchOptions) (cr.SwitchOutcome, error) {
	if f.onSwitch != nil {
		return f.onSwitch(id, opts)
	}
	return cr.SwitchOutcome{}, f.switchErr
}

func (f *fakeMainchatRegistry) Resolve(id, decision string, confirm bool, expected *uint64) error {
	if f.onResolve != nil {
		return f.onResolve(id, decision, confirm, expected)
	}
	return f.resolveErr
}

func (f *fakeMainchatRegistry) BindProjectIfUnset(id, projectID string) error {
	if f.onBind != nil {
		return f.onBind(id, projectID)
	}
	return f.bindErr
}

func (f *fakeMainchatRegistry) ConfigFor(string, string) mainchat.RuntimeConfig {
	return mainchat.RuntimeConfig{Model: f.lastMetaModel, Effort: f.lastMetaEff}
}

func (f *fakeMainchatRegistry) UpdateMeta(_ string, patch mainchat.ManagedMetaPatch) error {
	if patch.ModelOverrideSet {
		if patch.ModelOverride != nil {
			f.lastMetaModel = *patch.ModelOverride
			f.state.Model = *patch.ModelOverride
		} else {
			f.lastMetaModel = ""
			f.state.Model = ""
		}
	}
	if patch.ReasoningEffortSet {
		if patch.ReasoningEffort != nil {
			f.lastMetaEff = *patch.ReasoningEffort
			f.state.Effort = *patch.ReasoningEffort
		} else {
			f.lastMetaEff = ""
			f.state.Effort = ""
		}
	}
	return nil
}

func (f *fakeMainchatRegistry) SetProject(_ context.Context, id, projectID string) error {
	return f.BindProjectIfUnset(id, projectID)
}

func TestMobilecpSessionSourceFirstMessageAndPartialDedup(t *testing.T) {
	store := convstore.New(t.TempDir())
	if _, err := store.Put(json.RawMessage(`{"id":"c1","name":"Chat 1","backend":"nomi","updatedAt":100}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	reg := &fakeMainchatRegistry{
		state: cr.SessionState{Phase: cr.PhaseRunning, Backend: "claude", Partial: "half"},
	}
	src := newMobilecpSessionSource(store, reg, nil)
	var got []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		got = append(got, ev)
	}

	// 打开空会话拉取历史：初始化 seenInit["c:c1"]
	h, err := src.History(context.Background(), "c:c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Events) != 1 || !h.Events[0].Partial {
		t.Fatalf("expected 1 partial event in history, got %+v", h.Events)
	}

	// 写入第一条完整消息，emitConvSnapshot 必须立即发出，不被 first=true 跳过
	if err := store.Append(convstore.AppendInput{
		ID:       "c1",
		Messages: []json.RawMessage{json.RawMessage(`{"id":"m1","role":"user","content":"hello","timestamp":101}`)},
	}); err != nil {
		t.Fatal(err)
	}
	src.emitConvSnapshot("c:c1")
	src.emitConvSnapshot("c:c1") // 第二次相同 Partial 不重复发出

	var msgCount, partialCount int
	for _, ev := range got {
		if ev.Type == mobilecp.EventMessage {
			if ev.Message.Partial {
				partialCount++
			} else if ev.Message.ID == "m1" {
				msgCount++
			}
		}
	}
	if msgCount != 1 {
		t.Fatalf("first message count = %d, want 1", msgCount)
	}
	if partialCount != 1 {
		t.Fatalf("partial event count = %d, want 1 (dedup failed)", partialCount)
	}

	// 回合结束后即便 rt.Partial 仍残留文本，也不再输出带光标的 partial 消息
	reg.state.Phase = cr.PhaseCompleted
	got = nil
	src.emitConvSnapshot("c:c1")
	for _, ev := range got {
		if ev.Type == mobilecp.EventMessage && ev.Message.Partial {
			t.Fatalf("completed phase must not emit partial message: %+v", ev)
		}
	}
	hDone, err := src.History(context.Background(), "c:c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range hDone.Events {
		if m.Partial {
			t.Fatalf("completed phase history must not include partial message: %+v", m)
		}
	}
}

func TestMobilecpSessionSourceSendUnmanagedAutoAdoptAndBlocked(t *testing.T) {
	store := convstore.New(t.TempDir())
	if _, err := store.Put(json.RawMessage(`{"id":"c2","name":"API Chat","backend":"nomi","updatedAt":100}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	reg := &fakeMainchatRegistry{err: os.ErrNotExist}
	adopted := false
	sentText := ""
	reg.onAdopt = func(id, name string, confirm bool, _ mainchat.SwitchOptions) error {
		if id != "c2" || name != "api" || !confirm {
			t.Fatalf("unexpected adopt args: id=%s name=%s confirm=%v", id, name, confirm)
		}
		adopted = true
		reg.err = nil
		reg.state = cr.SessionState{Phase: cr.PhaseIdle, Backend: "api", Generation: 1}
		return nil
	}
	reg.onSend = func(_ string, req cr.Request, expected uint64) (cr.AttemptToken, error) {
		sentText = req.Text
		if expected != 1 {
			t.Fatalf("expected generation 1, got %d", expected)
		}
		return cr.AttemptToken{}, nil
	}
	src := newMobilecpSessionSource(store, reg, nil)
	if err := src.Send(context.Background(), "c:c2", "hi"); err != nil {
		t.Fatalf("expected auto-adopt send to succeed, got %v", err)
	}
	if !adopted || sentText != "hi" {
		t.Fatalf("adopted=%v sentText=%q", adopted, sentText)
	}

	// 当迁移被阻止时，应返回可读的 UNAVAILABLE
	regBlocked := &fakeMainchatRegistry{err: os.ErrNotExist, adoptErr: convstore.ErrMigrationBlocked}
	srcBlocked := newMobilecpSessionSource(store, regBlocked, nil)
	err := srcBlocked.Send(context.Background(), "c:c2", "hi")
	var pe *mobilecp.Error
	if !errors.As(err, &pe) || pe.Code != mobilecp.CodeUnavailable {
		t.Fatalf("expected UNAVAILABLE error when migration blocked, got %v", err)
	}
}

func TestMobilecpSessionSourceAutoAbandonAndStaleRetry(t *testing.T) {
	store := convstore.New(t.TempDir())
	if _, err := store.Put(json.RawMessage(`{"id":"c3","name":"Managed","backend":"nomi","updatedAt":100}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	reg := &fakeMainchatRegistry{
		state: cr.SessionState{Phase: cr.PhaseFailed, Backend: "claude", Generation: 2},
	}
	resolved := false
	switched := false
	attempts := 0
	reg.onResolve = func(_ string, decision string, confirm bool, _ *uint64) error {
		if decision == "abandon" && confirm {
			resolved = true
			reg.state.Phase = cr.PhaseIdle
			reg.state.Generation = 3
		}
		return nil
	}
	reg.onSwitch = func(_ string, opts mainchat.SwitchOptions) (cr.SwitchOutcome, error) {
		switched = opts.Confirm && opts.Backend == "claude"
		reg.state.Generation = 4
		return cr.SwitchOutcome{}, nil
	}
	reg.onSend = func(_ string, _ cr.Request, expected uint64) (cr.AttemptToken, error) {
		attempts++
		if attempts == 1 {
			if expected != 3 {
				t.Fatalf("first send expected gen 3 after abandon, got %d", expected)
			}
			return cr.AttemptToken{}, cr.ErrStaleBinding
		}
		if expected != 4 {
			t.Fatalf("retry send expected gen 4 after switch, got %d", expected)
		}
		return cr.AttemptToken{}, nil
	}
	src := newMobilecpSessionSource(store, reg, nil)
	if err := src.Send(context.Background(), "c:c3", "retry please"); err != nil {
		t.Fatalf("expected send to recover and succeed, got %v", err)
	}
	if !resolved || !switched || attempts != 2 {
		t.Fatalf("resolved=%v switched=%v attempts=%d", resolved, switched, attempts)
	}
}

func TestMobilecpSessionSourceRuntimesSwitchAndCreate(t *testing.T) {
	dir := t.TempDir()
	store := convstore.New(dir)
	workDir := filepath.Join(dir, "proj")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projs := projects.New(projects.Deps{File: filepath.Join(dir, "projects.json")})
	pv, err := projs.Create("MyRepo", workDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(json.RawMessage(`{"id":"c4","name":"Switchable","backend":"nomi","updatedAt":100}`),
		[]json.RawMessage{json.RawMessage(`{"id":"m1","role":"user","content":"hi","timestamp":100}`)}, nil); err != nil {
		t.Fatal(err)
	}
	reg := &fakeMainchatRegistry{
		err: os.ErrNotExist,
		choices: []mainchat.RuntimeChoice{
			{ID: "api", Available: true, Status: "ready"},
			{ID: "claude", Available: false, RequiresProject: true, Status: "no-project"},
			{ID: "antigravity", Available: true, RequiresProject: true, Status: "ready"},
		},
	}
	var adoptedBackend string
	reg.onAdopt = func(id, name string, confirm bool, _ mainchat.SwitchOptions) error {
		adoptedBackend = name
		reg.err = nil
		reg.state = cr.SessionState{Phase: cr.PhaseIdle, Backend: name, Generation: 1}
		return nil
	}
	src := newMobilecpSessionSource(store, reg, nil)
	src.SetWorkspace(projs, nil)

	// 当运行时正在忙碌时，Runtimes 应标记不可切换
	regBusy := &fakeMainchatRegistry{
		state:   cr.SessionState{Phase: cr.PhaseRunning, Backend: "claude"},
		choices: reg.choices,
	}
	srcBusy := newMobilecpSessionSource(store, regBusy, nil)
	srcBusy.SetWorkspace(projs, nil)
	busyInfo, err := srcBusy.Runtimes(context.Background(), "c:c4")
	if err != nil {
		t.Fatal(err)
	}
	if busyInfo.CanSwitch || busyInfo.LockReason == "" {
		t.Fatalf("expected busy session CanSwitch=false, got %+v", busyInfo)
	}

	rtInfo, err := src.Runtimes(context.Background(), "c:c4")
	if err != nil {
		t.Fatal(err)
	}
	if !rtInfo.CanSwitch || len(rtInfo.Projects) != 1 || rtInfo.Projects[0].ID != pv.ID {
		t.Fatalf("unexpected runtimes info: %+v", rtInfo)
	}

	// 切换到需要项目的 claude：只有 1 个项目时自动绑定并接管
	sum, err := src.SwitchRuntime(context.Background(), "c:c4", "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Backend != "claude" || adoptedBackend != "claude" {
		t.Fatalf("unexpected switched summary: %+v (adopted=%s)", sum, adoptedBackend)
	}
	metaRaw, ok, _ := store.ConversationMeta("c4")
	if !ok {
		t.Fatal("missing c4 meta")
	}
	if decodeMeta(metaRaw).ProjectID != pv.ID {
		t.Fatalf("expected projectId %s bound on c4, got %s", pv.ID, string(metaRaw))
	}

	// 新建 antigravity 会话
	created, err := src.CreateSession(context.Background(), "antigravity", pv.ID, "New Agy")
	if err != nil {
		t.Fatal(err)
	}
	if created.Backend != "antigravity" || created.Title != "New Agy" {
		t.Fatalf("unexpected created summary: %+v", created)
	}
}

func TestMobilecpSessionSourceHarnessDeltaAndSafeRecover(t *testing.T) {
	src := newMobilecpSessionSource(nil, nil, nil)
	var mu sync.Mutex
	var got []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	}
	ev := util.NewObj("tabId", "tab-1", "event", util.NewObj("type", "text-delta", "text", "hel"))
	src.harnessEvent("event", ev)
	ev2 := util.NewObj("tabId", "tab-1", "event", util.NewObj("type", "text-delta", "text", "lo"))
	src.harnessEvent("event", ev2)

	deadline := time.Now().Add(250 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	snap := append([]mobilecp.SourceEvent(nil), got...)
	mu.Unlock()
	if len(snap) != 2 || snap[1].Message.Text != "hello" || !snap[1].Message.Partial {
		t.Fatalf("unexpected delta events: %+v", snap)
	}
	if err := callOrchSafe(func() { panic("boom") }); err == nil {
		t.Fatal("callOrchSafe must catch panics")
	}
}

func TestMobilecpSessionSourceExtPaginationTraceAndChanges(t *testing.T) {
	dir := t.TempDir()
	store := convstore.New(dir)
	repoDir := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projs := projects.New(projects.Deps{File: filepath.Join(dir, "projects.json")})
	pv, err := projs.Create("DemoRepo", repoDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(json.RawMessage(`{"id":"c_page","name":"PagedChat","backend":"api","projectId":"`+pv.ID+`","updatedAt":200}`), []json.RawMessage{
		json.RawMessage(`{"id":"m1","role":"user","content":"one","timestamp":10}`),
		json.RawMessage(`{"id":"m2","role":"assistant","content":"two","timestamp":20,"durationMs":120,"trace":[{"type":"thinking","text":"thought"},{"type":"tool","name":"Read","status":"done","output":"ok"}]}`),
		json.RawMessage(`{"id":"m3","role":"user","content":"three","timestamp":30}`),
	}, nil); err != nil {
		t.Fatal(err)
	}
	reg := &fakeMainchatRegistry{state: cr.SessionState{Phase: cr.PhaseIdle, Backend: "api"}}
	src := newMobilecpSessionSource(store, reg, nil)
	src.SetWorkspace(projs, nil)

	before := 3
	p1, err := src.HistoryPage(context.Background(), "c:c_page", &before, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !p1.More || len(p1.Events) != 1 || p1.Events[0].ID != "m2" || p1.Events[0].Seq != 2 {
		t.Fatalf("unexpected page 1: %+v", p1)
	}
	if len(p1.Events[0].Trace) != 2 || p1.Events[0].Trace[0].Kind != "thinking" || p1.Events[0].Trace[1].Name != "Read" {
		t.Fatalf("unexpected structured trace: %+v", p1.Events[0].Trace)
	}
	if p1.Session.ProjectID != pv.ID || p1.Session.ProjectName != "DemoRepo" {
		t.Fatalf("unexpected project metadata: %+v", p1.Session)
	}

	var liveEvents []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		liveEvents = append(liveEvents, ev)
	}
	src.harnessEvent("event", util.NewObj("tabId", "tab-live", "event", util.NewObj("type", "tool", "id", "t1", "name", "Bash", "detail", "go test", "status", "running")))
	if len(liveEvents) != 1 || !liveEvents[0].Message.Partial || len(liveEvents[0].Message.Trace) != 1 || liveEvents[0].Message.Trace[0].Name != "Bash" {
		t.Fatalf("unexpected live trace event: %+v", liveEvents)
	}

	ch, err := src.Changes(context.Background(), "c:c_page")
	if err != nil {
		t.Fatal(err)
	}
	if ch.Available || ch.Project != "DemoRepo" {
		t.Fatalf("unexpected changes for non-git dir: %+v", ch)
	}
}

func TestMobilecpSessionSourceModelsAndQuotaMapping(t *testing.T) {
	store := convstore.New(t.TempDir())
	if _, err := store.Put(json.RawMessage(`{"id":"c_mod","name":"ModChat","backend":"nomi","updatedAt":300}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	var switchedOpts mainchat.SwitchOptions
	reg := &fakeMainchatRegistry{
		state: cr.SessionState{
			Phase:   cr.PhaseIdle,
			Backend: "antigravity",
			Source:  "local",
			Model:   "gemini-4-neon",
			Effort:  "xhigh",
		},
		onSwitch: func(_ string, opts mainchat.SwitchOptions) (cr.SwitchOutcome, error) {
			switchedOpts = opts
			return cr.SwitchOutcome{}, nil
		},
	}
	src := newMobilecpSessionSource(store, reg, nil)
	if _, err := store.AdoptManaged("c_mod"); err != nil {
		t.Fatal(err)
	}

	// List summary populates model and effort
	list, err := src.List(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("list err=%v len=%d", err, len(list))
	}
	if list[0].Model != "gemini-4-neon" || list[0].Effort != "xhigh" {
		t.Fatalf("expected summary model/effort populated, got %+v", list[0])
	}

	// SetSessionModel forwards switch and refreshes
	st, err := src.SetSessionModel(context.Background(), mobilecp.SetSessionModelReq{
		SessionID: "c:c_mod",
		Model:     "gemini-4-neon",
		Effort:    "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	if switchedOpts.Backend != "antigravity" || switchedOpts.Model != "gemini-4-neon" || switchedOpts.Effort != "high" {
		t.Fatalf("unexpected switch opts: %+v", switchedOpts)
	}
	if st.Backend != "antigravity" {
		t.Fatalf("unexpected returned model state: %+v", st)
	}

	// mapQuotaEntries preserves subscription tools and windows while dropping non-subscription entries
	wMin := 300.0
	resAt := 1796400000000.0
	exp := false
	mapped := mapQuotaEntries([]usage.QuotaEntry{
		{
			ID:     "antigravity",
			Label:  "Antigravity CLI",
			Status: "ok",
			Plan:   "Pro",
			Auth:   "subscription",
			Windows: []usage.QuotaWindow{
				{ID: "gemini-5h", UsedPercent: 20, WindowMinutes: &wMin, ResetAt: &resAt, Expired: &exp},
				{ID: "3p-5h", UsedPercent: 5, WindowMinutes: &wMin, ResetAt: &resAt, Expired: &exp},
			},
		},
		{ID: "dsh", Label: "dsh", Status: "api"},
		{ID: "nomi", Label: "Nomi", Status: "api"},
	})
	if len(mapped) != 1 || mapped[0].ID != "antigravity" || mapped[0].Plan != "Pro" || len(mapped[0].Windows) != 2 {
		t.Fatalf("unexpected mapped quotas: %+v", mapped)
	}
	if mapped[0].Windows[0].ID != "gemini-5h" || mapped[0].Windows[0].UsedPercent != 20 {
		t.Fatalf("unexpected mapped window: %+v", mapped[0].Windows[0])
	}
}

func TestMobilecpAskUserAndGatewayModelsAndWorkspaceDirs(t *testing.T) {
	ud := t.TempDir()
	store := convstore.New(ud)
	if _, err := store.Put(json.RawMessage(`{"id":"c_ask","name":"AskChat","backend":"nomi","updatedAt":500}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AdoptManaged("c_ask"); err != nil {
		t.Fatal(err)
	}

	// 1. 构造真实 gwstore：供应商与模型均省略 enabled 字段（默认启用），验证可正确列出并切换
	gw := gwstore.NewServiceForUserData(ud, nil, nil)
	port := 0
	gw.AttachRuntime(gwstore.RuntimeDeps{Root: filepath.Join(ud, "gateway"), Port: &port, Lazy: true, Env: map[string]string{}})
	if err := gw.Init(); err != nil {
		t.Fatal(err)
	}
	_, err := gw.UpsertProvider(util.NewObj(
		"name", "DeepSeek",
		"presetId", "deepseek",
		"urls", util.NewObj("chat", "https://api.deepseek.com/v1"),
		"newKeys", []any{util.NewObj("value", "sk-testkey-123456789")},
		"models", []any{
			util.NewObj("id", "deepseek-v4.1-flash", "label", "deepseek-v4.1-flash"),
			util.NewObj("id", "deepseek-disabled", "label", "Disabled Model", "enabled", false),
		},
	))
	if err != nil {
		t.Fatal(err)
	}
	// 清空 models[0] 上 upsertProvider 可能写入的默认值模拟老配置文件：直接传无 enabled 的 env/模型测试
	provs := gw.Store.Providers()
	if len(provs) == 1 {
		if rawObj, ok := provs[0].(*util.Obj); ok && rawObj != nil {
			p0 := rawObj.Clone()
			p0.Delete("enabled")
			if ms, ok := p0.Get("models").([]any); ok && len(ms) >= 1 {
				if mo, ok2 := ms[0].(*util.Obj); ok2 && mo != nil {
					m0 := mo.Clone()
					m0.Delete("enabled")
					ms[0] = m0
					p0.Set("models", ms)
				}
			}
			gw.Store.UpsertProvider(p0)
			_ = gw.Store.Save()
		}
	}

	reg := &fakeMainchatRegistry{
		state: cr.SessionState{Phase: cr.PhaseRunning, Backend: "api"},
	}
	projs := projects.New(projects.Deps{File: filepath.Join(ud, "projects.json")})
	src := newMobilecpSessionSource(store, reg, nil)
	src.SetWorkspace(projs, nil)
	src.SetModelsAndQuota(gw, nil, nil)

	var events []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		events = append(events, ev)
	}
	broker := askuser.New(askuser.Options{
		Changed: src.syncAskQuestions,
	})
	src.SetAskAndWorkspaceGuard(broker, nil, nil)

	// 验证 gwstore 缺省 enabled 字段的可用模型可被列出，且即使会话 running 中也可切换 API 模型
	cat, err := src.ModelCatalog(context.Background(), mobilecp.SessionModelCatalogReq{SessionID: "c:c_ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !cat.State.CanSwitchModel || len(cat.Models) != 1 || !strings.HasSuffix(cat.Models[0].ID, "/deepseek-v4.1-flash") {
		t.Fatalf("expected 1 enabled gateway model when enabled is nil, got canSwitch=%v models=%+v", cat.State.CanSwitchModel, cat.Models)
	}
	st, err := src.SetSessionModel(context.Background(), mobilecp.SetSessionModelReq{
		SessionID: "c:c_ask",
		Model:     cat.Models[0].ID,
	})
	if err != nil || st.Model != cat.Models[0].ID {
		t.Fatalf("expected API model switch to succeed even during active turn, err=%v st=%+v", err, st)
	}

	// 2. AskUser 问题卡触发与作答闭环
	ansCh := make(chan askuser.Result, 1)
	go func() {
		res, _ := broker.Ask(context.Background(), "c_ask", []askuser.Question{{
			ID:     "city",
			Prompt: "想查哪个城市的天气？",
			Header: "地点",
			Options: []askuser.Option{
				{ID: "a", Label: "北京"},
				{ID: "b", Label: "上海"},
			},
		}})
		ansCh <- res
	}()

	// 等待问题挂起
	var qID string
	for i := 0; i < 100; i++ {
		if qs := broker.Pending(); len(qs) == 1 {
			qID = qs[0].ID
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if qID == "" {
		t.Fatal("timed out waiting for askBroker question")
	}
	hist, err := src.History(context.Background(), "c:c_ask")
	if err != nil {
		t.Fatal(err)
	}
	if hist.Session.Status != mobilecp.StatusWaitingApproval || len(hist.Questions) != 1 || hist.Questions[0].ID != qID {
		t.Fatalf("expected waitingApproval and 1 question in history, got status=%q qs=%+v", hist.Session.Status, hist.Questions)
	}
	if err := src.AnswerQuestion(context.Background(), mobilecp.AnswerQuestionReq{
		SessionID:  "c:c_ask",
		QuestionID: qID,
		Action:     "answer",
		Answers:    []mobilecp.QuestionAnswerPick{{QuestionID: "city", Selected: []string{"b"}}},
		Details:    "顺带看明天的",
	}); err != nil {
		t.Fatal(err)
	}
	gotRes := <-ansCh
	if gotRes.Action != askuser.ActionAnswer || len(gotRes.Answers) != 1 || gotRes.Answers[0].Selected[0] != "b" {
		t.Fatalf("unexpected Ask result: %+v", gotRes)
	}
	sawQuestion, sawResolved := false, false
	for _, ev := range events {
		if ev.Type == mobilecp.EventQuestion && ev.Question.ID == qID {
			sawQuestion = true
		}
		if ev.Type == mobilecp.EventQuestionDone && ev.Question.ID == qID {
			sawResolved = true
		}
	}
	if !sawQuestion || !sawResolved {
		t.Fatalf("expected session.question & resolved events, got=%+v", events)
	}

	// 3. 工作区目录浏览（过滤隐藏与受保护目录）与选中项目
	wsRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(wsRoot, "repo-alpha", ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(wsRoot, ".ssh"), 0o755)
	_ = os.MkdirAll(filepath.Join(wsRoot, ".hidden-dir"), 0o755)

	dirs, err := src.ListWorkspaceDirs(context.Background(), wsRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs.Entries) != 1 || dirs.Entries[0].Name != "repo-alpha" || !dirs.Entries[0].IsGit {
		t.Fatalf("expected only repo-alpha git dir, got %+v", dirs.Entries)
	}
	if _, err := src.ListWorkspaceDirs(context.Background(), filepath.Join(wsRoot, ".ssh")); err == nil {
		t.Fatal("expected protected .ssh path to be rejected")
	}
	picked, err := src.PickWorkspaceDir(context.Background(), filepath.Join(wsRoot, "repo-alpha"), "")
	if err != nil || picked.Name != "repo-alpha" {
		t.Fatalf("PickWorkspaceDir err=%v picked=%+v", err, picked)
	}
	if _, err := src.SetSessionProject(context.Background(), "c:c_ask", picked.ID); err != nil {
		t.Fatal(err)
	}
}

func TestReduceTraceItemsMergesStartDoneAndSettlesHistory(t *testing.T) {
	raw := json.RawMessage(`{
		"id": "m_trace",
		"role": "assistant",
		"content": "完成审查",
		"timestamp": 1000,
		"durationMs": 5000,
		"trace": [
			{"type":"thinking","text":"先读文件","at":100},
			{"type":"thinking","text":"再跑测试","at":120},
			{"type":"thinking","text":"子代理思考","parentId":"sub1","at":130},
			{"type":"agent-text","agent":"reviewer","text":"内部文本"},
			{"type":"tool","id":"call_1","name":"workspace_run","detail":"go test","status":"start","at":200},
			{"type":"tool","id":"call_1","name":"workspace_run","detail":"go test","status":"done","output":"ok","endedAt":450},
			{"type":"tool","id":"call_2","name":"delegate_followup","detail":"check","status":"start","at":500},
			{"type":"tool","id":"call_2","name":"delegate_followup","detail":"check","status":"error","output":"denied","endedAt":600},
			{"type":"tool","id":"call_3","name":"plan_update","detail":"step 1","status":"start","at":700}
		]
	}`)
	msg := convStoredMessage("cid1", 0, raw)
	if len(msg.Trace) != 4 {
		t.Fatalf("expected 4 reduced items (1 merged thinking + 3 tools), got %d: %+v", len(msg.Trace), msg.Trace)
	}
	if msg.Trace[0].Kind != "thinking" || !strings.Contains(msg.Trace[0].Detail, "先读文件") || !strings.Contains(msg.Trace[0].Detail, "再跑测试") {
		t.Fatalf("expected merged thinking, got %+v", msg.Trace[0])
	}
	if msg.Trace[1].Status != "done" || msg.Trace[1].DurationMs != 250 || msg.Trace[1].Output != "ok" {
		t.Fatalf("expected merged workspace_run done 250ms, got %+v", msg.Trace[1])
	}
	if msg.Trace[2].Status != "error" || msg.Trace[2].DurationMs != 100 {
		t.Fatalf("expected merged delegate_followup error 100ms, got %+v", msg.Trace[2])
	}
	if msg.Trace[3].Status != "done" {
		t.Fatalf("expected unsettled start in finished turn to settle as done, got %+v", msg.Trace[3])
	}
}

func TestMobilecpSessionSourceBoardSwarmAndTasks(t *testing.T) {
	dir := t.TempDir()
	store := convstore.New(dir)
	repoDir := filepath.Join(dir, "secret-abs-parent", "app-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projs := projects.New(projects.Deps{File: filepath.Join(dir, "projects.json")})
	pv, err := projs.Create("AppRepo", repoDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(json.RawMessage(`{"id":"c1","name":"主开发","backend":"nomi","projectId":"`+pv.ID+`","updatedAt":100}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(json.RawMessage(`{"id":"c2","name":"专职QA","backend":"nomi","projectId":"`+pv.ID+`","updatedAt":90}`), nil, nil); err != nil {
		t.Fatal(err)
	}

	swSvc := swarm.New(swarm.Deps{
		Root:          filepath.Join(dir, "swarm"),
		InstalledCLIs: func() []string { return []string{"claude"} },
		ListConversations: func() []swarm.PeerConversation {
			return []swarm.PeerConversation{
				{ConversationID: "c1", Title: "主开发", ProjectID: pv.ID},
				{ConversationID: "c2", Title: "专职QA", ProjectID: pv.ID},
			}
		},
	})
	flSvc := fleet.New(fleet.Deps{
		Now: time.Now,
		Tabs: func() []fleet.Tab {
			return []fleet.Tab{{
				ID:         "tab-1",
				Title:      "worker",
				Backend:    "claude",
				Cwd:        repoDir,
				Status:     "running",
				HasSession: true,
				UpdatedAt:  time.Now().UnixMilli(),
			}}
		},
	})
	t.Cleanup(flSvc.Close)

	taskSvc := tasks.NewService(tasks.ServiceDeps{Root: filepath.Join(dir, "tasks")})
	taskSvc.RegisterExecutor("nomi", tasks.NewNomiExecutor(tasks.NomiDeps{}))
	taskSvc.Start()
	t.Cleanup(taskSvc.Stop)

	src := newMobilecpSessionSource(store, nil, nil)
	src.SetWorkspace(projs, nil)
	src.SetBoardServices(taskSvc)
	src.swarmOverride = func() *swarm.Service { return swSvc }
	src.fleetOverride = func() *fleet.Service { return flSvc }

	ctx := context.Background()

	// 1) Fleet 脱敏 Cwd，仅暴露 folder 基名
	fb, err := src.FleetState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(fb.Agents) != 1 || fb.Agents[0].Folder != "app-repo" || fb.Agents[0].SessionID != "t:tab-1" {
		t.Fatalf("unexpected sanitized fleet agent: %+v", fb.Agents)
	}
	fb2, err := src.FleetControl(ctx, mobilecp.FleetControlReq{Action: "setPolicy", Mode: "saver"})
	if err != nil || fb2.Policy.Mode != "saver" {
		t.Fatalf("fleet setPolicy failed: err=%v view=%+v", err, fb2)
	}

	// 2) 可被蜂群与 sessions.send 激活蜂群
	qaPrompt := "负责全链路端到端集成验收，执行回归并汇报缺陷。"
	setOut, err := src.SwarmSetJoinable(ctx, "c:c2", true, &qaPrompt)
	if err != nil {
		t.Fatal(err)
	}
	if setOut.RolePrompt != qaPrompt {
		t.Fatalf("expected rolePrompt %q, got %q", qaPrompt, setOut.RolePrompt)
	}
	// 未在桌面端开启蜂群时，移动端不得静默启动新蜂群
	if err := src.ActivateSwarmForSend(ctx, "c:c1", "请检查支付并发", []string{"c:c2"}); err == nil {
		t.Fatal("expected FORBIDDEN when activating inactive swarm from mobile")
	}
	// 桌面端先开启蜂群后，移动端发送指令允许挂载已授权同伴
	if _, err := swSvc.Start(swarm.StartInput{ConversationID: "c1", ProjectID: pv.ID, Goal: "请检查支付并发"}); err != nil {
		t.Fatal(err)
	}
	if err := src.ActivateSwarmForSend(ctx, "c:c1", "请检查支付并发", []string{"c:c2"}); err != nil {
		t.Fatal(err)
	}
	ss, err := src.SwarmSession(ctx, "c:c1")
	if err != nil || ss.Swarm == nil || len(ss.Swarm.LinkedPeers) != 1 || ss.Swarm.LinkedPeers[0].SessionID != "c:c2" {
		t.Fatalf("unexpected SwarmSession after ActivateSwarmForSend: err=%v view=%+v", err, ss)
	}
	list, err := src.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var c1Found, c2Found bool
	for _, s := range list {
		if s.ID == "c:c1" && s.SwarmActive {
			c1Found = true
		}
		if s.ID == "c:c2" && s.Joinable {
			c2Found = true
		}
	}
	if !c1Found || !c2Found {
		t.Fatalf("expected SwarmActive on c1 and Joinable on c2 in sessions.List: %+v", list)
	}

	// 3) 持续任务创建、列表与命令
	created, err := src.TasksCreate(ctx, mobilecp.TaskCreateReq{
		Title:        "每日巡检",
		Goal:         "检查单元测试状态",
		ProjectID:    pv.ID,
		EveryMinutes: 60,
	})
	if err != nil || created.ProjectID != pv.ID || created.EveryMinutes != 60 {
		t.Fatalf("TasksCreate failed: err=%v task=%+v", err, created)
	}
	tl, err := src.TasksList(ctx)
	if err != nil || len(tl.Tasks) != 1 {
		t.Fatalf("TasksList unexpected: err=%v list=%+v", err, tl)
	}
	cmdRes, err := src.TasksCommand(ctx, mobilecp.TaskCommandReq{ID: created.ID, Action: "pause"})
	if err != nil || !cmdRes.OK {
		t.Fatalf("TasksCommand pause failed: err=%v res=%+v", err, cmdRes)
	}
}

func TestMobilecpSessionContextStatsCompactionAndFallback(t *testing.T) {
	dir := t.TempDir()
	store := convstore.New(dir)
	src := newMobilecpSessionSource(store, nil, nil)
	ctx := context.Background()

	// 1) 带真实 usage.contextTokens + cacheReadTokens + 压缩边界的对话
	if _, err := store.Put(
		json.RawMessage(`{"id":"c_real","name":"RealCtx","backend":"claude","modelOverride":"claude-sonnet-4","updatedAt":1000}`),
		[]json.RawMessage{
			json.RawMessage(`{"id":"m1","role":"user","content":"早期很长很长的历史消息，应该在压缩后被忽略"}`),
			json.RawMessage(`{"id":"m2","role":"user","origin":"compaction","content":"This session is being continued from a previous conversation: summary here"}`),
			json.RawMessage(`{"id":"m3","role":"assistant","content":"好的，我们继续","usage":{"contextTokens":48000,"contextWindow":200000,"inputTokens":1000,"cacheReadTokens":9000,"model":"claude-sonnet-4"}}`),
		},
		nil,
	); err != nil {
		t.Fatal(err)
	}

	realCtx, err := src.SessionContext(ctx, "c:c_real")
	if err != nil {
		t.Fatalf("SessionContext real failed: %v", err)
	}
	if !realCtx.Available || !realCtx.Compacted || realCtx.Basis != "actual" || realCtx.WindowSource != "reported" {
		t.Fatalf("unexpected real context metadata: %+v", realCtx)
	}
	if realCtx.UsedTokens != 48_000 || realCtx.WindowTokens != 200_000 || realCtx.Percent != 24 || realCtx.MessageCount != 2 {
		t.Fatalf("unexpected real context counts: %+v", realCtx)
	}
	if realCtx.CacheHitPct == nil || *realCtx.CacheHitPct != 90 {
		t.Fatalf("expected 90%% cache hit, got %+v", realCtx.CacheHitPct)
	}

	// 2) 无 usage 时估算回退
	if _, err := store.Put(
		json.RawMessage(`{"id":"c_est","name":"EstCtx","backend":"api","modelOverride":"gpt-4o","updatedAt":1000}`),
		[]json.RawMessage{
			json.RawMessage(`{"id":"e1","role":"user","content":"请帮我看看登录逻辑"}`),
			json.RawMessage(`{"id":"e2","role":"assistant","content":"好的，我先排查相关代码。","trace":[{"type":"thinking","text":"先找 auth 模块"}]}`),
		},
		nil,
	); err != nil {
		t.Fatal(err)
	}

	estCtx, err := src.SessionContext(ctx, "c:c_est")
	if err != nil {
		t.Fatalf("SessionContext estimate failed: %v", err)
	}
	if !estCtx.Available || estCtx.Basis != "estimate" || estCtx.WindowTokens != 128_000 || estCtx.WindowSource != "table" || estCtx.UsedTokens <= 0 {
		t.Fatalf("unexpected estimate context: %+v", estCtx)
	}
	if len(estCtx.Categories) == 0 {
		t.Fatalf("expected non-empty estimated categories")
	}

	// 3) 不存在的会话返回 ErrSessionNotFound
	if _, err := src.SessionContext(ctx, "c:missing"); !errors.Is(err, mobilecp.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
}

type blockingMainchatRegistry struct {
	fakeMainchatRegistry
	mu           sync.Mutex
	onStateEnter func()
}

func (b *blockingMainchatRegistry) State(id string) (cr.SessionState, error) {
	if b.onStateEnter != nil {
		b.onStateEnter()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state, b.err
}

func TestMobilecpSessionSourceEmitConvSnapshotSerialized(t *testing.T) {
	store := convstore.New(t.TempDir())
	if _, err := store.Put(json.RawMessage(`{"id":"c_ser","name":"Ser","backend":"api","updatedAt":100}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	inState := make(chan struct{}, 1)
	releaseState := make(chan struct{})
	var firstCall sync.Once
	reg := &blockingMainchatRegistry{
		fakeMainchatRegistry: fakeMainchatRegistry{
			state: cr.SessionState{Phase: cr.PhaseRunning, Backend: "api", Partial: "thinking..."},
		},
	}
	src := newMobilecpSessionSource(store, reg, nil)
	// 初始化 seenInit，让后续写入的消息不被当作首次历史跳过
	if _, err := src.History(context.Background(), "c:c_ser"); err != nil {
		t.Fatal(err)
	}
	reg.onStateEnter = func() {
		firstCall.Do(func() {
			inState <- struct{}{}
			<-releaseState
		})
	}

	var mu sync.Mutex
	var events []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		src.emitConvSnapshot("c:c_ser")
	}()
	<-inState

	// 在第一个快照卡在 runtimeState 时，状态已完成且落盘，并触发第二次 emitConvSnapshot
	if err := store.Append(convstore.AppendInput{
		ID:       "c_ser",
		Messages: []json.RawMessage{json.RawMessage(`{"id":"m_done","role":"assistant","content":"all done","timestamp":200}`)},
	}); err != nil {
		t.Fatal(err)
	}
	reg.mu.Lock()
	reg.state = cr.SessionState{Phase: cr.PhaseCompleted, Backend: "api"}
	reg.mu.Unlock()

	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		src.emitConvSnapshot("c:c_ser")
	}()
	close(releaseState)
	<-done1
	<-done2

	mu.Lock()
	defer mu.Unlock()
	var lastUpdate mobilecp.SessionSummary
	hasFinalMsg := false
	for _, ev := range events {
		if ev.Type == mobilecp.EventMessage && ev.Message.ID == "m_done" && !ev.Message.Partial {
			hasFinalMsg = true
		}
		if ev.Type == mobilecp.EventUpdate {
			lastUpdate = ev.Summary
		}
	}
	if !hasFinalMsg {
		t.Fatalf("expected final message m_done in events: %+v", events)
	}
	if lastUpdate.Status != mobilecp.StatusIdle {
		t.Fatalf("expected final summary status idle, got %q (events=%+v)", lastUpdate.Status, events)
	}
}

func TestMobilecpSessionSourceSubscribeSnapshotDoesNotPolluteSeen(t *testing.T) {
	store := convstore.New(t.TempDir())
	if _, err := store.Put(json.RawMessage(`{"id":"c_sub","name":"Sub","backend":"api","updatedAt":100}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	reg := &fakeMainchatRegistry{
		state: cr.SessionState{Phase: cr.PhaseRunning, Backend: "api", Partial: "half"},
	}
	src := newMobilecpSessionSource(store, reg, nil)
	var events []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		events = append(events, ev)
	}

	// 1) history 初始化
	if _, err := src.History(context.Background(), "c:c_sub"); err != nil {
		t.Fatal(err)
	}
	// 2) history → subscribe 窗口期落盘了最终消息
	if err := store.Append(convstore.AppendInput{
		ID:       "c_sub",
		Messages: []json.RawMessage{json.RawMessage(`{"id":"m_win","role":"assistant","content":"final answer","timestamp":102}`)},
	}); err != nil {
		t.Fatal(err)
	}
	reg.state = cr.SessionState{Phase: cr.PhaseCompleted, Backend: "api"}

	// 3) subscribe 调 SubscribeSnapshot，不能把 m_win 提前标记进 seen
	snap, err := src.SubscribeSnapshot(context.Background(), "c:c_sub")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Session.Status != mobilecp.StatusIdle {
		t.Fatalf("expected idle snapshot, got %q", snap.Session.Status)
	}

	// 4) 随后 runtimeChanged 触发 emitConvSnapshot，必须发出 m_win 且先于 session.update(idle)
	src.emitConvSnapshot("c:c_sub")
	msgIdx, idleIdx := -1, -1
	for i, ev := range events {
		if ev.Type == mobilecp.EventMessage && ev.Message.ID == "m_win" && !ev.Message.Partial {
			msgIdx = i
		}
		if ev.Type == mobilecp.EventUpdate && ev.Summary.Status == mobilecp.StatusIdle {
			idleIdx = i
		}
	}
	if msgIdx < 0 || idleIdx < 0 || msgIdx > idleIdx {
		t.Fatalf("expected final message before idle update, got msgIdx=%d idleIdx=%d events=%+v", msgIdx, idleIdx, events)
	}
}

func TestMobilecpSessionSourceUnmanagedNomiStreamAndPersistence(t *testing.T) {
	store := convstore.New(t.TempDir())
	if _, err := store.Put(json.RawMessage(`{"id":"c_nomi","name":"Nomi Chat","backend":"nomi","updatedAt":100}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	r := contract.NewRouter()
	convListeners := &shellhandlers.ConversationListeners{}
	shellhandlers.InstallConversationsWith(r, store, convListeners)

	frames := make(chan contract.ServerFrame, 16)
	csess := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) {
		frames <- f
	})
	defer csess.Close()
	callAppend := func(id, msgJSON string) {
		csess.Handle([]byte(`{"t":"req","id":"` + id + `","kind":"call","name":"conversations.append","input":{"id":"c_nomi","messages":[` + msgJSON + `]}}`))
		f := <-frames
		if f.T != "res" {
			t.Fatalf("conversations.append %s failed: %+v", id, f)
		}
	}

	reg := &blockingMainchatRegistry{
		fakeMainchatRegistry: fakeMainchatRegistry{
			err: convstore.ErrNotFound,
		},
	}
	src := newMobilecpSessionSource(store, reg, nil)
	defer src.AddConversationListeners(convListeners)()

	var mu sync.Mutex
	var events []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	// 1) 初始化 seenInit
	if _, err := src.History(context.Background(), "c:c_nomi"); err != nil {
		t.Fatal(err)
	}

	// 2) PC 端通过契约 conversations.append 写入用户消息 -> ConversationListeners 自动通知
	callAppend("req-u1", `{"id":"u1","role":"user","content":"你好 Nomi","timestamp":101}`)

	// 3) 开启非托管流式生成：start -> reasoning -> tool -> delta
	src.HandleUnmanagedStream(airouter.StreamEvent{
		ConversationID: "c_nomi",
		ReqID:          "req1",
		Kind:           "start",
	})
	toolName := "search"
	toolID := "t1"
	toolArgs := `{"q":"weather"}`
	toolOut := "sunny"
	src.HandleUnmanagedStream(airouter.StreamEvent{
		ConversationID: "c_nomi",
		ReqID:          "req1",
		Kind:           "chunk",
		Chunk:          llm.ChatChunk{Type: "reasoning", Content: "先查询一下", Phase: "start"},
	})
	src.HandleUnmanagedStream(airouter.StreamEvent{
		ConversationID: "c_nomi",
		ReqID:          "req1",
		Kind:           "chunk",
		Chunk:          llm.ChatChunk{Type: "tool_call.delta", Index: 0, ID: &toolID, Name: &toolName, ArgumentsJSON: &toolArgs},
	})
	src.HandleUnmanagedStream(airouter.StreamEvent{
		ConversationID: "c_nomi",
		ReqID:          "req1",
		Kind:           "chunk",
		Chunk:          llm.ChatChunk{Type: "tool_call.result", ID: &toolID, Name: &toolName, Output: &toolOut},
	})
	src.HandleUnmanagedStream(airouter.StreamEvent{
		ConversationID: "c_nomi",
		ReqID:          "req1",
		Kind:           "chunk",
		Chunk:          llm.ChatChunk{Type: "delta", Content: "今天晴天"},
	})

	// 等待防抖刷新出 running 与 partial
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		sawRunning, sawPartial := false, false
		for _, ev := range events {
			if ev.Type == mobilecp.EventUpdate && ev.Summary.Status == mobilecp.StatusRunning {
				sawRunning = true
			}
			if ev.Type == mobilecp.EventMessage && ev.Message.Partial && ev.Message.Text == "今天晴天" {
				sawPartial = true
			}
		}
		mu.Unlock()
		if sawRunning && sawPartial {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 流式期间 List / History / SubscribeSnapshot 均应体现 running 和 partial
	list, err := src.List(context.Background())
	if err != nil || len(list) != 1 || list[0].Status != mobilecp.StatusRunning {
		t.Fatalf("List during unmanaged stream = %+v, err=%v", list, err)
	}
	hist, err := src.History(context.Background(), "c:c_nomi")
	if err != nil || hist.Session.Status != mobilecp.StatusRunning || len(hist.Events) < 2 || !hist.Events[len(hist.Events)-1].Partial {
		t.Fatalf("History during unmanaged stream = %+v, err=%v", hist, err)
	}
	snap, err := src.SubscribeSnapshot(context.Background(), "c:c_nomi")
	if err != nil || snap.Session.Status != mobilecp.StatusRunning {
		t.Fatalf("SubscribeSnapshot during unmanaged stream = %+v, err=%v", snap, err)
	}

	// 4) 流式结束并通过契约 conversations.append 落盘最终助手消息
	src.HandleUnmanagedStream(airouter.StreamEvent{
		ConversationID: "c_nomi",
		ReqID:          "req1",
		Kind:           "done",
	})
	callAppend("req-a1", `{"id":"a1","role":"assistant","content":"今天晴天，适合出门。","timestamp":105}`)

	deadline = time.Now().Add(2 * time.Second)
	var sawUser, sawPartial, sawFinal, sawRunning, sawIdle bool
	for time.Now().Before(deadline) {
		mu.Lock()
		sawUser, sawPartial, sawFinal, sawRunning, sawIdle = false, false, false, false, false
		for _, ev := range events {
			if ev.Type == mobilecp.EventUpdate && ev.Summary.Status == mobilecp.StatusRunning {
				sawRunning = true
			}
			if ev.Type == mobilecp.EventUpdate && ev.Summary.Status == mobilecp.StatusIdle {
				sawIdle = true
			}
			if ev.Type == mobilecp.EventMessage {
				if ev.Message.ID == "u1" {
					sawUser = true
				}
				if ev.Message.Partial && ev.Message.ID == "partial-c_nomi" {
					sawPartial = true
				}
				if ev.Message.ID == "a1" && !ev.Message.Partial {
					sawFinal = true
				}
			}
		}
		mu.Unlock()
		if sawUser && sawPartial && sawFinal && sawRunning && sawIdle {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !sawUser || !sawPartial || !sawFinal || !sawRunning || !sawIdle {
		mu.Lock()
		t.Fatalf("missing expected unmanaged events (user=%v partial=%v final=%v running=%v idle=%v), events=%+v",
			sawUser, sawPartial, sawFinal, sawRunning, sawIdle, events)
		mu.Unlock()
	}

	// 5) 测试非托管会话 Cancel 调用 aborter
	abortedID := ""
	src.SetUnmanagedChatAborter(func(id string) { abortedID = id })
	if err := src.Cancel(context.Background(), "c:c_nomi"); err != nil || abortedID != "c_nomi" {
		t.Fatalf("Cancel unmanaged = err:%v abortedID:%q", err, abortedID)
	}
}

func TestMobilecpSessionSourceLastMessagePreviewAndCache(t *testing.T) {
	store := convstore.New(t.TempDir())
	// 1. 插入包含 Markdown 与多行空白的历史对话
	msg2Raw, _ := json.Marshal(map[string]any{
		"id":        "m2",
		"role":      "assistant",
		"content":   "# 结论\n\n> **核心问题**已修复\n\n```go\nfmt.Println(1)\n```",
		"timestamp": 100,
	})
	_, err := store.Put(
		json.RawMessage(`{"id":"c_prev","name":"Markdown 对话","backend":"nomi","updatedAt":100}`),
		[]json.RawMessage{
			json.RawMessage(`{"id":"m1","role":"user","content":"帮我看看代码","timestamp":99}`),
			msg2Raw,
		},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	reg := &fakeMainchatRegistry{err: convstore.ErrNotFound}
	src := newMobilecpSessionSource(store, reg, nil)

	list, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 session, got %+v", list)
	}
	wantPreview := "结论 核心问题已修复 fmt.Println(1)"
	if list[0].LastMessage != wantPreview || list[0].LastMessageRole != "assistant" {
		t.Fatalf("List lastMessage = (%q, %q), want (%q, assistant)",
			list[0].LastMessage, list[0].LastMessageRole, wantPreview)
	}

	// 2. 更新对话并新增用户消息 -> updatedAt + count 变化应失效缓存并反映最新一句话
	var events []mobilecp.SourceEvent
	src.onEvent = func(_ string, ev mobilecp.SourceEvent) {
		events = append(events, ev)
	}
	if _, err := src.History(context.Background(), "c:c_prev"); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(convstore.AppendInput{
		ID:       "c_prev",
		Meta:     json.RawMessage(`{"id":"c_prev","name":"Markdown 对话","backend":"nomi","updatedAt":200}`),
		Messages: []json.RawMessage{json.RawMessage(`{"id":"m3","role":"user","content":"再帮忙跑一下测试","timestamp":200}`)},
	}); err != nil {
		t.Fatal(err)
	}
	src.emitConvSnapshot("c:c_prev")

	list2, err := src.List(context.Background())
	if err != nil || len(list2) != 1 {
		t.Fatal(err)
	}
	if list2[0].LastMessage != "再帮忙跑一下测试" || list2[0].LastMessageRole != "user" {
		t.Fatalf("after append List lastMessage = (%q, %q)", list2[0].LastMessage, list2[0].LastMessageRole)
	}
	var gotSummaryUpdate bool
	for _, ev := range events {
		if ev.Type == mobilecp.EventUpdate && ev.Summary.LastMessage == "再帮忙跑一下测试" && ev.Summary.LastMessageRole == "user" {
			gotSummaryUpdate = true
		}
	}
	if !gotSummaryUpdate {
		t.Fatalf("expected EventUpdate with lastMessage, got %+v", events)
	}

	// 3. 流式输出期间，List 优先展示 partial 文本
	src.HandleUnmanagedStream(airouter.StreamEvent{ConversationID: "c_prev", ReqID: "r1", Kind: "start"})
	src.HandleUnmanagedStream(airouter.StreamEvent{
		ConversationID: "c_prev",
		ReqID:          "r1",
		Kind:           "chunk",
		Chunk:          llm.ChatChunk{Type: "delta", Content: "正在运行单元测试…"},
	})
	list3, err := src.List(context.Background())
	if err != nil || len(list3) != 1 {
		t.Fatal(err)
	}
	if list3[0].Status != mobilecp.StatusRunning || list3[0].LastMessage != "正在运行单元测试…" || list3[0].LastMessageRole != "assistant" {
		t.Fatalf("streaming List = %+v", list3[0])
	}
}
