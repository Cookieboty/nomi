package harness

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type ackOnlyInterruptChild struct {
	mu     sync.Mutex
	killed bool
	stdout []func(string)
	closes []func(*int, string)
	mode   string // "claude" | "codex"
}

func (c *ackOnlyInterruptChild) PID() int       { return 0 }
func (c *ackOnlyInterruptChild) ExitCode() *int { return nil }
func (c *ackOnlyInterruptChild) Killed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.killed
}
func (c *ackOnlyInterruptChild) Stdin() clisdk.StdinLike { return c }
func (c *ackOnlyInterruptChild) OnStdout(fn func(string)) {
	c.mu.Lock()
	c.stdout = append(c.stdout, fn)
	c.mu.Unlock()
}
func (c *ackOnlyInterruptChild) OnStderr(func(string)) {}
func (c *ackOnlyInterruptChild) OnClose(fn func(*int, string)) {
	c.mu.Lock()
	c.closes = append(c.closes, fn)
	c.mu.Unlock()
}
func (c *ackOnlyInterruptChild) OnError(func(error)) {}
func (c *ackOnlyInterruptChild) Writable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.killed
}
func (c *ackOnlyInterruptChild) End() {}
func (c *ackOnlyInterruptChild) emitLine(msg *util.Obj) {
	c.mu.Lock()
	fns := append([]func(string){}, c.stdout...)
	c.mu.Unlock()
	line := util.Stringify(msg) + "\n"
	for _, fn := range fns {
		fn(line)
	}
}
func (c *ackOnlyInterruptChild) Write(s string) bool {
	v, _ := util.ParseString(s)
	obj := util.AsObj(v)
	if obj == nil {
		return true
	}
	if c.mode == "claude" && obj.Get("type") == "control_request" {
		reqID, _ := obj.Get("request_id").(string)
		go c.emitLine(util.NewObj(
			"type", "control_response",
			"response", util.NewObj(
				"subtype", "success",
				"request_id", reqID,
				"response", util.NewObj("still_queued", []any{}),
			),
		))
	}
	if c.mode == "codex" && obj.Get("method") == "turn/interrupt" {
		id := obj.Get("id")
		go c.emitLine(util.NewObj("id", id, "result", util.NewObj()))
	}
	return true
}
func (c *ackOnlyInterruptChild) Kill(string) bool {
	c.mu.Lock()
	c.killed = true
	closes := append([]func(*int, string){}, c.closes...)
	c.mu.Unlock()
	go func() {
		for _, fn := range closes {
			fn(nil, "")
		}
	}()
	return true
}

func TestInterruptClaudeTurnTearsDownWhenAckNeverSettles(t *testing.T) {
	o := titleTestOrch(t)
	defer o.Dispose()
	graceMs := 40.0
	o.d.ClaudeInterruptGraceMs = &graceMs

	child := &ackOnlyInterruptChild{mode: "claude"}
	gated := &gatedChild{ChildLike: child}
	drv := drivers.NewStreamJsonDriver(drivers.StreamJsonDriverOptions{
		Child: gated,
		ParseLine: func(string) []drivers.SessionEvent {
			return nil
		},
	})
	var rejected atomic.Bool
	turn := &claudeTurnWaiter{
		reject: func(error) { rejected.Store(true) },
	}
	live := &claudeLiveSession{child: gated, driver: drv, turn: turn}
	o.live.setClaude("tab_claude_ack_hang", live)

	o.interruptClaudeTurn("tab_claude_ack_hang", live, turn)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		stillLive := o.live.claude["tab_claude_ack_hang"] != nil
		o.mu.Unlock()
		if !stillLive && child.Killed() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("interruptClaudeTurn did not tear down session after ACK when turn never settled")
}

func TestInterruptCodexTurnTearsDownWhenAckNeverSettles(t *testing.T) {
	o := titleTestOrch(t)
	defer o.Dispose()
	graceMs := 40.0
	o.d.ClaudeInterruptGraceMs = &graceMs

	child := &ackOnlyInterruptChild{mode: "codex"}
	drv := drivers.NewAppServerDriver(drivers.AppServerDriverOptions{Child: child})
	var rejected atomic.Bool
	turn := &codexTurn{
		reject: func(error) { rejected.Store(true) },
	}
	live := &codexLiveSession{driver: drv, turn: turn}
	o.live.setCodex("tab_codex_ack_hang", live)

	o.interruptCodexTurn("tab_codex_ack_hang", live, turn)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		stillLive := o.live.codex["tab_codex_ack_hang"] != nil
		o.mu.Unlock()
		if !stillLive && child.Killed() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("interruptCodexTurn did not tear down session after ACK when turn never settled")
}

func TestSendTabCancelledBeforeAbortRegistration(t *testing.T) {
	o, id, _ := taskPlanFixture(t)
	var stopped atomic.Bool
	o.Events().On("tabs", func(any) {
		o.mu.Lock()
		match := !stopped.Load() && len(o.messages[id]) == 1 && o.sendAborts[id] == nil
		o.mu.Unlock()
		if match && stopped.CompareAndSwap(false, true) {
			if !o.CancelTab(id) {
				t.Error("expected CancelTab to report pending send cancelled")
			}
		}
	})
	p := o.SendTab(id, "non-task send", nil, false)
	_, err := taskResult(t, p)
	var stop *StoppedError
	if !stopped.Load() || !errors.As(err, &stop) {
		t.Fatalf("stopped=%v err=%v", stopped.Load(), err)
	}
	o.mu.Lock()
	abortNil := o.sendAborts[id] == nil
	running := o.running
	pendingLeft := len(o.pendingSends[id])
	o.mu.Unlock()
	if !abortNil || running != 0 || pendingLeft != 0 {
		t.Fatalf("expected clean stop, got abortNil=%v running=%d pendingLeft=%d", abortNil, running, pendingLeft)
	}
}

func TestSendTaskTabRegistersSynchronously(t *testing.T) {
	o, id, _ := taskPlanFixture(t)
	next := util.NewFuture[*util.Obj]()
	var calls atomic.Int32
	p := o.sendTaskTab(id, "plan", func(string) *util.Future[*util.Obj] {
		calls.Add(1)
		return next
	})
	o.mu.Lock()
	registered := o.taskSends[id] != nil
	o.mu.Unlock()
	if !registered {
		t.Fatal("expected SendTaskTab to register o.taskSends[id] synchronously")
	}
	if !o.CancelTab(id) {
		t.Fatal("expected immediate CancelTab to stop synchronously registered taskSend")
	}
	_, err := taskResult(t, p)
	var stop *StoppedError
	if !errors.As(err, &stop) {
		t.Fatalf("expected StoppedError, got %v", err)
	}
	if n := calls.Load(); n > 1 {
		t.Fatalf("expected at most 1 pre-cancel send invocation, got %d", n)
	}
	o.mu.Lock()
	leaked := o.taskSends[id] != nil
	o.mu.Unlock()
	if leaked {
		t.Fatal("expected o.taskSends[id] cleared after cancel")
	}
}
