package igtools

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aifacade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/google/uuid"
)

//go:embed browser_page.js
var pageScript string

type AgentBrowser interface {
	Acquire(context.Context, string, string, string) (string, func(), error)
	Evaluate(context.Context, string, string) (string, error)
	Handoff(context.Context, string, string, string, string) error
	CloseAssisted(string) error
}

type browserStateReporter interface {
	AgentState(string, string, string, string)
}

type browserDownloadTracker interface {
	BrowserDownloads(string) []desktop.BrowserDownload
	WaitBrowserDownloads(context.Context, string, int64, time.Duration) []desktop.BrowserDownload
}

var browserFailStreaks = struct {
	sync.Mutex
	n map[string]int
}{n: map[string]int{}}

func recordBrowserOutcome(owner string, failed bool) int {
	browserFailStreaks.Lock()
	defer browserFailStreaks.Unlock()
	if !failed {
		delete(browserFailStreaks.n, owner)
		return 0
	}
	browserFailStreaks.n[owner]++
	return browserFailStreaks.n[owner]
}

func withBrowserStreakHint(owner string, err error) error {
	if err == nil {
		return nil
	}
	te, ok := err.(*desktop.ToolError)
	if !ok {
		return err
	}
	if te.Code != "stale" && te.Code != "obscured" && te.Code != "unsupported_field" {
		return err
	}
	if count := recordBrowserStreakOnly(owner, true); count >= 3 {
		return &desktop.ToolError{
			Code:    te.Code,
			Message: te.Message + "（已连续失败多次：请先调用 browser_scroll 的 dismissPopup=true 关闭遮挡浮层，或滚动页面后重新 browser_read；如果是日期/下拉控件，请点击浮层中的具体选项或单元格；仍无法操作时改用 handoff=true 或向用户说明，勿重复打开新标签循环重试。）",
		}
	}
	return err
}

func recordBrowserStreakOnly(owner string, failed bool) int {
	return recordBrowserOutcome(owner, failed)
}

func (k *deskKit) authorizeDownloads(recs []desktop.BrowserDownload) []*u.Obj {
	if len(recs) == 0 {
		return nil
	}
	out := make([]*u.Obj, 0, len(recs))
	for _, rec := range recs {
		authorized := false
		path := rec.Path
		if rec.Status == "completed" && path != "" && k.d.Broker != nil {
			realPath := path
			if r, err := filepath.EvalSymlinks(path); err == nil {
				realPath = r
			}
			if st, err := os.Stat(realPath); err == nil && st.Mode().IsRegular() && k.d.Broker.CheckProtectedDir(realPath) == "" {
				k.d.Broker.Grant(realPath, "read", "file", true)
				path = realPath
				authorized = true
			}
		}
		o := u.NewObj("path", path, "name", rec.Name, "status", rec.Status)
		if rec.Size > 0 {
			o.Set("size", rec.Size)
		}
		if rec.Error != "" {
			o.Set("error", rec.Error)
		}
		if authorized {
			o.Set("readable", true)
		}
		out = append(out, o)
	}
	return out
}

type browserReadConsent struct {
	tab, page string
	provider  tools.ToolCallProvider
}
type liveBotGrantKey struct{}

// A desktop approval can remain open while the user changes bot settings.
func WithLiveBotGrant(ctx context.Context, check func(string) bool) context.Context {
	return context.WithValue(ctx, liveBotGrantKey{}, check)
}
func liveBotGrant(ctx context.Context, name string) bool {
	check, _ := ctx.Value(liveBotGrantKey{}).(func(string) bool)
	return check == nil || check(name)
}

type browserWriteKey struct{}

// Notify the task journal at the dispatch boundary, after consent and before DOM changes.
func WithBrowserWriteCheckpoint(ctx context.Context, cb func(string, string, string) error) context.Context {
	return context.WithValue(ctx, browserWriteKey{}, cb)
}

type identityKey struct{}

func WithIdentityCheckpoint(ctx context.Context, cb func(string, string) error) context.Context {
	return context.WithValue(ctx, identityKey{}, cb)
}

type browserURLKey struct{}

// WithBrowserURLCheckpoint gives the Bot journal the already checked public
// URL of the current document. The callback decides what may be persisted.
func WithBrowserURLCheckpoint(ctx context.Context, cb func(string) error) context.Context {
	return context.WithValue(ctx, browserURLKey{}, cb)
}

