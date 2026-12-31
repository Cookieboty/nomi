package bots

import (
	"maps"
	"strings"
	"time"
)

type runLiveTracker struct {
	nodeID            string
	seq               int64
	textBuf           strings.Builder
	hasUnflushedDelta bool
	thinking          *bool
	trace             []map[string]any
	startedAt         int64
	updatedAt         int64
}

func cloneTraceMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	maps.Copy(dst, src)
	return dst
}

func cloneTraceSlice(src []map[string]any) []map[string]any {
	if len(src) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(src))
	for _, item := range src {
		if item == nil {
			continue
		}
		out = append(out, cloneTraceMap(item))
	}
	return out
}

// SanitizePriorTrace keeps completed tool call pairs and settled thinking blocks
// from an earlier attempt of the same node (e.g. before graceful dev shutdown or
// HITL resume), dropping unfinished start-only tool calls.
func SanitizePriorTrace(raw []map[string]any, nowMs int64) []map[string]any {
	if len(raw) == 0 {
		return nil
	}
	completedToolIDs := make(map[string]bool)
	for _, ev := range raw {
		if ev == nil || ev["type"] != "tool" {
			continue
		}
		status, _ := ev["status"].(string)
		if status != "done" && status != "error" {
			continue
		}
		if id, _ := ev["id"].(string); id != "" {
			completedToolIDs[id] = true
		}
	}
	var out []map[string]any
	for _, ev := range raw {
		if ev == nil {
			continue
		}
		typ, _ := ev["type"].(string)
		switch typ {
		case "thinking":
			cp := cloneTraceMap(ev)
			cp["textAt"] = 0
			if _, hasEnd := cp["endedAt"]; !hasEnd {
				if at, ok := cp["at"]; ok && at != nil {
					cp["endedAt"] = at
				} else if nowMs > 0 {
					cp["endedAt"] = nowMs
				}
			}
			out = append(out, cp)
		case "tool":
			id, _ := ev["id"].(string)
			status, _ := ev["status"].(string)
			if id == "" {
				if status != "done" && status != "error" {
					continue
				}
			} else if !completedToolIDs[id] {
				continue
			}
			cp := cloneTraceMap(ev)
			cp["textAt"] = 0
			out = append(out, cp)
		case "interject":
			text, _ := ev["text"].(string)
			if strings.TrimSpace(text) == "" {
				continue
			}
			cp := cloneTraceMap(ev)
			cp["textAt"] = 0
			out = append(out, cp)
		}
	}
	return out
}

// ComputeRunTiming computes the active elapsed-timer anchor (activeStartedAt) and
// total active execution duration (activeDurationMs) excluding downtime across
// restarts or HITL pauses.
func ComputeRunTiming(run BotRun, cps []StepCheckpoint, nowMs int64) (activeStartedAt int64, activeDurationMs int64) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	var priorMs int64
	var runningStart int64
	for _, cp := range cps {
		if cp.DurationMs > 0 {
			priorMs += cp.DurationMs
		}
		if cp.Status == StepRunning && cp.StartedAt > 0 {
			if runningStart == 0 || cp.StartedAt < runningStart {
				runningStart = cp.StartedAt
			}
		}
	}
	if run.Status == RunRunning {
		// Dead/unclaimed lease guard: do not keep counting downtime from a crashed or exited process.
		if run.LeaseOwner == "" || (run.LeaseExpires > 0 && run.LeaseExpires <= nowMs) {
			runningStart = nowMs
		}
		if runningStart <= 0 {
			runningStart = max(run.StartedAt, nowMs)
		}
		activeStartedAt = runningStart - priorMs
		activeDurationMs = priorMs + max(0, nowMs-runningStart)
		return activeStartedAt, activeDurationMs
	}
	if priorMs > 0 {
		activeDurationMs = priorMs
	}
	return 0, activeDurationMs
}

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

func (s *Service) nowMs() int64 {
	if s != nil && s.d.Now != nil {
		return s.d.Now()
	}
	if s != nil && s.Engine != nil && s.Engine.d.Now != nil {
		return s.Engine.d.Now()
	}
	return time.Now().UnixMilli()
}

func (s *Service) ensureLiveTrackerLocked(runID string) *runLiveTracker {
	if s.liveRuns == nil {
		s.liveRuns = map[string]*runLiveTracker{}
	}
	tr := s.liveRuns[runID]
	if tr == nil {
		tr = &runLiveTracker{}
		s.liveRuns[runID] = tr
	}
	return tr
}

func (s *Service) RecordLiveStreamReset(runID, botID, nodeID string, startedAt int64, priorTrace []map[string]any) map[string]any {
	if s == nil || runID == "" {
		return nil
	}
	now := s.nowMs()
	cloned := cloneTraceSlice(priorTrace)
	s.liveMu.Lock()
	tr := s.ensureLiveTrackerLocked(runID)
	tr.seq++
	seq := tr.seq
	tr.nodeID = nodeID
	tr.textBuf.Reset()
	tr.hasUnflushedDelta = false
	tr.thinking = nil
	tr.trace = cloned
	if startedAt > 0 {
		tr.startedAt = startedAt
	} else {
		tr.startedAt = now
	}
	tr.updatedAt = now
	s.liveMu.Unlock()

	payload := map[string]any{
		"runId": runID,
		"botId": botID,
		"kind":  "reset",
		"seq":   seq,
	}
	if nodeID != "" {
		payload["nodeId"] = nodeID
	}
	if len(cloned) > 0 {
		payload["trace"] = cloneTraceSlice(cloned)
	}
	return payload
}

