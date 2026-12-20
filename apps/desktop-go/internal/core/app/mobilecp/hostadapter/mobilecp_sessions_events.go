package hostadapter

// 会话适配器的运行时事件与标签推送（与 mobilecp_sessions.go 同包）。

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (m *mobilecpSessionSource) runtimeChanged(id string) {
	if m.isActive != nil && !m.isActive() {
		return
	}
	sid := mobilecpConvPrefix + id
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if m.pendingFlush == nil {
		m.pendingFlush = map[string]bool{}
	}
	m.pendingFlush[sid] = true
	flush := !m.flushScheduled
	if flush {
		m.flushScheduled = true
		m.flushTimer = time.AfterFunc(50*time.Millisecond, m.flushRuntime)
	}
	m.mu.Unlock()
}

func (m *mobilecpSessionSource) flushRuntime() {
	m.mu.Lock()
	m.flushScheduled = false
	m.flushTimer = nil
	if m.closed {
		m.mu.Unlock()
		return
	}
	ids := make([]string, 0, len(m.pendingFlush))
	for sid := range m.pendingFlush {
		ids = append(ids, sid)
		delete(m.pendingFlush, sid)
	}
	m.mu.Unlock()
	for _, sid := range ids {
		m.emitConvSnapshot(sid)
	}
}

// emitConvSnapshot：按会话串行化拿一次运行时状态并推送；若执行期间有新请求到来，结束后补跑一轮。
func (m *mobilecpSessionSource) emitConvSnapshot(sid string) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if m.snapshotBusy == nil {
		m.snapshotBusy = map[string]bool{}
	}
	if m.snapshotDirty == nil {
		m.snapshotDirty = map[string]bool{}
	}
	if m.snapshotBusy[sid] {
		m.snapshotDirty[sid] = true
		m.mu.Unlock()
		return
	}
	m.snapshotBusy[sid] = true
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()

	for {
		m.emitConvSnapshotOnce(sid)
		m.mu.Lock()
		if m.closed || !m.snapshotDirty[sid] {
			delete(m.snapshotDirty, sid)
			delete(m.snapshotBusy, sid)
			m.mu.Unlock()
			return
		}
		delete(m.snapshotDirty, sid)
		m.mu.Unlock()
	}
}

// emitConvSnapshotOnce：拿一次运行时状态，补齐 status / 新消息 / 半截回答 / 批准卡。
// 消息按会话记一份「已经推过的 id」，只推新的（与手机侧的 history 去重）。
func (m *mobilecpSessionSource) emitConvSnapshotOnce(sid string) {
	cid := sid[len(mobilecpConvPrefix):]
	st, err := m.runtimeState(cid)
	if err != nil {
		m.emitUnmanagedConvSnapshotOnce(sid, cid)
		return
	}
	meta, preview, ok := m.convMeta(cid)
	if !ok {
		return
	}
	backend := st.Backend
	if backend == "" {
		backend = meta.Backend
	}
	pid, pname := m.resolveProjectName(meta.ProjectID, meta.Cwd)
	cModel, cModelLabel, cEffort := m.summarizeConvModel(meta, &st)
	sumStatus := runtimeStatus(st)
	pendingCnt := convPendingApprovalCount(st)
	if qCount := len(m.pendingQuestionsForSession(sid)); qCount > 0 {
		pendingCnt += qCount
		sumStatus = mobilecp.StatusWaitingApproval
	}
	sum := mobilecp.SessionSummary{
		Kind:             mobilecp.KindConversation,
		Title:            conversationTitle(meta, preview),
		Status:           sumStatus,
		Backend:          backend,
		Model:            cModel,
		ModelLabel:       cModelLabel,
		Effort:           cEffort,
		ProjectID:        pid,
		ProjectName:      pname,
		PendingApprovals: pendingCnt,
		UpdatedAt:        meta.UpdatedAt,
	}
	streaming := isStreamingPhase(st.Phase)
	// 新消息：流式期间 updatedAt 未变时不重读磁盘；非流式（回合结束）始终刷新一次。
	lastText, lastRole := m.emitFreshConvMessages(sid, cid, meta.UpdatedAt, !streaming)
	if streaming {
		if strings.TrimSpace(st.Partial) != "" {
			sum.LastMessage = formatLastMessagePreview(st.Partial)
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
	if pmsg, ok := convPartialMessage(cid, st); ok {
		fp := st.Partial + "\x1f" + traceFingerprint(pmsg.Trace)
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
	details := map[string]cr.ApprovalInfo{}
	for _, a := range st.ApprovalDetails {
		details[a.ID] = a
	}
	live := map[string]bool{}
	var fresh []mobilecp.PendingApproval
	var gone []string
	m.mu.Lock()
	if m.approvals == nil {
		m.approvals = map[string]string{}
	}
	for _, aid := range st.Approvals {
		live[aid] = true
		k := sid + capSep + aid
		if m.approvals[k] == "" {
			app := convApproval(aid, details[aid])
			m.approvals[k] = app.Kind
			fresh = append(fresh, app)
		}
	}
	// 之前推过的卡不在列表里了：解决掉了（谁点的都是 allow；超时 / 拒绝按 expired 报，手机只收起）
	for k := range m.approvals {
		sp, aid, ok := strings.Cut(k, capSep)
		if ok && sp == sid && !live[aid] {
			gone = append(gone, aid)
			delete(m.approvals, k)
		}
	}
	m.mu.Unlock()
	for _, app := range fresh {
		m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventApproval, Approval: app})
	}
	for _, aid := range gone {
		m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventApprovalDone, Approval: mobilecp.PendingApproval{ID: aid}, Decision: "allow"})
	}
	if !streaming {
		m.emitSummary(sid, sum)
	}
}

