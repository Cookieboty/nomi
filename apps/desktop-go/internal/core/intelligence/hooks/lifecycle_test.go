package hooks

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestDispatchConcurrentCallsBothRun(t *testing.T) {
	svc := New(t.TempDir(), nil)
	_, err := svc.Save(HookRule{
		ID:       "parallel",
		Name:     "Parallel",
		Enabled:  true,
		Event:    "llm:beforeRequest",
		Runtime:  RuntimeDeclarative,
		Priority: 1,
		Action:   ActionLog,
		Value:    "ran",
	})
	if err != nil {
		t.Fatal(err)
	}
	const n = 8
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		go func() {
			trace := svc.Dispatch(context.Background(), DispatchInput{Event: "llm:beforeRequest", Payload: map[string]string{"text": "x"}})
			if len(trace.Steps) != 1 || trace.Steps[0].Status == "skipped" {
				errs <- fmt.Sprintf("unexpected trace: %+v", trace)
				return
			}
			errs <- ""
		}()
	}
	for i := 0; i < n; i++ {
		if msg := <-errs; msg != "" {
			t.Fatal(msg)
		}
	}
}

func TestFireBeforeBlocks(t *testing.T) {
	svc := New(t.TempDir(), nil)
	_, err := svc.Save(HookRule{
		ID:      "block-llm",
		Name:    "Block LLM",
		Enabled: true,
		Event:   "llm:beforeRequest",
		Runtime: RuntimeDeclarative,
		Action:  ActionBlock,
		Value:   "nope",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = FireBefore(context.Background(), svc, "llm:beforeRequest", map[string]string{"model": "m"})
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("expected ErrBlocked, got %v", err)
	}
}

func TestFireScheduleAndToolEvents(t *testing.T) {
	svc := New(t.TempDir(), nil)
	for i, ev := range []string{"schedule:tick", "tool:beforeCall", "tool:afterCall", "mascot:moodChanged", "llm:afterResponse"} {
		_, err := svc.Save(HookRule{
			ID:      fmt.Sprintf("hook-%d", i),
			Name:    ev,
			Enabled: true,
			Event:   ev,
			Runtime: RuntimeDeclarative,
			Action:  ActionLog,
			Value:   "ok",
		})
		if err != nil {
			t.Fatalf("save %s: %v", ev, err)
		}
		tr := Fire(context.Background(), svc, ev, map[string]string{"k": "v"})
		if len(tr.Steps) != 1 || tr.Steps[0].Status != "applied" {
			t.Fatalf("%s trace = %+v", ev, tr)
		}
	}
}

func TestDispatchReentrancyGuard(t *testing.T) {
	svc := New(t.TempDir(), nil)
	t.Cleanup(svc.Close)

	var nestedSteps int
	svc.SetWasmInvoker(func(ctx context.Context, _ HookRule, _ map[string]string) (string, error) {
		nested := svc.Dispatch(ctx, DispatchInput{Event: "file:changed", Payload: map[string]string{"path": "/a"}})
		nestedSteps = len(nested.Steps)
		return "ok", nil
	})
	_, err := svc.Save(HookRule{
		ID:        "reentrant",
		Name:      "Reentrant",
		Enabled:   true,
		Event:     "file:changed",
		Runtime:   RuntimeWasm,
		WasmEntry: "hook.wasm",
	})
	if err != nil {
		t.Fatal(err)
	}
	outer := svc.Dispatch(context.Background(), DispatchInput{Event: "file:changed", Payload: map[string]string{"path": "/a"}})
	if len(outer.Steps) != 1 || nestedSteps != 0 {
		t.Fatalf("expected outer=1 step and re-entrant inner=0 steps, got outer=%d inner=%d", len(outer.Steps), nestedSteps)
	}
}

func TestDispatchAsyncBoundedPoolAndQueueDrop(t *testing.T) {
	svc := New(t.TempDir(), nil)
	t.Cleanup(svc.Close)

	var active atomic.Int32
	var maxActive atomic.Int32
	var executed atomic.Int32
	gate := make(chan struct{})

	svc.SetWasmInvoker(func(_ context.Context, _ HookRule, _ map[string]string) (string, error) {
		cur := active.Add(1)
		for {
			prev := maxActive.Load()
			if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		<-gate
		executed.Add(1)
		active.Add(-1)
		return "ok", nil
	})
	_, err := svc.Save(HookRule{
		ID:        "async-wasm",
		Name:      "Async Wasm",
		Enabled:   true,
		Event:     "file:changed",
		Runtime:   RuntimeWasm,
		WasmEntry: "hook.wasm",
	})
	if err != nil {
		t.Fatal(err)
	}

	accepted := 0
	dropped := 0
	for i := 0; i < asyncHookQueueSize+20; i++ {
		if svc.DispatchAsync(DispatchInput{Event: "file:changed", Payload: map[string]string{"i": fmt.Sprint(i)}}) {
			accepted++
		} else {
			dropped++
		}
	}
	time.Sleep(40 * time.Millisecond)
	close(gate)

	deadline := time.Now().Add(3 * time.Second)
	for int(executed.Load()) < accepted && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if maxActive.Load() > asyncHookWorkers || maxActive.Load() == 0 {
		t.Fatalf("expected bounded concurrency 1..%d, got maxActive=%d", asyncHookWorkers, maxActive.Load())
	}
	if dropped == 0 {
		t.Fatalf("expected excess events beyond queue %d to be dropped without blocking, accepted=%d", asyncHookQueueSize, accepted)
	}
	if int(executed.Load()) != accepted {
		t.Fatalf("expected all %d accepted events executed, got %d", accepted, executed.Load())
	}
}
