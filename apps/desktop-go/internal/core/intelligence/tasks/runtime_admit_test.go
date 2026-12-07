package tasks

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
)

// 内存守护的放行判断：不放行时留在队列里，放行后 Tick 就开始
func TestRuntimeAdmit(t *testing.T) {
	ex := &syncExec{fakeExec{reporters: map[string]Reporter{}, prepErr: map[string]TaskError{}}}
	rt := newTestRuntime(ex)
	var open atomic.Bool
	rt.SetAdmit(func(Task) bool { return open.Load() })
	rt.Start()
	id := rt.Create(CreateInput{Title: "t", Trigger: Trigger{Kind: "manual"}, Executor: ExecutorSpec{Kind: "nomi"}, Acceptance: "auto"}).ID
	if r := rt.Command(id, Command{Type: "runNow"}); !r.OK {
		t.Fatal(r)
	}
	if st := rt.Get(id).Task.Status; st != StatusQueued {
		t.Fatalf("held task status = %s, want queued", st)
	}
	open.Store(true)
	rt.Tick()
	if st := rt.Get(id).Task.Status; st != StatusDone {
		t.Fatalf("after release status = %s, want done", st)
	}
}

func TestRuntimeStartHoldsRecoveredRunningTaskUntilAdmitted(t *testing.T) {
	st := newMemStoreSafe()
	attID := "att_1"
	_, err := st.Save(Record{
		Task: Task{
			ID:            "task_boot_running",
			Title:         "boot",
			Status:        StatusRunning,
			Enabled:       true,
			Gen:           1,
			Origin:        Origin{CreatedBy: "user", CreatedAt: 1_800_000_000_000},
			Trigger:       Trigger{Kind: "manual"},
			Executor:      ExecutorSpec{Kind: "nomi"},
			Grant:         Grant{Version: 1},
			Budget:        Budget{MaxRetries: 1},
			Acceptance:    "auto",
			LastAttemptID: &attID,
			UpdatedAt:     1_800_000_000_000,
			SchemaVersion: SchemaVersion,
		},
		Attempts: []Attempt{{
			ID:        attID,
			TaskID:    "task_boot_running",
			Gen:       1,
			Status:    "running",
			Cause:     AttemptCause{Kind: "manual"},
			StartedAt: 1_800_000_000_000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ex := &syncExec{fakeExec{reporters: map[string]Reporter{}, prepErr: map[string]TaskError{}}}
	var ids atomic.Int64
	rt := NewRuntime(RuntimeDeps{
		Store:         st,
		Executors:     map[string]Executor{"nomi": ex},
		Now:           func() int64 { return 1_800_000_001_000 },
		SetTimer:      func(fn func(), ms int64) func() { return func() {} },
		NewID:         func(p string) string { return fmt.Sprintf("%s_%d", p, ids.Add(1)) },
		Log:           &nopLog{},
		MaxConcurrent: 2,
	})
	var open atomic.Bool
	rt.SetAdmit(func(Task) bool { return open.Load() })
	rt.Start()

	if len(ex.calls) != 0 {
		t.Fatalf("executor ran before admit opened: calls = %v", ex.calls)
	}
	if got := rt.Get("task_boot_running").Task.Status; got != StatusQueued {
		t.Fatalf("recovered status while gate closed = %s, want queued", got)
	}

	open.Store(true)
	rt.Tick()
	if len(ex.calls) == 0 {
		t.Fatal("executor did not start after admit opened and Tick()")
	}
	if got := rt.Get("task_boot_running").Task.Status; got != StatusDone {
		t.Fatalf("status after Tick() = %s, want done", got)
	}
}

func TestRunTaskContext(t *testing.T) {
	ctx := WithRunTask(context.Background(), "task_1")
	if RunTaskFrom(ctx) != "task_1" || RunTaskFrom(context.Background()) != "" || RunTaskFrom(nil) != "" {
		t.Fatal("RunTaskFrom")
	}
	if WithRunTask(ctx, "") != ctx {
		t.Fatal("empty id leaves ctx alone")
	}
}