func (m *mobilecpSessionSource) emitFreshConvMessages(sid, cid string, updatedAt int64, forceRead ...bool) (string, string) {
	if m.store == nil {
		return "", ""
	}
	force := len(forceRead) > 0 && forceRead[0]
	m.mu.Lock()
	if !force && m.seenInit[sid] && updatedAt > 0 && m.lastMsgSyncedAt[sid] == updatedAt {
		cached := m.lastMessages[cid]
		m.mu.Unlock()
		return cached.text, cached.role
	}
	m.mu.Unlock()
	raw, err := m.store.Messages(cid, mobilecpHistoryLimit)
	if err != nil {
		return "", ""
	}
	lastText, lastRole := lastMessageFromStoredRaw(cid, raw)
	m.updateConvLastMessageCache(cid, updatedAt, len(raw), lastText, lastRole)
	var fresh []mobilecp.HistoryMessage
	m.mu.Lock()
	if m.lastMsgSyncedAt == nil {
		m.lastMsgSyncedAt = map[string]int64{}
	}
	if updatedAt > 0 {
		m.lastMsgSyncedAt[sid] = updatedAt
	}
	seen := m.seen[sid]
	first := !m.seenInit[sid]
	if first {
		// 第一次（之前没调用过 convHistory）：已有的消息都算推过
		if seen == nil {
			seen = make(map[string]bool, len(raw))
			m.seen[sid] = seen
		}
		if m.seenInit == nil {
			m.seenInit = map[string]bool{}
		}
		m.seenInit[sid] = true
	}
	for i, r := range raw {
		mid := convMessageID(cid, r, i)
		if first || seen[mid] {
			seen[mid] = true
			continue
		}
		seen[mid] = true
		msg := convStoredMessage(cid, i, r)
		msg.ID = mid
		fresh = append(fresh, msg)
	}
	if len(seen) > 2000 {
		trimmed := make(map[string]bool, len(raw))
		for i, r := range raw {
			trimmed[convMessageID(cid, r, i)] = true
		}
		m.seen[sid] = trimmed
	}
	m.mu.Unlock()
	for _, msg := range fresh {
		m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventMessage, Message: msg})
	}
	return lastText, lastRole
}

