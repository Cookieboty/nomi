package shellhandlers

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

// displayTraceFieldMax：display / 发送前轨迹瘦身时，工具 input/output 等大字段最多保留这么多 rune。
const displayTraceFieldMax = 2048

// displayMaxTraceEvents：display 视图下单条消息合并相邻思考碎片后最多保留的尾部轨迹事件数。
const displayMaxTraceEvents = 1000

// slimMessagesForView：display 去掉 steps 并截断轨迹大字段；full 对最近一次有效压缩之前剥离旧 steps（当前窗口仍保留完整 steps）。
func slimMessagesForView(msgs []json.RawMessage, view string) []json.RawMessage {
	if len(msgs) == 0 {
		return msgs
	}
	if view != "display" {
		out, _ := convstore.StripStepsBeforeLastCompaction(msgs)
		return out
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
	if json.Unmarshal(raw, &arr) != nil || len(arr) == 0 {
		return raw
	}
	merged := mergeDisplayThinkingEvents(arr)
	if len(merged) > displayMaxTraceEvents {
		merged = merged[len(merged)-displayMaxTraceEvents:]
	}
	for _, ev := range merged {
		for _, key := range []string{"input", "output", "detail", "text", "markdown"} {
			if v, ok := ev[key]; ok {
				ev[key] = truncateJSONString(v, displayTraceFieldMax)
			}
		}
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return raw
	}
	return b
}

type displayThinkingAccum struct {
	base        map[string]json.RawMessage
	parentKey   string
	textAtKey   string
	sb          strings.Builder
	runes       int
	textCapped  bool
	hasAt       bool
	atRaw       json.RawMessage
	hasEndedAt  bool
	endedAtRaw  json.RawMessage
	hasLatestAt bool
	latestAtRaw json.RawMessage
	count       int
}

func traceJSONString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func isJSONNullOrEmpty(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

func traceEventType(ev map[string]json.RawMessage) string {
	s, _ := traceJSONString(ev["type"])
	return s
}

func traceParentKey(ev map[string]json.RawMessage) string {
	raw, ok := ev["parentId"]
	if !ok || isJSONNullOrEmpty(raw) {
		return ""
	}
	if s, ok := traceJSONString(raw); ok {
		if s == "" {
			return ""
		}
		return "s:" + s
	}
	return "r:" + string(bytes.TrimSpace(raw))
}

func traceTextAtKey(ev map[string]json.RawMessage) string {
	raw, ok := ev["textAt"]
	if !ok || isJSONNullOrEmpty(raw) {
		return "0"
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil {
		return strconv.FormatFloat(n, 'g', -1, 64)
	}
	return string(bytes.TrimSpace(raw))
}

func firstNonNullField(ev map[string]json.RawMessage, keys ...string) (json.RawMessage, bool) {
	for _, k := range keys {
		if v, ok := ev[k]; ok && !isJSONNullOrEmpty(v) {
			return v, true
		}
	}
	return nil, false
}

func (a *displayThinkingAccum) appendText(raw json.RawMessage) {
	if a.textCapped {
		return
	}
	s, ok := traceJSONString(raw)
	if !ok || s == "" {
		return
	}
	rc := utf8.RuneCountInString(s)
	if a.runes+rc <= displayTraceFieldMax {
		a.sb.WriteString(s)
		a.runes += rc
		return
	}
	remain := displayTraceFieldMax - a.runes
	for _, r := range s {
		if remain <= 0 {
			break
		}
		a.sb.WriteRune(r)
		a.runes++
		remain--
	}
	a.textCapped = true
}

func (a *displayThinkingAccum) build() map[string]json.RawMessage {
	if a.count == 1 {
		return a.base
	}
	out := make(map[string]json.RawMessage, len(a.base)+2)
	for k, v := range a.base {
		out[k] = v
	}
	text := a.sb.String()
	if a.textCapped {
		text += "…"
	}
	if tb, err := json.Marshal(text); err == nil {
		out["text"] = tb
	}
	if a.hasAt {
		out["at"] = a.atRaw
	}
	// 只有原始片段显式带有 endedAt 时才保留 endedAt；其余只记录 lastAt，避免破坏前端 explicitEnd 语义。
	if a.hasEndedAt {
		out["endedAt"] = a.endedAtRaw
	} else {
		delete(out, "endedAt")
		if a.hasLatestAt && (!a.hasAt || !bytes.Equal(bytes.TrimSpace(a.latestAtRaw), bytes.TrimSpace(a.atRaw))) {
			out["lastAt"] = a.latestAtRaw
		}
	}
	return out
}

func mergeDisplayThinkingEvents(arr []map[string]json.RawMessage) []map[string]json.RawMessage {
	out := make([]map[string]json.RawMessage, 0, min(len(arr), displayMaxTraceEvents))
	var acc *displayThinkingAccum
	flush := func() {
		if acc != nil {
			out = append(out, acc.build())
			acc = nil
		}
	}
	for _, ev := range arr {
		if ev == nil || traceEventType(ev) != "thinking" {
			flush()
			out = append(out, ev)
			continue
		}
		pk := traceParentKey(ev)
		tk := traceTextAtKey(ev)
		if acc != nil && acc.parentKey == pk && acc.textAtKey == tk {
			acc.count++
			acc.appendText(ev["text"])
			if !acc.hasAt {
				if at, ok := firstNonNullField(ev, "at"); ok {
					acc.hasAt = true
					acc.atRaw = at
				}
			}
			if ended, ok := firstNonNullField(ev, "endedAt"); ok {
				acc.hasEndedAt = true
				acc.endedAtRaw = ended
			}
			if latest, ok := firstNonNullField(ev, "endedAt", "lastAt", "at"); ok {
				acc.hasLatestAt = true
				acc.latestAtRaw = latest
			}
			continue
		}
		flush()
		acc = &displayThinkingAccum{
			base:      ev,
			parentKey: pk,
			textAtKey: tk,
			count:     1,
		}
		acc.appendText(ev["text"])
		if at, ok := firstNonNullField(ev, "at"); ok {
			acc.hasAt = true
			acc.atRaw = at
		}
		if ended, ok := firstNonNullField(ev, "endedAt"); ok {
			acc.hasEndedAt = true
			acc.endedAtRaw = ended
		}
		if latest, ok := firstNonNullField(ev, "endedAt", "lastAt", "at"); ok {
			acc.hasLatestAt = true
			acc.latestAtRaw = latest
		}
	}
	flush()
	return out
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
