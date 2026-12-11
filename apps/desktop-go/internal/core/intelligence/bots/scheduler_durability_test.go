package bots

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestInboxDeliverySurvivesFailedAcknowledgement(t *testing.T) {
	for _, mode := range []string{ScheduleSerial, ScheduleConcurrent, ScheduleBatch, ScheduleReactive} {
		t.Run(mode, func(t *testing.T) {
			dbFile := filepath.Join(t.TempDir(), "bots.db")
			svc, err := NewService(ServiceDeps{DBFile: dbFile})
			if err != nil {
				t.Fatal(err)
			}
			defer svc.Stop()
			for _, id := range []string{"healthy", "cooldown"} {
				bot := baseTriggerBot(id, nil, nil)
				bot.Triggers = []TriggerSpec{{ID: "hook", Kind: "webhook", Enabled: true, Config: map[string]any{"connectorId": "shared"}}}
				bot.SchedulePolicy.Mode = mode
				bot.SchedulePolicy.BatchMaxItems = 2
				if id == "healthy" {
					bot.SchedulePolicy.BatchWindowMs = 60_000
					bot.SchedulePolicy.DebounceMs = 60_000
				} else {
					bot.SchedulePolicy.BatchWindowMs = 50
					bot.SchedulePolicy.DebounceMs = 50
				}
				if _, err := svc.CreateBot(bot); err != nil {
					t.Fatal(err)
				}
			}
			svc.Scheduler.cooldownEnd["cooldown"] = time.Now().Add(time.Hour).UnixMilli()
			if _, _, err := svc.Store.EnqueueTriggerInbox(TriggerInboxItem{ConnectorID: "shared", TriggerKind: "webhook"}); err != nil {
				t.Fatal(err)
			}
			svc.Scheduler.PumpTriggerInbox()
			svc.Scheduler.PumpTriggerInbox()
			if err := svc.Stop(); err != nil {
				t.Fatal(err)
			}

			restarted, err := NewService(ServiceDeps{DBFile: dbFile})
			if err != nil {
				t.Fatal(err)
			}
			defer restarted.Stop()
			if _, err := restarted.Store.db.Exec(`CREATE TRIGGER reject_ack BEFORE UPDATE ON bot_trigger_inbox
    BEGIN SELECT RAISE(ABORT, 'ack failed'); END`); err != nil {
				t.Fatal(err)
			}
			if err := restarted.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, 3*time.Second, func() bool {
				runs, _ := restarted.Store.ListRuns("cooldown", 10)
				return len(runs) == 1
			})
			restarted.Scheduler.PumpTriggerInbox()
			if _, err := restarted.Store.db.Exec(`DROP TRIGGER reject_ack`); err != nil {
				t.Fatal(err)
			}
			restarted.Scheduler.PumpTriggerInbox()

			for _, id := range []string{"healthy", "cooldown"} {
				runs, err := restarted.Store.ListRuns(id, 10)
				if err != nil || len(runs) != 1 {
					t.Fatalf("%s runs = %v, err = %v", id, runs, err)
				}
				if count, _ := ResolvePath("payload.count", map[string]any{"payload": runs[0].TriggerPayload}); mode == ScheduleBatch && count != float64(1) {
					t.Fatalf("%s received duplicate batch deliveries: %v", id, runs[0].TriggerPayload)
				}
			}
			pending, err := restarted.Store.ListPendingTriggerInbox(10)
			if err != nil || len(pending) != 0 {
				t.Fatalf("pending inbox = %v, err = %v", pending, err)
			}
		})
	}
}

func TestScheduleRetriesWithoutAdvancingCursor(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).UnixMilli()
	svc, err := NewService(ServiceDeps{Now: func() int64 { return now }, Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	bot := baseTriggerBot("cron", nil, nil)
	bot.Triggers = []TriggerSpec{{ID: "cron", Kind: "schedule", Enabled: true, Config: map[string]any{"cron": "* * * * *"}}}
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}
	svc.Scheduler.cooldownEnd[bot.ID] = now + 10_000
	svc.Scheduler.EvalScheduleDue(now)
	if _, found, err := svc.Store.GetTriggerState("sched:cron:cron"); err != nil || found {
		t.Fatalf("rejected admission advanced the schedule: found=%v err=%v", found, err)
	}
	svc.Scheduler.ResetBreaker(bot.ID)
	if _, err := svc.Store.db.Exec(`CREATE TRIGGER reject_run BEFORE INSERT ON bot_runs
  BEGIN SELECT RAISE(ABORT, 'run write failed'); END`); err != nil {
		t.Fatal(err)
	}
	svc.Scheduler.EvalScheduleDue(now + 1000)
	if _, found, err := svc.Store.GetTriggerState("sched:cron:cron"); err != nil || found {
		t.Fatalf("failed run write advanced the schedule: found=%v err=%v", found, err)
	}
	if _, err := svc.Store.db.Exec(`DROP TRIGGER reject_run`); err != nil {
		t.Fatal(err)
	}
	svc.Scheduler.EvalScheduleDue(now + 2000)
	svc.Scheduler.EvalScheduleDue(now + 3000)
	runs, err := svc.Store.ListRuns(bot.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("cron runs = %v, err = %v", runs, err)
	}
}

func TestStartupRecoversRunAfterOldLeaseExpires(t *testing.T) {
	var now atomic.Int64
	now.Store(time.Now().UnixMilli())
	svc, err := NewService(ServiceDeps{Now: now.Load})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	bot := baseTriggerBot("leased", nil, nil)
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.CreateRun(BotRun{ID: "interrupted", BotID: bot.ID, Status: RunRunning, TriggerKind: "manual"}); err != nil {
		t.Fatal(err)
	}
	if claimed, err := svc.Store.ClaimRunLease("interrupted", "old-process", 30_000); err != nil || !claimed {
		t.Fatalf("old lease: claimed=%v, err=%v", claimed, err)
	}
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	run, err := svc.Store.GetRun("interrupted")
	if err != nil || run.LeaseOwner != "old-process" || run.Status != RunRunning {
		t.Fatalf("run was recovered before expiration: %v, %v", run, err)
	}
	now.Add(30_000)
	waitUntil(t, 8*time.Second, func() bool {
		run, _ := svc.Store.GetRun("interrupted")
		return run.Status == RunCompleted
	})
}