// harnessEvent：编排器的事件（见 wireMobilecpHarnessEvents）。
//   - "event"：标签里的流式文本 / 工具调用 / 权限卡；
//   - "tabs"：标签状态（在跑 / 空闲 / 出错）；
//   - "tab-finished"：一轮结束：补最后一条完整消息，出错时推 session.error。
//
// 这里只读事件带进来的值，推给门面是内存操作。
func (m *mobilecpSessionSource) harnessEvent(name string, v any) {
	if m.isActive != nil && !m.isActive() {
		return
	}
	switch name {
	case "event":
		ev, _ := v.(*util.Obj)
		if ev == nil {
			return
		}
		tabID := util.Str(ev.Get("tabId"))
		inner, _ := ev.Get("event").(*util.Obj)
		if inner == nil || !mobilecpTabIDOK(tabID) {
			return
		}
		sid := mobilecpTabPrefix + tabID
		switch typ := util.Str(inner.Get("type")); typ {
		case "text-delta", "text", "done":
			delta := util.Str(inner.Get("text"))
			var cur string
			var changed bool
			var traces []mobilecp.TraceItem
			m.mu.Lock()
			if m.tabPartial == nil {
				m.tabPartial = map[string]string{}
			}
			prev := m.tabPartial[sid]
			switch typ {
			case "text-delta":
				cur = prev + delta
			case "text":
				cur, _ = cli.MergeAssistantText(prev, delta, nil, "segment")
			case "done":
				cur, _ = cli.MergeAssistantText(prev, delta, nil, "final")
			}
			if cur != "" && cur != prev {
				m.tabPartial[sid] = cur
				changed = true
			}
			traces = append([]mobilecp.TraceItem(nil), m.tabLiveTraces[sid]...)
			m.mu.Unlock()
			if changed {
				emitPartial := func() {
					m.mu.Lock()
					latest := m.tabPartial[sid]
					latestTraces := append([]mobilecp.TraceItem(nil), m.tabLiveTraces[sid]...)
					m.mu.Unlock()
					if latest == "" {
						return
					}
					m.emit(sid, mobilecp.SourceEvent{
						Type: mobilecp.EventMessage,
						Message: mobilecp.HistoryMessage{
							ID:        tabPartialMessageID(tabID),
							Role:      "assistant",
							Text:      clipRunes(latest, mobilecpTextLimit),
							Trace:     latestTraces,
							Timestamp: time.Now().UnixMilli(),
							Partial:   true,
						},
					})
				}
				if typ == "text-delta" {
					m.mu.Lock()
					if m.tabDeltaTimers == nil {
						m.tabDeltaTimers = map[string]*time.Timer{}
					}
					if m.closed {
						m.mu.Unlock()
						return
					}
					if m.tabDeltaTimers[sid] == nil {
						// Leading-edge emit on first delta; coalesce subsequent bursts inside 60ms.
						m.tabDeltaTimers[sid] = time.AfterFunc(60*time.Millisecond, func() {
							m.mu.Lock()
							closed := m.closed
							delete(m.tabDeltaTimers, sid)
							m.mu.Unlock()
							if !closed {
								emitPartial()
							}
						})
						m.mu.Unlock()
						emitPartial()
					} else {
						m.mu.Unlock()
					}
				} else {
					m.mu.Lock()
					if tm := m.tabDeltaTimers[sid]; tm != nil {
						tm.Stop()
						delete(m.tabDeltaTimers, sid)
					}
					m.mu.Unlock()
					emitPartial()
				}
				_ = traces
			}
		case "tool", "thinking", "agent":
			var item mobilecp.TraceItem
			switch typ {
			case "tool":
				stStr := normalizeTraceStatus(util.Str(inner.Get("status")))
				name := util.Str(inner.Get("name"))
				title := util.Str(inner.Get("title"))
				detail := util.Str(inner.Get("detail"))
				if title == "" {
					title = detail
				}
				tid := util.Str(inner.Get("id"))
				if tid == "" {
					tid = name + ":" + detail
				}
				item = mobilecp.TraceItem{
					ID:     tid,
					Kind:   "tool",
					Name:   name,
					Title:  clipRunes(title, 200),
					Detail: clipRunes(detail, 800),
					Input:  clipRunes(anyToString(inner.Get("input")), 2000),
					Output: clipRunes(anyToString(inner.Get("output")), 3200),
					Status: stStr,
					At:     time.Now().UnixMilli(),
				}
			case "thinking":
				txt := strings.TrimSpace(util.Str(inner.Get("text")))
				if txt == "" {
					return
				}
				item = mobilecp.TraceItem{
					ID:     "live-thinking",
					Kind:   "thinking",
					Detail: clipRunes(txt, 2400),
					Status: "running",
					At:     time.Now().UnixMilli(),
				}
			case "agent":
				op := util.Str(inner.Get("op"))
				stStr := "running"
				if op == "stop" {
					stStr = "done"
				}
				item = mobilecp.TraceItem{
					ID:     util.Str(inner.Get("id")),
					Kind:   "agent",
					Name:   util.Str(inner.Get("label")),
					Title:  op,
					Status: stStr,
					At:     time.Now().UnixMilli(),
				}
			}
			m.upsertTabLiveTrace(sid, item)
			m.mu.Lock()
			cur := m.tabPartial[sid]
			traces := append([]mobilecp.TraceItem(nil), m.tabLiveTraces[sid]...)
			m.mu.Unlock()
			m.emit(sid, mobilecp.SourceEvent{
				Type: mobilecp.EventMessage,
				Message: mobilecp.HistoryMessage{
					ID:        tabPartialMessageID(tabID),
					Role:      "assistant",
					Text:      clipRunes(cur, mobilecpTextLimit),
					Trace:     traces,
					Timestamp: time.Now().UnixMilli(),
					Partial:   true,
				},
			})
		case "permission":
			rawKind := util.Str(inner.Get("kind"))
			if rawKind == "" {
				rawKind = "tool"
			}
			kind := rawKind
			if kind == "approve-plan" {
				kind = "plan"
			}
			aid := util.Str(inner.Get("id"))
			toolName := util.Str(inner.Get("toolName"))
			if aid == "" {
				return
			}
			// 若用户在手机端已选择过「本会话允许同类普通工具」，直接自动放行
			if kind == "tool" && toolName != "" && m.isSessionToolGranted(sid, toolName) {
				if orch := m.orchestrator(); orch != nil {
					_ = callOrchSafe(func() { orch.ReplyPermission(tabID, aid, true, "", "") })
					return
				}
			}
			p := mobilecp.PendingApproval{
				ID:              aid,
				Kind:            kind,
				Summary:         util.Str(inner.Get("summary")),
				Tool:            toolName,
				CanApprovePlan:  rawKind == "approve-plan",
				CanAllowSession: rawKind != "approve-plan",
			}
			if rawKind == "approve-plan" {
				p.Options = []mobilecp.ApprovalOption{
					{ID: "manual", Kind: "manual", Name: "逐项确认"},
					{ID: "acceptEdits", Kind: "acceptEdits", Name: "自动编辑"},
				}
			} else {
				p.Options = []mobilecp.ApprovalOption{
					{ID: "allow_once", Kind: "allow_once", Name: "仅本次"},
					{ID: "allow_session", Kind: "allow_always", Name: "本会话允许"},
				}
			}
			m.mu.Lock()
			if m.approvals == nil {
				m.approvals = map[string]string{}
			}
			k := sid + capSep + p.ID
			known := m.approvals[k] != ""
			m.approvals[k] = p.Kind
			m.mu.Unlock()
			if !known {
				m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventApproval, Approval: p})
			}
		case "permission-resolved":
			aid := util.Str(inner.Get("id"))
			if aid == "" {
				return
			}
			m.mu.Lock()
			known := false
			if _, ok := m.approvals[sid+capSep+aid]; ok {
				delete(m.approvals, sid+capSep+aid)
				known = true
			}
			m.mu.Unlock()
			if !known {
				return // 这张卡没推给过手机（或被用户点掉时略过）：不凭空补一条
			}
			dec := "allow"
			switch util.Str(inner.Get("reason")) {
			case "denied", "deny", "timeout":
				dec = "expired"
			}
			m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventApprovalDone, Approval: mobilecp.PendingApproval{ID: aid}, Decision: dec})
		}
	case "tabs":
		obj, _ := v.(*util.Obj)
		if obj == nil {
			return
		}
		items, _ := obj.Get("tabs").([]any)
		liveTabSIDs := make(map[string]bool, len(items))
		for _, x := range items {
			tab, _ := x.(*util.Obj)
			if tab == nil {
				continue
			}
			tid := util.Str(tab.Get("id"))
			if !mobilecpTabIDOK(tid) {
				continue
			}
			liveTabSIDs[mobilecpTabPrefix+tid] = true
			backend := util.Str(tab.Get("backend"))
			if backend == "" || backend == "nomi" {
				continue
			}
			updatedAt, _ := util.Num(tab.Get("updatedAt"))
			status := mobilecp.StatusIdle
			switch util.Str(tab.Get("status")) {
			case "running", "queued":
				status = mobilecp.StatusRunning
			case "error":
				status = mobilecp.StatusError
			default:
				if util.Truthy(tab.Get("lastError")) {
					status = mobilecp.StatusError
				}
			}
			// PendingPermissions 在编排器自己的锁里读
			tabSID := mobilecpTabPrefix + tid
			pending := m.pendingPermissions(tid)
			if qCount := len(m.pendingQuestionsForSession(tabSID)); qCount > 0 {
				pending += qCount
				status = mobilecp.StatusWaitingApproval
			} else if pending > 0 {
				status = mobilecp.StatusWaitingApproval
			}
			pid, pname := m.resolveProjectName(util.Str(tab.Get("projectId")), util.Str(tab.Get("cwd")))
			tModel, tModelLabel, tEffort := m.summarizeTabModel(tab)
			var tabMsgs []*util.Obj
			if orch := m.orchestrator(); orch != nil {
				_ = callOrchSafe(func() { tabMsgs = orch.TabMessages(tid) })
			}
			lastText, lastRole := m.tabLastMessage(tid, tabMsgs)
			m.emitSummary(tabSID, mobilecp.SessionSummary{Kind: mobilecp.KindAgentTab, Title: util.Str(tab.Get("title")),
				Status: status, Backend: backend, Model: tModel, ModelLabel: tModelLabel, Effort: tEffort,
				ProjectID: pid, ProjectName: pname,
				PendingApprovals: pending, UpdatedAt: int64(updatedAt),
				LastMessage: lastText, LastMessageRole: lastRole})
		}
		m.mu.Lock()
		for sid := range m.tabPartial {
			if !liveTabSIDs[sid] {
				delete(m.tabPartial, sid)
			}
		}
		for sid := range m.tabLiveTraces {
			if !liveTabSIDs[sid] {
				delete(m.tabLiveTraces, sid)
			}
		}
		m.mu.Unlock()
	case "tab-finished":
		fin, ok := v.(harness.TabFinished)
		if !ok || !mobilecpTabIDOK(fin.TabID) {
			return
		}
		sid := mobilecpTabPrefix + fin.TabID
		m.mu.Lock()
		delete(m.tabPartial, sid)
		delete(m.tabLiveTraces, sid)
		m.mu.Unlock()
		// 一轮结束：按 transcript（没变化的话）补最后一条完整消息；只推没推过的 id
		orch := m.orchestrator()
		if orch != nil {
			var msgs []*util.Obj
			_ = callOrchSafe(func() { msgs = orch.TabMessages(fin.TabID) })
			if n := len(msgs); n > 0 {
				msg := tabMessage(msgs[n-1])
				seenKey := "msg:" + msg.ID
				if msg.ID == "" {
					seenKey = "msg-anon:" + strconv.FormatInt(msg.Timestamp, 10) + ":" + strconv.Itoa(len(msg.Text))
				}
				m.mu.Lock()
				seen := m.seen[sid]
				if seen == nil {
					seen = map[string]bool{}
					m.seen[sid] = seen
				}
				fresh := !seen[seenKey]
				seen[seenKey] = true
				m.mu.Unlock()
				if fresh {
					m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventMessage, Message: msg})
				}
			}
		}
		if !fin.Ok && fin.Error != nil && *fin.Error != "" {
			m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventError, ErrorText: *fin.Error})
		}
	}
}

