package aisdk

import u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"

// DropHistoryReasoning：历史轮次里助手消息的 reasoning 部分去掉；不改原对象，没有时原样返回。
// 只剥最后一个 user 消息之前的——本轮工具循环的思考要留着：thinking 模式（DeepSeek / Kimi 等）
// 要求带 tool_calls 的 assistant 回传 reasoning_content，剥干净了只能补空串，模型就看不到自己上一步推了什么。
func DropHistoryReasoning(msgs []*u.Obj) []*u.Obj {
	// 本轮起点：最后一个 user 消息之后
	currentTurn := 0
	for i, m := range msgs {
		if m.Get("role") == "user" {
			currentTurn = i + 1
		}
	}
	var out []*u.Obj
	for i, m := range msgs {
		if i >= currentTurn {
			continue
		}
		parts, ok := m.Get("content").([]any)
		if !ok || m.Get("role") != "assistant" {
			continue
		}
		kept := make([]any, 0, len(parts))
		for _, x := range parts {
			if o, ok := x.(*u.Obj); ok && o.Get("type") == "reasoning" {
				continue
			}
			kept = append(kept, x)
		}
		if len(kept) == len(parts) {
			continue
		}
		if out == nil {
			out = append([]*u.Obj{}, msgs...)
		}
		out[i] = m.Clone().Set("content", kept)
	}
	if out == nil {
		return msgs
	}
	return out
}
