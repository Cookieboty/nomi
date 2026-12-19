package bootstrap

import (
	"context"
	"errors"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"golang.org/x/net/html"
	"io"
	"net/http"
	"strings"
	"time"
)

// Read only the saved public endpoint. No user profile, redirects, cookies or JS.
func (a *bootstrapApp) scheduledBotPage(ctx context.Context, r bots.LLMRequest) (string, error) {
	live, err := a.b8.Bots.Store.GetBot(r.BotID)
	if err == nil {
		var run bots.BotRun
		run, err = a.b8.Bots.Store.GetRun(r.RunID)
		if err == nil {
			live, err = live.SelectWorkflow(run.WorkflowID)
		}
	}
	if err != nil || !live.Enabled || live.Capabilities.ScheduledPage != r.ScheduledPage || r.TriggerKind != "schedule" || r.Tainted {
		return "", bots.ErrActionDenied
	}
	if d := bots.StepDecision(ctx); d != nil && d.Action == bots.HITLActionRejectWithFeedback {
		return igtools.WrapWeb("user-feedback", d.Feedback), nil
	}
	return readScheduledPage(ctx, r.ScheduledPage, gwnet.DefaultUpstreamFetch())
}
func readScheduledPage(ctx context.Context, raw string, fetch gwnet.UpstreamFetch) (string, error) {
	cu, err := igtools.CheckURL(raw)
	if err != nil || !strings.HasPrefix(cu.Href, "https://") || strings.ContainsAny(raw, "?#") || len(raw) > 2000 {
		return "", bots.ErrActionDenied
	}
	pause := func() (string, error) {
		return "", &bots.PauseForHITL{Title: i18n.T("ui.bots.schedule-interrupt"), Summary: i18n.T("ui.bots.schedule-interrupt-help", cu.Host), TargetAction: "bot.public_page", ImpactDiff: map[string]any{"site": cu.Host}, AllowedActions: []string{bots.HITLActionApprove, bots.HITLActionRejectWithFeedback, bots.HITLActionAbort}}
	}
	parentCtx := ctx
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cu.Href, nil)
		if err != nil {
			return "", err
		}
		resp, err := fetch(req)
		if err != nil || resp.StatusCode >= 500 {
			if resp != nil {
				resp.Body.Close()
			}
			if parentCtx.Err() != nil {
				return "", parentCtx.Err()
			}
			if attempt == 0 {
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(300 * time.Millisecond):
				}
				continue
			}
			return pause()
		}
		defer resp.Body.Close()
		typ, _, _ := strings.Cut(strings.ToLower(resp.Header.Get("Content-Type")), ";")
		if resp.StatusCode != 200 || (typ != "text/html" && typ != "text/plain") {
			return pause()
		}
		text, err := publicPageText(io.LimitReader(resp.Body, 1<<20))
		if parentCtx.Err() != nil {
			return "", parentCtx.Err()
		}
		if err != nil || text == "" {
			return pause()
		}
		return igtools.WrapWeb(cu.Host, text), nil
	}
	return pause()
}
func publicPageText(r io.Reader) (string, error) {
	z := html.NewTokenizer(r)
	var b strings.Builder
	skip := ""
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			if !errors.Is(z.Err(), io.EOF) {
				return "", z.Err()
			}
			break
		}
		if kind == html.TextToken {
			if skip == "" && b.Len() < 24000 {
				text := strings.Join(strings.Fields(string(z.Text())), " ")
				if text != "" {
					b.WriteString(text)
					b.WriteByte('\n')
				}
			}
			continue
		}
		if kind != html.StartTagToken && kind != html.EndTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tok := z.Token()
		if kind == html.EndTagToken {
			if tok.Data == skip {
				skip = ""
			}
			continue
		}
		switch tok.Data {
		case "style", "script", "noscript", "template":
			if skip == "" {
				skip = tok.Data
			}
		case "input":
			for _, a := range tok.Attr {
				if strings.EqualFold(a.Val, "password") || strings.EqualFold(a.Val, "one-time-code") {
					return "", bots.ErrActionDenied
				}
			}
		}
	}
	text := strings.TrimSpace(b.String())
	for _, word := range []string{"请先登录", "扫码登录", "人机验证", "sign in to continue", "verify you are human"} {
		if strings.Contains(strings.ToLower(text), word) {
			return "", bots.ErrActionDenied
		}
	}
	runes := []rune(text)
	return string(runes[:min(len(runes), 12000)]), nil
}
