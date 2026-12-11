package shellhandlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

// steeringFake is the optional steering extension (conversationruntime
// .SteerableRuntime) over an ingressFake. Embedding alone would promote the
// base Capabilities method, so it is re-declared explicitly.
type steeringFake struct {
	*ingressFake
	mu        sync.Mutex
	steerCaps bool
	steers    []string
	silents   int
	ok        bool
}

func (f *steeringFake) SteerWithOptions(ctx context.Context, token cr.AttemptToken, text string, opts cr.SteerOptions) (bool, error) {
	f.mu.Lock()
	if opts.Silent {
		f.silents++
	}
	f.mu.Unlock()
	return f.Steer(ctx, token, text)
}

func (f *steeringFake) Capabilities() cr.Capabilities {
	caps := f.ingressFake.Capabilities()
	f.mu.Lock()
	defer f.mu.Unlock()
	caps.Steer = f.steerCaps
	return caps
}

func (f *steeringFake) Steer(_ context.Context, token cr.AttemptToken, text string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if token != f.calls[0].Token {
		return false, nil
	}
	f.steers = append(f.steers, text)
	return f.ok, nil
}

func (f *steeringFake) payloadSilents() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.silents
}

func (f *steeringFake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.steers)
}

func steerTarget(f *steeringFake, name string) func(string) (cr.Target, error) {
	return func(string) (cr.Target, error) {
		t, err := f.ingressFake.target(name)
		t.Runtime = f
		return t, err
	}
}

// steerPayload reads the running attempt token from the IPC state and builds
// the runtimeSteer input for it.
func steerPayload(t *testing.T, c *convSession, text string) string {
	t.Helper()
	b, _ := json.Marshal(requireOK(t, c.call("conversations.runtimeState", `{"id":"c"}`)))
	var st struct {
		Capabilities struct {
			Steer *bool `json:"steer"`
		} `json:"capabilities"`
		Token struct {
			ConversationID string `json:"conversationId"`
			AttemptID      string `json:"attemptId"`
			Generation     uint64 `json:"generation"`
		} `json:"token"`
	}
	if err := json.Unmarshal(b, &st); err != nil || st.Token.AttemptID == "" {
		t.Fatalf("running state without token: %s", b)
	}
	if st.Capabilities.Steer == nil {
		t.Fatalf("runtimeState must serialize capabilities.steer explicitly: %s", b)
	}
	return fmt.Sprintf(`{"id":"c","token":{"conversationId":%q,"attemptId":%q,"generation":%d},"text":%q}`,
		st.Token.ConversationID, st.Token.AttemptID, st.Token.Generation, text)
}

// drainEvents drops frames already queued (adoption pushes its own changes).
func drainEvents(c *convSession) {
	for {
		select {
		case <-c.ch:
		default:
			return
		}
	}
}

func steerFixture(t *testing.T, f *steeringFake, backend string) *convSession {
	t.Helper()
	_, r, c := fixtureIngress(t, t.TempDir())
	r.Register(backend, steerTarget(f, backend))
	seedIngress(t, c)
	requireOK(t, c.call("conversations.runtimeAdopt", fmt.Sprintf(`{"id":"c","backend":%q,"confirm":true}`, backend)))
	requireOK(t, sendIngress(t, c, "one"))
	drainEvents(c)
	return c
}

func TestManagedIPCRuntimeSteerInjectsAndReportsAccepted(t *testing.T) {
	f := &steeringFake{ingressFake: &ingressFake{name: "claude", hold: true}, steerCaps: true, ok: true}
	c := steerFixture(t, f, "claude")
	// mode=queue：系统自己的状态注入，照常交给这一轮，但不记成用户的「插入」
	payload := strings.Replace(steerPayload(t, c, "后台委派完成"), `"text":`, `"mode":"queue","text":`, 1)
	requireOK(t, c.call("conversations.runtimeSteer", payload))
	if f.payloadSilents() != 1 {
		t.Fatalf("silent steer count = %d, want 1", f.payloadSilents())
	}
	out := requireOK(t, c.call("conversations.runtimeSteer", steerPayload(t, c, "先看测试再改文档")))
	b, _ := json.Marshal(out)
	if string(b) != `{"accepted":true}` {
		t.Fatalf("runtimeSteer output: %s", b)
	}
	if f.count() != 2 {
		t.Fatalf("native steer calls = %d, want 2 (one silent injection + one user insert)", f.count())
	}
	// Other runtime mutations push conversations.runtimeChanged (the observed
	// runtime publishing path is covered by TestObservedRuntimeSteerForwardsAndPublishes;
	// here the trail must stay a non-blocking running phase).
}

func TestManagedIPCRuntimeSteerReportsNativeRefusalWithoutQueueLoss(t *testing.T) {
	f := &steeringFake{ingressFake: &ingressFake{name: "claude", hold: true}, steerCaps: true, ok: false}
	c := steerFixture(t, f, "claude")
	b, _ := json.Marshal(requireOK(t, c.call("conversations.runtimeSteer", steerPayload(t, c, "插不进去"))))
	if string(b) != `{"accepted":false}` {
		t.Fatalf("refused steer must report accepted=false (front keeps it queued): %s", b)
	}
}

func TestManagedIPCRuntimeSteerRefusedForHonestQueueOnlyBackend(t *testing.T) {
	f := &steeringFake{ingressFake: &ingressFake{name: "dsh", hold: true}, steerCaps: false, ok: true}
	c := steerFixture(t, f, "dsh")
	stateBytes, _ := json.Marshal(requireOK(t, c.call("conversations.runtimeState", `{"id":"c"}`)))
	if !strings.Contains(string(stateBytes), `"steer":false`) {
		t.Fatalf("queue-only runtime must serialize capabilities.steer=false: %s", stateBytes)
	}
	got := c.call("conversations.runtimeSteer", steerPayload(t, c, "不该插进去"))
	if got.T != "err" || got.Error == nil || got.Error.Code != "BAD_INPUT" {
		t.Fatalf("non-steerable runtime accepted an IPC steer: %+v", got)
	}
	if f.count() != 0 {
		t.Fatal("native steer reached a backend that advertises no steer")
	}
}

func TestManagedIPCRuntimeSteerStaleTokenIsRejected(t *testing.T) {
	f := &steeringFake{ingressFake: &ingressFake{name: "claude", hold: true}, steerCaps: true, ok: true}
	c := steerFixture(t, f, "claude")
	c.call("conversations.runtimeState", `{"id":"c"}`)
	input := fmt.Sprintf(`{"id":"c","token":{"conversationId":"c","attemptId":"a-foreign","generation":%d},"text":"错代次"}`, 99)
	got := c.call("conversations.runtimeSteer", input)
	if got.T != "err" || got.Error == nil || got.Error.Code != "RUNTIME_STALE" {
		t.Fatalf("stale token accepted: %+v", got)
	}
	if f.count() != 0 {
		t.Fatal("stale steer reached the native runtime")
	}
}
