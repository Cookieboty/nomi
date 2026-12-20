package browserwindow

import (
	"net/url"
	"strings"

	"github.com/google/uuid"
)

func sameNormalizedURL(a, b string) bool {
	if a == b {
		return true
	}
	ua, ea := url.Parse(strings.TrimSpace(a))
	ub, eb := url.Parse(strings.TrimSpace(b))
	if ea != nil || eb != nil {
		return false
	}
	normPath := func(p string) string {
		if p == "" {
			return "/"
		}
		return p
	}
	normHost := func(u *url.URL) string {
		h := strings.ToLower(u.Hostname())
		p := u.Port()
		if (strings.EqualFold(u.Scheme, "http") && p == "80") || (strings.EqualFold(u.Scheme, "https") && p == "443") {
			p = ""
		}
		if p != "" {
			return h + ":" + p
		}
		return h
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) &&
		normHost(ua) == normHost(ub) &&
		normPath(ua.Path) == normPath(ub.Path) &&
		ua.RawQuery == ub.RawQuery &&
		ua.Fragment == ub.Fragment
}

// SetRecoveredHandoffResume binds the browser Continue/Stop action to the
// durable Bot inbox. The handler is called once per recovered request.
func (m *Manager) SetRecoveredHandoffResume(fn func(inboxID string, proceed bool) bool) {
	m.recoveredMu.Lock()
	m.recoveredResume = fn
	m.recoveredMu.Unlock()
}

// RestoreHandoff rebuilds a hidden run-owned page and emits a fresh request
// after an application restart. If the tab is already open in this process
// (for example after a live 5-minute handoff timeout), keep the live WebView
// and its loaded state intact so in-progress user input is never wiped.
func (m *Manager) RestoreHandoff(runID, tab, actor, site, entry, reason, inboxID string) bool {
	if runID == "" || tab == "" || inboxID == "" {
		return false
	}
	target, err := normalizeURL(entry)
	if err != nil {
		return false
	}
	owner := "run:" + runID
	id := "browser:browser:" + tab
	request := uuid.NewString()
	m.mu.Lock()
	alreadyOpen := m.open[id] != nil
	if current := m.open[id]; current != nil && !current.background {
		m.mu.Unlock()
		return false
	}
	if current := m.open[id]; current != nil {
		current.background = true
		current.owner = 0
		if current.url != "" {
			target = current.url
		}
	}
	s := m.sessions[owner]
	if s == nil {
		s = &session{id: tab, actor: actor, runID: runID, background: true, site: site, reason: reason, request: request, tabs: map[string]bool{tab: true}}
		if m.sessions == nil {
			m.sessions = map[string]*session{}
		}
		m.sessions[owner] = s
	} else {
		s.id = tab
		s.actor = actor
		s.runID = runID
		s.background = true
		s.site = site
		s.reason = reason
		s.request = request
		if s.tabs == nil {
			s.tabs = map[string]bool{}
		}
		s.tabs[tab] = true
	}
	m.mu.Unlock()
	m.recoveredMu.Lock()
	if m.recovered == nil {
		m.recovered = map[string]*recoveredHandoff{}
	}
	m.recovered[id] = &recoveredHandoff{request: request, inboxID: inboxID, runID: runID, actor: actor, site: site, reason: reason, entry: target}
	m.recoveredMu.Unlock()

	if !alreadyOpen {
		if res := m.ShowBackgroundOwned(id, target, 0); !res.OK {
			if isTransientBrowserHostError(res) {
				return true
			}
			m.closeSession(s)
			return false
		}
		// Fallback hosts may use the regular window path. Keep the durable run
		// marked as background so a chat connection can still answer this request.
		m.mu.Lock()
		if st := m.open[id]; st != nil {
			st.background = true
			st.owner = 0
		}
		m.mu.Unlock()
	}
	m.emitAgentState(tab, "handoff", site)
	event := map[string]any{"action": "handoff", "phase": "handoff", "id": tab, "actor": actor, "site": site, "request": request, "url": target, "background": true, "runId": runID}
	if reason == "upload" || reason == "download" {
		event["transfer"] = reason
	}
	if m.emit != nil {
		m.emit("browserWindow.assist", event)
	}
	return true
}

func isTransientBrowserHostError(res ShowResult) bool {
	if res.Reason != nil && *res.Reason == "unsupported" {
		return true
	}
	if res.Message == nil {
		return false
	}
	msg := strings.ToLower(*res.Message)
	return strings.Contains(msg, "no chat window") ||
		strings.Contains(msg, "no native window") ||
		strings.Contains(msg, "no app")
}