type browserResumeURLKey struct{}

// WithBrowserResumeURL supplies a sanitized entry point after a process
// restart. It is consumed only by a scoped Bot browser_open call.
func WithBrowserResumeURL(ctx context.Context, raw string) context.Context {
	return context.WithValue(ctx, browserResumeURLKey{}, raw)
}

type browserBotKey struct{}
type browserBot struct {
	owner, actor, source string
	grants               []string
	wait                 func() func()
	stop                 func()
	read                 *browserReadConsent
	onHandoff            func(host string)
}

// Browser privileges are attached by the runner, never by model-supplied arguments.
func WithBotBrowser(ctx context.Context, bot, name, run, node string, grants []string, wait func() func(), stop func()) context.Context {
	return context.WithValue(ctx, browserBotKey{}, browserBot{"run:" + run, name, "bot:" + bot + "/" + run + "/" + node, slices.Clone(grants), wait, stop, &browserReadConsent{}, nil})
}

type pageResult struct {
	URL, Title, Text, Error, Transfer string
	ActualValue                       string `json:"actualValue,omitempty"`
	Done, Handoff, Truncated          bool
	TotalElements                     int  `json:"totalElements,omitempty"`
	HasMoreElements                   bool `json:"hasMoreElements,omitempty"`
	ScrollTop                         int  `json:"scrollTop,omitempty"`
	MaxScroll                         int  `json:"maxScroll,omitempty"`
	ClientHeight                      int  `json:"clientHeight,omitempty"`
	Dismissed                         bool `json:"dismissed,omitempty"`
	Elements                          []struct {
		Ref, Tag, Role, Label, Href, Transfer string
		Value                                 string   `json:"value,omitempty"`
		Checked                               *bool    `json:"checked,omitempty"`
		Options                               []string `json:"options,omitempty"`
	}
	Target json.RawMessage
}

var browserRef = regexp.MustCompile(`^@[0-9a-f]{12}-[1-9][0-9]{0,2}$`)

func browserFailure(code string) error { return toolErr(code, i18n.T(browserMessages[code])) }

func publicPage(ctx context.Context, raw string) (checkedURL, error) {
	cu, err := CheckURL(raw)
	if err != nil {
		return checkedURL{}, err
	}
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := gwnet.CheckUpstream(lookup, cu.Href, gwnet.GuardOpts{}); err != nil {
		return checkedURL{}, browserFailure("blocked_url")
	}
	return cu, nil
}

func stripURLFragment(raw string) string {
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		return raw[:i]
	}
	return raw
}

func samePageURL(a, b string) bool {
	if a == b {
		return true
	}
	ua, ea := CheckURL(stripURLFragment(a))
	ub, eb := CheckURL(stripURLFragment(b))
	if ea != nil || eb != nil {
		return false
	}
	return ua.Href == ub.Href
}

func evaluatePage(ctx context.Context, b AgentBrowser, id string, op map[string]any) (pageResult, error) {
	var p pageResult
	if ctx.Err() != nil {
		return p, browserFailure("user_denied")
	}
	args, err := json.Marshal(op)
	if err != nil {
		return p, err
	}
	raw, err := b.Evaluate(ctx, id, "(()=>{\n"+pageScript+"\nreturn browserPage("+string(args)+");})()")
	if err != nil {
		return p, err
	}
	if len(raw) > 512<<10 || json.Unmarshal([]byte(raw), &p) != nil {
		return p, browserFailure("load_failed")
	}
	// When the native WebView host reports an authoritative top-level URL,
	// reject any spoofed URL returned from untrusted page JS.
	if np, ok := b.(interface{ BrowserURL(string) string }); ok {
		if nativeURL := strings.TrimSpace(np.BrowserURL(id)); nativeURL != "" {
			if p.URL != "" && !samePageURL(nativeURL, p.URL) {
				return pageResult{}, browserFailure("stale")
			}
			p.URL = nativeURL
		}
	}
	switch p.Error {
	case "":
		return p, nil
	case "stale", "sensitive", "obscured", "unsupported_field", "loading":
		return p, browserFailure(p.Error)
	default:
		return p, browserFailure("load_failed")
	}
}

