package harness

import (
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	maxCompactedThinkingRunes  = 8000
	maxDisplayToolFieldRunes   = 8192
	maxDisplayPlanMarkdownRune = 16384
)

func truncateStringRunes(s string, max int) (string, bool) {
	if max <= 0 || len(s) <= max {
		return s, false
	}
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	r := []rune(s)
	return string(r[:max]) + "…", true
}

func slimObjFieldsForDisplay(ev *util.Obj, limits map[string]int) *util.Obj {
	if ev == nil {
		return nil
	}
	var cloned *util.Obj
	for key, limit := range limits {
		raw, ok := ev.Lookup(key)
		if !ok {
			continue
		}
		s, ok := raw.(string)
		if !ok {
			continue
		}
		if trimmed, changed := truncateStringRunes(s, limit); changed {
			if cloned == nil {
				cloned = ev.Clone()
			}
			cloned.Set(key, trimmed)
		}
	}
	if cloned != nil {
		return cloned
	}
	return ev
}

var (
	traceToolDisplayLimits = map[string]int{
		"input":  maxDisplayToolFieldRunes,
		"output": maxDisplayToolFieldRunes,
		"detail": maxDisplayToolFieldRunes,
		"text":   maxDisplayToolFieldRunes,
	}
	tracePlanDisplayLimits = map[string]int{
		"markdown": maxDisplayPlanMarkdownRune,
	}
	legacyToolDisplayLimits = map[string]int{
		"input":  maxDisplayToolFieldRunes,
		"output": maxDisplayToolFieldRunes,
	}
)

func slimSliceObjsForDisplay(raw any, chooseLimits func(*util.Obj) map[string]int) (any, bool) {
	switch arr := raw.(type) {
	case []any:
		var out []any
		for i, item := range arr {
			ev, _ := item.(*util.Obj)
			limits := chooseLimits(ev)
			slim := ev
			if limits != nil {
				slim = slimObjFieldsForDisplay(ev, limits)
			}
			if slim != ev {
				if out == nil {
					out = make([]any, len(arr))
					copy(out[:i], arr[:i])
				}
				out[i] = slim
			} else if out != nil {
				out[i] = item
			}
		}
		if out != nil {
			return out, true
		}
	case []*util.Obj:
		var out []*util.Obj
		for i, ev := range arr {
			limits := chooseLimits(ev)
			slim := ev
			if limits != nil {
				slim = slimObjFieldsForDisplay(ev, limits)
			}
			if slim != ev {
				if out == nil {
					out = make([]*util.Obj, len(arr))
					copy(out[:i], arr[:i])
				}
				out[i] = slim
			} else if out != nil {
				out[i] = ev
			}
		}
		if out != nil {
			return out, true
		}
	}
	return raw, false
}

// SlimTabMessageForDisplay 返回适合发往视图的只读显示副本，截断 trace / tools 中超大的单字段
// 字符串而不改动底层内存消息；所有字段均未超限时零分配直接返回原指针。
func SlimTabMessageForDisplay(m *util.Obj) *util.Obj {
	if m == nil {
		return nil
	}
	var cloned *util.Obj
	if tr, ok := m.Lookup("trace"); ok {
		if nextTr, changed := slimSliceObjsForDisplay(tr, func(ev *util.Obj) map[string]int {
			if ev == nil {
				return nil
			}
			if str(ev, "type") == "plan" {
				return tracePlanDisplayLimits
			}
			return traceToolDisplayLimits
		}); changed {
			cloned = m.Clone()
			cloned.Set("trace", nextTr)
		}
	}
	if tools, ok := m.Lookup("tools"); ok {
		if nextTools, changed := slimSliceObjsForDisplay(tools, func(ev *util.Obj) map[string]int {
			if ev == nil {
				return nil
			}
			return legacyToolDisplayLimits
		}); changed {
			if cloned == nil {
				cloned = m.Clone()
			}
			cloned.Set("tools", nextTools)
		}
	}
	if cloned != nil {
		return cloned
	}
	return m
}