// pendingPermissions：某个标签还在等的权限请求数。
func (m *mobilecpSessionSource) pendingPermissions(tid string) int {
	orch := m.orchestrator()
	if orch == nil {
		return 0
	}
	var n int
	_ = callOrchSafe(func() { n = orch.PendingPermissions(tid) })
	return n
}

// emitSummary：状态 / 标题 / 待批数（或非运行态时的最后一条消息）变了才推，避免流式逐字刷屏。
func (m *mobilecpSessionSource) emitSummary(sid string, sum mobilecp.SessionSummary) {
	sum.ID = sid
	key := sum.Status + "\x1f" + sum.Title + "\x1f" + sum.Backend + "\x1f" + sum.Model + "\x1f" + sum.Effort + "\x1f" + sum.ProjectID + "\x1f" + strconv.Itoa(sum.PendingApprovals)
	if sum.Status != mobilecp.StatusRunning {
		key += "\x1f" + sum.LastMessage + "\x1f" + sum.LastMessageRole
	}
	m.mu.Lock()
	if m.states == nil {
		m.states = map[string]string{}
	}
	if len(m.states) >= 256 {
		if _, exists := m.states[sid]; !exists {
			for k := range m.states {
				delete(m.states, k)
				if len(m.states) < 256 {
					break
				}
			}
		}
	}
	prev, ok := m.states[sid]
	m.states[sid] = key
	m.mu.Unlock()
	if ok && prev == key {
		return
	}
	m.emit(sid, mobilecp.SourceEvent{Type: mobilecp.EventUpdate, Summary: sum})
}

