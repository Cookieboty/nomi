package cli

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// MergeAssistantText = mergeAssistantText（kind "segment" | "final"）。
func MergeAssistantText(prev, incoming string, breaks []float64, kind string) (string, []float64) {
	cp := append([]float64{}, breaks...)
	next := incoming
	if util.JSTrim(next) == "" {
		return prev, cp
	}
	if prev == "" {
		return next, cp
	}
	if next == prev || strings.HasSuffix(prev, next) {
		return prev, cp
	}
	if strings.HasPrefix(next, prev) {
		return next, cp
	}
	if kind == "final" && strings.Contains(prev, util.JSTrim(next)) {
		return prev, cp
	}
	return prev + "\n\n" + next, append(cp, float64(util.UTF16Len(prev)+2))
}

// FoldAssistantEvent = foldAssistantEvent（ev 为 HarnessEvent 对象；需要改动时返回浅拷贝）。
func FoldAssistantEvent(prev string, breaks []float64, ev *util.Obj) (string, []float64, *util.Obj) {
	t, _ := ev.Get("type").(string)
	text, _ := ev.Get("text").(string)
	switch {
	case t == "text-delta":
		return prev + text, append([]float64{}, breaks...), ev
	case t == "text" || t == "done":
		kind := "segment"
		if t == "done" {
			kind = "final"
		}
		s, b := MergeAssistantText(prev, text, breaks, kind)
		return s, b, ev
	case (t == "tool" || t == "thinking" || t == "interject" || t == "system" || t == "agent-text" || t == "agent-input" || t == "plan") && isUndefined(ev, "textAt"):
		c := ev.Clone()
		c.Set("textAt", float64(util.UTF16Len(prev)))
		return prev, append([]float64{}, breaks...), c
	}
	return prev, append([]float64{}, breaks...), ev
}

// TextCursor 是流式累加助手正文、断点及 UTF-16 长度的可变光标，避免每 token O(N^2) 拼接与切片拷贝。
type TextCursor struct {
	sb       strings.Builder
	utf16Len int
	breaks   []float64
}

func (c *TextCursor) String() string    { return c.sb.String() }
func (c *TextCursor) UTF16Len() int     { return c.utf16Len }
func (c *TextCursor) Breaks() []float64 { return append([]float64{}, c.breaks...) }

func (c *TextCursor) Reset(s string) {
	c.sb.Reset()
	c.sb.WriteString(s)
	c.utf16Len = util.UTF16Len(s)
}

func (c *TextCursor) Fold(ev *util.Obj) *util.Obj {
	t, _ := ev.Get("type").(string)
	text, _ := ev.Get("text").(string)
	switch {
	case t == "text-delta":
		if text != "" {
			c.sb.WriteString(text)
			c.utf16Len += util.UTF16Len(text)
		}
		return ev
	case t == "text" || t == "done":
		kind := "segment"
		if t == "done" {
			kind = "final"
		}
		prev := c.sb.String()
		s, b := MergeAssistantText(prev, text, c.breaks, kind)
		c.breaks = b
		if s != prev {
			if strings.HasPrefix(s, prev) {
				tail := s[len(prev):]
				c.sb.WriteString(tail)
				c.utf16Len += util.UTF16Len(tail)
			} else {
				c.Reset(s)
			}
		}
		return ev
	case (t == "tool" || t == "thinking" || t == "interject" || t == "system" || t == "agent-text" || t == "agent-input" || t == "plan") && isUndefined(ev, "textAt"):
		cl := ev.Clone()
		cl.Set("textAt", float64(c.utf16Len))
		return cl
	}
	return ev
}

// isUndefined：o[k] === undefined（缺失或显式 undefined；null 不算）。
func isUndefined(o *util.Obj, k string) bool {
	v, ok := o.Lookup(k)
	if !ok {
		return true
	}
	_, u := v.(util.JSUndefined)
	return u
}
