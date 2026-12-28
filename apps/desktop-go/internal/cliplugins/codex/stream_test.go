package codex

import (
	"strings"
	"testing"
)

func TestParseLineExtractsTurnFailedObjectMessage(t *testing.T) {
	evs := ParseLine(`{"type":"turn.failed","error":{"message":"stream disconnected before completion: connection reset by peer"}}`)
	if len(evs) != 1 || evs[0].Get("type") != "error" ||
		evs[0].Get("message") != "stream disconnected before completion: connection reset by peer" {
		t.Fatalf("got %v", evs)
	}
}

func TestParseLineMcpToolCallEmitsImageOnce(t *testing.T) {
	line := `{"type":"item.completed","item":{"type":"mcp_tool_call","id":"mcp-1","server":"browser","tool":"screenshot","status":"completed","result":{"content":[{"type":"image","mimeType":"image/png","data":"iVBORw0KGgo="}]}}}`
	evs := ParseLine(line)
	var toolCount, imageCount int
	for _, ev := range evs {
		switch ev.Get("type") {
		case "tool":
			toolCount++
		case "text-delta":
			if txt, _ := ev.Get("text").(string); strings.Contains(txt, "data:image/png;base64,iVBORw0KGgo=") {
				imageCount++
			}
		}
	}
	if toolCount != 1 {
		t.Fatalf("expected 1 tool event, got %d (%v)", toolCount, evs)
	}
	if imageCount != 1 {
		t.Fatalf("expected 1 image text-delta event, got %d (%v)", imageCount, evs)
	}
}
