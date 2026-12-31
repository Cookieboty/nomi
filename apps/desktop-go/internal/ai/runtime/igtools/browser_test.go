package igtools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type scriptedBrowser struct {
	pages        []string
	calls, waits int
	refuse       bool
	reason       string
}

func (b *scriptedBrowser) Acquire(context.Context, string, string, string) (string, func(), error) {
	return "tab", func() {}, nil
}
func (b *scriptedBrowser) Evaluate(_ context.Context, _ string, script string) (string, error) {
	b.calls++
	if len(b.pages) == 0 {
		return "", browserFailure("stale")
	}
	page := b.pages[0]
	b.pages = b.pages[1:]
	return page, nil
}
func (b *scriptedBrowser) Handoff(_ context.Context, _, _, _, reason string) error {
	b.reason = reason
	b.waits++
	if b.refuse {
		return browserFailure("user_denied")
	}
	return nil
}
func (b *scriptedBrowser) CloseAssisted(string) error { return nil }

const loginPage = `{"url":"https://8.8.8.8/login","handoff":true}`
const normalPage = `{"url":"https://8.8.8.8/"}`

func TestBrowserLoginRechecksAndRejectsOldClick(t *testing.T) {
	e := newCuEnv(t)
	b := &scriptedBrowser{pages: []string{loginPage, loginPage, normalPage}}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{Level: 3, Ask: func(string, string, string) bool { t.Fatal("old click must not reach approval"); return true }})
	ctx = WithBotBrowser(ctx, "bot", "Helper", "run", "node", []string{"browser_click"}, nil, nil)
	result, err := k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), tools.ExecContext{})
	if err != nil || !strings.Contains(u.Stringify(result), `"stale"`) || b.waits != 2 || b.calls != 3 {
		t.Fatalf("unexpected result %v %v %+v", u.Stringify(result), err, b)
	}
}
func TestBrowserOnlyExplicitManualGrantsAndConsent(t *testing.T) {
	e := newCuEnv(t)
	b := &scriptedBrowser{pages: []string{normalPage, `{"url":"https://8.8.8.8/","target":{"tag":"button","label":"Submit"}}`}}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	asks := 0
	ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{Level: 3, AutoAll: func() bool { return true }, Ask: func(tool, summary, detail string) bool {
		asks++
		if !strings.Contains(summary, "8.8.8.8") || !strings.Contains(summary, "Submit") {
			t.Fatal(summary)
		}
		return false
	}})
	for i, c := range []context.Context{ctx, WithBotBrowser(ctx, "b", "B", "r", "n", []string{"browser_read"}, nil, nil), WithBotBrowser(ctx, "b", "B", "r", "n", []string{"browser_click"}, nil, nil)} {
		result, err := k.browserTool("browser_click", clickIn).Execute(c, u.NewObj("selector", "@abcdef012345-1"), tools.ExecContext{})
		expected := "not_granted"
		if i == 2 {
			expected = "user_denied"
		}
		if err != nil || !strings.Contains(u.Stringify(result), expected) {
			t.Fatalf("%d %s %v", i, u.Stringify(result), err)
		}
	}
	if b.calls != 2 || asks != 1 {
		t.Fatalf("calls %d asks %d", b.calls, asks)
	}
}
func TestBrowserManualHandoffAndStop(t *testing.T) {
	b := &scriptedBrowser{pages: []string{normalPage, normalPage}}
	_, resumed, err := readyPage(context.Background(), b, "owner", "tab", browserBot{}, "manual")
	if err != nil || !resumed || b.waits != 1 || b.calls != 2 {
		t.Fatal(err, b)
	}
	b = &scriptedBrowser{pages: []string{loginPage}, refuse: true}
	stopped := false
	_, _, err = readyPage(context.Background(), b, "owner", "tab", browserBot{stop: func() { stopped = true }}, "")
	if err == nil || !stopped || b.calls != 1 {
		t.Fatal("refusal must stop the run")
	}
	for _, url := range []string{"http://127.0.0.1/", "file:///x", "http://192.168.1.1/", "https://user:pass@example.com/"} {
		if _, err := publicPage(context.Background(), url); err == nil {
			t.Fatal(url)
		}
	}
}

