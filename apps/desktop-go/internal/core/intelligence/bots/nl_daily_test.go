package bots

import (
	"context"
	"testing"
)

func TestPromptClockAndIssueSource(t *testing.T) {
	for input, want := range map[string]string{"每天早上九点整理昨天的 GitHub Issues": "0 9 * * *", "每日 18:25 生成日报": "25 18 * * *", "每天晚上八点半提醒我": "30 20 * * *", "Every day at 3:15 pm summarize": "15 15 * * *", "每天 5 个任务": "", "每天 25:66": ""} {
		if got := dailyClock(input); got != want {
			t.Errorf("%q: %q, want %q", input, got, want)
		}
	}
	b, v, err := CompilePromptToDAG(context.Background(), "每天早上九点整理昨天的 GitHub Issues", nil)
	if err != nil || !v.Valid || b.Enabled || b.Triggers[0].Kind != "schedule" || b.Triggers[0].Config["cron"] != "0 9 * * *" || len(b.Capabilities.Connections) != 0 || b.Playbook.Nodes[1].Config["action"] != "github.read" || len(v.Issues) == 0 {
		t.Fatalf("unexpected %v: %+v %+v", err, b, v)
	}
}

func TestPromptClockFallbackOnMissedTrigger(t *testing.T) {
	b, v, err := CompilePromptToDAG(context.Background(), "每天早上九点汇总最近的 GitHub Issues", func(context.Context, string, string) (string, error) {
		return `{"name":"Events","triggers":[{"id":"tr","kind":"github","enabled":true}],"playbook":{"schemaVersion":1,"nodes":[{"id":"in","type":"trigger"},{"id":"ai","type":"llm","config":{"prompt":"summarize"}}],"edges":[{"id":"e","source":"in","target":"ai"}]}}`, nil
	})
	if err != nil || !v.Valid || b.Triggers[0].Kind != "schedule" || b.SchedulePolicy.Mode != ScheduleSerial || b.Playbook.Nodes[1].Config["action"] != "github.read" {
		t.Fatalf("missed daily read: %+v %v", b, err)
	}
}

func TestCompilePromptRejectsTriggerOnlySpec(t *testing.T) {
	rawTriggerOnly := `{"name":"Empty","triggers":[{"id":"tr","kind":"manual","enabled":true}],"playbook":{"schemaVersion":1,"nodes":[{"id":"t","type":"trigger"}],"edges":[]}}`
	if _, reason, ok := PreviewCompiledSpec("summarize notes", rawTriggerOnly); ok || reason == "" {
		t.Fatalf("expected PreviewCompiledSpec to reject trigger-only DAG, got ok=%v reason=%q", ok, reason)
	}
	b, v, err := CompilePromptToDAG(context.Background(), "summarize notes", func(context.Context, string, string) (string, error) {
		return rawTriggerOnly, nil
	})
	if err != nil || !v.Valid {
		t.Fatalf("expected fallback valid spec, got err=%v val=%+v", err, v)
	}
	if !DAGHasExecutableSteps(b.Playbook) {
		t.Fatalf("expected fallback spec to contain executable steps, got %+v", b.Playbook)
	}
	foundFallback := false
	for _, iss := range v.Issues {
		if iss.Code == "nl_compile_fallback" {
			foundFallback = true
			break
		}
	}
	if !foundFallback {
		t.Fatalf("expected nl_compile_fallback warning, got %+v", v.Issues)
	}
}
