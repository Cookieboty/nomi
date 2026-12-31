package delegate

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
)

type activityFakeTaskPort struct {
	*fakeTasks
	mu     sync.Mutex
	actFns []func(string)
}

func (p *activityFakeTaskPort) OnActivity(fn func(string)) func() {
	p.mu.Lock()
	idx := len(p.actFns)
	p.actFns = append(p.actFns, fn)
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		p.actFns[idx] = nil
		p.mu.Unlock()
	}
}

func (p *activityFakeTaskPort) emitActivity(id string) {
	p.mu.Lock()
	fns := append([]func(string){}, p.actFns...)
	p.mu.Unlock()
	for _, fn := range fns {
		if fn != nil {
			fn(id)
		}
	}
}

func TestWaitNomiTaskSettledTouchesParentOnActivity(t *testing.T) {
	ft := newFakeTasks()
	port := &activityFakeTaskPort{fakeTasks: ft}
	port.recs["task_act"] = &tasks.Record{Task: tasks.Task{ID: "task_act", Status: tasks.StatusRunning}}

	var touches atomic.Int32
	done := make(chan *tasks.Record, 1)
	go func() {
		done <- waitNomiTaskSettled(context.Background(), port, "task_act", nil, func() {
			touches.Add(1)
		})
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		port.mu.Lock()
		n := len(port.actFns)
		port.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	before := touches.Load()
	port.emitActivity("task_act")
	waitTouch := time.Now().Add(time.Second)
	for time.Now().Before(waitTouch) {
		if touches.Load() > before {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if touches.Load() <= before {
		t.Fatalf("expected OnActivity to trigger touchParent (before=%d, after=%d)", before, touches.Load())
	}

	port.mu.Lock()
	port.recs["task_act"].Task.Status = tasks.StatusDone
	port.mu.Unlock()

	select {
	case rec := <-done:
		if rec == nil || rec.Task.Status != tasks.StatusDone {
			t.Fatalf("expected done record, got %+v", rec)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waitNomiTaskSettled timed out")
	}
}
