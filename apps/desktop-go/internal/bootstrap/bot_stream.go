package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
)

const (
	botTraceMaxEvents = 160
	botTraceFieldCap  = 4000
)

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func clipUTF16(s string, maxUnits int) string {
	if maxUnits <= 0 || len(s) == 0 {
		return ""
	}
	if len(s) <= maxUnits {
		return s
	}
	var units int
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if units+w > maxUnits {
			return s[:i] + "…"
		}
		units += w
	}
	return s
}

func cloneTraceEvent(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (a *bootstrapApp) emitBotRunStream(payload map[string]any) {
	if a == nil || a.router == nil || payload == nil {
		return
	}
	a.router.EmitTo("bots.runStream", payload, "chat")
}

type botPendingTool struct {
	id       string
	name     string
	args     strings.Builder
	textAt   int
	at       int64
	sent     bool
	traceIdx int
}

type botStreamCollector struct {
	app    *bootstrapApp
	botID  string
	runID  string
	nodeID string

	content      strings.Builder
	textLen      int
	model        string
	usage        *blm.ChatUsage
	finishReason string
	streamErr    error

	trace           []map[string]any
	openThinkingIdx int
	thinkingBuf     strings.Builder
	thinkingTextAt  int
	thinkingAt      int64

	pendingByIdx map[int]*botPendingTool
	pendingByID  map[string]*botPendingTool
	seq          int
}

func newBotStreamCollector(app *bootstrapApp, botID, runID, nodeID string) *botStreamCollector {
	return &botStreamCollector{
		app:             app,
		botID:           botID,
		runID:           runID,
		nodeID:          nodeID,
		openThinkingIdx: -1,
		pendingByIdx:    map[int]*botPendingTool{},
		pendingByID:     map[string]*botPendingTool{},
	}
}

func (s *botStreamCollector) base(kind string) map[string]any {
	m := map[string]any{
		"runId": s.runID,
		"botId": s.botID,
		"kind":  kind,
	}
	if s.nodeID != "" {
		m["nodeId"] = s.nodeID
	}
	return m
}

func (s *botStreamCollector) emitReset() {
	if s.runID == "" || s.botID == "" {
		return
	}
	s.app.emitBotRunStream(s.base("reset"))
}

func (s *botStreamCollector) emitDelta(delta string) {
	if delta == "" {
		return
	}
	p := s.base("delta")
	p["text"] = delta
	s.app.emitBotRunStream(p)
}

func (s *botStreamCollector) emitThinking(active bool) {
	p := s.base("thinking")
	p["active"] = active
	s.app.emitBotRunStream(p)
}

func (s *botStreamCollector) emitTrace(evt map[string]any) {
	p := s.base("trace")
	p["event"] = cloneTraceEvent(evt)
	s.app.emitBotRunStream(p)
}

func (s *botStreamCollector) appendTrace(evt map[string]any) {
	if len(s.trace) < botTraceMaxEvents {
		s.trace = append(s.trace, cloneTraceEvent(evt))
	}
	s.emitTrace(evt)
}

func (s *botStreamCollector) ensurePending(idx int, id, name string, nowMs int64) *botPendingTool {
	pt := s.pendingByIdx[idx]
	if pt != nil && id != "" && pt.id != "" && pt.id != id {
		pt = nil
	}
	if pt == nil && id != "" {
		pt = s.pendingByID[id]
	}
	if pt == nil {
		pt = &botPendingTool{
			id:       id,
			name:     name,
			textAt:   s.textLen,
			at:       nowMs,
			traceIdx: -1,
		}
		s.pendingByIdx[idx] = pt
	}
	if id != "" && pt.id != id {
		pt.id = id
	}
	if pt.id != "" {
		s.pendingByID[pt.id] = pt
	}
	if name != "" {
		pt.name = name
	}
	return pt
}

func (s *botStreamCollector) onChunk(ch blm.ChatChunk) {
	nowMs := time.Now().UnixMilli()
	switch ch.Type {
	case "delta":
		if ch.Content == "" {
			return
		}
		s.openThinkingIdx = -1
		s.content.WriteString(ch.Content)
		s.textLen += utf16Len(ch.Content)
		s.emitDelta(ch.Content)

	case "reasoning":
		switch ch.Phase {
		case "start":
			s.thinkingBuf.Reset()
			s.thinkingTextAt = s.textLen
			s.thinkingAt = nowMs
			s.openThinkingIdx = len(s.trace)
			s.emitThinking(true)
			return
		case "end":
			s.emitThinking(false)
			s.openThinkingIdx = -1
			return
		}
		if ch.Content == "" {
			return
		}
		if s.openThinkingIdx < 0 {
			s.thinkingBuf.Reset()
			s.thinkingTextAt = s.textLen
			s.thinkingAt = nowMs
			s.openThinkingIdx = len(s.trace)
			s.emitThinking(true)
		}
		if s.thinkingBuf.Len() < botTraceFieldCap*4 {
			s.thinkingBuf.WriteString(ch.Content)
		}
		evt := map[string]any{
			"type":   "thinking",
			"text":   clipUTF16(s.thinkingBuf.String(), botTraceFieldCap),
			"at":     s.thinkingAt,
			"textAt": s.thinkingTextAt,
		}
		if s.openThinkingIdx < len(s.trace) {
			s.trace[s.openThinkingIdx] = cloneTraceEvent(evt)
		} else if len(s.trace) < botTraceMaxEvents {
			s.trace = append(s.trace, cloneTraceEvent(evt))
		}
		s.emitTrace(evt)

	case "tool_call.delta":
		s.openThinkingIdx = -1
		idx := int(ch.Index)
		id := ""
		if ch.ID != nil {
			id = *ch.ID
		}
		name := ""
		if ch.Name != nil {
			name = *ch.Name
		}
		pt := s.ensurePending(idx, id, name, nowMs)
		if ch.ArgumentsJSON != nil && pt.args.Len() < botTraceFieldCap*4 {
			pt.args.WriteString(*ch.ArgumentsJSON)
		}
		if !pt.sent && pt.name != "" {
			if pt.id == "" {
				s.seq++
				pt.id = fmt.Sprintf("bot_tc_%s_%d", s.nodeID, s.seq)
				s.pendingByID[pt.id] = pt
			}
			pt.sent = true
			startEvt := map[string]any{
				"type":   "tool",
				"id":     pt.id,
				"name":   pt.name,
				"status": "start",
				"at":     pt.at,
				"textAt": pt.textAt,
			}
			if raw := pt.args.String(); raw != "" {
				startEvt["input"] = clipUTF16(raw, botTraceFieldCap)
			}
			prevLen := len(s.trace)
			s.appendTrace(startEvt)
			if len(s.trace) > prevLen {
				pt.traceIdx = len(s.trace) - 1
			}
		} else if pt.sent && ch.ArgumentsJSON != nil {
			if raw := strings.TrimSpace(pt.args.String()); raw != "" && json.Valid([]byte(raw)) {
				startEvt := map[string]any{
					"type":   "tool",
					"id":     pt.id,
					"name":   pt.name,
					"status": "start",
					"input":  clipUTF16(raw, botTraceFieldCap),
					"at":     pt.at,
					"textAt": pt.textAt,
				}
				if pt.traceIdx >= 0 && pt.traceIdx < len(s.trace) {
					s.trace[pt.traceIdx] = cloneTraceEvent(startEvt)
				}
				s.emitTrace(startEvt)
			}
		}

	case "tool_call.result":
		s.openThinkingIdx = -1
		id := ""
		if ch.ID != nil {
			id = *ch.ID
		}
		name := ""
		if ch.Name != nil {
			name = *ch.Name
		}
		var pt *botPendingTool
		if id != "" {
			pt = s.pendingByID[id]
		}
		if pt == nil {
			s.seq++
			if id == "" {
				id = fmt.Sprintf("bot_tc_%s_%d", s.nodeID, s.seq)
			}
			pt = &botPendingTool{id: id, name: name, textAt: s.textLen, at: nowMs}
		} else if name != "" {
			pt.name = name
		}
		input := clipUTF16(pt.args.String(), botTraceFieldCap)
		if !pt.sent && pt.name != "" {
			pt.sent = true
			startEvt := map[string]any{
				"type":   "tool",
				"id":     pt.id,
				"name":   pt.name,
				"status": "start",
				"at":     pt.at,
				"textAt": pt.textAt,
			}
			if input != "" {
				startEvt["input"] = input
			}
			s.appendTrace(startEvt)
		}
		status := "done"
		errText := ""
		if ch.Error != nil && *ch.Error != "" {
			status = "error"
			errText = clipUTF16(*ch.Error, botTraceFieldCap)
		}
		outText := ""
		if ch.Output != nil && *ch.Output != "" {
			outText = clipUTF16(*ch.Output, botTraceFieldCap)
		}
		resEvt := map[string]any{
			"type":   "tool",
			"id":     pt.id,
			"name":   pt.name,
			"status": status,
			"at":     nowMs,
			"textAt": pt.textAt,
		}
		if input != "" {
			resEvt["input"] = input
		}
		if outText != "" {
			resEvt["output"] = outText
		}
		if errText != "" {
			resEvt["error"] = errText
		}
		s.appendTrace(resEvt)
		delete(s.pendingByID, pt.id)
		for k, v := range s.pendingByIdx {
			if v == pt {
				delete(s.pendingByIdx, k)
			}
		}

	case "usage":
		if ch.Usage != nil {
			u := *ch.Usage
			s.usage = &u
		}
		if ch.ResponseModel != nil && *ch.ResponseModel != "" {
			s.model = *ch.ResponseModel
		} else if ch.Model != nil && *ch.Model != "" {
			s.model = *ch.Model
		}

	case "done":
		s.finishReason = ch.FinishReason

	case "error":
		if ch.Error != nil && *ch.Error != "" {
			s.streamErr = fmt.Errorf("%s", *ch.Error)
		}
	}
}

func (s *botStreamCollector) response(fallbackModel string) *blm.ChatResponse {
	model := s.model
	if model == "" {
		model = fallbackModel
	}
	return &blm.ChatResponse{
		Model:        model,
		Content:      s.content.String(),
		FinishReason: s.finishReason,
		Usage:        s.usage,
	}
}

func isUnexpectedStreamErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unexpected stream")
}

