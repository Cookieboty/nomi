package botrt

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	botTraceMaxEvents     = 640
	botTraceFieldCap      = 4000
	botTraceFlushInterval = 500 * time.Millisecond
	botDeltaCoalesceWait  = 50 * time.Millisecond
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

var delegateCoreFields = []string{
	"taskId",
	"tabId",
	"cli",
	"status",
	"background",
	"filesVerified",
	"durationMs",
	"approvals",
	"isolationNote",
	"conversationId",
}

func isDelegateToolName(name string) bool {
	return name == "delegate_to_cli" ||
		name == "delegate_to_nomi" ||
		strings.HasSuffix(name, ":delegate_to_cli") ||
		strings.HasSuffix(name, ":delegate_to_nomi")
}

func marshalDelegateEnvelope(data map[string]any) (string, bool) {
	b, err := json.Marshal(map[string]any{"ok": true, "data": data})
	if err != nil {
		return "", false
	}
	return string(b), true
}

func compactDelegateEnvelopeMap(src map[string]any, summary string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	// First try the full payload if it fits directly.
	full := make(map[string]any, len(src)+1)
	for k, v := range src {
		full[k] = v
	}
	if summary != "" {
		if _, ok := full["summary"]; !ok {
			full["summary"] = summary
		}
	}
	if s, ok := marshalDelegateEnvelope(full); ok && utf16Len(s) <= maxUnits {
		return s
	}

	// Build compact map keeping identity/status fields and optionally changedFiles + report/summary.
	compact := make(map[string]any, len(delegateCoreFields)+3)
	for _, k := range delegateCoreFields {
		if v, ok := src[k]; ok && v != nil {
			compact[k] = v
		}
	}
	if cf, ok := src["changedFiles"]; ok && cf != nil {
		compact["changedFiles"] = cf
	}
	if rpt, ok := src["report"]; ok && rpt != nil {
		compact["report"] = rpt
	}
	if summary != "" {
		compact["summary"] = summary
	}
	if s, ok := marshalDelegateEnvelope(compact); ok && utf16Len(s) <= maxUnits {
		return s
	}

	// Drop oversized report first while trying to keep summary.
	delete(compact, "report")
	if s, ok := marshalDelegateEnvelope(compact); ok && utf16Len(s) <= maxUnits {
		return s
	}

	// Binary-search summary length to fit within maxUnits as valid JSON.
	if summary != "" {
		runes := []rune(summary)
		fit := func(n int) (string, bool) {
			if n <= 0 {
				delete(compact, "summary")
			} else if n >= len(runes) {
				compact["summary"] = summary
			} else {
				compact["summary"] = string(runes[:n]) + "…"
			}
			s, ok := marshalDelegateEnvelope(compact)
			return s, ok && utf16Len(s) <= maxUnits
		}
		if s, ok := fit(0); ok {
			lo, hi := 0, len(runes)
			best := s
			for lo <= hi {
				mid := (lo + hi) / 2
				if cand, cok := fit(mid); cok {
					best = cand
					lo = mid + 1
				} else {
					hi = mid - 1
				}
			}
			return best
		}
	}

	// Drop changedFiles and summary if still too large, keeping core fields.
	delete(compact, "summary")
	delete(compact, "changedFiles")
	if s, ok := marshalDelegateEnvelope(compact); ok && utf16Len(s) <= maxUnits {
		return s
	}
	// Minimal identity fallback if core fields themselves exceeded maxUnits.
	minimal := map[string]any{}
	for _, k := range []string{"taskId", "tabId", "cli", "status"} {
		if v, ok := src[k]; ok && v != nil {
			minimal[k] = v
		}
	}
	if s, ok := marshalDelegateEnvelope(minimal); ok {
		if utf16Len(s) <= maxUnits {
			return s
		}
		return clipUTF16(s, maxUnits)
	}
	return clipUTF16(summary, maxUnits)
}

func encodeDelegateTraceOutput(data *u.Obj, summary string, maxUnits int) string {
	src := map[string]any{}
	if data != nil {
		raw := u.Stringify(data)
		var parsed map[string]any
		if json.Unmarshal([]byte(raw), &parsed) == nil && parsed != nil {
			src = parsed
		}
	}
	if summary == "" {
		if s, ok := src["summary"].(string); ok {
			summary = s
		}
	}
	return compactDelegateEnvelopeMap(src, summary, maxUnits)
}

