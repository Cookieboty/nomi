package shellhandlers

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
)

type staleHealFake struct {
	st        cr.SessionState
	firstErr  error
	switchErr error
	sendCalls []uint64
	resolved  bool
	switched  bool
}

func (f *staleHealFake) State(string) (cr.SessionState, error) { return f.st, nil }

func (f *staleHealFake) Resolve(_ string, decision string, _ bool, _ *uint64) error {
	if decision != "abandon" {
		return errors.New("unexpected decision")
	}
	f.resolved = true
	f.st.Generation++
	return nil
}

func (f *staleHealFake) Switch(_ context.Context, _ string, opts mainchat.SwitchOptions) (cr.SwitchOutcome, error) {
	if f.switchErr != nil {
		return cr.SwitchOutcome{}, f.switchErr
	}
	f.switched = true
	f.st.Backend = opts.Backend
	f.st.Generation++
	return cr.SwitchOutcome{}, nil
}

func (f *staleHealFake) Send(_ context.Context, _ string, _ cr.Request, expected uint64) (cr.AttemptToken, error) {
	f.sendCalls = append(f.sendCalls, expected)
	if len(f.sendCalls) == 1 {
		if f.firstErr != nil {
			return cr.AttemptToken{}, f.firstErr
		}
		return cr.AttemptToken{}, cr.ErrStaleBinding
	}
	return cr.AttemptToken{ConversationID: "c", AttemptID: "a"}, nil
}