func ensureBotChatUsage(resp *blm.ChatResponse, opts *facade.ChatStreamOptions, trace []map[string]any) {
	if resp == nil {
		return
	}
	if resp.Usage != nil && (resp.Usage.PromptTokens > 0 || resp.Usage.CompletionTokens > 0 || resp.Usage.TotalTokens > 0) {
		if resp.Usage.TotalTokens == 0 {
			resp.Usage.TotalTokens = resp.Usage.PromptTokens + resp.Usage.CompletionTokens
		}
		return
	}
	if strings.TrimSpace(resp.Content) == "" && len(trace) == 0 {
		return
	}
	var basePrompt float64
	if opts != nil {
		for _, m := range opts.Messages {
			basePrompt += facade.EstimateMessageTokens(m)
		}
	}
	var toolDoneCount int
	var toolInTok, toolOutTok, thinkTok float64
	for _, ev := range trace {
		switch ev["type"] {
		case "thinking":
			if s, ok := ev["text"].(string); ok {
				thinkTok += facade.EstimateTokens(s)
			}
		case "tool":
			status, _ := ev["status"].(string)
			if status == "done" || status == "error" {
				toolDoneCount++
				if s, ok := ev["input"].(string); ok {
					toolInTok += facade.EstimateTokens(s)
				}
				if s, ok := ev["output"].(string); ok {
					toolOutTok += facade.EstimateTokens(s)
				}
				if s, ok := ev["error"].(string); ok {
					toolOutTok += facade.EstimateTokens(s)
				}
			}
		}
	}
	turns := float64(1 + toolDoneCount)
	inTok := math.Round(basePrompt*turns + toolOutTok)
	outTok := math.Round(facade.EstimateTokens(resp.Content) + thinkTok + toolInTok)
	if inTok == 0 && outTok == 0 {
		outTok = 1
	}
	resp.Usage = &blm.ChatUsage{
		PromptTokens:     inTok,
		CompletionTokens: outTok,
		TotalTokens:      inTok + outTok,
	}
}

