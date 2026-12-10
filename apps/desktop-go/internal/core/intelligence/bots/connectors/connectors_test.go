package connectors

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

type fakeSecretBox struct{}

func (fakeSecretBox) CanEncrypt() bool { return true }
func (fakeSecretBox) Encrypt(v, _ string) (string, error) {
	return "enc:" + v, nil
}
func (fakeSecretBox) Decrypt(v string) string {
	return strings.TrimPrefix(v, "enc:")
}

func signBody(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	_, _ = m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func TestWebhookInboundSecurityAndOutboundSSRF(t *testing.T) {
	var mu sync.Mutex
	var events []bots.TriggerEvent

	mgr, err := NewManager(ManagerDeps{
		Secrets:      fakeSecretBox{},
		WebhookPort:  0,
		TunnelBase:   "https://hooks.example.com",
		PollInterval: time.Hour,
		GuardLookup: func(ctx context.Context, host string) ([]gatewaynet.LookupAddress, error) {
			if host == "api.public.test" {
				return []gatewaynet.LookupAddress{{Address: "93.184.216.34", Family: 4}}, nil
			}
			return nil, fmt.Errorf("unknown test host %s", host)
		},
		HTTPDo: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			}, nil
		},
		OnTrigger: func(ev bots.TriggerEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Stop() })

	conn, err := mgr.Create(ConnectorCreateInput{
		ID:       "wh-1",
		Provider: ProviderWebhook,
		Name:     "GitHub/Linear Hook",
		Enabled:  true,
		Secret:   "topsecret",
		Settings: map[string]any{
			"routeId":       "inbox",
			"targetBotId":   "bot-triage",
			"ratePerMinute": 5,
		},
	})
	if err != nil || !conn.HasSecret {
		t.Fatalf("Create webhook err=%v conn=%+v", err, conn)
	}

	st := mgr.WebhookStatus()
	if !st.Listening || len(st.Routes) != 1 || st.Routes[0].PublicURL != "https://hooks.example.com/hooks/inbox" {
		t.Fatalf("unexpected webhook status: %+v", st)
	}
	url := st.Routes[0].LocalURL

	// 1. Missing/Bad HMAC -> 401
	reqBad, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"hello":"bad"}`))
	reqBad.Header.Set("X-Signature-256", "sha256=deadbeef")
	resp, err := http.DefaultClient.Do(reqBad)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad HMAC, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 2. Valid HMAC -> 202 + tainted TriggerEvent
	body := []byte(`{"issue":42}`)
	reqOK, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	reqOK.Header.Set("X-Signature-256", signBody("topsecret", body))
	reqOK.Header.Set("X-Webhook-Id", "deliv-001")
	resp, err = http.DefaultClient.Do(reqOK)
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 for valid HMAC, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	mu.Lock()
	if len(events) != 1 || !events[0].TaintedFromExternal || events[0].BotID != "bot-triage" {
		t.Fatalf("unexpected emitted webhook event: %+v", events)
	}
	mu.Unlock()

	// 3. Replay same X-Webhook-Id -> 409 Conflict
	reqReplay, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	reqReplay.Header.Set("X-Signature-256", signBody("topsecret", body))
	reqReplay.Header.Set("X-Webhook-Id", "deliv-001")
	resp, err = http.DefaultClient.Do(reqReplay)
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on replay, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 4. Payload > 1 MiB -> 413
	huge := bytes.Repeat([]byte("a"), MaxWebhookBodyBytes+64)
	reqHuge, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(huge))
	reqHuge.Header.Set("X-Signature-256", signBody("topsecret", huge))
	resp, err = http.DefaultClient.Do(reqHuge)
	if err != nil || resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >1MB body, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 5. Outbound SSRF blocked for metadata & loopback
	for _, blockedURL := range []string{"http://169.254.169.254/latest/meta-data", "http://127.0.0.1:9999/hook"} {
		_, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
			ConnectionID: "wh-1",
			Action:       "webhook.send",
			Params:       map[string]any{"url": blockedURL, "body": map[string]any{"a": 1}},
		})
		var blockedErr *gatewaynet.UpstreamBlockedError
		if !errors.As(err, &blockedErr) {
			t.Fatalf("expected SSRF block for %s, got err=%v", blockedURL, err)
		}
	}

	// 6. Outbound allowed public host succeeds
	outResp, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "wh-1",
		Action:       "webhook.send",
		Params:       map[string]any{"url": "https://api.public.test/notify", "body": map[string]any{"ok": true}},
	})
	if err != nil || outResp.Output.(map[string]any)["status"] != 200 {
		t.Fatalf("expected outbound success, got out=%+v err=%v", outResp, err)
	}
}

func TestGitHubConnectorPrimingAndActions(t *testing.T) {
	pollStep := 0
	var postedBody string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/issues") {
			if pollStep == 0 {
				_, _ = w.Write([]byte(`[{"id":1,"number":1,"title":"old issue"}]`))
			} else {
				_, _ = w.Write([]byte(`[{"id":2,"number":2,"title":"new issue"},{"id":1,"number":1,"title":"old issue"}]`))
			}
			return
		}
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/comments") {
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			postedBody, _ = m["body"].(string)
			_, _ = w.Write([]byte(`{"id":99}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(ts.Close)

	var gotEvents []bots.TriggerEvent
	mgr, err := NewManager(ManagerDeps{
		Secrets:      fakeSecretBox{},
		PollInterval: time.Hour,
		OnTrigger: func(ev bots.TriggerEvent) {
			gotEvents = append(gotEvents, ev)
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Stop() })

	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "gh-1",
		Provider: ProviderGitHub,
		Name:     "Nomi Repo",
		Enabled:  true,
		Secret:   "ghp_test",
		Settings: map[string]any{
			"repo":        "Cookieboty/nomi",
			"apiBaseUrl":  ts.URL,
			"targetBotId": "bot-issue",
		},
	})
	if err != nil {
		t.Fatalf("Create github: %v", err)
	}

	// Poll 0: baseline priming -> 0 events fired for old issues
	mgr.PollOnce(context.Background())
	if len(gotEvents) != 0 {
		t.Fatalf("expected 0 events on baseline priming poll, got %d", len(gotEvents))
	}

	// Poll 1: detects new issue #2
	pollStep = 1
	mgr.PollOnce(context.Background())
	if len(gotEvents) != 1 || !gotEvents[0].TaintedFromExternal || gotEvents[0].TriggerKind != "github" {
		t.Fatalf("expected 1 new tainted github event, got %+v", gotEvents)
	}

	// Action: comment appends idempotency marker
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "gh-1",
		RunID:        "run-1",
		NodeID:       "n_comment",
		Action:       "github.comment",
		Params:       map[string]any{"number": 2, "body": "On it!"},
	})
	if err != nil || !strings.Contains(postedBody, "<!-- nomi-task:run-1:n_comment -->") {
		t.Fatalf("expected idempotency marker in comment, got err=%v body=%q", err, postedBody)
	}

	// Action: github.merge hard-denied
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "gh-1",
		Action:       "github.merge",
		Params:       map[string]any{"number": 2},
	})
	if !errors.Is(err, bots.ErrNeverCapability) {
		t.Fatalf("expected ErrNeverCapability for github.merge, got %v", err)
	}
}

