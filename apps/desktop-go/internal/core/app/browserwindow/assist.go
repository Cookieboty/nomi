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
	request, inboxID, runID, actor, site, reason string
}

type session struct {
	id, actor, request string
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
	m.mu.Lock()
	if current := m.open["browser:browser:"+tab]; current != nil && !current.background {
		m.mu.Unlock()
		return false
	}
	s := m.sessions[owner]
	if s == nil {
		s = &session{id: tab, actor: actor, runID: runID, background: true, tabs: map[string]bool{tab: true}}
		if m.sessions == nil {
			m.sessions = map[string]*session{}
		}
		m.sessions[owner] = s
	} else {
		s.id = tab
		s.actor = actor
		s.runID = runID
		s.background = true
		if s.tabs == nil {
			s.tabs = map[string]bool{}
		}
		s.tabs[tab] = true
	}
	m.mu.Unlock()
	if res := m.ShowBackgroundOwned("browser:browser:"+tab, target, 0); !res.OK {
		m.closeSession(s)
		return false
	}
	// Fallback hosts may use the regular window path. Keep the durable run
	// marked as background so a chat connection can still answer this request.
	m.mu.Lock()
	if st := m.open["browser:browser:"+tab]; st != nil {
		st.background = true
		st.owner = 0
	}
	m.mu.Unlock()
	request := uuid.NewString()
	m.recoveredMu.Lock()
	if m.recovered == nil {
		m.recovered = map[string]*recoveredHandoff{}
	}
	m.recovered["browser:browser:"+tab] = &recoveredHandoff{request: request, inboxID: inboxID, runID: runID, actor: actor, site: site, reason: reason}
	m.recoveredMu.Unlock()
	m.mu.Lock()
	s.request = request
	m.mu.Unlock()
	m.emitAgentState(tab, "handoff", site)
	m.emit("browserWindow.assist", map[string]any{"action": "handoff", "id": tab, "actor": actor, "site": site, "request": request, "url": target, "background": true, "runId": runID})
	return true
}

func (m *Manager) deleteRecovered(id string) {
	m.recoveredMu.Lock()
	delete(m.recovered, id)
	m.recoveredMu.Unlock()
}

// replayAssist emits durable handoffs again after the chat contract reconnects.
func (m *Manager) replayAssist() {
	if m.emit == nil {
		return
	}
	m.mu.Lock()
	events := make([]map[string]any, 0)
	for _, s := range m.sessions {
		if s.request == "" || s.id == "" {
			continue
		}
		event := map[string]any{"action": "handoff", "id": s.id, "actor": s.actor, "request": s.request, "background": s.background, "runId": s.runID}
		if st := m.open[s.window()]; st != nil && st.url != "" {
			event["url"] = st.url
		}
		events = append(events, event)
	}
	m.mu.Unlock()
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
				release()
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
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		s.request = ""
		s.reply = nil
		m.mu.Unlock()
		m.emit("browserWindow.assist", map[string]any{"action": "clear", "id": s.id, "request": request})
	}()
	event := map[string]any{"action": "handoff", "id": s.id, "actor": s.actor, "site": site, "request": request}
	m.mu.Lock()
	pageURL := ""
	if st := m.open[id]; st != nil {
		pageURL = st.url
	}
	m.mu.Unlock()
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
			m.emitAgentState(s.id, "verifying", site)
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
	ids := make([]string, 0, len(s.tabs))
	for tab := range s.tabs {
		id := "browser:browser:" + tab
		if _, ok := m.open[id]; ok {
			delete(m.open, id)
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		m.deleteRecovered(id)
	}
	m.mu.Unlock()
	host := m.host()
	if host == nil {
		return
	}
	for _, id := range ids {
		host.CloseBrowser(id)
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
	m.recoveredMu.Unlock()
	if recovered == nil || recovered.request != request || handler == nil || !handler(recovered.inboxID, proceed) {
		return false
	}
	m.deleteRecovered(id)
	m.mu.Lock()
	if session := m.sessions["run:"+recovered.runID]; session != nil && session.request == request {
		session.request = ""
	}
	m.mu.Unlock()
	m.emit("browserWindow.assist", map[string]any{"action": "clear", "id": strings.TrimPrefix(id, "browser:browser:"), "request": request})
	m.emitAgentState(strings.TrimPrefix(id, "browser:browser:"), "verifying", recovered.site)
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
