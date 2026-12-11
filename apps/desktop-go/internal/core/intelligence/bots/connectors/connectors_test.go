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
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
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

func signGenericWebhook(secret, id, ts string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	_, _ = m.Write([]byte(id))
	_, _ = m.Write([]byte{'.'})
	_, _ = m.Write([]byte(ts))
	_, _ = m.Write([]byte{'.'})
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

	// 2. Valid HMAC with timestamp + X-Webhook-Id -> 202 + tainted TriggerEvent
	body := []byte(`{"issue":42}`)
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	reqOK, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	reqOK.Header.Set("X-Webhook-Id", "deliv-001")
	reqOK.Header.Set("X-Timestamp", ts)
	reqOK.Header.Set("X-Signature-256", signGenericWebhook("topsecret", "deliv-001", ts, body))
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
	reqReplay.Header.Set("X-Webhook-Id", "deliv-001")
	reqReplay.Header.Set("X-Timestamp", ts)
	reqReplay.Header.Set("X-Signature-256", signGenericWebhook("topsecret", "deliv-001", ts, body))
	resp, err = http.DefaultClient.Do(reqReplay)
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on replay, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 3b. Generic webhook omitting X-Webhook-Id or X-Timestamp must be rejected (401)
	bodyNoID := []byte(`{"issue":43}`)
	rNoID, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(bodyNoID))
	rNoID.Header.Set("X-Timestamp", ts)
	rNoID.Header.Set("X-Signature-256", signBody("topsecret", bodyNoID))
	resp, err = http.DefaultClient.Do(rNoID)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when X-Webhook-Id omitted on generic webhook, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	rNoTS, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(bodyNoID))
	rNoTS.Header.Set("X-Webhook-Id", "deliv-nots")
	rNoTS.Header.Set("X-Signature-256", signBody("topsecret", bodyNoID))
	resp, err = http.DefaultClient.Do(rNoTS)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when timestamp omitted on generic webhook, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 3c. Negative timestamp overflow attempt -> 401
	reqNegTs, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	reqNegTs.Header.Set("X-Timestamp", "-1")
	reqNegTs.Header.Set("X-Signature-256", signGenericWebhook("topsecret", "deliv-neg", "-1", body))
	reqNegTs.Header.Set("X-Webhook-Id", "deliv-neg")
	resp, err = http.DefaultClient.Do(reqNegTs)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for negative timestamp, got %v err=%v", resp, err)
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
	// 7. Outbound real Fetch (HTTPDo == nil) blocks HTTP 302 redirect to loopback/metadata SSRF
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:9999/internal", http.StatusFound)
	}))
	t.Cleanup(redirSrv.Close)
	_, _ = mgr.Create(ConnectorCreateInput{
		ID:       "wh-real",
		Provider: ProviderWebhook,
		Name:     "Real SSRF Hook",
		Enabled:  true,
		Secret:   "s",
	})
	mgr.d.HTTPDo = nil // exercise gatewaynet.CreateUpstreamFetch
	if _, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "wh-real",
		Action:       "webhook.send",
		Params:       map[string]any{"url": redirSrv.URL, "body": map[string]any{"a": 1}},
	}); err == nil {
		t.Fatalf("expected SSRF block on direct/redirect loopback target with nil HTTPDo")
	}
}

