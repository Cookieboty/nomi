package browserwindow

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
	"github.com/google/uuid"
)

// A tool can only operate its own randomly allocated sidebar tab. User-created
// tabs, including tabs displaying the very same URL, are never candidates.
type recoveredHandoff struct {
	request, inboxID, runID, actor, site, reason, entry string
}

type session struct {
	id, actor, request string
	site, reason       string
	runID              string
	background         bool
	reply              chan bool
	busy               bool
	tabs               map[string]bool
}

func (s *session) window() string { return "browser:browser:" + s.id }
func browserError(code string) error {
	return &desktop.ToolError{Code: code, Message: i18n.T(browserMessages[code])}
}

// SetRecoveredHandoffResume binds the browser Continue/Stop action to the
// durable Bot inbox. The handler is called once per recovered request.
func (m *Manager) SetRecoveredHandoffResume(fn func(inboxID string, proceed bool) bool) {
	m.recoveredMu.Lock()
	m.recoveredResume = fn
	m.recoveredMu.Unlock()
}

// RestoreHandoff rebuilds a hidden run-owned page and emits a fresh request
// after an application restart. The saved URL is already sanitized by the Bot
// journal and the tab key is reused so verification resumes on the same page.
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
	if current := m.open[id]; current != nil && !current.background {
		m.mu.Unlock()
		return false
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

// Acquire serializes actions for a user-visible assisted browser tab.
func (m *Manager) Acquire(ctx context.Context, owner, actor, target string) (string, func(), error) {
	return m.acquire(ctx, owner, actor, target, false)
}

// AcquireBackground serializes actions in a hidden native WebView. The page is
// revealed only when Handoff asks the user to sign in or make a decision.
func (m *Manager) AcquireBackground(ctx context.Context, owner, actor, target string) (string, func(), error) {
	return m.acquire(ctx, owner, actor, target, true)
}

func (m *Manager) acquire(ctx context.Context, owner, actor, target string, background bool) (string, func(), error) {
	if _, ok := m.host().(shell.BrowserEvaluator); !ok || m.emit == nil {
		return "", nil, browserError("unsupported")
	}
	if ctx.Err() != nil || owner == "" {
		return "", nil, browserError("no_page")
	}
	m.mu.Lock()
	if m.sessions == nil {
		m.sessions = make(map[string]*session)
	}
	s := m.sessions[owner]
	for key, other := range m.sessions {
		// Hidden Bot pages are isolated by run and can execute concurrently.
		// A visible chat tab still owns the shared assisted-browser surface.
		if other.busy && (key == owner || !background || !other.background) {
			m.mu.Unlock()
			return "", nil, browserError("busy")
		}
	}
	if target != "" {
		// Prune closed tabs even when a run never requested browser_close.
		for key, old := range m.sessions {
			if !old.busy && !m.hasTab(old) {
				delete(m.sessions, key)
			}
		}
		if len(m.open) >= maxWindows {
			m.mu.Unlock()
			return "", nil, browserError("busy")
		}
		tabs := map[string]bool{}
		if s != nil {
			for old := range s.tabs {
				if m.open["browser:browser:"+old] != nil {
					tabs[old] = true
				}
			}
		}
		s = &session{id: uuid.NewString(), actor: actor, runID: runIDFromOwner(owner), background: background, tabs: tabs}
		tabs[s.id] = true
		m.sessions[owner] = s
	} else if s == nil || m.open[s.window()] == nil {
		m.mu.Unlock()
		return "", nil, browserError("no_page")
	}
	s.busy = true
	m.mu.Unlock()
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			m.mu.Lock()
			s.busy = false
			cancelled := ctx.Err() != nil
			m.mu.Unlock()
			if cancelled {
				m.closeSession(s)
			}
		})
	}
	if target != "" {
		if background {
			// Create the WebView in the background. The browser remains available
			// to the agent even when no sidebar tab is mounted.
			if res := m.ShowBackgroundOwned(s.window(), target, 0); !res.OK {
				release()
				return "", nil, browserError(resReason(res))
			}
			m.emit("browserWindow.assist", m.assistEvent(s, map[string]any{
				"action": "open", "id": s.id, "url": target, "actor": actor, "background": true,
			}))
			m.emitAgentState(s.id, "opening", "")
		} else {
			// The interactive chat path owns a visible sidebar tab. Its event
			// handler mounts the tab and calls ShowOwned.
			m.emit("browserWindow.assist", m.assistEvent(s, map[string]any{
				"action": "open", "id": s.id, "url": target, "actor": actor,
			}))
		}
		wait, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		tick := time.NewTicker(60 * time.Millisecond)
		defer tick.Stop()
		seen := false
		for {
			m.mu.Lock()
			st := m.open[s.window()]
			loaded := st != nil && st.loaded
			failed := st != nil && st.failed
			m.mu.Unlock()
			if loaded && !failed {
				m.emitAgentState(s.id, "reading", "")
				break
			}
			if failed || (seen && st == nil) || wait.Err() != nil {
				winID := s.window()
				tabID := s.id
				release()
				m.Close(winID)
				m.mu.Lock()
				if s.tabs != nil {
					delete(s.tabs, tabID)
				}
				m.mu.Unlock()
				m.emitAgentState(tabID, "failed", "")
				return "", nil, browserError("load_failed")
			}
			seen = seen || st != nil
			select {
			case <-wait.Done():
			case <-tick.C:
			}
		}
	}
	return s.window(), release, nil
}