// Only the probe is repeated. No input, click or form submission is carried
// across a login boundary, even if the user returns to the same URL.
func readyPage(ctx context.Context, b AgentBrowser, owner, id string, bot browserBot, reason string) (checkedURL, bool, error) {
	resumed := false
	wait, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for {
		action := "probe"
		if reason != "" {
			action = "handoff"
		}
		// A verification redirect may still be loading when the user presses Continue.
		var p pageResult
		var err error
		for attempt := 0; ; attempt++ {
			p, err = evaluatePage(wait, b, id, map[string]any{"action": action, "resumed": resumed})
			if p.Error != "loading" || attempt >= 10 {
				break
			}
			select {
			case <-wait.Done():
				return checkedURL{}, resumed, wait.Err()
			case <-time.After(150 * time.Millisecond):
			}
		}
		if err != nil {
			return checkedURL{}, resumed, err
		}
		cu, err := publicPage(wait, p.URL)
		if err != nil {
			return checkedURL{}, resumed, err
		}
		if !p.Handoff && reason == "" {
			if remember, _ := ctx.Value(browserURLKey{}).(func(string) error); remember != nil {
				if err = remember(cu.Href); err != nil {
					return checkedURL{}, resumed, err
				}
			}
			if resumed {
				if checkpoint, _ := ctx.Value(identityKey{}).(func(string, string) error); checkpoint != nil {
					if err = checkpoint("", id); err != nil {
						return checkedURL{}, resumed, err
					}
				}
			}
			return cu, resumed, nil
		}
		if bot.read != nil {
			*bot.read = browserReadConsent{}
		}
		if bot.onHandoff != nil {
			bot.onHandoff(cu.Host)
		}
		finish := func() {}
		if bot.wait != nil {
			finish = bot.wait()
		}
		checkpoint, _ := ctx.Value(identityKey{}).(func(string, string) error)
		if checkpoint != nil {
			if err = checkpoint(cu.Host, id); err != nil {
				finish()
				return checkedURL{}, resumed, err
			}
		}
		if remember, _ := ctx.Value(browserURLKey{}).(func(string) error); remember != nil {
			if err = remember(cu.Href); err != nil {
				finish()
				return checkedURL{}, resumed, err
			}
		}
		err = b.Handoff(wait, owner, id, cu.Host, reason)
		reason = ""
		finish()
		if err != nil {
			if checkpoint != nil && (wait.Err() != nil || ctx.Err() != nil) {
				return checkedURL{}, resumed, err
			}
			if bot.stop != nil {
				bot.stop()
			}
			return checkedURL{}, resumed, err
		}
		resumed = true
	}
}

