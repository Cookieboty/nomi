package claudert

import (
	"strings"
	"testing"
)

func TestDisallowedNativeTools(t *testing.T) {
	withMCP := disallowedNativeTools(true)
	for _, name := range []string{
		"Task", "Workflow", "ListAgents", "SendMessage", "TaskStop",
		"Monitor", "ScheduleWakeup", "CronCreate", "CronDelete", "CronList",
	} {
		if !strings.Contains(withMCP, name) {
			t.Fatalf("disallowed tools missing %q: %s", name, withMCP)
		}
	}
	if strings.Contains(withMCP, "mcp__*") {
		t.Fatalf("bridged MCP must not be disabled: %s", withMCP)
	}
	without := disallowedNativeTools(false)
	if !strings.Contains(without, "mcp__*") {
		t.Fatalf("unbridged MCP must be disabled: %s", without)
	}
}