func (m *Manager) Evaluate(ctx context.Context, id, script string) (string, error) {
	m.mu.Lock()
	st := m.open[id]
	m.mu.Unlock()
	if st == nil || ctx.Err() != nil {
		return "", browserError("no_page")
	}
	host, ok := m.host().(shell.BrowserEvaluator)
	if !ok {
		return "", browserError("unsupported")
	}
	raw, err := host.EvaluateBrowser(ctx, id, script)
	if err != nil || ctx.Err() != nil {
		return "", browserError("load_failed")
	}
	return raw, nil
}

// AgentState reports progress without revealing the page. It is intentionally
// best-effort so an unavailable UI never blocks the browser action itself.
func (m *Manager) AgentState(id, phase, ref, site string) {
	if strings.HasPrefix(id, "browser:browser:") {
		id = strings.TrimPrefix(id, "browser:browser:")
	}
	if m.emit == nil || id == "" {
		return
	}
	payload := map[string]any{"action": "state", "id": id, "phase": phase}
	m.mu.Lock()
	for _, s := range m.sessions {
		if s.id == id {
			if s.runID != "" {
				payload["runId"] = s.runID
			}
			break
		}
	}
	m.mu.Unlock()
	if ref != "" {
		payload["ref"] = ref
	}
	if site != "" {
		payload["site"] = site
	}
	m.emit("browserWindow.assist", payload)
}

func (m *Manager) CloseAssisted(id string) error {
	if !strings.HasPrefix(id, "browser:browser:") || !m.Close(id) {
		return browserError("no_page")
	}
	sessionID := strings.TrimPrefix(id, "browser:browser:")
	m.emitAgentState(sessionID, "done", "")
	m.emit("browserWindow.assist", map[string]any{"action": "close", "id": sessionID})
	return nil
}

// Handoff parks the original tool call, so continuing never replays a node.
func (m *Manager) Handoff(ctx context.Context, owner, id, site, reason string) error {
	m.mu.Lock()
	s := m.sessions[owner]
	if s == nil || s.window() != id || !s.busy || m.open[id] == nil {
		m.mu.Unlock()
		return browserError("no_page")
	}
	request := uuid.NewString()
	reply := make(chan bool, 1)
	s.request = request
	s.reply = reply
	s.site = site
	s.reason = reason
	pageURL := ""
	if st := m.open[id]; st != nil {
		pageURL = st.url
	}
	m.mu.Unlock()
	proceeded := false
	defer func() {
		m.mu.Lock()
		s.request = ""
		s.reply = nil
		s.site = ""
		s.reason = ""
		m.mu.Unlock()
		m.emit("browserWindow.assist", map[string]any{"action": "clear", "id": s.id, "request": request})
		if proceeded {
			m.emitAgentState(s.id, "verifying", site)
		}
	}()
	event := map[string]any{"action": "handoff", "phase": "handoff", "id": s.id, "actor": s.actor, "site": site, "request": request}
	if pageURL != "" {
		event["url"] = pageURL
	}
	m.emitAgentState(s.id, "handoff", site)
	if reason == "upload" || reason == "download" {
		event["transfer"] = reason
	}
	m.emit("browserWindow.assist", m.assistEvent(s, event))
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return browserError("handoff_timeout")
		case proceed := <-reply:
			if !proceed || ctx.Err() != nil {
				return browserError("user_denied")
			}
			proceeded = true
			return nil
		case <-tick.C:
			m.mu.Lock()
			closed := m.open[id] == nil
			m.mu.Unlock()
			if closed {
				return browserError("no_page")
			}
		}
	}
}

