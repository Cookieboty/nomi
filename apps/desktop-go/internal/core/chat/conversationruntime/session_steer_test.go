package conversationruntime

import (
	"context"
	"sync"
	"testing"
)

// steerableFake is the optional steering extension on top of fakeRuntime.
type steerableFake struct {
	*fakeRuntime
	mu       sync.Mutex
	steers   []string
	tokens   []AttemptToken
	steerCap bool
	ok       bool
	err      error
	hook     func()
	// pending, when set, blocks Steer until closed (an in-flight native call).
	pending chan struct{}
	counted chan struct{}
}

func (s *steerableFake) Steer(_ context.Context, token AttemptToken, text string) (bool, error) {
	s.mu.Lock()
	s.steers = append(s.steers, text)
	s.tokens = append(s.tokens, token)
	hook, ok, err, pending, counted := s.hook, s.ok, s.err, s.pending, s.counted
	s.counted = nil
	s.mu.Unlock()
	if counted != nil {
		close(counted)
	}
	if pending != nil {
		<-pending
	}
	if hook != nil {
		hook()
	}
	return ok, err
}

// Capabilities advertises the optional steering extension on top of the
// embedded fake (embedding alone promotes (*fakeRuntime).Capabilities).
func (s *steerableFake) Capabilities() Capabilities {
	caps := s.fakeRuntime.Capabilities()
	s.mu.Lock()
	defer s.mu.Unlock()
	caps.Steer = s.steerCap
	return caps
}

func (s *steerableFake) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.steers)
}

func newSteerable(prefix string) *steerableFake {
	f := newFakeRuntime(prefix)
	return &steerableFake{fakeRuntime: f, steerCap: true, ok: true, counted: make(chan struct{}, 8)}
}

func steerSession(t *testing.T, s *steerableFake) *Session {
	t.Helper()
	c, err := NewSession("product_conv", nil)
	expectErrIs(t, err, nil)
	expectErrIs(t, c.Select(steerTarget(s)), nil)
	return c
}

// steerTarget is sessionTarget with the steerable wrapper as the runtime, so
// the optional interface (not just the embedded fake) is what the session sees.
func steerTarget(s *steerableFake) Target {
	t := sessionTarget(s.fakeRuntime, "claude")
	t.Runtime = s
	return t
}

func TestCapabilitiesCarrySteer(t *testing.T) {
	s := newSteerable("claude")
	c := steerSession(t, s)
	if !c.State().Capabilities.Steer {
		t.Fatal("advertised steer capability was dropped by session selection")
	}
	plain := newFakeRuntime("dsh")
	pc, err := NewSession("plain", nil)
	expectErrIs(t, err, nil)
	expectErrIs(t, pc.Select(sessionTarget(plain, "dsh")), nil)
	if pc.State().Capabilities.Steer {
		t.Fatal("runtime without the extension advertised steer")
	}
}

func TestSteerRoutesToRunningAttempt(t *testing.T) {
	s := newSteerable("claude")
	c := steerSession(t, s)
	token := sendFake(t, c, "one")
	call := s.call(t, 0)
	expectErrIs(t, call.deliver(), nil)
	accepted, err := c.Steer(context.Background(), token, "补充约束")
	expectErrIs(t, err, nil)
	if !accepted || s.count() != 1 {
		t.Fatalf("steer not routed: accepted=%v calls=%d", accepted, s.count())
	}
	s.mu.Lock()
	got := s.tokens[0]
	s.mu.Unlock()
	if got != token {
		t.Fatalf("steer token = %+v, want %+v", got, token)
	}
	// Refusal is a safe fallback (queue it), never an error that poisons the turn.
	s.ok = false
	accepted, err = c.Steer(context.Background(), token, "再补一句")
	expectErrIs(t, err, nil)
	if accepted {
		t.Fatal("native refusal reported as accepted")
	}
	if st := c.State(); st.Phase != PhaseRunning {
		t.Fatalf("refused steer changed the attempt phase: %s", st.Phase)
	}
}

func TestSteerRequiresSteerCapability(t *testing.T) {
	s := newSteerable("claude")
	s.steerCap = false
	c := steerSession(t, s)
	token := sendFake(t, c, "one")
	call := s.call(t, 0)
	expectErrIs(t, call.deliver(), nil)
	accepted, err := c.Steer(context.Background(), token, "补充")
	if accepted || err != ErrPermission || s.count() != 0 {
		t.Fatalf("honest runtime accepted unsupported steer: ok=%v err=%v calls=%d", accepted, err, s.count())
	}
}