func TestGitHubConnectorPrimingAndActions(t *testing.T) {
	pollStep := 0
	var postedBody string
	var commentPosts int

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/commits") {
			_, _ = w.Write([]byte(`[{"sha":"abc1234","commit":{"message":"fix"}}]`))
			return
		}
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/issues") {
			if pollStep == 0 {
				_, _ = w.Write([]byte(`[{"id":1,"number":1,"title":"old issue"}]`))
			} else {
				_, _ = w.Write([]byte(`[{"id":2,"number":2,"title":"new issue"},{"id":1,"number":1,"title":"old issue"}]`))
			}
			return
		}
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/comments") {
			commentPosts++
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

	// Non-HTTPS apiBaseUrl must fail without test hook.
	if _, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "gh-1",
		Action:       "github.read",
	}); !errors.Is(err, ErrInsecureTransport) {
		t.Fatalf("expected ErrInsecureTransport for http apiBaseUrl in production mode, got %v", err)
	}

	allowInsecureTransportForTest = true
	allowLoopbackEmailForTest = true
	t.Cleanup(func() {
		allowInsecureTransportForTest = false
		allowLoopbackEmailForTest = false
	})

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

	// Action: comment appends idempotency marker AND ExternalJournal deduplicates retries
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
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "gh-1",
		RunID:        "run-1",
		NodeID:       "n_comment",
		Action:       "github.comment",
		Params:       map[string]any{"number": 2, "body": "On it!"},
	})
	if err != nil || commentPosts != 1 {
		t.Fatalf("expected ExternalJournal to short-circuit duplicate execution, posts=%d err=%v", commentPosts, err)
	}

	// Action: github.merge & uppercase GITHUB.MERGE hard-denied
	for _, act := range []string{"github.merge", "GITHUB.MERGE"} {
		_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
			ConnectionID: "gh-1",
			Action:       act,
			Params:       map[string]any{"number": 2},
		})
		if !errors.Is(err, bots.ErrNeverCapability) {
			t.Fatalf("expected ErrNeverCapability for %s, got %v", act, err)
		}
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
					case "CAPABILITY":
						_, _ = fmt.Fprintf(w, "* CAPABILITY IMAP4rev1 MOVE UIDPLUS\r\n%s OK CAPABILITY completed\r\n", tag)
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
							hdr := fmt.Sprintf("From: sender@allowed.com\r\nTo: bot@example.com\r\nSubject: %s\r\nMessage-ID: <uid-%d@allowed.com>\r\n\r\n", pair[0], uid)
							// Emit RFC 3501 multi-literal FETCH response to verify multi-literal parser.
							_, _ = fmt.Fprintf(w, "* %d FETCH (BODY[HEADER.FIELDS (FROM TO SUBJECT DATE MESSAGE-ID)] {%d}\r\n%s BODY[TEXT] {%d}\r\n%s\r\n)\r\n%s OK UID FETCH completed\r\n",
								uid, len(hdr), hdr, len(pair[1]), pair[1], tag)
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

	// 1. Plaintext rejected EVEN IF caller passes _allowInsecureForTest in Settings
	_, _ = mgr.Create(ConnectorCreateInput{
		ID:       "mail-bad",
		Provider: ProviderEmail,
		Name:     "Plain",
		Enabled:  true,
		Settings: map[string]any{
			"username":              "bot@example.com",
			"requireTls":            false,
			"_allowInsecureForTest": true,
		},
	})
	if _, err := mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-bad",
		Action:       "email.read",
	}); !errors.Is(err, ErrInsecureTransport) {
		t.Fatalf("expected ErrInsecureTransport even with fake setting, got %v", err)
	}

	allowInsecureTransportForTest = true
	allowLoopbackEmailForTest = true
	t.Cleanup(func() {
		allowInsecureTransportForTest = false
		allowLoopbackEmailForTest = false
	})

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

	// Send denied on ESMTP ORCPT parameter injection bypass attempt
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-1",
		Action:       "email.send",
		Params:       map[string]any{"to": "evil@attacker.com> ORCPT=rfc822;<x@allowed.com", "subject": "Hi", "body": "Nope"},
	})
	if !errors.Is(err, ErrRecipientDenied) {
		t.Fatalf("expected ErrRecipientDenied on ESMTP ORCPT bypass, got %v", err)
	}

	// Send denied on SMTP CRLF header injection attempt
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-1",
		Action:       "email.send",
		Params:       map[string]any{"to": "client@allowed.com", "subject": "Hi\r\nBcc: evil@attacker.com", "body": "Nope"},
	})
	if !errors.Is(err, ErrBadConfig) {
		t.Fatalf("expected ErrBadConfig on CRLF header injection, got %v", err)
	}

	// Move label denied on IMAP CRLF command injection attempt
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		ConnectionID: "mail-1",
		Action:       "email.move_label",
		Params:       map[string]any{"uid": 10, "targetFolder": "Archive\"\r\nA999 EXPUNGE"},
	})
	if !errors.Is(err, ErrBadConfig) {
		t.Fatalf("expected ErrBadConfig on IMAP injection, got %v", err)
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

	// Also assert UID 11 body parsed cleanly from multi-literal RFC 3501 FETCH
	if gotEvents[0].Payload["body"] != "Please review" {
		t.Fatalf("expected multi-literal email body 'Please review', got %q", gotEvents[0].Payload["body"])
	}
}

