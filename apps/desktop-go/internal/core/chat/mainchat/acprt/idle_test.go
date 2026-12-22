package acprt

import (
	"os"
	"testing"
	"time"
)

func TestACPKeepWarmUntilColdResumeSupported(t *testing.T) {
	r := &Runtime{worker: &worker{completed: true, completedAt: time.Now()}}
	if !r.RequiresWarmProcess() {
		t.Fatal("unconfirmed load/resume must keep the process")
	}
	r.worker.completedAt = time.Now().Add(-(maxWarmIdleTTL + time.Minute))
	if r.RequiresWarmProcess() {
		t.Fatal("expired idle process must be reclaimable")
	}
	r.worker.completedAt = time.Now()
	r.coldResume = true
	if r.RequiresWarmProcess() {
		t.Fatal("resumable process pinned")
	}
}

func TestInplaceConfigAppliedOnlyAfterCommit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := Config{BackendID: "antigravity", Executable: exe, Cwd: dir, ConfigDir: dir, Source: "local", Model: "first", Effort: "medium"}
	f := New(cfg.BackendID, func(string) (Config, error) { return cfg, nil })
	defer f.Release("c")
	original, err := f.Target("c")
	if err != nil {
		t.Fatal(err)
	}
	r := original.Runtime.(*Runtime)
	cfg.Model, cfg.Effort = "second", "high"
	for _, commit := range []bool{false, true} {
		finish := f.Begin("c")
		next, err := f.Target("c")
		if err != nil {
			t.Fatal(err)
		}
		if next.Runtime != r || next.Model != "second" || next.Effort != "high" {
			t.Fatal("wrong proposed model or owner")
		}
		if r.config.Model != "first" || r.config.Effort != "medium" {
			t.Fatal("configuration changed before commit")
		}
		finish(commit)
	}
	if r.config.Model != "second" || r.config.Effort != "high" {
		t.Fatal("configuration not applied")
	}
}