func TestSteerRejectsStaleTokenAndEndedAttempt(t *testing.T) {
	s := newSteerable("claude")
	c := steerSession(t, s)
	token := sendFake(t, c, "one")
	call := s.call(t, 0)
	expectErrIs(t, call.deliver(), nil)
	stale := AttemptToken{ConversationID: token.ConversationID, AttemptID: token.AttemptID, Generation: token.Generation + 1}
	if ok, err := c.Steer(context.Background(), stale, "补充"); ok || err != ErrStaleEvent {
		t.Fatalf("stale token injected: ok=%v err=%v", ok, err)
	}
	call.complete(t, "done", Activity{Known: true})
	if ok, err := c.Steer(context.Background(), token, "补充"); ok || err != ErrStaleEvent {
		t.Fatalf("ended attempt injected: ok=%v err=%v", ok, err)
	}
	if ok, err := c.Steer(context.Background(), token, "   "); ok || err != ErrBadEdit {
		t.Fatalf("blank text accepted: ok=%v err=%v", ok, err)
	}
	if s.count() != 0 {
		t.Fatal("native steer called for a rejected request")
	}
}

func TestSteerFencedByConcurrentCancel(t *testing.T) {
	s := newSteerable("claude")
	c := steerSession(t, s)
	token := sendFake(t, c, "one")
	call := s.call(t, 0)
	expectErrIs(t, call.deliver(), nil)
	// The native steer holds the attempt gate until it returns (a slow native
	// call); a concurrent cancel fences the generation meanwhile. The steer
	// must then NOT report acceptance, and the queue keeps the message.
	s.mu.Lock()
	s.pending = make(chan struct{})
	pending, counted := s.pending, s.counted
	s.mu.Unlock()
	done := make(chan struct{})
	var accepted bool
	var err error
	go func() {
		accepted, err = c.Steer(context.Background(), token, "迟到的插入")
		close(done)
	}()
	awaitTest(t, counted) // in flight, owning the gate
	c.mu.Lock()
	a := c.active
	c.generation++
	a.phase = PhaseCanceling
	a.cancel()
	c.mu.Unlock()
	close(pending)
	awaitTest(t, done)
	if accepted || err != ErrStaleEvent {
		t.Fatalf("steer fenced by cancel: ok=%v err=%v", accepted, err)
	}
	if st := c.State(); st.Phase == PhaseRunning {
		t.Fatalf("cancel did not win: %s", st.Phase)
	}
}

// silentSteerable records whether a silent injection was requested.
type silentSteerable struct {
	*steerableFake
	mu           sync.Mutex
	silentCalls  int
	regularCalls int
}

func (s *silentSteerable) SteerWithOptions(ctx context.Context, token AttemptToken, text string, opts SteerOptions) (bool, error) {
	s.mu.Lock()
	if opts.Silent {
		s.silentCalls++
	} else {
		s.regularCalls++
	}
	s.mu.Unlock()
	return s.steerableFake.Steer(ctx, token, text)
}

func TestSteerWithOptionsForwardsSilentIntent(t *testing.T) {
	base := newSteerable("claude")
	s := &silentSteerable{steerableFake: base}
	c, err := NewSession("product_conv", nil)
	expectErrIs(t, err, nil)
	tgt := steerTarget(base)
	tgt.Runtime = s
	expectErrIs(t, c.Select(tgt), nil)
	token := sendFake(t, c, "one")
	call := base.call(t, 0)
	expectErrIs(t, call.deliver(), nil)
	accepted, err := c.SteerWithOptions(context.Background(), token, "<cli-output>done</cli-output>", SteerOptions{Silent: true})
	expectErrIs(t, err, nil)
	if !accepted {
		t.Fatal("silent steer rejected")
	}
	accepted, err = c.Steer(context.Background(), token, "补充")
	expectErrIs(t, err, nil)
	if !accepted {
		t.Fatal("regular steer rejected")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.silentCalls != 1 || s.regularCalls != 1 {
		t.Fatalf("silent=%d regular=%d", s.silentCalls, s.regularCalls)
	}
}