// SlimTabMessagesForDisplay 对整组 CLI 标签消息做显示级轨迹瘦身（未超限元素零拷贝复用）。
func SlimTabMessagesForDisplay(list []*util.Obj) []*util.Obj {
	if len(list) == 0 {
		return list
	}
	var out []*util.Obj
	for i, m := range list {
		slim := SlimTabMessageForDisplay(m)
		if slim != m {
			if out == nil {
				out = make([]*util.Obj, len(list))
				copy(out[:i], list[:i])
			}
			out[i] = slim
		} else if out != nil {
			out[i] = m
		}
	}
	if out != nil {
		return out
	}
	return list
}

func hasTraceValue(o *util.Obj, k string) bool {
	if o == nil {
		return false
	}
	v, ok := o.Lookup(k)
	if !ok || v == nil {
		return false
	}
	_, undef := v.(util.JSUndefined)
	return !undef
}

func traceTextAtNum(o *util.Obj) float64 {
	if !hasTraceValue(o, "textAt") {
		return 0
	}
	n, _ := util.Num(o.Get("textAt"))
	return n
}

func canMergeThinkingObjs(prev, ev *util.Obj) bool {
	if prev == nil || ev == nil {
		return false
	}
	if prev.Get("type") != "thinking" || ev.Get("type") != "thinking" {
		return false
	}
	return str(prev, "parentId") == str(ev, "parentId") && traceTextAtNum(prev) == traceTextAtNum(ev)
}

func mergeThinkingInto(dst, ev *util.Obj) {
	prevText := str(dst, "text")
	addText := str(ev, "text")
	if addText != "" && utf8.RuneCountInString(prevText) < maxCompactedThinkingRunes {
		dst.Set("text", clisdk.Slice0(prevText+addText, maxCompactedThinkingRunes))
	}
	if !hasTraceValue(dst, "at") && hasTraceValue(ev, "at") {
		dst.Set("at", ev.Get("at"))
	}
	if hasTraceValue(ev, "endedAt") {
		dst.Set("endedAt", ev.Get("endedAt"))
		return
	}
	var latest any
	switch {
	case hasTraceValue(ev, "lastAt"):
		latest = ev.Get("lastAt")
	case hasTraceValue(ev, "at"):
		latest = ev.Get("at")
	}
	if latest != nil && (!hasTraceValue(dst, "at") || dst.Get("at") != latest) {
		dst.Set("lastAt", latest)
	}
}

// appendPartTraceEvent 向进行中的回合轨迹追加事件；相邻同段 thinking 碎片就地合并以控制内存。
func appendPartTraceEvent(events []*util.Obj, ev *util.Obj) []*util.Obj {
	if ev == nil {
		return events
	}
	if n := len(events); n > 0 && canMergeThinkingObjs(events[n-1], ev) {
		mergeThinkingInto(events[n-1], ev)
		return events
	}
	if ev.Get("type") == "thinking" {
		return append(events, ev.Clone())
	}
	return append(events, ev)
}

// compactMessageListTraces 合并已落盘 CLI 消息轨迹里的相邻同段 thinking 碎片（无碎片时零分配跳过）。
func compactMessageListTraces(list []*util.Obj) {
	for _, m := range list {
		if m == nil {
			continue
		}
		raw, ok := m.Get("trace").([]any)
		if !ok || len(raw) < 2 {
			continue
		}
		hasAdjacent := false
		for i := 1; i < len(raw); i++ {
			a, _ := raw[i-1].(*util.Obj)
			b, _ := raw[i].(*util.Obj)
			if canMergeThinkingObjs(a, b) {
				hasAdjacent = true
				break
			}
		}
		if !hasAdjacent {
			continue
		}
		out := make([]any, 0, len(raw))
		var cur *util.Obj
		for _, item := range raw {
			ev, _ := item.(*util.Obj)
			if ev == nil || ev.Get("type") != "thinking" {
				cur = nil
				out = append(out, item)
				continue
			}
			if cur != nil && canMergeThinkingObjs(cur, ev) {
				mergeThinkingInto(cur, ev)
				continue
			}
			cur = ev.Clone()
			out = append(out, cur)
		}
		m.Set("trace", out)
	}
}