func clipToolTraceOutput(toolName, raw string, maxUnits int) string {
	if !isDelegateToolName(toolName) || utf16Len(raw) <= maxUnits {
		return clipUTF16(raw, maxUnits)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(raw), &env); err == nil && env != nil {
		if okFlag, _ := env["ok"].(bool); okFlag {
			if data, ok := env["data"].(map[string]any); ok && data != nil {
				summary, _ := data["summary"].(string)
				return compactDelegateEnvelopeMap(data, summary, maxUnits)
			}
		}
	}
	return clipUTF16(raw, maxUnits)
}

func cloneTraceEvent(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (a *Runtime) emitBotRunStream(payload map[string]any) {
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
	app        *Runtime
	botID      string
	runID      string
	nodeID     string
	attempt    int
	leaseOwner string
	startedAt  int64

	content      strings.Builder
	textLen      int
	model        string
	usage        *blm.ChatUsage
	finishReason string
	streamErr    error

	trace           []map[string]any
	thinking        *bool
	openThinkingIdx int
	thinkingBuf     strings.Builder
	thinkingTextAt  int
	thinkingAt      int64
	lastTraceFlush  time.Time
	traceDirty      bool

	pendingByIdx map[int]*botPendingTool
	pendingByID  map[string]*botPendingTool
	seq          int
	touch        func()

	traceMu         sync.Mutex
	emitMu          sync.Mutex
	deltaMu         sync.Mutex
	deltaBuf   strings.Builder
	deltaTimer *time.Timer
}

func newBotStreamCollector(app *Runtime, botID, runID, nodeID string) *botStreamCollector {
	return newBotStreamCollectorWithPrior(app, botID, runID, nodeID, 1, "", nil)
}

func newBotStreamCollectorWithPrior(app *Runtime, botID, runID, nodeID string, attempt int, leaseOwner string, priorTrace []map[string]any) *botStreamCollector {
	if attempt <= 0 {
		attempt = 1
	}
	nowMs := time.Now().UnixMilli()
	var seeded []map[string]any
	for _, ev := range bots.SanitizePriorTrace(priorTrace, nowMs) {
		if len(seeded) >= botTraceMaxEvents {
			break
		}
		if ev != nil {
			seeded = append(seeded, cloneTraceEvent(ev))
		}
	}
	return &botStreamCollector{
		app:             app,
		botID:           botID,
		runID:           runID,
		nodeID:          nodeID,
		attempt:         attempt,
		leaseOwner:      leaseOwner,
		startedAt:       nowMs,
		trace:           seeded,
		openThinkingIdx: -1,
		pendingByIdx:    map[int]*botPendingTool{},
		pendingByID:     map[string]*botPendingTool{},
	}
}

func (s *botStreamCollector) botsSvc() *bots.Service {
	if s.app == nil {
		return nil
	}
	return s.app.botsSvc
}

func (s *botStreamCollector) flushTrace(force bool) {
	svc := s.botsSvc()
	if svc == nil || svc.Store == nil || s.runID == "" || s.nodeID == "" {
		return
	}
	if !force && time.Since(s.lastTraceFlush) < botTraceFlushInterval {
		s.traceMu.Lock()
		s.traceDirty = true
		s.traceMu.Unlock()
		return
	}
	s.traceMu.Lock()
	cloned := make([]map[string]any, 0, len(s.trace))
	for _, ev := range s.trace {
		cloned = append(cloned, cloneTraceEvent(ev))
	}
	s.lastTraceFlush = time.Now()
	s.traceDirty = false
	s.traceMu.Unlock()
	_ = svc.Store.UpdateRunningCheckpointTrace(s.runID, s.nodeID, s.leaseOwner, cloned)
}

func (s *botStreamCollector) finish() {
	s.flushDelta()
	s.traceMu.Lock()
	dirty := s.traceDirty
	s.traceMu.Unlock()
	if dirty {
		s.flushTrace(true)
	}
	if svc := s.botsSvc(); svc != nil {
		svc.FinishNodeLiveStream(s.runID, s.nodeID)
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
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	s.flushDeltaLocked()
	if s.runID == "" || s.botID == "" {
		return
	}
	s.traceMu.Lock()
	snapshot := make([]map[string]any, 0, len(s.trace))
	for _, ev := range s.trace {
		snapshot = append(snapshot, cloneTraceEvent(ev))
	}
	s.traceMu.Unlock()
	if svc := s.botsSvc(); svc != nil {
		s.app.emitBotRunStream(svc.RecordLiveStreamReset(s.runID, s.botID, s.nodeID, s.startedAt, snapshot))
		return
	}
	p := s.base("reset")
	if len(snapshot) > 0 {
		p["trace"] = snapshot
	}
	s.app.emitBotRunStream(p)
}

func (s *botStreamCollector) flushDelta() {
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	s.flushDeltaLocked()
}

// flushDeltaLocked requires s.emitMu to be held so stream events remain strictly ordered.
func (s *botStreamCollector) flushDeltaLocked() {
	s.deltaMu.Lock()
	if s.deltaTimer != nil {
		s.deltaTimer.Stop()
		s.deltaTimer = nil
	}
	if s.deltaBuf.Len() == 0 {
		s.deltaMu.Unlock()
		return
	}
	delta := s.deltaBuf.String()
	s.deltaBuf.Reset()
	fullText := s.content.String()
	s.deltaMu.Unlock()

	var payload map[string]any
	if svc := s.botsSvc(); svc != nil {
		payload = svc.RecordLiveStreamDelta(s.runID, s.botID, s.nodeID, delta, fullText)
	} else {
		offset := utf16Len(fullText) - utf16Len(delta)
		if offset < 0 {
			offset = 0
		}
		payload = s.base("delta")
		payload["text"] = delta
		payload["offset"] = offset
	}
	if payload != nil {
		s.app.emitBotRunStream(payload)
	}
}

func (s *botStreamCollector) snapshotTrace() []map[string]any {
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	if len(s.trace) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(s.trace))
	for _, ev := range s.trace {
		out = append(out, cloneTraceEvent(ev))
	}
	return out
}

func (s *botStreamCollector) emitDelta(delta string) {
	if delta == "" {
		return
	}
	f := false
	s.traceMu.Lock()
	s.thinking = &f
	s.traceMu.Unlock()
	if svc := s.botsSvc(); svc != nil {
		svc.RecordLiveStreamDeltaSnapshot(s.runID, s.nodeID, delta)
	}
	s.deltaMu.Lock()
	s.deltaBuf.WriteString(delta)
	if s.deltaTimer == nil {
		s.deltaTimer = time.AfterFunc(botDeltaCoalesceWait, s.flushDelta)
	}
	s.deltaMu.Unlock()
}

func (s *botStreamCollector) appendDelta(delta string) {
	if delta == "" {
		return
	}
	s.deltaMu.Lock()
	s.content.WriteString(delta)
	s.deltaMu.Unlock()
	s.traceMu.Lock()
	s.textLen += utf16Len(delta)
	s.traceMu.Unlock()
	s.emitDelta(delta)
}

func (s *botStreamCollector) emitThinking(active bool) {
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	s.flushDeltaLocked()
	v := active
	s.thinking = &v
	if svc := s.botsSvc(); svc != nil {
		s.app.emitBotRunStream(svc.RecordLiveStreamThinking(s.runID, s.botID, s.nodeID, active))
		return
	}
	p := s.base("thinking")
	p["active"] = active
	s.app.emitBotRunStream(p)
}

func (s *botStreamCollector) emitTrace(evt map[string]any) {
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	s.flushDeltaLocked()
	if svc := s.botsSvc(); svc != nil {
		s.traceMu.Lock()
		snapshot := make([]map[string]any, 0, len(s.trace))
		for _, ev := range s.trace {
			snapshot = append(snapshot, cloneTraceEvent(ev))
		}
		thinking := s.thinking
		s.traceMu.Unlock()
		s.app.emitBotRunStream(svc.RecordLiveStreamTrace(s.runID, s.botID, s.nodeID, thinking, evt, snapshot))
		return
	}
	p := s.base("trace")
	p["event"] = cloneTraceEvent(evt)
	s.app.emitBotRunStream(p)
}

func (s *botStreamCollector) openReservedToolSlots() int {
	count := 0
	for _, pt := range s.pendingByID {
		if pt != nil && pt.traceIdx >= 0 {
			count++
		}
	}
	return count
}

func (s *botStreamCollector) appendTrace(evt map[string]any) {
	s.traceMu.Lock()
	if len(s.trace)+s.openReservedToolSlots() < botTraceMaxEvents {
		s.trace = append(s.trace, cloneTraceEvent(evt))
	}
	s.traceMu.Unlock()
	s.emitTrace(evt)
	s.flushTrace(true)
}

func (s *botStreamCollector) appendInterject(text string) {
	body := strings.TrimSpace(text)
	if body == "" {
		return
	}
	nowMs := time.Now().UnixMilli()
	s.traceMu.Lock()
	s.seq++
	evt := map[string]any{
		"type":   "interject",
		"id":     fmt.Sprintf("bot_ij_%s_%d_%d", s.nodeID, max(1, s.attempt), s.seq),
		"text":   clipUTF16(body, botTraceFieldCap),
		"at":     nowMs,
		"textAt": s.textLen,
	}
	if len(s.trace) < botTraceMaxEvents {
		s.trace = append(s.trace, cloneTraceEvent(evt))
	}
	s.traceMu.Unlock()
	s.emitTrace(evt)
	s.flushTrace(true)
	if s.touch != nil {
		s.touch()
	}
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
	if s.touch != nil {
		s.touch()
	}
	nowMs := time.Now().UnixMilli()
	switch ch.Type {
	case "delta":
		if ch.Content == "" {
			return
		}
		s.openThinkingIdx = -1
		s.appendDelta(ch.Content)

	case "reasoning":
		switch ch.Phase {
		case "start":
			s.thinkingBuf.Reset()
			s.traceMu.Lock()
			s.thinkingTextAt = s.textLen
			s.traceMu.Unlock()
			s.thinkingAt = nowMs
			s.openThinkingIdx = -1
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
		if s.openThinkingIdx == -1 {
			s.thinkingBuf.Reset()
			s.traceMu.Lock()
			s.thinkingTextAt = s.textLen
			s.traceMu.Unlock()
			s.thinkingAt = nowMs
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
		s.traceMu.Lock()
		if s.openThinkingIdx >= 0 && s.openThinkingIdx < len(s.trace) {
			s.trace[s.openThinkingIdx] = cloneTraceEvent(evt)
		} else if s.openThinkingIdx == -1 {
			if len(s.trace)+s.openReservedToolSlots()+1 <= botTraceMaxEvents {
				s.openThinkingIdx = len(s.trace)
				s.trace = append(s.trace, cloneTraceEvent(evt))
			} else {
				s.openThinkingIdx = -2
			}
		}
		tVal := true
		s.thinking = &tVal
		s.traceMu.Unlock()
		s.emitTrace(evt)
		s.flushTrace(false)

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
				pt.id = fmt.Sprintf("bot_tc_%s_%d_%d", s.nodeID, max(1, s.attempt), s.seq)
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
			s.traceMu.Lock()
			if len(s.trace)+s.openReservedToolSlots()+2 <= botTraceMaxEvents {
				pt.traceIdx = len(s.trace)
				s.trace = append(s.trace, cloneTraceEvent(startEvt))
			} else {
				pt.traceIdx = -1
			}
			s.traceMu.Unlock()
			s.emitTrace(startEvt)
			s.flushTrace(true)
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
				s.traceMu.Lock()
				if pt.traceIdx >= 0 && pt.traceIdx < len(s.trace) {
					s.trace[pt.traceIdx] = cloneTraceEvent(startEvt)
				}
				s.traceMu.Unlock()
				s.emitTrace(startEvt)
				s.flushTrace(true)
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
				id = fmt.Sprintf("bot_tc_%s_%d_%d", s.nodeID, max(1, s.attempt), s.seq)
			}
			pt = &botPendingTool{id: id, name: name, textAt: s.textLen, at: nowMs, traceIdx: -1}
		} else if name != "" {
			pt.name = name
		}
		input := clipUTF16(pt.args.String(), botTraceFieldCap)
		wasSent := pt.sent
		wasTracked := pt.traceIdx >= 0
		var startEvt map[string]any
		if !wasSent && pt.name != "" {
			pt.sent = true
			startEvt = map[string]any{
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
		}
		status := "done"
		errText := ""
		if ch.Error != nil && *ch.Error != "" {
			status = "error"
			errText = clipUTF16(*ch.Error, botTraceFieldCap)
		}
		outText := ""
		if ch.Output != nil && *ch.Output != "" {
			outText = clipToolTraceOutput(pt.name, *ch.Output, botTraceFieldCap)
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
		if !wasSent && startEvt != nil {
			s.traceMu.Lock()
			if len(s.trace)+s.openReservedToolSlots()+2 <= botTraceMaxEvents {
				s.trace = append(s.trace, cloneTraceEvent(startEvt), cloneTraceEvent(resEvt))
			}
			s.traceMu.Unlock()
			s.emitTrace(startEvt)
		} else if wasTracked {
			s.traceMu.Lock()
			s.trace = append(s.trace, cloneTraceEvent(resEvt))
			s.traceMu.Unlock()
		}
		delete(s.pendingByID, pt.id)
		for k, v := range s.pendingByIdx {
			if v == pt {
				delete(s.pendingByIdx, k)
			}
		}
		s.emitTrace(resEvt)
		s.flushTrace(true)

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
func (a *Runtime) streamBotAgent(ctx context.Context, c *facade.Chat, opts *facade.ChatStreamOptions, botID, runID, nodeID string) (*blm.ChatResponse, []map[string]any, error) {
	return a.streamBotAgentWithPrior(ctx, c, opts, botID, runID, nodeID, 1, bots.StepLease(ctx), nil)
}

func (a *Runtime) streamBotAgentWithPrior(ctx context.Context, c *facade.Chat, opts *facade.ChatStreamOptions, botID, runID, nodeID string, attempt int, leaseOwner string, priorTrace []map[string]any) (*blm.ChatResponse, []map[string]any, error) {
	return a.streamBotAgentWithSteer(ctx, c, opts, botID, runID, nodeID, attempt, leaseOwner, priorTrace, nil)
}

func (a *Runtime) streamBotAgentWithSteer(ctx context.Context, c *facade.Chat, opts *facade.ChatStreamOptions, botID, runID, nodeID string, attempt int, leaseOwner string, priorTrace []map[string]any, extraSteer func(text string) bool) (*blm.ChatResponse, []map[string]any, error) {
	col := newBotStreamCollectorWithPrior(a, botID, runID, nodeID, attempt, leaseOwner, priorTrace)
	col.touch = func() { bots.TouchStepActivity(ctx) }
	defer col.finish()
	if opts != nil && (opts.ReqID == nil || strings.TrimSpace(*opts.ReqID) == "") {
		rid := fmt.Sprintf("bot-req-%s-%s-%d", runID, nodeID, max(1, attempt))
		opts.ReqID = &rid
	}
	if runID != "" {
		unregister := a.registerSteerer(runID, func(text string) bool {
			if extraSteer != nil && extraSteer(text) {
				col.appendInterject(text)
				return true
			}
			if c != nil && opts != nil && opts.ReqID != nil && *opts.ReqID != "" && c.Steer(*opts.ReqID, text) {
				col.appendInterject(text)
				return true
			}
			return false
		})
		defer unregister()
	}
	col.emitReset()
	err := c.AgentStream(ctx, opts, col.onChunk)
	if isUnexpectedStreamErr(err) {
		resp, fallbackErr := c.Agent(ctx, opts)
		tr := col.snapshotTrace()
		ensureBotChatUsage(resp, opts, tr)
		return resp, tr, fallbackErr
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
	tr := col.snapshotTrace()
	ensureBotChatUsage(resp, opts, tr)
	return resp, tr, err
}

// streamBotChat executes a tool-less chat call via Stream, emitting live delta/thinking
// events while keeping test mock compatibility via SendMessage fallback.
func (a *Runtime) streamBotChat(ctx context.Context, c *facade.Chat, opts *facade.ChatStreamOptions, botID, runID, nodeID string) (*blm.ChatResponse, []map[string]any, error) {
	return a.streamBotChatWithPrior(ctx, c, opts, botID, runID, nodeID, 1, bots.StepLease(ctx), nil)
}

func (a *Runtime) streamBotChatWithPrior(ctx context.Context, c *facade.Chat, opts *facade.ChatStreamOptions, botID, runID, nodeID string, attempt int, leaseOwner string, priorTrace []map[string]any) (*blm.ChatResponse, []map[string]any, error) {
	col := newBotStreamCollectorWithPrior(a, botID, runID, nodeID, attempt, leaseOwner, priorTrace)
	col.touch = func() { bots.TouchStepActivity(ctx) }
	defer col.finish()
	col.emitReset()
	err := c.Stream(ctx, opts, col.onChunk)
	if isUnexpectedStreamErr(err) {
		resp, fallbackErr := c.SendMessage(ctx, opts)
		tr := col.snapshotTrace()
		ensureBotChatUsage(resp, opts, tr)
		return resp, tr, fallbackErr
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
	tr := col.snapshotTrace()
	ensureBotChatUsage(resp, opts, tr)
	return resp, tr, err
}