func TestSendWithStaleHealRebindsOnce(t *testing.T) {
	f := &staleHealFake{st: cr.SessionState{Backend: "claude", Generation: 5}}
	token, err := sendWithStaleHeal(context.Background(), f, "c", cr.Request{Text: "hi"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if token.AttemptID != "a" || !f.switched {
		t.Fatalf("token=%+v switched=%v", token, f.switched)
	}
	if len(f.sendCalls) != 2 || f.sendCalls[0] != 5 || f.sendCalls[1] != 6 {
		t.Fatalf("send generations = %v", f.sendCalls)
	}
}

func TestSendWithStaleHealAbandonsInterruptedFirst(t *testing.T) {
	f := &staleHealFake{st: cr.SessionState{Backend: "claude", Generation: 5, Phase: cr.PhaseFailed}}
	if _, err := sendWithStaleHeal(context.Background(), f, "c", cr.Request{Text: "hi"}, 5); err != nil {
		t.Fatal(err)
	}
	if !f.resolved {
		t.Fatal("expected abandon before rebind")
	}
	if len(f.sendCalls) != 2 || f.sendCalls[1] != 7 {
		t.Fatalf("send generations = %v", f.sendCalls)
	}
}

func TestSendWithStaleHealKeepsOriginalErrorWhenSwitchFails(t *testing.T) {
	f := &staleHealFake{st: cr.SessionState{Backend: "claude", Generation: 5}, switchErr: errors.New("busy")}
	_, err := sendWithStaleHeal(context.Background(), f, "c", cr.Request{Text: "hi"}, 5)
	if !errors.Is(err, cr.ErrStaleBinding) {
		t.Fatalf("err = %v", err)
	}
	if len(f.sendCalls) != 1 {
		t.Fatalf("send generations = %v", f.sendCalls)
	}
}

func TestSendWithStaleHealPassesOtherErrorsThrough(t *testing.T) {
	f := &staleHealFake{st: cr.SessionState{Backend: "claude", Generation: 5}, firstErr: cr.ErrBusy}
	_, err := sendWithStaleHeal(context.Background(), f, "c", cr.Request{Text: "hi"}, 5)
	if !errors.Is(err, cr.ErrBusy) || f.switched {
		t.Fatalf("err = %v switched=%v", err, f.switched)
	}
}

func TestSendWithStaleHealSkipsAPI(t *testing.T) {
	f := &staleHealFake{st: cr.SessionState{Backend: "api", Generation: 5}}
	_, err := sendWithStaleHeal(context.Background(), f, "c", cr.Request{Text: "hi"}, 5)
	if !errors.Is(err, cr.ErrStaleBinding) || f.switched {
		t.Fatalf("err = %v switched=%v", err, f.switched)
	}
}

func TestSendFailMapsUnknownStateToUnresolved(t *testing.T) {
	err := sendFail(cr.ErrUnknownState)
	var ce *contract.Error
	if !errors.As(err, &ce) || ce.Code != "RUNTIME_UNRESOLVED" {
		t.Fatalf("expected RUNTIME_UNRESOLVED, got %+v", err)
	}
	// 其他契约路径（如取消）保持原映射，不随发送路径一起改。
	if err := runtimeFail(cr.ErrUnknownState); !errors.As(err, &ce) || ce.Code != "RUNTIME_FAILED" {
		t.Fatalf("runtimeFail changed unexpectedly: %+v", err)
	}
}

type staleHealSessionRuntime struct {
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
	cancels int
}

func (f *staleHealSessionRuntime) Capabilities() cr.Capabilities {
	return cr.Capabilities{Resume: true, Cancel: true, Approval: true, PermissionModes: []string{"ask"}, Budget: 8192}
}

func (f *staleHealSessionRuntime) Recover(ctx context.Context, _ cr.RecoveryRequest) cr.RecoveryResult {
	close(f.entered)
	select {
	case <-ctx.Done():
		return cr.RecoveryResult{Kind: cr.RecoveryUnknown}
	case <-f.release:
		return cr.RecoveryResult{Kind: cr.RecoveryNew, NativeSessionID: "rebound_native"}
	}
}

func (f *staleHealSessionRuntime) Start(context.Context, cr.RuntimeRequest, func(cr.Event) error) cr.SubmitResult {
	return cr.SubmitResult{Kind: cr.SubmitNotSent}
}

func (f *staleHealSessionRuntime) Cancel(context.Context, cr.AttemptToken) cr.CancelResult {
	f.mu.Lock()
	f.cancels++
	f.mu.Unlock()
	return cr.CancelResult{Kind: cr.CancelStopped, Work: cr.Activity{Known: true}}
}

func (f *staleHealSessionRuntime) Approve(context.Context, cr.ApprovalDecision) error { return nil }

type staleHealSessionAdapter struct {
	session *cr.Session
	rt      *staleHealSessionRuntime
	backend string
	first   bool
}

func (a *staleHealSessionAdapter) State(string) (cr.SessionState, error) {
	st := a.session.State()
	st.Backend = a.backend
	return st, nil
}

func (a *staleHealSessionAdapter) Resolve(_ string, _ string, _ bool, _ *uint64) error {
	return errors.New("unexpected resolve")
}

func (a *staleHealSessionAdapter) Switch(_ context.Context, _ string, opts mainchat.SwitchOptions) (cr.SwitchOutcome, error) {
	if err := a.session.Select(cr.Target{
		Runtime: a.rt,
		Identity: cr.NativeIdentity{
			DriverID: opts.Backend, Transport: "fake", DriverVersion: "2", ResumeProtocol: "fake",
			Executable: "/fake/" + opts.Backend, Source: "local", AccountID: "acct", ConfigDir: "/cfg", Cwd: "/cwd", ConfigGen: 2,
		},
		Env: cr.CompatibilityKey{Model: "fake", PermissionMode: "ask"},
	}); err != nil {
		return cr.SwitchOutcome{}, err
	}
	return cr.SwitchOutcome{}, nil
}

func (a *staleHealSessionAdapter) Send(ctx context.Context, _ string, req cr.Request, expected uint64) (cr.AttemptToken, error) {
	if !a.first {
		a.first = true
		return cr.AttemptToken{}, cr.ErrStaleBinding
	}
	return a.session.StartAt(ctx, req, expected)
}

func TestSendWithStaleHealConcurrentCancelWithInitialGeneration(t *testing.T) {
	sess, err := cr.NewSession("c", nil)
	if err != nil {
		t.Fatal(err)
	}
	rt := &staleHealSessionRuntime{entered: make(chan struct{}), release: make(chan struct{})}
	if err := sess.Select(cr.Target{
		Runtime: rt,
		Identity: cr.NativeIdentity{
			DriverID: "antigravity", Transport: "fake", DriverVersion: "1", ResumeProtocol: "fake",
			Executable: "/fake/antigravity", Source: "local", AccountID: "acct", ConfigDir: "/cfg", Cwd: "/cwd", ConfigGen: 1,
		},
		Env: cr.CompatibilityKey{Model: "fake", PermissionMode: "ask"},
	}); err != nil {
		t.Fatal(err)
	}
	before := sess.State().Generation
	adapter := &staleHealSessionAdapter{session: sess, rt: rt, backend: "antigravity"}

	sendDone := make(chan error, 1)
	go func() {
		_, e := sendWithStaleHeal(context.Background(), adapter, "c", cr.Request{MessageID: "u1", TurnID: "turn_u1", Text: "hi"}, before)
		sendDone <- e
	}()

	select {
	case <-rt.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("rebound send never entered Recover")
	}

	// 使用重绑前的 before 代次取消正在准备中的新代次尝试。
	res, cancelErr := sess.CancelTurn(context.Background(), "turn_u1", before)
	if errors.Is(cancelErr, cr.ErrStaleEvent) {
		t.Fatalf("CancelTurn rejected rebound send with ErrStaleEvent: %v", cancelErr)
	}
	if res.Kind != cr.CancelStopped || sess.State().Phase != cr.PhaseCanceled {
		t.Fatalf("unexpected cancel outcome: res=%+v state=%+v err=%v", res, sess.State(), cancelErr)
	}
	rt.mu.Lock()
	cancels := rt.cancels
	rt.mu.Unlock()
	if cancels != 1 {
		t.Fatalf("expected native Cancel to be called once, got %d", cancels)
	}

	close(rt.release)
	select {
	case sendErr := <-sendDone:
		if !errors.Is(sendErr, cr.ErrStaleEvent) {
			t.Fatalf("expected canceled sendWithStaleHeal to return ErrStaleEvent, got %v", sendErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled sendWithStaleHeal never returned")
	}
}