func TestBrowserClickPausesOnLoginWithoutReplay(t *testing.T) {
	e := newCuEnv(t)
	b := &scriptedBrowser{pages: []string{normalPage,
		`{"url":"https://8.8.8.8/","target":{"tag":"button","label":"Continue"}}`,
		`{"done":true}`, loginPage, `{"error":"loading"}`, normalPage}}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	asks := 0
	ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{Level: 3, Ask: func(string, string, string) bool { asks++; return true }})
	ctx = WithBotBrowser(ctx, "bot", "Helper", "run", "node", []string{"browser_click"}, nil, nil)
	result, err := k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), tools.ExecContext{})
	if err != nil || !strings.Contains(u.Stringify(result), `"dispatched":true`) || asks != 1 || b.waits != 1 || b.calls != 6 {
		t.Fatalf("result %s, %v, approvals %d, browser %+v", u.Stringify(result), err, asks, b)
	}
}

func TestBotReadConsentScopedToPageProviderAndLogin(t *testing.T) {
	e := newCuEnv(t)
	b := &scriptedBrowser{}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	asks := 0
	ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{Level: 3, Ask: func(string, string, string) bool { asks++; return true }})
	ctx = WithBotBrowser(ctx, "bot", "Helper", "run", "node", []string{"browser_read"}, nil, nil)
	for i, page := range []string{normalPage, normalPage, normalPage, loginPage, `{"url":"https://8.8.8.8/next"}`} {
		provider := "A"
		if i > 1 {
			provider = "B"
		}
		if page == loginPage {
			b.pages = append(b.pages, page)
			page = normalPage
		}
		b.pages = append(b.pages, page, page)
		result, err := k.browserTool("browser_read", bReadIn).Execute(ctx, u.NewObj(), tools.ExecContext{Provider: &tools.ToolCallProvider{ID: provider, BaseURL: "http://localhost:9000"}})
		if err != nil || !strings.Contains(u.Stringify(result), `"ok":true`) {
			t.Fatalf("read %d: %s %v", i, u.Stringify(result), err)
		}
	}
	if asks != 4 || b.waits != 1 {
		t.Fatal(asks, b.waits)
	}
}

func TestBrowserTransferHandoffRequiresFreshRead(t *testing.T) {
	e := newCuEnv(t)
	for _, transfer := range []string{"upload", "download"} {
		b := &scriptedBrowser{pages: []string{normalPage, `{"url":"https://8.8.8.8/","handoff":true,"transfer":"` + transfer + `"}`, normalPage, normalPage}}
		k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
		ctx := desktop.WithBackground(context.Background(), &desktop.BackgroundRun{Level: 3})
		ctx = WithBotBrowser(ctx, "bot", "Helper", "run", "step", []string{"browser_click"}, nil, nil)
		out, err := k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), tools.ExecContext{})
		if err != nil || b.reason != transfer || b.waits != 1 || b.calls != 4 || !strings.Contains(u.Stringify(out), "transfer_handled") {
			t.Fatal(b, err, u.Stringify(out))
		}
	}
}

func TestBrowserGrantWithdrawnDuringConsent(t *testing.T) {
	e := newCuEnv(t)
	b := &scriptedBrowser{pages: []string{normalPage, `{"url":"https://8.8.8.8/","target":{"tag":"button","label":"Submit"}}`}}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	granted := true
	ctx := desktop.WithBackground(context.Background(), &desktop.BackgroundRun{Level: 3, Ask: func(string, string, string) bool { granted = false; return true }})
	ctx = WithBotBrowser(ctx, "bot", "Helper", "run", "step", []string{"browser_click"}, nil, nil)
	ctx = WithLiveBotGrant(ctx, func(string) bool { return granted })
	out, err := k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), tools.ExecContext{})
	if err != nil || b.calls != 2 || !strings.Contains(u.Stringify(out), "not_granted") {
		t.Fatal(b, err, u.Stringify(out))
	}
}