func formatLastMessagePreview(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "```") {
			rest := strings.TrimSpace(strings.TrimPrefix(l, "```"))
			if rest != "" {
				// 行内带语言标（如 ```go）则跳过，只保留正文
				continue
			}
			continue
		}
		for strings.HasPrefix(l, "#") || strings.HasPrefix(l, ">") {
			l = strings.TrimSpace(strings.TrimLeft(l, "#>"))
		}
		l = strings.ReplaceAll(l, "**", "")
		l = strings.ReplaceAll(l, "__", "")
		if l != "" {
			cleaned = append(cleaned, l)
		}
	}
	out := strings.Join(strings.Fields(strings.Join(cleaned, " ")), " ")
	if out == "" {
		out = strings.Join(strings.Fields(trimmed), " ")
	}
	return clipRunes(out, 160)
}

func lastMessageFromStoredRaw(cid string, raw []json.RawMessage) (string, string) {
	for i := len(raw) - 1; i >= 0; i-- {
		var hdr struct {
			Hidden bool `json:"hidden"`
		}
		_ = json.Unmarshal(raw[i], &hdr)
		if hdr.Hidden {
			continue
		}
		msg := convStoredMessage(cid, i, raw[i])
		if strings.TrimSpace(msg.Text) == "" {
			continue
		}
		text := formatLastMessagePreview(msg.Text)
		if text == "" {
			text = clipRunes(strings.TrimSpace(msg.Text), 160)
		}
		return text, msg.Role
	}
	return "", ""
}

