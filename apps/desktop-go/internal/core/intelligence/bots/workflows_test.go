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
