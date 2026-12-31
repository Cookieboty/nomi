package browserwindow

import (
	"context"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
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
	var handoffEvent map[string]any
	var request string
	var gotInbox string
	var gotProceed bool
	m := New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		if msg["action"] == "handoff" {
			handoffEvent = msg
			request, _ = msg["request"].(string)
		}
	})
	m.SetRecoveredHandoffResume(func(inboxID string, proceed bool) bool {
		gotInbox, gotProceed = inboxID, proceed
		return true
	})
	if !m.RestoreHandoff("recovered", "tab-recovered", "Bot", "example.com", "https://example.com/login?token=removed", "identity", "inbox-1") {
		t.Fatal("restore handoff")
	}
	if request == "" {
		t.Fatal("missing fresh request")
	}
	if handoffEvent["site"] != "example.com" || handoffEvent["phase"] != "handoff" || handoffEvent["url"] != "https://example.com/login?token=removed" || handoffEvent["runId"] != "recovered" {
		t.Fatalf("unexpected handoff event: %+v", handoffEvent)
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
	m.CloseRun("first")
	if !has(host.closed, first) {
		t.Fatalf("closing first run did not close %q: %v", first, host.closed)
	}
	if _, _, err := m.AcquireTabBackground(context.Background(), "run:first", firstID); err == nil {
		t.Fatalf("first run tab remained acquirable after CloseRun")
	}
	releaseSecond()
	if _, _, err := m.AcquireTabBackground(context.Background(), "run:second", secondID); err != nil {
		t.Fatalf("closing first run affected second run: %v", err)
	}
}

func TestRestoreHandoffQueuesUntilHostReadyAndReplaysOnConnect(t *testing.T) {
	var host shell.BrowserHost
	var replayed []map[string]any
	m := New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event == "browserWindow.assist" {
			replayed = append(replayed, data.(map[string]any))
		}
	})
	var gotInbox string
	var gotProceed bool
	m.SetRecoveredHandoffResume(func(inboxID string, proceed bool) bool {
		gotInbox, gotProceed = inboxID, proceed
		return true
	})
	if !m.RestoreHandoff("r1", "t1", "Bot", "example.com", "https://example.com/login", "identity", "inbox-1") {
		t.Fatal("expected RestoreHandoff to queue while host is nil")
	}
	bg := &backgroundEvalHost{}
	host = bg
	done := make(chan struct{})
	defer close(done)
	m.watch(contract.Caller{ID: 5, Done: done})
	if len(bg.opened) != 1 || bg.opened[0].id != "browser:browser:t1" {
		t.Fatalf("expected lazy ShowBackgroundOwned on connect, got %+v", bg.opened)
	}
	var handoff map[string]any
	for _, ev := range replayed {
		if ev["action"] == "handoff" {
			handoff = ev
		}
	}
	if handoff == nil || handoff["phase"] != "handoff" || handoff["site"] != "example.com" || handoff["url"] != "https://example.com/login" || handoff["runId"] != "r1" {
		t.Fatalf("unexpected replayed handoff: %+v", replayed)
	}
	req, _ := handoff["request"].(string)
	if req == "" || !m.resume(5, "browser:browser:t1", req, true) {
		t.Fatalf("failed to resume lazy restored handoff: %q", req)
	}
	if gotInbox != "inbox-1" || !gotProceed {
		t.Fatalf("unexpected resolution %q %v", gotInbox, gotProceed)
	}
}

func TestShowOwnedPreservesLoadedForBackgroundHandoff(t *testing.T) {
	host := &backgroundEvalHost{}
	var loadedEvents []map[string]any
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		msg := data.(map[string]any)
		switch event {
		case "browserWindow.assist":
			if msg["action"] == "open" {
				host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
			}
		case "browserWindow.loaded":
			loadedEvents = append(loadedEvents, msg)
		}
	})
	id, release, err := m.AcquireBackground(context.Background(), "run:bg1", "Bot", "https://example.com/app")
	if err != nil {
		t.Fatal(err)
	}
	release()
	if res := m.ShowOwned(id, "https://example.com/app", Region{Width: 400, Height: 300}, 9); !res.OK {
		t.Fatalf("ShowOwned failed: %+v", res)
	}
	if len(loadedEvents) < 2 {
		t.Fatalf("expected ShowOwned to re-emit browserWindow.loaded for already loaded same-URL page, got %+v", loadedEvents)
	}
	tabID := id[len("browser:browser:"):]
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	got, rel2, err := m.AcquireTabBackground(ctx, "run:bg1", tabID)
	if err != nil || got != id {
		t.Fatalf("AcquireTabBackground failed after ShowOwned: %v %q", err, got)
	}
	rel2()
}

func TestCloseRunEmitsDoneAndCloseAndCancelClearsState(t *testing.T) {
	host := &backgroundEvalHost{}
	var events []map[string]any
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		events = append(events, msg)
		if msg["action"] == "open" {
			host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
		}
	})
	id, release, err := m.AcquireBackground(context.Background(), "run:r1", "Bot", "https://example.com/work")
	if err != nil {
		t.Fatal(err)
	}
	release()
	m.CloseRun("r1")
	if !has(host.closed, id) {
		t.Fatalf("CloseRun did not close %q: %v", id, host.closed)
	}
	var sawDone, sawClose bool
	for _, ev := range events {
		if ev["action"] == "state" && ev["phase"] == "done" && ev["runId"] == "r1" {
			sawDone = true
		}
		if ev["action"] == "close" && ev["runId"] == "r1" {
			sawClose = true
		}
	}
	if !sawDone || !sawClose {
		t.Fatalf("expected done and close events on CloseRun, got %+v", events)
	}
}

