package browserwindow

import (
	"context"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

type evalHost struct{ fakeHost }

func (*evalHost) EvaluateBrowser(context.Context, string, string) (string, error) { return "{}", nil }

type backgroundEvalHost struct{ evalHost }

func (h *backgroundEvalHost) OpenBrowserBackground(id, url string, events shell.BrowserEvents) error {
	return h.OpenBrowser(id, url, shell.BrowserRegion{}, events)
}

func TestBackgroundStateCarriesRunID(t *testing.T) {
	host := &backgroundEvalHost{}
	var states []map[string]any
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		if msg["action"] == "open" {
			host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
		}
		if msg["action"] == "state" {
			states = append(states, msg)
		}
	})
	_, release, err := m.AcquireBackground(context.Background(), "run:state", "State", "https://example.com/state")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if len(states) == 0 || states[0]["runId"] != "state" {
		t.Fatalf("state event lost run id: %+v", states)
	}
}

func TestRecoveredHandoffUsesFreshRequestAndResolvesInbox(t *testing.T) {
	host := &backgroundEvalHost{}
	var request string
	var gotInbox string
	var gotProceed bool
	m := New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		if msg["action"] == "handoff" {
			request, _ = msg["request"].(string)
		}
	})
	m.SetRecoveredHandoffResume(func(inboxID string, proceed bool) bool {
		gotInbox, gotProceed = inboxID, proceed
		return true
	})
	if !m.RestoreHandoff("run:recovered", "tab-recovered", "Bot", "example.com", "https://example.com/login?token=removed", "identity", "inbox-1") {
		t.Fatal("restore handoff")
	}
	if request == "" {
		t.Fatal("missing fresh request")
	}
	if !m.resume(9, "browser:browser:tab-recovered", request, true) {
		t.Fatal("resume recovered handoff")
	}
	if gotInbox != "inbox-1" || !gotProceed {
		t.Fatalf("wrong resolution %q %v", gotInbox, gotProceed)
	}
	if m.resume(9, "browser:browser:tab-recovered", request, true) {
		t.Fatal("reused recovered request")
	}
}

func TestBackgroundBrowserRemainsEvaluableWhenHidden(t *testing.T) {
	host := &backgroundEvalHost{}
	m := New(func() shell.BrowserHost { return host }, nil)
	if res := m.ShowBackgroundOwned("browser:background", "https://example.com", 0); !res.OK {
		t.Fatalf("open background: %+v", res)
	}
	if !m.SetRegion("browser:background", Region{}, false) {
		t.Fatal("set hidden region")
	}
	got, err := m.Evaluate(context.Background(), "browser:background", "(()=>42)()")
	if err != nil || got != "{}" {
		t.Fatalf("evaluate hidden page = %q, %v", got, err)
	}
	if len(host.regions) == 0 || host.regions[len(host.regions)-1].visible {
		t.Fatalf("background page became visible: %+v", host.regions)
	}
}

func TestBackgroundRunsCanUseSeparatePagesConcurrently(t *testing.T) {
	host := &backgroundEvalHost{}
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		if msg["action"] != "open" {
			return
		}
		host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
	})
	ctx := context.Background()
	first, releaseFirst, err := m.AcquireBackground(ctx, "run:first", "First", "https://example.com/first")
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()
	second, releaseSecond, err := m.AcquireBackground(ctx, "run:second", "Second", "https://example.com/second")
	if err != nil {
		t.Fatal("second background run blocked:", err)
	}
	defer releaseSecond()
	if first == second {
		t.Fatalf("background runs reused the same page: %q", first)
	}
}

