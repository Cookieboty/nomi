package hostadapter

// 非托管主对话（ai.chat.*）的流式事件处理与节流推送（与 mobilecp_sessions_events.go 同包）。

import (
	"strconv"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/airouter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
)

// HandleUnmanagedStream：消费 airouter 非托管主对话（ai.chat.*）流式事件并节流推送给手机。
func (m *mobilecpSessionSource) HandleUnmanagedStream(ev airouter.StreamEvent) {
	if m.isActive != nil && !m.isActive() {
		return
	}
	cid := strings.TrimSpace(ev.ConversationID)
	if cid == "" || (m.store != nil && m.store.IsManaged(cid)) {
		return
	}
	sid := mobilecpConvPrefix + cid
	switch ev.Kind {
	case "start":
		m.mu.Lock()
		if m.unmanagedStreams == nil {
			m.unmanagedStreams = map[string]*unmanagedConvStream{}
		}
		m.unmanagedStreams[cid] = &unmanagedConvStream{
			reqID:     ev.ReqID,
			toolByIdx: map[int]string{},
			startedAt: time.Now().UnixMilli(),
		}
		delete(m.lastPartial, sid)
		m.mu.Unlock()
		m.runtimeChanged(cid)
	case "chunk":
		m.mu.Lock()
		u := m.unmanagedStreams[cid]
		if u == nil || u.reqID != ev.ReqID {
			m.mu.Unlock()
			return
		}
		changed := false
		switch ev.Chunk.Type {
		case "delta":
			if ev.Chunk.Content != "" {
				u.text.WriteString(ev.Chunk.Content)
				for i := range u.traces {
					if u.traces[i].ID == "live-thinking" && u.traces[i].Status == "running" {
						u.traces[i].Status = "done"
					}
				}
				changed = true
			}
		case "reasoning":
			if ev.Chunk.Content != "" {
				u.thinking.WriteString(ev.Chunk.Content)
			}
			stStr := "running"
			if ev.Chunk.Phase == "end" {
				stStr = "done"
			}
			if detail := strings.TrimSpace(u.thinking.String()); detail != "" {
				upsertUnmanagedTrace(u, mobilecp.TraceItem{
					ID:     "live-thinking",
					Kind:   "thinking",
					Detail: clipRunes(detail, 2400),
					Status: stStr,
					At:     time.Now().UnixMilli(),
				})
				changed = true
			} else if ev.Chunk.Phase == "end" {
				for i := range u.traces {
					if u.traces[i].ID == "live-thinking" && u.traces[i].Status == "running" {
						u.traces[i].Status = "done"
						changed = true
					}
				}
			}
		case "tool_call.delta":
			tid := ""
			if ev.Chunk.ID != nil {
				tid = strings.TrimSpace(*ev.Chunk.ID)
			}
			idx := int(ev.Chunk.Index)
			if tid == "" {
				tid = u.toolByIdx[idx]
			}
			if tid == "" {
				tid = "tool-" + strconv.Itoa(idx)
			}
			u.toolByIdx[idx] = tid
			name := ""
			if ev.Chunk.Name != nil {
				name = *ev.Chunk.Name
			}
			args := ""
			if ev.Chunk.ArgumentsJSON != nil {
				args = *ev.Chunk.ArgumentsJSON
			}
			existingIdx := findUnmanagedTraceByID(u.traces, tid)
			if existingIdx >= 0 {
				it := u.traces[existingIdx]
				if name != "" {
					it.Name = name
					if it.Title == "" {
						it.Title = clipRunes(name, 200)
					}
				}
				if args != "" {
					it.Input = clipRunes(it.Input+args, 2000)
				}
				it.Status = "running"
				u.traces[existingIdx] = it
			} else {
				u.traces = append(u.traces, mobilecp.TraceItem{
					ID:     tid,
					Kind:   "tool",
					Name:   name,
					Title:  clipRunes(name, 200),
					Input:  clipRunes(args, 2000),
					Status: "running",
					At:     time.Now().UnixMilli(),
				})
			}
			changed = true
		case "tool_call.result":
			tid := ""
			if ev.Chunk.ID != nil {
				tid = strings.TrimSpace(*ev.Chunk.ID)
			}
			name := ""
			if ev.Chunk.Name != nil {
				name = *ev.Chunk.Name
			}
			idx := -1
			if tid != "" {
				idx = findUnmanagedTraceByID(u.traces, tid)
			}
			if idx < 0 && name != "" {
				for i := len(u.traces) - 1; i >= 0; i-- {
					if u.traces[i].Kind == "tool" && u.traces[i].Name == name && u.traces[i].Status == "running" {
						idx = i
						break
					}
				}
			}
			stStr := "done"
			outText := ""
			if ev.Chunk.Error != nil && *ev.Chunk.Error != "" {
				stStr = "error"
				outText = *ev.Chunk.Error
			} else if ev.Chunk.Output != nil {
				outText = *ev.Chunk.Output
			}
			if idx >= 0 {
				it := u.traces[idx]
				it.Status = stStr
				if outText != "" {
					it.Output = clipRunes(outText, 3200)
				}
				u.traces[idx] = it
			} else {
				if tid == "" {
					tid = "tool-result-" + strconv.Itoa(len(u.traces))
				}
				u.traces = append(u.traces, mobilecp.TraceItem{
					ID:     tid,
					Kind:   "tool",
					Name:   name,
					Title:  clipRunes(name, 200),
					Output: clipRunes(outText, 3200),
					Status: stStr,
					At:     time.Now().UnixMilli(),
				})
			}
			changed = true
		}
		m.mu.Unlock()
		if changed {
			m.runtimeChanged(cid)
		}
	case "done", "error", "aborted":
		m.mu.Lock()
		u := m.unmanagedStreams[cid]
		if u != nil && u.reqID == ev.ReqID {
			delete(m.unmanagedStreams, cid)
		}
		m.mu.Unlock()
		if ev.Kind == "error" && strings.TrimSpace(ev.ErrorText) != "" {
			m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventError, ErrorText: ev.ErrorText})
		}
		m.runtimeChanged(cid)
	}
}