func lastMessageFromTabObjs(msgs []*util.Obj) (string, string) {
	for i := len(msgs) - 1; i >= 0; i-- {
		hm := tabMessage(msgs[i])
		if strings.TrimSpace(hm.Text) == "" {
			continue
		}
		text := formatLastMessagePreview(hm.Text)
		if text == "" {
			text = clipRunes(strings.TrimSpace(hm.Text), 160)
		}
		return text, hm.Role
	}
	return "", ""
}

func (m *mobilecpSessionSource) updateConvLastMessageCache(cid string, updatedAt int64, count int, text, role string) {
	if cid == "" {
		return
	}
	m.mu.Lock()
	if m.lastMessages == nil {
		m.lastMessages = map[string]cachedLastMessage{}
	}
	if len(m.lastMessages) >= 128 {
		if _, exists := m.lastMessages[cid]; !exists {
			for k := range m.lastMessages {
				delete(m.lastMessages, k)
				if len(m.lastMessages) < 128 {
					break
				}
			}
		}
	}
	m.lastMessages[cid] = cachedLastMessage{
		updatedAt: updatedAt,
		count:     count,
		text:      text,
		role:      role,
	}
	m.mu.Unlock()
}

func (m *mobilecpSessionSource) convLastMessage(cid string, updatedAt int64, count int) (string, string) {
	if m.store == nil || cid == "" {
		return "", ""
	}
	m.mu.Lock()
	cached, ok := m.lastMessages[cid]
	m.mu.Unlock()
	if ok {
		if count >= 0 && cached.updatedAt == updatedAt && cached.count == count {
			return cached.text, cached.role
		}
		if count < 0 && updatedAt > 0 && cached.updatedAt == updatedAt {
			return cached.text, cached.role
		}
	}
	raw, err := m.store.Messages(cid, 8)
	if err != nil {
		return "", ""
	}
	text, role := lastMessageFromStoredRaw(cid, raw)
	saveCount := count
	if saveCount < 0 {
		saveCount = len(raw)
	}
	m.updateConvLastMessageCache(cid, updatedAt, saveCount, text, role)
	return text, role
}