func (m *Manager) hasRecovered(id string) bool {
	m.recoveredMu.Lock()
	_, ok := m.recovered[id]
	m.recoveredMu.Unlock()
	return ok
}

func (m *Manager) deleteRecovered(id string) {
	m.recoveredMu.Lock()
	delete(m.recovered, id)
	m.recoveredMu.Unlock()
}

// ClearRecoveredInbox removes a restored browser handoff after the user
// resolves the same pause from the Bot inbox or mobile companion.
func (m *Manager) ClearRecoveredInbox(inboxID string, proceeded bool) {
	if inboxID == "" {
		return
	}
	var cleared []*recoveredHandoff
	var ids []string
	m.recoveredMu.Lock()
	for id, rec := range m.recovered {
		if rec.inboxID == inboxID {
			ids = append(ids, id)
			cleared = append(cleared, rec)
			delete(m.recovered, id)
		}
	}
	m.recoveredMu.Unlock()
	if len(cleared) == 0 {
		return
	}
	m.mu.Lock()
	for _, rec := range cleared {
		if session := m.sessions["run:"+rec.runID]; session != nil && session.request == rec.request {
			session.request = ""
			session.site = ""
			session.reason = ""
		}
	}
	m.mu.Unlock()
	for i, rec := range cleared {
		tabID := strings.TrimPrefix(ids[i], "browser:browser:")
		if m.emit != nil {
			m.emit("browserWindow.assist", map[string]any{"action": "clear", "id": tabID, "request": rec.request})
		}
		if proceeded {
			m.emitAgentState(tabID, "verifying", rec.site)
		}
	}
}

// replayAssist emits durable handoffs again after the chat contract reconnects.
func (m *Manager) replayAssist() {
	if m.emit == nil {
		return
	}
	type pendingRec struct {
		id  string
		rec *recoveredHandoff
	}
	m.recoveredMu.Lock()
	pending := make([]pendingRec, 0, len(m.recovered))
	for id, rec := range m.recovered {
		if rec != nil && rec.entry != "" {
			pending = append(pending, pendingRec{id: id, rec: rec})
		}
	}
	m.recoveredMu.Unlock()

	if len(pending) > 0 {
		m.mu.Lock()
		missing := make([]pendingRec, 0, len(pending))
		for _, item := range pending {
			if m.open[item.id] == nil {
				missing = append(missing, item)
			}
		}
		m.mu.Unlock()
		for _, item := range missing {
			if res := m.ShowBackgroundOwned(item.id, item.rec.entry, 0); res.OK {
				m.mu.Lock()
				if st := m.open[item.id]; st != nil {
					st.background = true
					st.owner = 0
				}
				m.mu.Unlock()
			}
		}
	}

	type candidate struct {
		id, tab, actor, request, runID, site, reason, openURL string
		background                                            bool
		hasOpen                                               bool
	}
	m.mu.Lock()
	cands := make([]candidate, 0, len(m.sessions))
	for _, s := range m.sessions {
		if s.request == "" || s.id == "" {
			continue
		}
		winID := s.window()
		st := m.open[winID]
		openURL := ""
		if st != nil {
			openURL = st.url
		}
		cands = append(cands, candidate{
			id:         winID,
			tab:        s.id,
			actor:      s.actor,
			request:    s.request,
			runID:      s.runID,
			site:       s.site,
			reason:     s.reason,
			openURL:    openURL,
			background: s.background,
			hasOpen:    st != nil,
		})
	}
	m.mu.Unlock()

	m.recoveredMu.Lock()
	events := make([]map[string]any, 0, len(cands))
	for _, c := range cands {
		rec := m.recovered[c.id]
		if !c.hasOpen && rec == nil {
			continue
		}
		url := c.openURL
		if url == "" && rec != nil {
			url = rec.entry
		}
		site := c.site
		if site == "" && rec != nil {
			site = rec.site
		}
		reason := c.reason
		if reason == "" && rec != nil {
			reason = rec.reason
		}
		event := map[string]any{
			"action":     "handoff",
			"phase":      "handoff",
			"id":         c.tab,
			"actor":      c.actor,
			"request":    c.request,
			"background": c.background,
			"runId":      c.runID,
		}
		if url != "" {
			event["url"] = url
		}
		if site != "" {
			event["site"] = site
		}
		if reason == "upload" || reason == "download" {
			event["transfer"] = reason
		}
		events = append(events, event)
	}
	m.recoveredMu.Unlock()

	for _, event := range events {
		m.emit("browserWindow.assist", event)
	}
}