func startMockIMAPServer(t *testing.T) (host string, port int, addUID func(uid int, sub, body string), appended *[]string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock imap: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	var mu sync.Mutex
	uids := []int{10}
	msgs := map[int][2]string{10: {"Old Welcome", "old body"}}
	var appBuf []string

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				w := bufio.NewWriter(conn)
				_, _ = w.WriteString("* OK Mock IMAP ready\r\n")
				_ = w.Flush()
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimRight(line, "\r\n")
					parts := strings.SplitN(line, " ", 3)
					if len(parts) < 2 {
						continue
					}
					tag := parts[0]
					cmd := strings.ToUpper(parts[1])
					arg := ""
					if len(parts) == 3 {
						arg = parts[2]
					}
					switch cmd {
					case "LOGIN":
						_, _ = fmt.Fprintf(w, "%s OK LOGIN completed\r\n", tag)
					case "SELECT":
						_, _ = fmt.Fprintf(w, "* OK [UIDVALIDITY 777] UIDs valid\r\n%s OK SELECT completed\r\n", tag)
					case "UID":
						upperArg := strings.ToUpper(arg)
						if strings.HasPrefix(upperArg, "SEARCH") {
							mu.Lock()
							var strUIDs []string
							for _, u := range uids {
								strUIDs = append(strUIDs, strconv.Itoa(u))
							}
							mu.Unlock()
							_, _ = fmt.Fprintf(w, "* SEARCH %s\r\n%s OK UID SEARCH completed\r\n", strings.Join(strUIDs, " "), tag)
						} else if strings.HasPrefix(upperArg, "FETCH ") {
							fParts := strings.Fields(arg)
							uid, _ := strconv.Atoi(fParts[1])
							mu.Lock()
							pair := msgs[uid]
							mu.Unlock()
							_, _ = fmt.Fprintf(w, "* %d FETCH (BODY[HEADER]\r\nFrom: sender@allowed.com\r\nTo: bot@example.com\r\nSubject: %s\r\nMessage-ID: <uid-%d@allowed.com>\r\n\r\n%s\r\n)\r\n%s OK UID FETCH completed\r\n", uid, pair[0], uid, pair[1], tag)
						}
					case "APPEND":
						idx := strings.LastIndex(arg, "{")
						end := strings.LastIndex(arg, "}")
						n, _ := strconv.Atoi(arg[idx+1 : end])
						_, _ = w.WriteString("+ Ready for literal data\r\n")
						_ = w.Flush()
						buf := make([]byte, n)
						_, _ = io.ReadFull(r, buf)
						_, _ = r.ReadString('\n')
						mu.Lock()
						appBuf = append(appBuf, string(buf))
						mu.Unlock()
						_, _ = fmt.Fprintf(w, "%s OK APPEND completed\r\n", tag)
					default:
						_, _ = fmt.Fprintf(w, "%s OK\r\n", tag)
					}
					_ = w.Flush()
				}
			}(c)
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", tcpAddr.Port, func(uid int, sub, body string) {
		mu.Lock()
		uids = append(uids, uid)
		msgs[uid] = [2]string{sub, body}
		mu.Unlock()
	}, &appBuf
}

