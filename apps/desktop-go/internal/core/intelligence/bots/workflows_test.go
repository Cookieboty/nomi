package bots

import (
	"testing"
	"time"
)

func TestWorkflowScheduleAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).UnixMilli()
	svc, err := NewService(ServiceDeps{Now: func() int64 { return now }, Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	bot := baseTriggerBot("team", nil, nil)
	bot.Triggers = []TriggerSpec{{ID: "tr1", Kind: "schedule", Enabled: true, Config: map[string]any{"cron": "* * * * *"}}}
	bot.Workflows = []Workflow{{ID: "reports", Name: "Reports", Playbook: bot.Playbook, Triggers: bot.Triggers}}
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}
	svc.Scheduler.EvalScheduleDue(now)
	svc.Scheduler.EvalScheduleDue(now + 1000)
	runs, err := svc.ListRuns(bot.ID, 10)
	if err != nil || len(runs) != 2 || runs[0].WorkflowID == runs[1].WorkflowID || (runs[0].WorkflowID != "reports" && runs[1].WorkflowID != "reports") {
		t.Fatalf("unexpected scheduled runs: %+v %v", runs, err)
	}
	bot.Workflows[0].Name = " TEAM "
	if _, err := svc.UpdateBot(bot); err == nil {
		t.Fatal("accepted duplicate workflow name")
	}
	bot.Workflows[0].Name = "Reports"
	bot.Workflows[0].Playbook = PlaybookDAG{}
	if _, err := svc.UpdateBot(bot); err == nil {
		t.Fatal("accepted invalid additional DAG")
	}
}

func TestHydrateRunWorkflowNameReflectsRename(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).UnixMilli()
	svc, err := NewService(ServiceDeps{Now: func() int64 { return now }, Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	bot := baseTriggerBot("bot-rename", nil, nil)
	bot.Name = "Bot 1"
	bot.Workflows = []Workflow{{ID: "reports", Name: "Old Reports", Playbook: bot.Playbook, Triggers: bot.Triggers}}
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}
	primaryRun, err := svc.TriggerManual(bot.ID, map[string]any{"message": "hi"})
	if err != nil {
		t.Fatal(err)
	}
	wfRun, err := svc.EnqueueTrigger(TriggerEvent{BotID: bot.ID, WorkflowID: "reports", TriggerKind: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	bot.Name = "发布助手"
	bot.Workflows[0].Name = "周报助手"
	if _, err := svc.UpdateBot(bot); err != nil {
		t.Fatal(err)
	}
	runs, err := svc.ListRuns(bot.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]BotRun{}
	for _, r := range runs {
		byID[r.ID] = r
	}
	if got := byID[primaryRun.ID].WorkflowName; got != "发布助手" {
		t.Fatalf("ListRuns primary WorkflowName = %q, want 发布助手", got)
	}
	if got := byID[wfRun.ID].WorkflowName; got != "周报助手" {
		t.Fatalf("ListRuns workflow WorkflowName = %q, want 周报助手", got)
	}
	detail, err := svc.GetRunDetail(primaryRun.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Run.WorkflowName != "发布助手" {
		t.Fatalf("GetRunDetail primary WorkflowName = %q, want 发布助手", detail.Run.WorkflowName)
	}
}