func (m *mobilecpSessionSource) tabLastMessage(tid string, msgs []*util.Obj) (string, string) {
	sid := mobilecpTabPrefix + tid
	m.mu.Lock()
	partial := m.tabPartial[sid]
	m.mu.Unlock()
	if strings.TrimSpace(partial) != "" {
		return formatLastMessagePreview(partial), "assistant"
	}
	return lastMessageFromTabObjs(msgs)
}

// emit：门面的出口（只在 main 里接一次 phoneCtl.SourceEvent）。若该 CLI 标签关联了侧栏镜像对话，一并推送。
func (m *mobilecpSessionSource) emit(sid string, ev mobilecp.SourceEvent) {
	ev.SessionID = sid
	if m.onEvent != nil {
		m.onEvent(sid, ev)
	}
	if strings.HasPrefix(sid, mobilecpTabPrefix) && m.onEvent != nil {
		tid := sid[len(mobilecpTabPrefix):]
		m.mu.Lock()
		cid := m.tabMirrors[tid]
		m.mu.Unlock()
		if cid != "" {
			mirrorSID := mobilecpConvPrefix + cid
			mirrorEv := ev
			mirrorEv.SessionID = mirrorSID
			if ev.Type == mobilecp.EventUpdate {
				sum := ev.Summary
				sum.ID = mirrorSID
				sum.Kind = mobilecp.KindConversation
				mirrorEv.Summary = sum
			}
			m.onEvent(mirrorSID, mirrorEv)
		}
	}
}

// ---- 错误 ----

// runtimeBusyErr：运行时正在忙（在回答上一轮 / 等批准）。门面的会话方法只认这几种错误：
// 自己的错误码（*mobilecp.Error）、ErrSessionNotFound，以及契约的 *contract.Error（mapSourceErr 按码映射）。
// 这里用的是门面已有的码，不另发明协议码：RUNTIME_BUSY → FORBIDDEN。
func runtimeBusyErr(msg string) error { return mobilecp.NewError(mobilecp.CodeForbidden, msg) }

// planDesktopOnlyErr：批准计划 / 恢复提示只能去电脑上处理。BAD_INPUT（手机给了这边永远不会接受的答案）。
// 误用 FORBIDDEN，与 RUNTIME_BUSY（现在不行）区分开。
func planDesktopOnlyErr(msg string) error { return mobilecp.NewError(mobilecp.CodeBadInput, msg) }

// ---- 小工具 ----

func (m *mobilecpSessionSource) orchestrator() *harness.Orchestrator {
	if m.harness == nil {
		return nil
	}
	return m.harness()
}

func mobilecpTabIDOK(id string) bool {
	if id == "" || id == harness.MainTabID || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

const capSep = "\x1f"

// mobilecpTabView：一次取回的标签快照。
type mobilecpTabView struct {
	id, title, backend, status string
	projectID, cwd             string
	updatedAt                  int64
	messages                   []*util.Obj
	perms                      []harness.PendingPerm
}

// 编译期检查：适配器是门面的真相源，也实现了扩展窄端口。
var (
	_ mobilecp.SessionSource     = (*mobilecpSessionSource)(nil)
	_ mobilecpCancelExtensions   = (*mobilecpSessionSource)(nil)
	_ mobilecpApprovalExtensions = (*mobilecpSessionSource)(nil)
	_ mobilecpRuntimeExtensions  = (*mobilecpSessionSource)(nil)
	_ mainchatRegistryView       = (*mainchat.Registry)(nil)
	_ mainchatApproveDetailView  = (*mainchat.Registry)(nil)
)