func TestCancelledBackgroundReleaseClosesItsPage(t *testing.T) {
	host := &backgroundEvalHost{}
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		if msg["action"] == "open" {
			host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	id, release, err := m.AcquireBackground(ctx, "run:cancel", "Cancel", "https://example.com/cancel")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	release()
	if !has(host.closed, id) {
		t.Fatalf("cancelled page was not closed: %v", host.closed)
	}
}

func TestHandoffIsOneShotAndBoundToTabOwner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	host := &evalHost{}
	var m *Manager
	var seen string
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		id := "browser:browser:" + msg["id"].(string)
		switch msg["action"] {
		case "open":
			if !m.ShowOwned(id, msg["url"].(string), Region{}, 12).OK {
				t.Fatal("show")
			}
			host.opened[0].events.Loaded("https://example.com/", true, "")
		case "handoff":
			seen = msg["request"].(string)
			if m.resume(11, id, seen, true) || m.resume(12, id, "stale", true) || !m.resume(12, id, seen, true) || m.resume(12, id, seen, true) {
				t.Fatal("accepted wrong owner, stale or duplicate request")
			}
		}
	})
	id, release, err := m.Acquire(ctx, "first", "Reader", "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, _, err = m.Acquire(ctx, "other", "", ""); err == nil {
		t.Fatal("another run acquired the wrong tab")
	}
	if _, _, err = m.Acquire(ctx, "first", "", ""); err == nil {
		t.Fatal("concurrent action succeeded")
	}
	if _, _, err = m.Acquire(ctx, "other", "Other", "https://example.com/"); err == nil {
		t.Fatal("another run can interrupt the active sidebar")
	}
	if err = m.Handoff(ctx, "first", id, "example.com", ""); err != nil || seen == "" {
		t.Fatal(err)
	}
	m.Close(id)
	if err = m.Handoff(ctx, "first", id, "example.com", ""); err == nil {
		t.Fatal("closed tab")
	}
}

func TestSwitchOnlyOwnLiveTab(t *testing.T) {
	host := &evalHost{}
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		id := "browser:browser:" + msg["id"].(string)
		switch msg["action"] {
		case "open":
			if !m.ShowOwned(id, msg["url"].(string), Region{}, 7).OK {
				t.Fatal("show")
			}
			host.opened[len(host.opened)-1].events.Loaded("https://example.com/", true, "")
		case "focus":
			m.SetRegion(id, Region{}, true)
		}
	})
	ctx := context.Background()
	first, release, err := m.Acquire(ctx, "one", "Reader", "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	release()
	m.SetRegion(first, Region{}, false)
	second, release, err := m.Acquire(ctx, "one", "Reader", "https://example.com/")
	if err != nil || second == first {
		t.Fatal(err, second)
	}
	release()
	tab := first[len("browser:browser:"):]
	if _, _, err = m.AcquireTab(ctx, "two", tab); err == nil {
		t.Fatal("cross-owner switch")
	}
	got, release, err := m.AcquireTab(ctx, "one", tab)
	if err != nil || got != first {
		t.Fatal(err, got)
	}
	release()
	m.Close(first)
	if _, _, err = m.AcquireTab(ctx, "one", tab); err == nil {
		t.Fatal("closed tab")
	}
}

func TestBackgroundHandoffsStayIsolated(t *testing.T) {
	host := &backgroundEvalHost{}
	requests := make(chan struct{ id, request string }, 2)
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		if msg["action"] == "open" {
			host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
			return
		}
		if msg["action"] == "handoff" {
			requests <- struct{ id, request string }{msg["id"].(string), msg["request"].(string)}
		}
	})
	first, releaseFirst, err := m.AcquireBackground(context.Background(), "run:first", "First", "https://example.com/first")
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()
	second, releaseSecond, err := m.AcquireBackground(context.Background(), "run:second", "Second", "https://example.com/second")
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSecond()
	results := make(chan error, 2)
	go func() { results <- m.Handoff(context.Background(), "run:first", first, "example.com", "manual") }()
	go func() { results <- m.Handoff(context.Background(), "run:second", second, "example.com", "manual") }()
	seen := make(map[string]string)
	for range 2 {
		request := <-requests
		seen[request.id] = request.request
		if request.request == "" {
			t.Fatal("handoff request was empty")
		}
		if !m.resume(7, "browser:browser:"+request.id, request.request, true) {
			t.Fatalf("failed to resume %s", request.id)
		}
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	firstID := first[len("browser:browser:"):]
	secondID := second[len("browser:browser:"):]
	if len(seen) != 2 || seen[firstID] == seen[secondID] {
		t.Fatalf("background handoffs were not isolated: %+v", seen)
	}
	m.CloseRun("run:first")
	releaseSecond()
	if _, _, err := m.AcquireTabBackground(context.Background(), "run:second", secondID); err != nil {
		t.Fatalf("closing first run affected second run: %v", err)
	}
}