func (k *deskKit) browserTool(name string, input z) tools.Definition {
	return deskDef(name, deskDescs[name], func(ctx context.Context, raw any, ec tools.ExecContext) (any, error) {
		bot, scoped := ctx.Value(browserBotKey{}).(browserBot)
		owner, actor, source := "chat:"+ec.ConversationID, i18n.T("ui.bots.browser-chat"), sourceOf(ctx)
		if scoped {
			owner, actor, source = bot.owner, bot.actor, bot.source
		}
		if k.d.Broker != nil {
			convID := ec.ConversationID
			if convID == "" {
				convID = tools.ConversationFrom(ctx)
			}
			if convID != "" {
				bot.onHandoff = func(host string) {
					k.d.Broker.RevokeConversationBrowserGrants(convID, host)
				}
			}
		}
		audit := u.NewObj()
		return k.runAs(source, name, audit, func() (any, string, error) {
			if (!scoped && (desktop.BackgroundFrom(ctx) != nil || strings.HasPrefix(ec.ConversationID, "bot:"))) || (scoped && !slices.Contains(bot.grants, name)) {
				return nil, "", browserFailure("not_granted")
			}
			if scoped && (ctx.Err() != nil || desktop.BackgroundFrom(ctx) == nil) {
				return nil, "", browserFailure("user_denied")
			}
			if owner == "chat:" {
				if ec.ReqID == "" {
					return nil, "", browserFailure("no_page")
				}
				owner = "turn:" + ec.ReqID
			}
			if k.d.Browser == nil {
				return nil, "", browserFailure("unsupported")
			}
			parsed, _, ok := aifacade.Parse(input, raw)
			if !ok {
				return nil, "", browserFailure("invalid_args")
			}
			i := parsed.(*u.Obj)
			target, decision := "", ""
			cleanAutoBot := scoped && func() bool {
				bg := desktop.BackgroundFrom(ctx)
				return bg != nil && bg.Autonomous && !bg.Tainted
			}()
			force := &struct{ Dialog bool }{true}
			if cleanAutoBot {
				force = nil
			}
			if name == "browser_open" {
				if strings.TrimSpace(str0(i, "url")) == "" {
					resumeURL, _ := ctx.Value(browserResumeURLKey{}).(string)
					if resumeURL == "" {
						return nil, "", browserFailure("invalid_args")
					}
					i.Set("url", resumeURL)
				}
				cu, err := publicPage(ctx, str0(i, "url"))
				if err != nil {
					return nil, "", err
				}
				target = cu.Href
				audit.Set("site", cu.Host)
				decision, err = k.confirm(ctx, name, i18n.T("ui.bots.browser-open", actor, cu.Host), audit, strp(target), force, desktop.Workspace{})
				if err != nil {
					return nil, "", err
				}
			}
			b := k.d.Browser
			var id string
			var release func()
			var err error
			if tab := str0(i, "tab"); tab != "" {
				if scoped {
					if hiddenSwitcher, hiddenOK := b.(interface {
						AcquireTabBackground(context.Context, string, string) (string, func(), error)
					}); hiddenOK {
						id, release, err = hiddenSwitcher.AcquireTabBackground(ctx, owner, tab)
					} else if switcher, normalOK := b.(interface {
						AcquireTab(context.Context, string, string) (string, func(), error)
					}); normalOK {
						id, release, err = switcher.AcquireTab(ctx, owner, tab)
					} else {
						return nil, "", browserFailure("no_page")
					}
				} else if switcher, normalOK := b.(interface {
					AcquireTab(context.Context, string, string) (string, func(), error)
				}); normalOK {
					id, release, err = switcher.AcquireTab(ctx, owner, tab)
				} else {
					return nil, "", browserFailure("no_page")
				}
			} else if scoped {
				if hiddenAcquirer, hiddenOK := b.(interface {
					AcquireBackground(context.Context, string, string, string) (string, func(), error)
				}); hiddenOK {
					id, release, err = hiddenAcquirer.AcquireBackground(ctx, owner, actor, target)
				} else {
					id, release, err = b.Acquire(ctx, owner, actor, target)
				}
			} else {
				id, release, err = b.Acquire(ctx, owner, actor, target)
			}
			if err != nil {
				return nil, "", err
			}
			defer release()
			if name == "browser_close" {
				decision, err = k.confirm(ctx, name, i18n.T("ui.bots.browser-close", actor), audit, nil, force, desktop.Workspace{})
				if err != nil {
					return nil, "", err
				}
				if ctx.Err() != nil {
					return nil, "", browserFailure("user_denied")
				}
				return u.NewObj("closed", true), decision, b.CloseAssisted(id)
			}
			reason := ""
			if i.Get("handoff") == true {
				reason = "manual"
			}
			cu, resumed, err := readyPage(ctx, b, owner, id, bot, reason)
			if err != nil {
				if name == "browser_open" {
					_ = b.CloseAssisted(id)
				}
				return nil, "", err
			}
			audit.Set("site", cu.Host)
			if name == "browser_open" {
				if remember, _ := ctx.Value(browserURLKey{}).(func(string) error); remember != nil {
					if err = remember(cu.Href); err != nil {
						return nil, "", err
					}
				}
				return u.NewObj("opened", true, "tab", strings.TrimPrefix(id, "browser:browser:"), "next", "browser_read"), decision, nil
			}
			// A verification prompt may appear after the initial probe, including
			// while the user is reviewing a confirmation. Recheck it without replaying
			// an action or using an old approval to read the newly signed-in page.
			execute := func(op map[string]any) (pageResult, error) {
				if reporter, ok := b.(browserStateReporter); ok {
					phase := "acting"
					if op["action"] == "read" || op["action"] == "probe" || op["action"] == "handoff" {
						phase = "reading"
					}
					reporter.AgentState(id, phase, str0(i, "selector"), cu.Host)
				}
				p, err := evaluatePage(ctx, b, id, op)
				if err == nil && p.Handoff {
					if p.Transfer != "upload" && p.Transfer != "download" {
						p.Transfer = ""
					}
					if _, _, err = readyPage(ctx, b, owner, id, bot, p.Transfer); err == nil {
						err = browserFailure("stale")
						if p.Transfer != "" {
							err = browserFailure("transfer_handled")
						}
					}
				}
				return p, err
			}
			if name == "browser_read" || name == "browser_scroll" {
				if err = k.beforeSend(ctx, ec.Provider); err != nil {
					return nil, "", err
				}
				// Consent covers repeated reads within this invocation, only for the
				// same document URL, tab and provider. Never cache consent across a handoff.
				var consent browserReadConsent
				reuse := scoped && bot.read != nil && ec.Provider != nil && ec.Provider.ID != ""
				if reuse {
					consent = browserReadConsent{id, cu.Href, *ec.Provider}
				}
				if !reuse || *bot.read != consent {
					key := "ui.bots.browser-read"
					if reuse {
						key = "ui.bots.browser-read-task"
					}
					decision, err = k.confirm(ctx, name, i18n.T(key, actor, cu.Host), audit, nil, force, desktop.Workspace{})
					if err != nil {
						return nil, "", err
					}
					if reuse {
						*bot.read = consent
					}
				} else {
					decision = "auto"
				}
				if !liveBotGrant(ctx, name) {
					return nil, "", browserFailure("not_granted")
				}
				if name == "browser_scroll" {
					op := map[string]any{
						"action":       "scroll",
						"url":          cu.Href,
						"direction":    str0(i, "direction"),
						"dismissPopup": i.Get("dismissPopup") == true,
					}
					if ref := str0(i, "selector"); browserRef.MatchString(ref) {
						op["ref"] = ref
					}
					if amt := num0(i, "amount"); amt > 0 {
						op["amount"] = amt
					}
					p, err := execute(op)
					if err != nil {
						return nil, "", withBrowserStreakHint(owner, err)
					}
					recordBrowserOutcome(owner, false)
					out := u.NewObj("scrolled", true, "scrollTop", p.ScrollTop, "maxScroll", p.MaxScroll, "clientHeight", p.ClientHeight, "dismissed", p.Dismissed, "next", "browser_read")
					if dt, ok := b.(browserDownloadTracker); ok {
						if dls := k.authorizeDownloads(dt.BrowserDownloads(id)); len(dls) > 0 {
							out.Set("downloads", dls)
						}
					}
					return out, decision, nil
				}
				limit := int(num0(i, "maxChars"))
				snapshot := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
				p, err := execute(map[string]any{"action": "read", "offset": num0(i, "offset"), "elementOffset": num0(i, "elementOffset"), "limit": limit, "url": cu.Href, "snapshot": snapshot})
				if err != nil {
					return nil, "", err
				}
				if p.URL != cu.Href {
					return nil, "", browserFailure("stale")
				}
				k.markRead(ctx)
				if len(p.Elements) > 200 {
					p.Elements = p.Elements[:200]
				}
				body := map[string]any{"title": p.Title, "text": u.UTF16Slice0(p.Text, limit), "elements": p.Elements}
				if p.TotalElements > 0 {
					body["totalElements"] = p.TotalElements
					body["hasMoreElements"] = p.HasMoreElements
				}
				payload, _ := json.Marshal(body)
				out := u.NewObj("content", WrapWeb(cu.Host, string(payload)), "truncated", p.Truncated, "nextOffset", num0(i, "offset")+u.UTF16Len(p.Text))
				if dt, ok := b.(browserDownloadTracker); ok {
					if dls := k.authorizeDownloads(dt.BrowserDownloads(id)); len(dls) > 0 {
						out.Set("downloads", dls)
					}
				}
				return out, decision, nil
			}
			ref := str0(i, "selector")
			if resumed || !browserRef.MatchString(ref) {
				return nil, "", withBrowserStreakHint(owner, browserFailure("stale"))
			}
			audit.Set("ref", ref)
			op := map[string]any{"action": "inspect", "url": cu.Href, "ref": ref}
			p, err := execute(op)
			if err != nil {
				return nil, "", withBrowserStreakHint(owner, err)
			}
			var el struct{ Tag, Label, Destination string }
			if p.URL != cu.Href || json.Unmarshal(p.Target, &el) != nil || el.Tag == "" {
				return nil, "", withBrowserStreakHint(owner, browserFailure("stale"))
			}
			action := "ui.bots.browser-click"
			if name == "browser_type" {
				action = "ui.bots.browser-type"
			}
			submit := i.Get("submit") == true
			if submit {
				action = "ui.bots.browser-submit"
			}
			dest := ""
			if el.Destination != "" {
				d, err := publicPage(ctx, el.Destination)
				if err != nil {
					return nil, "", err
				}
				dest = d.Host
				if dest != "" && !strings.EqualFold(dest, cu.Host) {
					audit.Set("crossSite", true)
				}
			}
			label := strings.Join(strings.Fields(el.Label), " ")
			if label == "" {
				label = el.Tag
			}
			summary := i18n.T(action, actor, cu.Host, u.UTF16Slice0(label, 120), dest)
			var preview *string
			if name == "browser_type" {
				preview = strp(str0(i, "text"))
				audit.Set("submit", submit)
				audit.Set("length", u.UTF16Len(*preview))
			}
			actionForce := force
			if cleanAutoBot && audit.Get("crossSite") == true {
				actionForce = &struct{ Dialog bool }{true}
			}
			decision, err = k.confirm(ctx, name, summary, audit, preview, actionForce, desktop.Workspace{})
			if err != nil {
				return nil, "", err
			}
			op["action"] = strings.TrimPrefix(name, "browser_")
			op["expected"] = string(p.Target)
			op["until"] = time.Now().Add(5 * time.Second).UnixMilli()
			if preview != nil {
				op["text"] = *preview
				op["submit"] = submit
			}
			checkpoint, _ := ctx.Value(browserWriteKey{}).(func(string, string, string) error)
			if checkpoint != nil {
				if err = checkpoint(name, cu.Host, id); err != nil {
					return nil, decision, err
				}
			}
			startedAt := time.Now().UnixMilli()
			p, err = execute(op)
			if err != nil {
				return nil, "", withBrowserStreakHint(owner, err)
			}
			if !p.Done {
				return nil, "", withBrowserStreakHint(owner, browserFailure("stale"))
			}
			recordBrowserOutcome(owner, false)
			if reporter, ok := b.(browserStateReporter); ok {
				reporter.AgentState(id, "verifying", str0(i, "selector"), cu.Host)
			}
			if checkpoint != nil {
				if err = checkpoint("", cu.Host, id); err != nil {
					return nil, decision, err
				}
			}
			out := u.NewObj("dispatched", true, "next", "browser_read")
			if p.ActualValue != "" {
				out.Set("actualValue", p.ActualValue)
			}
			// A click or submit may itself open a sign-in screen or trigger a download.
			if name == "browser_click" || submit {
				if dt, ok := b.(browserDownloadTracker); ok {
					if dls := k.authorizeDownloads(dt.WaitBrowserDownloads(ctx, id, startedAt, 4*time.Second)); len(dls) > 0 {
						out.Set("downloads", dls)
					}
				} else {
					select {
					case <-ctx.Done():
						return nil, decision, ctx.Err()
					case <-time.After(300 * time.Millisecond):
					}
				}
				if _, _, err = readyPage(ctx, b, owner, id, bot, ""); err != nil {
					return nil, decision, err
				}
			}
			return out, decision, nil
		}), nil
	})
}

var browserMessages = map[string]string{
	"blocked_url":       "ui.bots.browser-blocked-url",
	"invalid_args":      "ui.bots.browser-invalid-args",
	"load_failed":       "ui.bots.browser-load-failed",
	"user_denied":       "ui.bots.browser-user-denied",
	"stale":             "ui.bots.browser-stale",
	"sensitive":         "ui.bots.browser-sensitive",
	"obscured":          "ui.bots.browser-obscured",
	"unsupported_field": "ui.bots.browser-unsupported-field",
	"loading":           "ui.bots.browser-loading",
	"transfer_handled":  "ui.bots.browser-transfer-handled",
	"not_granted":       "ui.bots.browser-not-granted",
	"no_page":           "ui.bots.browser-no-page",
	"unsupported":       "ui.bots.browser-unsupported",
}