func TestFix5SecurityHardening(t *testing.T) {
	prev := allowInsecureTransportForTest
	allowInsecureTransportForTest = true
	defer func() { allowInsecureTransportForTest = prev }()

	var mu sync.Mutex
	seenIfNoneMatch := []string{}
	pollCalls := 0
	mockDo := HTTPDo(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Host, "redirect.example.com") {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://127.0.0.1/evil"}},
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}
		mu.Lock()
		defer mu.Unlock()
		pollCalls++
		seenIfNoneMatch = append(seenIfNoneMatch, r.Header.Get("If-None-Match"))
		if pollCalls == 1 {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Etag": []string{`"etag-v1"`}},
				Body:       io.NopCloser(strings.NewReader(`[{"id": 101, "title": "First issue"}]`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusNotModified,
			Header:     http.Header{"Etag": []string{`"etag-v1"`}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})

	mgr, err := NewManager(ManagerDeps{
		Secrets:     fakeSecretBox{},
		WebhookPort: 0,
		HTTPDo:      mockDo,
		GuardLookup: func(context.Context, string) ([]gatewaynet.LookupAddress, error) {
			return []gatewaynet.LookupAddress{{Address: "93.184.216.34", Family: 4}}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Stop() })

	// 1. GitHub PAT must NOT fallback as webhookSecret; switching to webhook mode auto-generates separate webhookSecret.
	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "gh-pat-iso",
		Provider: ProviderGitHub,
		Name:     "GitHub Poll Only",
		Enabled:  true,
		Settings: map[string]any{"repo": "acme/repo", "mode": "poll"},
		Secret:   "ghp_super_secret_pat",
	})
	if err != nil {
		t.Fatalf("Create gh-pat-iso: %v", err)
	}
	_, sec1, wh1, err := mgr.Store.GetWithSecrets("gh-pat-iso")
	if err != nil || sec1 != "ghp_super_secret_pat" || wh1 != "" {
		t.Fatalf("expected PAT isolated from webhook secret, got sec=%q wh=%q err=%v", sec1, wh1, err)
	}
	modeWebhook := "webhook"
	_ = modeWebhook
	if _, err := mgr.Update(ConnectorUpdateInput{
		ID:       "gh-pat-iso",
		Settings: map[string]any{"repo": "acme/repo", "mode": "webhook"},
	}); err != nil {
		t.Fatalf("Update to webhook mode: %v", err)
	}
	_, sec2, wh2, err := mgr.Store.GetWithSecrets("gh-pat-iso")
	if err != nil || wh2 == "" || wh2 == sec2 {
		t.Fatalf("expected separate generated webhookSecret != PAT, got sec=%q wh=%q err=%v", sec2, wh2, err)
	}

	// 2. routeId with '/' must be rejected cleanly.
	if _, err := mgr.Create(ConnectorCreateInput{
		Provider: ProviderWebhook,
		Name:     "Slash Route",
		Enabled:  true,
		Settings: map[string]any{"routeId": "bad/slash"},
	}); !errors.Is(err, ErrBadConfig) {
		t.Fatalf("expected ErrBadConfig on slash in routeId, got %v", err)
	}

	// 3. 3xx redirect blocked must return ExternalNotAppliedError and record 'failed' in external journal.
	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "wh-302",
		Provider: ProviderWebhook,
		Name:     "Redirect Hook",
		Enabled:  true,
		Settings: map[string]any{"outboundUrl": "https://redirect.example.com/hook"},
	})
	if err != nil {
		t.Fatalf("Create wh-302: %v", err)
	}
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		BotID:        "b1",
		RunID:        "r-302",
		NodeID:       "n1",
		ConnectionID: "wh-302",
		Action:       "webhook.send",
		Params:       map[string]any{"body": map[string]any{"hello": "world"}},
	})
	var notApplied *connections.ExternalNotAppliedError
	if !errors.As(err, &notApplied) {
		t.Fatalf("expected ExternalNotAppliedError on 3xx, got %v", err)
	}
	jrec, found, jerr := mgr.Store.GetExternalJournal("bot:r-302:n1:webhook.send")
	if jerr != nil || !found || jrec.Status != "failed" {
		t.Fatalf("expected external journal status 'failed', got found=%v status=%q err=%v", found, jrec.Status, jerr)
	}

	// 4. GitHub polling must persist ETag and send If-None-Match on subsequent poll.
	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "gh-etag",
		Provider: ProviderGitHub,
		Name:     "ETag Poller",
		Enabled:  true,
		Settings: map[string]any{"repo": "acme/repo", "mode": "poll", "watch": "issues"},
		Secret:   "tok",
	})
	if err != nil {
		t.Fatalf("Create gh-etag: %v", err)
	}
	cfgEtag, tokEtag, _, _ := mgr.Store.GetWithSecrets("gh-etag")
	if _, err := PollGitHubGuarded(context.Background(), mgr.Store, cfgEtag, tokEtag, mockDo, nil, 0); err != nil {
		t.Fatalf("first poll: %v", err)
	}
	if _, err := PollGitHubGuarded(context.Background(), mgr.Store, cfgEtag, tokEtag, mockDo, nil, 0); err != nil {
		t.Fatalf("second poll: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seenIfNoneMatch) != 2 || seenIfNoneMatch[0] != "" || seenIfNoneMatch[1] != `"etag-v1"` {
		t.Fatalf("expected ETag persistence for If-None-Match, got %v", seenIfNoneMatch)
	}

	allowLoopbackEmailForTest = true
	t.Cleanup(func() { allowLoopbackEmailForTest = false })

	// 5. Email dialIMAP / cmd must honor context cancellation immediately without waiting 15s.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen stall imap: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, aerr := ln.Accept()
		if aerr == nil {
			defer conn.Close()
			time.Sleep(5 * time.Second)
		}
	}()
	stallPort := ln.Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, derr := dialIMAP(ctx, emailEndpoints{IMAPHost: "127.0.0.1", IMAPPort: stallPort, RequireTLS: false}, nil)
	if derr == nil || time.Since(start) > 1*time.Second {
		t.Fatalf("expected fast ctx cancellation from dialIMAP, err=%v elapsed=%v", derr, time.Since(start))
	}

	// 6. Case-insensitive email action routing must not silently fall through to unsupported action.
	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "em-case",
		Provider: ProviderEmail,
		Name:     "Email Case",
		Enabled:  true,
		Settings: map[string]any{"imapHost": "127.0.0.1", "imapPort": stallPort, "username": "u@example.com", "requireTls": false},
		Secret:   "pw",
	})
	if err != nil {
		t.Fatalf("Create em-case: %v", err)
	}
	_, err = mgr.ExecuteAction(ctx, bots.ConnectorRequest{
		BotID:        "b1",
		RunID:        "r-em-case",
		NodeID:       "n1",
		ConnectionID: "em-case",
		Action:       "EMAIL.READ",
	})
	if err == nil || strings.Contains(err.Error(), "unsupported email action") {
		t.Fatalf("expected EMAIL.READ to route into email.read handler (dial fail), got %v", err)
	}

	// 7. bots.ErrActionDenied (GitHub repo allowlist check) must mark ExternalJournal as 'failed'.
	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "gh-denied",
		Provider: ProviderGitHub,
		Name:     "GitHub Scoped",
		Enabled:  true,
		Settings: map[string]any{"repo": "acme/allowed"},
		Secret:   "tok",
	})
	if err != nil {
		t.Fatalf("Create gh-denied: %v", err)
	}
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		BotID:        "b1",
		RunID:        "r-gh-denied",
		NodeID:       "n1",
		ConnectionID: "gh-denied",
		Action:       "github.comment",
		Params:       map[string]any{"repo": "evil/other", "number": 1, "body": "hi"},
	})
	if !errors.Is(err, bots.ErrActionDenied) {
		t.Fatalf("expected ErrActionDenied, got %v", err)
	}
	deniedRec, dfound, derr2 := mgr.Store.GetExternalJournal("bot:r-gh-denied:n1:github.comment")
	if derr2 != nil || !dfound || deniedRec.Status != "failed" {
		t.Fatalf("expected external journal status 'failed' on ErrActionDenied, got found=%v status=%q err=%v", dfound, deniedRec.Status, derr2)
	}
}
