package tasks

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

func shortN(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func delegateBaseToolName(name string) string {
	if i := strings.LastIndex(name, "__"); i >= 0 {
		return name[i+2:]
	}
	if i := strings.LastIndex(name, ":"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func isStructuredDelegateTool(name string) bool {
	base := delegateBaseToolName(name)
	return base == "delegate_to_cli" || base == "delegate_to_nomi"
}

func clipStringField(m map[string]any, key string, limit int) {
	if s, ok := m[key].(string); ok {
		m[key] = shortN(s, limit)
	}
}

func clipSliceField(m map[string]any, key string, limit int) {
	if arr, ok := m[key].([]any); ok && len(arr) > limit {
		m[key] = arr[:limit]
	}
}

func compactToolInputForTrace(toolName, raw string) string {
	if !isStructuredDelegateTool(toolName) {
		return shortN(raw, 400)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
		return shortN(raw, 2000)
	}
	clipStringField(obj, "goal", 1200)
	clipStringField(obj, "done_when", 600)
	clipStringField(obj, "out_of_scope", 600)
	clipStringField(obj, "context", 800)
	b, err := json.Marshal(obj)
	if err != nil {
		return shortN(raw, 2000)
	}
	return string(b)
}

func compactToolOutputForTrace(toolName, raw string) string {
	if !isStructuredDelegateTool(toolName) {
		return shortN(raw, 400)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
		return shortN(raw, 4000)
	}
	if data, ok := obj["data"].(map[string]any); ok && data != nil {
		clipStringField(data, "summary", 3000)
		clipStringField(data, "isolationNote", 400)
		clipStringField(data, "error", 800)
		clipSliceField(data, "changedFiles", 50)
		clipSliceField(data, "conflictedFiles", 50)
		if rep, ok := data["report"].(map[string]any); ok && rep != nil {
			clipStringField(rep, "done", 3000)
			clipStringField(rep, "unfinished", 800)
			clipStringField(rep, "needsUser", 800)
			clipSliceField(rep, "changedFiles", 50)
		}
	}
	if errObj, ok := obj["error"].(map[string]any); ok && errObj != nil {
		clipStringField(errObj, "message", 800)
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return shortN(raw, 4000)
	}
	return string(b)
}