func startMockSMTPServer(t *testing.T) (host string, port int, received *[]string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var mu sync.Mutex
	var mails []string

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				w := bufio.NewWriter(conn)
				_, _ = w.WriteString("220 mock.smtp ESMTP\r\n")
				_ = w.Flush()
				inData := false
				var cur strings.Builder
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					trimmed := strings.TrimRight(line, "\r\n")
					if inData {
						if trimmed == "." {
							inData = false
							mu.Lock()
							mails = append(mails, cur.String())
							mu.Unlock()
							cur.Reset()
							_, _ = w.WriteString("250 2.0.0 Ok\r\n")
							_ = w.Flush()
						} else {
							cur.WriteString(line)
						}
						continue
					}
					upper := strings.ToUpper(trimmed)
					switch {
					case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
						_, _ = w.WriteString("250-mock.smtp\r\n250 SIZE 10485760\r\n")
					case strings.HasPrefix(upper, "MAIL FROM") || strings.HasPrefix(upper, "RCPT TO"):
						_, _ = w.WriteString("250 Ok\r\n")
					case strings.HasPrefix(upper, "DATA"):
						inData = true
						_, _ = w.WriteString("354 End data with <CR><LF>.<CR><LF>\r\n")
					case strings.HasPrefix(upper, "QUIT"):
						_, _ = w.WriteString("221 Bye\r\n")
						_ = w.Flush()
						return
					default:
						_, _ = w.WriteString("250 Ok\r\n")
					}
					_ = w.Flush()
				}
			}(c)
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", tcpAddr.Port, &mails
}