func (m *Manager) ShowBackgroundOwned(id, rawURL string, owner int) ShowResult {
	if id == "" || len(id) > maxID {
		return showResult("failed", "id")
	}
	target, err := normalizeURL(rawURL)
	if err != nil {
		return showResult("failed", err.Error())
	}
	host := m.host()
	if host == nil {
		return showResult("unsupported", "")
	}
	background, ok := host.(shell.BackgroundBrowserHost)
	if !ok {
		res := m.ShowOwned(id, target, Region{}, owner)
		if res.OK {
			m.SetRegion(id, Region{}, false)
		}
		return res
	}
	events := shell.BrowserEvents{
		Loaded: func(u string, ok bool, message string) { m.loaded(id, u, ok, message) },
		Closed: func() { m.closed(id) },
	}
	m.mu.Lock()
	cur := m.open[id]
	if cur == nil && len(m.open) >= maxWindows {
		m.mu.Unlock()
		return showResult("failed", "too many windows")
	}
	if cur != nil && cur.owner == 0 {
		owner = 0
	}
	m.open[id] = &state{url: target, visible: false, background: true, owner: owner}
	m.mu.Unlock()
	if err := background.OpenBrowserBackground(id, target, events); err != nil {
		m.mu.Lock()
		delete(m.open, id)
		m.mu.Unlock()
		return showResult("failed", err.Error())
	}
	return showResult("", "")
}

func runIDFromOwner(owner string) string {
	if !strings.HasPrefix(owner, "run:") {
		return ""
	}
	return strings.TrimPrefix(owner, "run:")
}

func (m *Manager) assistEvent(s *session, event map[string]any) map[string]any {
	if s != nil && s.runID != "" {
		event["runId"] = s.runID
	}
	return event
}

func (m *Manager) closeSession(s *session) {
	if s == nil {
		return
	}
	m.mu.Lock()
	if current := m.sessions["run:"+s.runID]; current == s && s.runID != "" {
		delete(m.sessions, "run:"+s.runID)
	} else {
		for owner, current := range m.sessions {
			if current == s {
				delete(m.sessions, owner)
				break
			}
		}
	}
	pendingReq := s.request
	pendingTab := s.id
	s.request = ""
	s.site = ""
	s.reason = ""
	runID := s.runID
	tabs := make([]string, 0, len(s.tabs))
	openIDs := make([]string, 0, len(s.tabs))
	for tab := range s.tabs {
		tabs = append(tabs, tab)
		id := "browser:browser:" + tab
		if _, ok := m.open[id]; ok {
			delete(m.open, id)
			openIDs = append(openIDs, id)
		}
	}
	m.mu.Unlock()
	for _, tab := range tabs {
		m.deleteRecovered("browser:browser:" + tab)
	}
	if host := m.host(); host != nil {
		for _, id := range openIDs {
			host.CloseBrowser(id)
		}
	}
	if m.emit != nil {
		if pendingReq != "" && pendingTab != "" {
			m.emit("browserWindow.assist", map[string]any{"action": "clear", "id": pendingTab, "request": pendingReq})
		}
		for _, tab := range tabs {
			stateEv := map[string]any{"action": "state", "id": tab, "phase": "done"}
			if runID != "" {
				stateEv["runId"] = runID
			}
			m.emit("browserWindow.assist", stateEv)
			closeEv := map[string]any{"action": "close", "id": tab}
			if runID != "" {
				closeEv["runId"] = runID
			}
			m.emit("browserWindow.assist", closeEv)
		}
	}
}

// CloseRun releases all hidden pages owned by one durable Bot run. A paused
// run keeps its page until it becomes terminal, so a resumed step can continue
// from the existing tab.
func (m *Manager) CloseRun(runID string) {
	if runID == "" {
		return
	}
	m.mu.Lock()
	s := m.sessions["run:"+runID]
	m.mu.Unlock()
	m.closeSession(s)
}

func resReason(res ShowResult) string {
	if res.Message != nil && *res.Message != "" {
		return *res.Message
	}
	if res.Reason != nil && *res.Reason != "" {
		return *res.Reason
	}
	return "unsupported"
}