func findUnmanagedTraceByID(items []mobilecp.TraceItem, id string) int {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].ID == id {
			return i
		}
	}
	return -1
}

func upsertUnmanagedTrace(u *unmanagedConvStream, item mobilecp.TraceItem) {
	if idx := findUnmanagedTraceByID(u.traces, item.ID); idx >= 0 {
		u.traces[idx] = item
		return
	}
	u.traces = append(u.traces, item)
}

func (m *mobilecpSessionSource) isUnmanagedRunning(cid string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.unmanagedStreams[cid] != nil
}

func (m *mobilecpSessionSource) unmanagedStreamSnapshot(cid string) (running bool, pmsg mobilecp.HistoryMessage, hasPartial bool) {
	m.mu.Lock()
	u := m.unmanagedStreams[cid]
	if u == nil {
		m.mu.Unlock()
		return false, mobilecp.HistoryMessage{}, false
	}
	text := u.text.String()
	traces := append([]mobilecp.TraceItem(nil), u.traces...)
	m.mu.Unlock()
	if len(traces) > 0 {
		traces = reduceTraceItems(traces, false, false)
	}
	if text == "" && len(traces) == 0 {
		return true, mobilecp.HistoryMessage{}, false
	}
	return true, mobilecp.HistoryMessage{
		ID:        partialMessageID(cid),
		Role:      "assistant",
		Text:      clipRunes(text, mobilecpTextLimit),
		Trace:     traces,
		Timestamp: time.Now().UnixMilli(),
		Partial:   true,
	}, true
}

func (m *mobilecpSessionSource) emitUnmanagedConvSnapshotOnce(sid, cid string) {
	meta, preview, ok := m.convMeta(cid)
	if !ok {
		return
	}
	isManaged := m.store != nil && m.store.IsManaged(cid)
	if isManaged || isLegacyCLIMirror(meta, false) {
		return
	}
	running, pmsg, hasPartial := m.unmanagedStreamSnapshot(cid)
	sumStatus := mobilecp.StatusIdle
	if running {
		sumStatus = mobilecp.StatusRunning
	}
	pendingCnt := 0
	if qCount := len(m.pendingQuestionsForSession(sid)); qCount > 0 {
		pendingCnt += qCount
		sumStatus = mobilecp.StatusWaitingApproval
	}
	pid, pname := m.resolveProjectName(meta.ProjectID, meta.Cwd)
	cModel, cModelLabel, cEffort := m.summarizeConvModel(meta, nil)
	sum := mobilecp.SessionSummary{
		Kind:             mobilecp.KindConversation,
		Title:            conversationTitle(meta, preview),
		Status:           sumStatus,
		Backend:          meta.Backend,
		Model:            cModel,
		ModelLabel:       cModelLabel,
		Effort:           cEffort,
		ProjectID:        pid,
		ProjectName:      pname,
		PendingApprovals: pendingCnt,
		UpdatedAt:        meta.UpdatedAt,
	}
	lastText, lastRole := m.emitFreshConvMessages(sid, cid, meta.UpdatedAt, !running)
	if running {
		if hasPartial && strings.TrimSpace(pmsg.Text) != "" {
			sum.LastMessage = formatLastMessagePreview(pmsg.Text)
			sum.LastMessageRole = "assistant"
		} else if lastText != "" {
			sum.LastMessage = lastText
			sum.LastMessageRole = lastRole
		} else {
			sum.LastMessage, sum.LastMessageRole = m.convLastMessage(cid, meta.UpdatedAt, -1)
		}
		m.emitSummary(sid, sum)
	} else {
		if lastText != "" {
			sum.LastMessage = lastText
			sum.LastMessageRole = lastRole
		} else {
			sum.LastMessage, sum.LastMessageRole = m.convLastMessage(cid, meta.UpdatedAt, -1)
		}
	}
	var emitPartialMsg *mobilecp.HistoryMessage
	m.mu.Lock()
	if m.lastPartial == nil {
		m.lastPartial = map[string]string{}
	}
	if running && hasPartial {
		fp := pmsg.Text + "\x1f" + traceFingerprint(pmsg.Trace)
		if m.lastPartial[sid] != fp {
			m.lastPartial[sid] = fp
			emitPartialMsg = &pmsg
		}
	} else {
		delete(m.lastPartial, sid)
	}
	m.mu.Unlock()
	if emitPartialMsg != nil {
		m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventMessage, Message: *emitPartialMsg})
	}
	if !running {
		m.emitSummary(sid, sum)
	}
}