func TestEmailConnectorPollingDraftSendAndGuards(t *testing.T) {
	imapHost, imapPort, addUID, drafts := startMockIMAPServer(t)
	smtpHost, smtpPort, sentMails := startMockSMTPServer(t)

	var gotEvents []bots.TriggerEvent
	mgr, err := NewManager(ManagerDeps{
		Secrets:      fakeSecretBox{},
		PollInterval: time.Hour,
		OnTrigger: func(ev bots.TriggerEvent) {
			gotEvents = append(gotEvents, ev)
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Stop() })

	// 1. Plaintext rejected unless test override
	_, _ = mgr.Create(ConnectorCreateInput{
		ID:       "mail-bad",
		Provider: ProviderEmail,
		Name:     "Plain",
		Enabled:  false,
		Settings: map[string]any{
			"username":   "bot@example.com",
			"requireTls": false,
		},
	})
	if _, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-bad",
		Action:       "email.read",
	}); err == nil {
		t.Fatalf("expected error for disabled/insecure connector")
	}

	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "mail-1",
		Provider: ProviderEmail,
		Name:     "Work Mail",
		Enabled:  true,
		Secret:   "app-pass",
		Settings: map[string]any{
			"imapHost":                imapHost,
			"imapPort":                imapPort,
			"smtpHost":                smtpHost,
			"smtpPort":                smtpPort,
			"username":                "bot@example.com",
			"targetBotId":             "bot-mail",
			"allowedRecipientDomains": []any{"allowed.com"},
			"requireTls":              false,
			"_allowInsecureForTest":   true,
		},
	})
	if err != nil {
		t.Fatalf("Create mail: %v", err)
	}

	// First poll primes baseline (UID 10 ignored)
	mgr.PollOnce(context.Background())
	if len(gotEvents) != 0 {
		t.Fatalf("expected 0 events on baseline priming poll, got %d", len(gotEvents))
	}

	// Add UID 11 -> second poll emits 1 tainted email event
	addUID(11, "Urgent Invoice", "Please review")
	mgr.PollOnce(context.Background())
	if len(gotEvents) != 1 || gotEvents[0].Payload["subject"] != "Urgent Invoice" || !gotEvents[0].TaintedFromExternal {
		t.Fatalf("expected 1 new email trigger event, got %+v", gotEvents)
	}

	// Draft create
	if _, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-1",
		Action:       "email.draft.create",
		Params:       map[string]any{"to": "client@allowed.com", "subject": "Re: Invoice", "body": "Draft body"},
	}); err != nil {
		t.Fatalf("email.draft.create: %v", err)
	}
	if len(*drafts) != 1 || !strings.Contains((*drafts)[0], "Subject: Re: Invoice") {
		t.Fatalf("expected draft appended, got %+v", *drafts)
	}

	// Send denied outside allowlist
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-1",
		Action:       "email.send",
		Params:       map[string]any{"to": "evil@blocked.org", "subject": "Hi", "body": "Nope"},
	})
	if !errors.Is(err, ErrRecipientDenied) {
		t.Fatalf("expected ErrRecipientDenied, got %v", err)
	}

	// Send allowed domain succeeds via SMTP
	res, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-1",
		Action:       "email.send",
		Params:       map[string]any{"to": "client@allowed.com", "subject": "Approved", "body": "Sent!"},
	})
	if err != nil || len(*sentMails) != 1 || !strings.Contains((*sentMails)[0], "Message-ID:") {
		t.Fatalf("email.send failed: err=%v res=%+v sent=%+v", err, res, *sentMails)
	}
}
