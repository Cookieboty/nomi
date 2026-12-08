package shellhandlers

import (
	"encoding/json"
	"unicode/utf8"
)

// displayTraceFieldMax：display / 发送前轨迹瘦身时，工具 input/output 等大字段最多保留这么多 rune。
const displayTraceFieldMax = 2048

// slimMessagesForView：display 去掉 steps 并截断轨迹大字段；full 原样。
func slimMessagesForView(msgs []json.RawMessage, view string) []json.RawMessage {
	if view != "display" || len(msgs) == 0 {
		return msgs
	}
	out := make([]json.RawMessage, len(msgs))
	for i, m := range msgs {
		out[i] = slimMessageForDisplay(m)
	}
	return out
}

func slimMessageForDisplay(raw json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return raw
	}
	delete(obj, "steps")
	if t, ok := obj["trace"]; ok {
		obj["trace"] = slimTraceJSON(t)
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return b
}

func slimTraceJSON(raw json.RawMessage) json.RawMessage {
	var arr []map[string]json.RawMessage
	if json.Unmarshal(raw, &arr) != nil {
		return raw
	}
	for _, ev := range arr {
		for _, key := range []string{"input", "output", "detail", "text", "markdown"} {
			if v, ok := ev[key]; ok {
				ev[key] = truncateJSONString(v, displayTraceFieldMax)
			}
		}
	}
	b, err := json.Marshal(arr)
	if err != nil {
		return raw
	}
	return b
}

func truncateJSONString(raw json.RawMessage, maxRunes int) json.RawMessage {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return raw
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return raw
	}
	r := []rune(s)
	trimmed := string(r[:maxRunes]) + "…"
	b, err := json.Marshal(trimmed)
	if err != nil {
		return raw
	}
	return b
}

// fitMessageBytes：从窗口头部丢掉更早消息直到不超过 maxBytes（至少留 1 条）。
// dropped 是从头部裁掉的条数。
func fitMessageBytes(msgs []json.RawMessage, maxBytes int) (out []json.RawMessage, dropped int, truncated bool) {
	if maxBytes <= 0 || len(msgs) == 0 {
		return msgs, 0, false
	}
	n := 0
	for _, m := range msgs {
		n += len(m) + 1
	}
	if n <= maxBytes {
		return msgs, 0, false
	}
	start := 0
	for start < len(msgs)-1 && n > maxBytes {
		n -= len(msgs[start]) + 1
		start++
	}
	return msgs[start:], start, start > 0
}

func messageBytes(msgs []json.RawMessage) int {
	n := 0
	for _, m := range msgs {
		n += len(m) + 1
	}
	return n
}