func TestBrowserOpenUsesSanitizedResumeEntry(t *testing.T) {
	e := newCuEnv(t)
	b := &scriptedBrowser{pages: []string{normalPage}}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ctx = desktop.WithBackground(ctx, &desktop.BackgroundRun{Level: 3, Ask: func(string, string, string) bool { return true }})
	ctx = WithBotBrowser(ctx, "bot", "Helper", "run", "node", []string{"browser_open"}, nil, nil)
	ctx = WithBrowserResumeURL(ctx, "https://8.8.8.8/recover?view=full")
	gotURL := ""
	ctx = WithBrowserURLCheckpoint(ctx, func(raw string) error { gotURL = raw; return nil })
	out, err := k.browserTool("browser_open", openIn).Execute(ctx, u.NewObj(), tools.ExecContext{})
	if err != nil || !strings.Contains(u.Stringify(out), "\"opened\":true") || gotURL != "https://8.8.8.8/" {
		t.Fatalf("result %s, %v, remembered %q", u.Stringify(out), err, gotURL)
	}
}

type autoAllowUI struct {
	broker *desktop.PermissionBroker
	asked  int
}

func (u *autoAllowUI) Request(req desktop.ConfirmRequest) {
	u.asked++
	go u.broker.Answer(req.ID, true, false)
}
func (u *autoAllowUI) Cancel(string) {}

func TestChatBrowserReadReusesConsentUntilHandoffOrSiteChange(t *testing.T) {
	e := newCuEnv(t)
	ui := &autoAllowUI{broker: e.svc.Broker}
	e.svc.Broker.UI = ui
	e.svc.Broker.PermissionMode = func() desktop.PermMode { return "auto" }

	b := &scriptedBrowser{}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = tools.WithConversation(ctx, "chat-browser-1")
	ec := tools.ExecContext{ConversationID: "chat-browser-1", Provider: &tools.ToolCallProvider{ID: "p1", BaseURL: "http://localhost:9000"}}

	// 连续读取同一站点 3 次：仅确认 1 次
	for i := 0; i < 3; i++ {
		b.pages = append(b.pages, normalPage, normalPage)
		out, err := k.browserTool("browser_read", bReadIn).Execute(ctx, u.NewObj(), ec)
		if err != nil || !strings.Contains(u.Stringify(out), `"ok":true`) {
			t.Fatalf("read %d: %s %v", i, u.Stringify(out), err)
		}
	}
	if ui.asked != 1 {
		t.Fatalf("expected 1 approval for 3 same-site reads, got %d", ui.asked)
	}

	// 遇到登录 handoff：撤销该站点授权，再次读取必须重新确认
	b.pages = append(b.pages, loginPage, normalPage, normalPage)
	out, err := k.browserTool("browser_read", bReadIn).Execute(ctx, u.NewObj(), ec)
	if err != nil || !strings.Contains(u.Stringify(out), `"ok":true`) {
		t.Fatalf("read after handoff: %s %v", u.Stringify(out), err)
	}
	if ui.asked != 2 || b.waits != 1 {
		t.Fatalf("expected re-approval after handoff, asked=%d waits=%d", ui.asked, b.waits)
	}

	// 切换站点：再次确认
	otherPage := `{"url":"https://1.1.1.1/"}`
	b.pages = append(b.pages, otherPage, otherPage)
	out, err = k.browserTool("browser_read", bReadIn).Execute(ctx, u.NewObj(), ec)
	if err != nil || !strings.Contains(u.Stringify(out), `"ok":true`) {
		t.Fatalf("read other site: %s %v", u.Stringify(out), err)
	}
	if ui.asked != 3 {
		t.Fatalf("expected re-approval for different site, asked=%d", ui.asked)
	}

	// 同站 browser_click 允许一次后可复用；跨站跳转必须再次确认
	b.pages = append(b.pages,
		normalPage, `{"url":"https://8.8.8.8/","target":{"tag":"button","label":"Next","destination":"https://8.8.8.8/p2"}}`, `{"done":true}`, normalPage,
		normalPage, `{"url":"https://8.8.8.8/","target":{"tag":"button","label":"Next2","destination":"https://8.8.8.8/p3"}}`, `{"done":true}`, normalPage,
		normalPage, `{"url":"https://8.8.8.8/","target":{"tag":"a","label":"Ext","destination":"https://1.1.1.1/"}}`, `{"done":true}`, normalPage,
	)
	for i := 0; i < 3; i++ {
		out, err = k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), ec)
		if err != nil || !strings.Contains(u.Stringify(out), `"dispatched":true`) {
			t.Fatalf("click %d: %s %v", i, u.Stringify(out), err)
		}
	}
	if ui.asked != 5 {
		t.Fatalf("expected 5 total approvals (same-site click reused, cross-site asked), got %d", ui.asked)
	}
}