func TestHandoffEmitsClearBeforeVerifyingAndStopSkipsVerifying(t *testing.T) {
	host := &backgroundEvalHost{}
	var events []map[string]any
	var m *Manager
	m = New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		events = append(events, msg)
		switch msg["action"] {
		case "open":
			host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
		case "handoff":
			if req, _ := msg["request"].(string); req != "" {
				go m.resume(5, "browser:browser:"+msg["id"].(string), req, true)
			}
		}
	})
	id, release, err := m.AcquireBackground(context.Background(), "run:h1", "Bot", "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := m.Handoff(context.Background(), "run:h1", id, "example.com", ""); err != nil {
		t.Fatal(err)
	}
	clearIdx, verifyIdx := -1, -1
	for i, ev := range events {
		if ev["action"] == "clear" {
			clearIdx = i
		}
		if ev["action"] == "state" && ev["phase"] == "verifying" {
			verifyIdx = i
		}
	}
	if clearIdx < 0 || verifyIdx < 0 || clearIdx >= verifyIdx {
		t.Fatalf("expected clear before verifying, got clear=%d verify=%d events=%+v", clearIdx, verifyIdx, events)
	}

	// Recovered handoff stop (proceed=false) must not emit verifying; ClearRecoveredInbox handles external resolve.
	events = nil
	m.SetRecoveredHandoffResume(func(inboxID string, proceed bool) bool { return true })
	if !m.RestoreHandoff("r2", "t2", "Bot", "example.com", "https://example.com/login", "identity", "inbox-2") {
		t.Fatal("restore r2")
	}
	var req2 string
	for _, ev := range events {
		if ev["action"] == "handoff" {
			req2, _ = ev["request"].(string)
		}
	}
	events = nil
	if !m.resume(5, "browser:browser:t2", req2, false) {
		t.Fatal("stop r2")
	}
	for _, ev := range events {
		if ev["action"] == "state" && ev["phase"] == "verifying" {
			t.Fatalf("stop must not emit verifying: %+v", events)
		}
	}

	events = nil
	if !m.RestoreHandoff("r3", "t3", "Bot", "example.com", "https://example.com/login", "identity", "inbox-3") {
		t.Fatal("restore r3")
	}
	var req3 string
	for _, ev := range events {
		if ev["action"] == "handoff" {
			req3, _ = ev["request"].(string)
		}
	}
	events = nil
	m.ClearRecoveredInbox("inbox-3", true)
	var sawClear, sawVerify bool
	for _, ev := range events {
		if ev["action"] == "clear" && ev["request"] == req3 {
			sawClear = true
		}
		if ev["action"] == "state" && ev["phase"] == "verifying" {
			sawVerify = true
		}
	}
	if !sawClear || !sawVerify {
		t.Fatalf("expected clear and verifying from ClearRecoveredInbox, got %+v", events)
	}
	if m.resume(5, "browser:browser:t3", req3, true) {
		t.Fatal("stale resume succeeded after ClearRecoveredInbox")
	}
}

func TestAcquireBackgroundLoadFailureClosesLeakedPage(t *testing.T) {
	host := &backgroundEvalHost{}
	var events []map[string]any
	m := New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event != "browserWindow.assist" {
			return
		}
		msg := data.(map[string]any)
		events = append(events, msg)
		if msg["action"] == "open" {
			host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), false, "boom")
		}
	})
	if _, _, err := m.AcquireBackground(context.Background(), "run:fail", "Bot", "https://example.com/fail"); err == nil {
		t.Fatal("expected load_failed error")
	}
	if len(host.opened) != 1 || !has(host.closed, host.opened[0].id) {
		t.Fatalf("failed background page leaked: opened=%+v closed=%v", host.opened, host.closed)
	}
	var sawFailed bool
	for _, ev := range events {
		if ev["action"] == "state" && ev["phase"] == "failed" {
			sawFailed = true
		}
	}
	if !sawFailed {
		t.Fatalf("expected failed state event, got %+v", events)
	}
}

func TestBrowserDownloadTrackingAndWait(t *testing.T) {
	host := &backgroundEvalHost{}
	m := New(func() shell.BrowserHost { return host }, func(event string, data any) {
		if event == "browserWindow.assist" {
			msg := data.(map[string]any)
			if msg["action"] == "open" {
				host.opened[len(host.opened)-1].events.Loaded(msg["url"].(string), true, "")
			}
		}
	})
	id, release, err := m.AcquireBackground(context.Background(), "run:dl", "Bot", "https://example.com/export")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ev := host.opened[0].events
	startedAt := time.Now().UnixMilli()
	ev.DownloadStarted("/tmp/report.csv", "report.csv")
	go func() {
		time.Sleep(80 * time.Millisecond)
		ev.Downloaded("/tmp/report.csv", "report.csv", 128, true, "")
	}()
	recs := m.WaitBrowserDownloads(context.Background(), id, startedAt, time.Second)
	if len(recs) != 1 || recs[0].Status != "completed" || recs[0].Size != 128 || recs[0].Path != "/tmp/report.csv" {
		t.Fatalf("unexpected tracked downloads: %+v", recs)
	}
}