func (m *Manager) emitAgentState(id, phase, site string) {
	if m.emit == nil || id == "" {
		return
	}
	payload := map[string]any{"action": "state", "id": id, "phase": phase}
	m.mu.Lock()
	for _, s := range m.sessions {
		if s.id == id {
			if s.runID != "" {
				payload["runId"] = s.runID
			}
			break
		}
	}
	m.mu.Unlock()
	if site != "" {
		payload["site"] = site
	}
	m.emit("browserWindow.assist", payload)
}

func (m *Manager) resume(caller int, id, request string, proceed bool) bool {
	m.mu.Lock()
	st := m.open[id]
	if st == nil || request == "" || (st.owner != caller && !(st.background && caller > 0)) {
		m.mu.Unlock()
		return false
	}
	for _, s := range m.sessions {
		if s.window() == id && s.request == request && s.reply != nil {
			s.reply <- proceed
			s.reply = nil
			m.mu.Unlock()
			return true
		}
	}
	m.mu.Unlock()
	m.recoveredMu.Lock()
	recovered := m.recovered[id]
	handler := m.recoveredResume
	if recovered == nil || recovered.request != request || handler == nil {
		m.recoveredMu.Unlock()
		return false
	}
	delete(m.recovered, id)
	m.recoveredMu.Unlock()
	if !handler(recovered.inboxID, proceed) {
		m.recoveredMu.Lock()
		if _, exists := m.recovered[id]; !exists {
			m.recovered[id] = recovered
		}
		m.recoveredMu.Unlock()
		return false
	}
	m.mu.Lock()
	if session := m.sessions["run:"+recovered.runID]; session != nil && session.request == request {
		session.request = ""
		session.site = ""
		session.reason = ""
	}
	m.mu.Unlock()
	tabID := strings.TrimPrefix(id, "browser:browser:")
	if m.emit != nil {
		m.emit("browserWindow.assist", map[string]any{"action": "clear", "id": tabID, "request": request})
	}
	if proceed {
		m.emitAgentState(tabID, "verifying", recovered.site)
	}
	return true
}

var browserMessages = map[string]string{
	"busy":            "ui.bots.browser-busy",
	"unsupported":     "ui.bots.browser-unsupported",
	"load_failed":     "ui.bots.browser-load-failed",
	"no_page":         "ui.bots.browser-no-page",
	"handoff_timeout": "ui.bots.browser-handoff-timeout",
	"user_denied":     "ui.bots.browser-user-denied",
}

func (m *Manager) hasTab(s *session) bool {
	for tab := range s.tabs {
		if m.open["browser:browser:"+tab] != nil {
			return true
		}
	}
	return false
}

// Switching is limited to still-open tabs allocated to this run.
func (m *Manager) AcquireTab(ctx context.Context, owner, tab string) (string, func(), error) {
	return m.acquireTab(ctx, owner, tab, true)
}

// AcquireTabBackground switches a background run without revealing its tab.
func (m *Manager) AcquireTabBackground(ctx context.Context, owner, tab string) (string, func(), error) {
	return m.acquireTab(ctx, owner, tab, false)
}

func (m *Manager) acquireTab(ctx context.Context, owner, tab string, reveal bool) (string, func(), error) {
	m.mu.Lock()
	s := m.sessions[owner]
	id := "browser:browser:" + tab
	if s == nil || !s.tabs[tab] || m.open[id] == nil || ctx.Err() != nil {
		m.mu.Unlock()
		return "", nil, browserError("no_page")
	}
	for key, other := range m.sessions {
		if other.busy && (key == owner || !s.background || !other.background) {
			m.mu.Unlock()
			return "", nil, browserError("busy")
		}
	}
	s.busy = true
	s.id = tab
	m.mu.Unlock()
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			m.mu.Lock()
			s.busy = false
			cancelled := ctx.Err() != nil
			m.mu.Unlock()
			if cancelled {
				m.closeSession(s)
			}
		})
	}
	if reveal {
		m.emit("browserWindow.assist", map[string]any{"action": "focus", "id": tab})
	}
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()
	for {
		m.mu.Lock()
		st := m.open[id]
		ok := st != nil && st.loaded && !st.failed
		m.mu.Unlock()
		if ok {
			return id, release, nil
		}
		if st == nil || wait.Err() != nil {
			release()
			return "", nil, browserError("no_page")
		}
		select {
		case <-wait.Done():
		case <-ticker.C:
		}
	}
}
