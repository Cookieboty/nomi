package harness

import (
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const maxCompactedThinkingRunes = 8000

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