// RecordLiveStreamDeltaSnapshot appends delta to the in-memory snapshot in O(len(delta)).
// Every observed snapshot version gets its own sequence so a reconnect cannot hide
// a later coalesced flush behind the earlier version.
func (s *Service) RecordLiveStreamDeltaSnapshot(runID, nodeID, delta string) {
	if s == nil || runID == "" || delta == "" {
		return
	}
	now := s.nowMs()
	f := false
	s.liveMu.Lock()
	tr := s.ensureLiveTrackerLocked(runID)
	tr.seq++
	tr.hasUnflushedDelta = true
	tr.nodeID = nodeID
	tr.textBuf.WriteString(delta)
	tr.thinking = &f
	tr.updatedAt = now
	s.liveMu.Unlock()
}

func (s *Service) RecordLiveStreamDelta(runID, botID, nodeID, delta, fullText string) map[string]any {
	if s == nil || runID == "" {
		return nil
	}
	now := s.nowMs()
	f := false
	s.liveMu.Lock()
	tr := s.ensureLiveTrackerLocked(runID)
	if tr.hasUnflushedDelta {
		tr.hasUnflushedDelta = false
	} else {
		tr.seq++
	}
	seq := tr.seq
	tr.nodeID = nodeID
	offset := utf16Len(fullText) - utf16Len(delta)
	if offset < 0 {
		offset = 0
	}
	if fullText != "" || tr.textBuf.Len() == 0 {
		tr.textBuf.Reset()
		tr.textBuf.WriteString(fullText)
	}
	tr.thinking = &f
	tr.updatedAt = now
	s.liveMu.Unlock()

	payload := map[string]any{
		"runId":  runID,
		"botId":  botID,
		"kind":   "delta",
		"text":   delta,
		"offset": offset,
		"seq":    seq,
	}
	if nodeID != "" {
		payload["nodeId"] = nodeID
	}
	return payload
}

func (s *Service) RecordLiveStreamThinking(runID, botID, nodeID string, active bool) map[string]any {
	if s == nil || runID == "" {
		return nil
	}
	now := s.nowMs()
	val := active
	s.liveMu.Lock()
	tr := s.ensureLiveTrackerLocked(runID)
	tr.seq++
	seq := tr.seq
	tr.nodeID = nodeID
	tr.thinking = &val
	tr.updatedAt = now
	s.liveMu.Unlock()

	payload := map[string]any{
		"runId":  runID,
		"botId":  botID,
		"kind":   "thinking",
		"active": active,
		"seq":    seq,
	}
	if nodeID != "" {
		payload["nodeId"] = nodeID
	}
	return payload
}

func (s *Service) RecordLiveStreamTrace(runID, botID, nodeID string, thinking *bool, event map[string]any, fullTrace []map[string]any) map[string]any {
	if s == nil || runID == "" {
		return nil
	}
	now := s.nowMs()
	evClone := cloneTraceMap(event)
	traceClone := cloneTraceSlice(fullTrace)
	s.liveMu.Lock()
	tr := s.ensureLiveTrackerLocked(runID)
	tr.seq++
	seq := tr.seq
	tr.nodeID = nodeID
	tr.trace = traceClone
	if thinking != nil {
		v := *thinking
		tr.thinking = &v
	}
	tr.updatedAt = now
	s.liveMu.Unlock()

	payload := map[string]any{
		"runId": runID,
		"botId": botID,
		"kind":  "trace",
		"event": evClone,
		"seq":   seq,
	}
	if nodeID != "" {
		payload["nodeId"] = nodeID
	}
	return payload
}

func (s *Service) GetLiveRunState(runID string) *RunLiveState {
	if s == nil || runID == "" {
		return nil
	}
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	tr := s.liveRuns[runID]
	if tr == nil || tr.nodeID == "" {
		return nil
	}
	var think *bool
	if tr.thinking != nil {
		v := *tr.thinking
		think = &v
	}
	return &RunLiveState{
		NodeID:    tr.nodeID,
		Seq:       tr.seq,
		Text:      tr.textBuf.String(),
		Thinking:  think,
		Trace:     cloneTraceSlice(tr.trace),
		StartedAt: tr.startedAt,
		UpdatedAt: tr.updatedAt,
	}
}

func (s *Service) FinishNodeLiveStream(runID, nodeID string) {
	if s == nil || runID == "" {
		return
	}
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	tr := s.liveRuns[runID]
	if tr == nil || tr.nodeID != nodeID {
		return
	}
	tr.nodeID = ""
	tr.textBuf.Reset()
	tr.hasUnflushedDelta = false
	tr.thinking = nil
	tr.trace = nil
	tr.startedAt = 0
	tr.updatedAt = s.nowMs()
}

func (s *Service) ClearRunLiveStream(runID string) {
	if s == nil || runID == "" {
		return
	}
	s.liveMu.Lock()
	delete(s.liveRuns, runID)
	s.liveMu.Unlock()
}