func contextAbortErr(ctx context.Context) error {
	if ctx == nil || ctx.Err() == nil {
		return nil
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return ctx.Err()
}

// streamBotAgent executes an agent call via AgentStream, collecting a bounded
// HarnessTraceEvent trace while emitting live bots.runStream events to the chat surface.
// Test mocks that return "unexpected stream" transparently fall back to c.Agent.
func (a *bootstrapApp) streamBotAgent(ctx context.Context, c *facade.Chat, opts *facade.ChatStreamOptions, botID, runID, nodeID string) (*blm.ChatResponse, []map[string]any, error) {
	col := newBotStreamCollector(a, botID, runID, nodeID)
	col.emitReset()
	err := c.AgentStream(ctx, opts, col.onChunk)
	if isUnexpectedStreamErr(err) {
		resp, fallbackErr := c.Agent(ctx, opts)
		ensureBotChatUsage(resp, opts, nil)
		return resp, nil, fallbackErr
	}
	if err == nil && col.streamErr != nil {
		err = col.streamErr
	}
	if err == nil {
		err = contextAbortErr(ctx)
	}
	fallbackModel := ""
	if opts != nil && opts.Model != nil {
		fallbackModel = *opts.Model
	}
	resp := col.response(fallbackModel)
	ensureBotChatUsage(resp, opts, col.trace)
	return resp, col.trace, err
}

// streamBotChat executes a tool-less chat call via Stream, emitting live delta/thinking
// events while keeping test mock compatibility via SendMessage fallback.
func (a *bootstrapApp) streamBotChat(ctx context.Context, c *facade.Chat, opts *facade.ChatStreamOptions, botID, runID, nodeID string) (*blm.ChatResponse, []map[string]any, error) {
	col := newBotStreamCollector(a, botID, runID, nodeID)
	col.emitReset()
	err := c.Stream(ctx, opts, col.onChunk)
	if isUnexpectedStreamErr(err) {
		resp, fallbackErr := c.SendMessage(ctx, opts)
		ensureBotChatUsage(resp, opts, nil)
		return resp, nil, fallbackErr
	}
	if err == nil && col.streamErr != nil {
		err = col.streamErr
	}
	if err == nil {
		err = contextAbortErr(ctx)
	}
	fallbackModel := ""
	if opts != nil && opts.Model != nil {
		fallbackModel = *opts.Model
	}
	resp := col.response(fallbackModel)
	ensureBotChatUsage(resp, opts, col.trace)
	return resp, col.trace, err
}
