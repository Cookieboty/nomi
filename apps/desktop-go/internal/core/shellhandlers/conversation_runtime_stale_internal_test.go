package shellhandlers

import (
	"context"
	"errors"
	"testing"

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
