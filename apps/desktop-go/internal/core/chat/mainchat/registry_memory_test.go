//go:build !windows

package mainchat

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

func TestForceAbortForMemoryKillsProcessAndReleasesHooks(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	s := convstore.New(t.TempDir())
	if _, err := s.Put(json.RawMessage(`{"id":"mem-conv","backend":"nomi"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdoptManaged("mem-conv"); err != nil {
		t.Fatal(err)
	}
	var notified atomic.Int32
	r := New(s, func(id string) {
		if id == "mem-conv" {
			notified.Add(1)
		}
	})
	defer r.Close()
	a, err := r.get("mem-conv")
	if err != nil {
		t.Fatal(err)
	}
	var released atomic.Int32
	r.RegisterOwned("codex", func(string) (cr.Target, error) { return cr.Target{}, nil }, func(id string) {
		if id == "mem-conv" {
			released.Add(1)
		}
	})

	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	const reason = "memory limit exceeded: test"
	if !r.ForceAbortForMemory("mem-conv", []int{cmd.Process.Pid}, reason) {
		t.Fatal("ForceAbortForMemory returned false")
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("process was not killed by ForceAbortForMemory")
	}
	if a.ctx.Err() == nil {
		t.Fatal("actor context should be canceled")
	}
	if got := released.Load(); got != 1 {
		t.Fatalf("released = %d, want 1", got)
	}
	if got := notified.Load(); got == 0 {
		t.Fatal("expected notify callback to run")
	}
	if st := a.session.State(); strings.Contains(strings.ToLower(string(st.Phase)), "running") {
		t.Fatalf("session must not remain running after ForceAbortForMemory: %+v", st)
	}
}

func TestMemoryAbortAllowsSubsequentTurn(t *testing.T) {
	const id = "conv-review"
	r, _ := newHandoffRegistry(t, id)
	send := func(msg string) error {
		st, e := r.State(id)
		if e != nil {
			return e
		}
		_, e = r.Send(context.Background(), id, cr.Request{MessageID: msg, TurnID: "t" + msg, Text: msg}, st.Generation)
		return e
	}
	if err := send("first"); err != nil {
		t.Fatal(err)
	}
	if !r.ForceAbortForMemory(id, nil, "test limit") {
		t.Fatal("abort failed")
	}
	if err := r.Resolve(id, "abandon", true, nil); err != nil {
		t.Fatal("resolve", err)
	}
	if err := send("second"); err != nil {
		t.Error("new turn after user recovery", err)
	}
}

type memSteerRuntime struct {
	mu      sync.Mutex
	steered []string
	starts  []string
	emit    func(cr.Event) error
	token   cr.AttemptToken
}

func (rt *memSteerRuntime) Capabilities() cr.Capabilities {
	return cr.Capabilities{PermissionModes: []string{"ask"}, Budget: 4096, Steer: true}
}
func (rt *memSteerRuntime) Recover(context.Context, cr.RecoveryRequest) cr.RecoveryResult {
	return cr.RecoveryResult{Kind: cr.RecoveryNew, NativeSessionID: "native_mem"}
}
func (rt *memSteerRuntime) Start(_ context.Context, q cr.RuntimeRequest, emit func(cr.Event) error) cr.SubmitResult {
	rt.mu.Lock()
	rt.starts = append(rt.starts, q.Payload())
	rt.emit = emit
	rt.token = q.Token
	rt.mu.Unlock()
	if emit != nil {
		_ = emit(cr.Event{Token: q.Token, NativeSessionID: q.NativeSessionID, Kind: cr.EventStream, Text: "partial before abort"})
	}
	return cr.SubmitResult{Kind: cr.SubmitAccepted}
}
func (rt *memSteerRuntime) Cancel(context.Context, cr.AttemptToken) cr.CancelResult {
	return cr.CancelResult{Kind: cr.CancelStopped, Work: cr.Activity{Known: true}}
}
func (rt *memSteerRuntime) Approve(context.Context, cr.ApprovalDecision) error { return nil }
func (rt *memSteerRuntime) Steer(_ context.Context, _ cr.AttemptToken, text string) (bool, error) {
	rt.mu.Lock()
	rt.steered = append(rt.steered, text)
	rt.mu.Unlock()
	return true, nil
}
func (rt *memSteerRuntime) SteerWithOptions(ctx context.Context, tok cr.AttemptToken, text string, _ cr.SteerOptions) (bool, error) {
	return rt.Steer(ctx, tok, text)
}

func newMemRegistry(t *testing.T, id string, rt *memSteerRuntime) (*Registry, *convstore.Store) {
	t.Helper()
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	s := convstore.New(t.TempDir())
	if _, err := s.Put(json.RawMessage(`{"id":"`+id+`","backend":"nomi","name":"Mem Test"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	r := New(s, nil)
	t.Cleanup(r.Close)
	r.Register("codex", func(string) (cr.Target, error) {
		return cr.Target{
			Runtime:  rt,
			Identity: cr.NativeIdentity{DriverID: "codex", Transport: "fake", DriverVersion: "1", ResumeProtocol: "none", Executable: "codex", Source: "local", ConfigDir: "/tmp/cfg", Cwd: "/tmp/ws", ConfigGen: 1},
			Env:      cr.CompatibilityKey{PermissionMode: "ask"},
		}, nil
	})
	if err := r.Adopt(id, "codex", true); err != nil {
		t.Fatal(err)
	}
	return r, s
}

func TestForceAbortForMemoryPersistsErrorReasonWithoutStoppedRace(t *testing.T) {
	const id = "conv-mem-reason"
	rt := &memSteerRuntime{}
	r, s := newMemRegistry(t, id, rt)
	st, err := r.State(id)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := r.Send(context.Background(), id, cr.Request{MessageID: "u1", TurnID: "t1", Text: "run tests"}, st.Generation)
	if err != nil {
		t.Fatal(err)
	}
	const reason = "已中止「codex」：子进程树内存占用达到 9.0 GB（上限 8.0 GB）"
	ok, snap := r.ForceAbortForMemoryWithSnapshot(id, nil, reason)
	if !ok || !snap.WasActive || snap.EntryID == "" || snap.Backend != "codex" {
		t.Fatalf("unexpected abort result: ok=%v snap=%+v", ok, snap)
	}
	// Late EventFailed after SIGKILL must be fenced out and not overwrite error or duplicate message.
	rt.mu.Lock()
	emit := rt.emit
	rt.mu.Unlock()
	if emit != nil {
		_ = emit(cr.Event{Token: tok, NativeSessionID: "native_mem", Kind: cr.EventFailed, Detail: "signal: killed"})
	}
	msgs := projected(t, s, id)
	var asst map[string]any
	for _, m := range msgs {
		if m["id"] == snap.EntryID {
			asst = m
		}
	}
	if asst == nil {
		t.Fatalf("expected persisted assistant entry %s in %+v", snap.EntryID, msgs)
	}
	if asst["error"] != reason {
		t.Fatalf("expected error=%q, got %+v", reason, asst["error"])
	}
	if stopped, _ := asst["stopped"].(bool); stopped {
		t.Fatalf("memory abort entry must not set stopped=true: %+v", asst)
	}
	if asst["content"] != "partial before abort" {
		t.Fatalf("expected partial text retained, got %+v", asst["content"])
	}
	afterSt, err := r.State(id)
	if err != nil {
		t.Fatal(err)
	}
	if afterSt.Phase != cr.PhaseUncertain || afterSt.Detail != reason {
		t.Fatalf("expected uncertain state with exact abort reason, got %+v", afterSt)
	}
}

func TestScheduleMemoryContinueAutoResumesAndRespectsLimit(t *testing.T) {
	const id = "conv-mem-continue"
	rt := &memSteerRuntime{}
	r, _ := newMemRegistry(t, id, rt)
	r.memoryContinueDelay = 20 * time.Millisecond
	r.memoryContinuePoll = 10 * time.Millisecond
	r.memoryContinueWait = 200 * time.Millisecond

	startAndAbort := func(msgID string) cr.MemoryAbortSnapshot {
		st, err := r.State(id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Send(context.Background(), id, cr.Request{MessageID: msgID, TurnID: "t_" + msgID, Text: msgID}, st.Generation); err != nil {
			t.Fatal(err)
		}
		_, snap := r.ForceAbortForMemoryWithSnapshot(id, nil, "memory limit hit")
		return snap
	}

	// 1. 第 1 次：保持 PhaseUncertain，自动 abandon + Send 续跑
	snap1 := startAndAbort("u1")
	if !r.ScheduleMemoryContinue(id, snap1, func(a, m int) string { return "auto-1" }, nil) {
		t.Fatal("expected first auto-continue scheduled")
	}
	waitStart := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			rt.mu.Lock()
			n := len(rt.starts)
			rt.mu.Unlock()
			if n >= want {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d starts", want)
	}
	waitStart(2)
	rt.mu.Lock()
	got1 := rt.starts[1]
	rt.mu.Unlock()
	if !strings.Contains(got1, "auto-1") {
		t.Fatalf("expected auto-1 sent, got %q", got1)
	}

	// 2. 第 2 次：模拟前端已提前 abandon 成 PhaseIdle，仍能识别最后一条消息并自动续跑
	_, snap2 := r.ForceAbortForMemoryWithSnapshot(id, nil, "memory limit hit 2")
	stBeforeAbandon, err := r.State(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Resolve(id, "abandon", true, &stBeforeAbandon.Generation); err != nil {
		t.Fatal(err)
	}
	if !r.ScheduleMemoryContinue(id, snap2, func(a, m int) string { return "auto-2" }, nil) {
		t.Fatal("expected second auto-continue scheduled")
	}
	waitStart(3)

	// 3. 第 3 次：达到 15 分钟最多 2 次上限，拒绝自动续跑
	if r.CanAutoContinueMemory(id) {
		t.Fatal("expected CanAutoContinueMemory=false after 2 attempts")
	}
	_, snap3 := r.ForceAbortForMemoryWithSnapshot(id, nil, "memory limit hit 3")
	if r.ScheduleMemoryContinue(id, snap3, func(a, m int) string { return "auto-3" }, nil) {
		t.Fatal("expected third auto-continue rejected by quota")
	}

	// 4. 用户在冷却期手动介入（发了新消息）→ 取消自动续跑
	const id2 = "conv-mem-user-cancel"
	rt2 := &memSteerRuntime{}
	r2, _ := newMemRegistry(t, id2, rt2)
	r2.memoryContinueDelay = 120 * time.Millisecond
	st2, err := r2.State(id2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r2.Send(context.Background(), id2, cr.Request{MessageID: "u1", TurnID: "t1", Text: "u1"}, st2.Generation); err != nil {
		t.Fatal(err)
	}
	_, snapUser := r2.ForceAbortForMemoryWithSnapshot(id2, nil, "memory limit")
	if !r2.ScheduleMemoryContinue(id2, snapUser, func(a, m int) string { return "should-not-send" }, nil) {
		t.Fatal("expected schedule")
	}
	stUser, err := r2.State(id2)
	if err != nil {
		t.Fatal(err)
	}
	if err := r2.Resolve(id2, "abandon", true, &stUser.Generation); err != nil {
		t.Fatal(err)
	}
	st2, err = r2.State(id2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r2.Send(context.Background(), id2, cr.Request{MessageID: "user-manual", TurnID: "tm", Text: "manual"}, st2.Generation); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	rt2.mu.Lock()
	for _, s := range rt2.starts {
		if strings.Contains(s, "should-not-send") {
			rt2.mu.Unlock()
			t.Fatal("auto-continue must abort when user intervened")
		}
	}
	rt2.mu.Unlock()
}

func TestTrimMemoryDescendantsKillsChildSteersAndSetsNotice(t *testing.T) {
	const id = "conv-mem-trim"
	rt := &memSteerRuntime{}
	r, _ := newMemRegistry(t, id, rt)
	r.trimSteerDelay = -1 // no wait in unit test
	st, err := r.State(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Send(context.Background(), id, cr.Request{MessageID: "u1", TurnID: "t1", Text: "go"}, st.Generation); err != nil {
		t.Fatal(err)
	}
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = child.Process.Kill()
		_, _ = child.Process.Wait()
	}()

	if !r.TrimMemoryDescendants(id, []int{child.Process.Pid}, "lower memory please", "trimmed child", "sleep(123):8.6 GB") {
		t.Fatal("TrimMemoryDescendants returned false")
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("child process was not killed")
	}
	afterSt, err := r.State(id)
	if err != nil {
		t.Fatal(err)
	}
	if afterSt.Phase != cr.PhaseRunning {
		t.Fatalf("session must stay running after trim, got %s", afterSt.Phase)
	}
	if afterSt.Notice != nil {
		t.Fatalf("expected trim not to attach floating notice, got %+v", afterSt.Notice)
	}
	var sysEntry *cr.TraceEntry
	for i := range afterSt.Trace {
		if afterSt.Trace[i].Kind == "system" {
			sysEntry = &afterSt.Trace[i]
			break
		}
	}
	if sysEntry == nil || sysEntry.Tool != "memory" || sysEntry.Summary != "trimmed child" || sysEntry.Detail != "sleep(123):8.6 GB" || sysEntry.TextAt == nil {
		t.Fatalf("expected system memory trace entry attached, got %+v", afterSt.Trace)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rt.mu.Lock()
		n := len(rt.steered)
		rt.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.steered) != 1 || rt.steered[0] != "lower memory please" {
		t.Fatalf("expected steer prompt delivered, got %+v", rt.steered)
	}
}