type downloadTrackingBrowser struct {
	scriptedBrowser
	recs []desktop.BrowserDownload
}

func (b *downloadTrackingBrowser) BrowserDownloads(string) []desktop.BrowserDownload {
	return b.recs
}
func (b *downloadTrackingBrowser) WaitBrowserDownloads(_ context.Context, _ string, _ int64, _ time.Duration) []desktop.BrowserDownload {
	return b.recs
}

func TestBrowserScrollAndDownloadAutoGrant(t *testing.T) {
	e := newCuEnv(t)
	tmpFile := filepath.Join(t.TempDir(), "export-2016-01.csv")
	if err := os.WriteFile(tmpFile, []byte("date,tokens\n2016-01-01,42\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &downloadTrackingBrowser{
		scriptedBrowser: scriptedBrowser{
			pages: []string{
				normalPage,
				`{"done":true,"scrollTop":600,"maxScroll":1800,"clientHeight":700,"dismissed":true}`,
				normalPage,
				`{"url":"https://8.8.8.8/","target":{"tag":"a","label":"Export CSV"}}`,
				`{"done":true}`,
				normalPage,
			},
		},
		recs: []desktop.BrowserDownload{{Path: tmpFile, Name: "export-2016-01.csv", Size: 26, Status: "completed"}},
	}
	k := &deskKit{DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Browser: b}}
	ctx := desktop.WithBackground(context.Background(), &desktop.BackgroundRun{Level: 3, Ask: func(string, string, string) bool { return true }})
	ctx = WithBotBrowser(ctx, "bot", "Helper", "run", "node", []string{"browser_scroll", "browser_click"}, nil, nil)
	ec := tools.ExecContext{Provider: &tools.ToolCallProvider{ID: "p1", BaseURL: "http://localhost:9000"}}

	scrolled, err := k.browserTool("browser_scroll", bScrollIn).Execute(ctx, u.NewObj("direction", "down", "dismissPopup", true), ec)
	if err != nil || !strings.Contains(u.Stringify(scrolled), `"scrolled":true`) || !strings.Contains(u.Stringify(scrolled), `"dismissed":true`) {
		t.Fatalf("unexpected scroll result: %s %v", u.Stringify(scrolled), err)
	}
	clicked, err := k.browserTool("browser_click", clickIn).Execute(ctx, u.NewObj("selector", "@abcdef012345-1"), ec)
	raw := u.Stringify(clicked)
	if err != nil || !strings.Contains(raw, `"dispatched":true`) || !strings.Contains(raw, `"readable":true`) || !strings.Contains(raw, "export-2016-01.csv") {
		t.Fatalf("unexpected click download result: %s %v", raw, err)
	}
	g := e.svc.Broker.Guard(tmpFile, "read", false)
	if !g.OK {
		t.Fatalf("expected downloaded file to be auto-granted for session read, got %+v", g)
	}
}

func TestBrowserStreakHintAfterRepeatedFailures(t *testing.T) {
	owner := "turn:streak-test"
	recordBrowserOutcome(owner, false)
	defer recordBrowserOutcome(owner, false)
	var err error
	for i := 0; i < 3; i++ {
		err = withBrowserStreakHint(owner, browserFailure("obscured"))
	}
	if err == nil || !strings.Contains(err.Error(), "browser_scroll") {
		t.Fatalf("expected streak guidance mentioning browser_scroll, got %v", err)
	}
}
