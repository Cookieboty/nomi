package hooks

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestDispatchReentrancyGuard(t *testing.T) {
	svc := New(t.TempDir(), nil)
	_, err := svc.Save(HookRule{
		ID:       "nested",
		Name:     "Nested",
		Enabled:  true,
		Event:    "llm:beforeRequest",
		Runtime:  RuntimeDeclarative,
		Priority: 1,
		Action:   ActionLog,
		Value:    "outer",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.mu.Lock()
	svc.dispatchDepth = 1
	svc.mu.Unlock()
	trace := svc.Dispatch(context.Background(), DispatchInput{Event: "llm:beforeRequest", Payload: map[string]string{"text": "x"}})
	if len(trace.Steps) != 1 || trace.Steps[0].Status != "skipped" {
		t.Fatalf("expected reentrancy skip, got %+v", trace)
	}
}

func TestFireBeforeBlocks(t *testing.T) {
	svc := New(t.TempDir(), nil)
	_, err := svc.Save(HookRule{
		ID:       "block-llm",
		Name:     "Block LLM",
		Enabled:  true,
		Event:    "llm:beforeRequest",
		Runtime:  RuntimeDeclarative,
		Action:   ActionBlock,
		Value:    "nope",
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
			ID:       fmt.Sprintf("hook-%d", i),
			Name:     ev,
			Enabled:  true,
			Event:    ev,
			Runtime:  RuntimeDeclarative,
			Action:   ActionLog,
			Value:    "ok",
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
