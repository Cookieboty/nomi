package connectors

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

func TestConnectorsHardening_WebhookPortGitHubAndFailureRetry(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "conn.db")
	var failDelivery atomic.Bool
	failDelivery.Store(true)
	var delivered []bots.TriggerEvent

	mgr, err := NewManager(ManagerDeps{
		DBFile:       dbFile,
		Secrets:      fakeSecretBox{},
		WebhookPort:  0,
		PollInterval: time.Hour,
		DeliverTrigger: func(ev bots.TriggerEvent) error {
			if failDelivery.Load() {
				return errors.New("db temporarily locked")
			}
			delivered = append(delivered, ev)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	port1 := mgr.Webhook.Port()
	if port1 == 0 {
		t.Fatalf("expected non-zero ephemeral webhook port")
	}
	savedMeta, err := mgr.Store.GetMeta("webhook_port")
	if err != nil || savedMeta != strconv.Itoa(port1) {
		t.Fatalf("expected webhook_port meta %d, got %q err=%v", port1, savedMeta, err)
	}

	// Create GitHub webhook connector
	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "gh-wh",
		Provider: ProviderGitHub,
		Name:     "GH Hook",
		Enabled:  true,
		Secret:   "pat",
		Settings: map[string]any{"mode": "webhook", "routeId": "gh-in", "repo": "acme/repo"},
	})
	if err != nil {
		t.Fatalf("Create gh-wh: %v", err)
	}
	_, _, whSec, _ := mgr.Store.GetWithSecrets("gh-wh")
	hookURL := fmt.Sprintf("http://127.0.0.1:%d/hooks/gh-in", port1)

	// GitHub missing X-GitHub-Delivery must return 401
	body := []byte(`{"action":"opened"}`)
	reqNoDeliv, _ := http.NewRequest(http.MethodPost, hookURL, bytes.NewReader(body))
	reqNoDeliv.Header.Set("X-Hub-Signature-256", signBody(whSec, body))
	resp, err := http.DefaultClient.Do(reqNoDeliv)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when X-GitHub-Delivery missing, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// DeliverTrigger fails -> must return 500 AND delete nonce so retry succeeds with 202
	reqFail, _ := http.NewRequest(http.MethodPost, hookURL, bytes.NewReader(body))
	reqFail.Header.Set("X-GitHub-Delivery", "gh-deliv-1")
	reqFail.Header.Set("X-Hub-Signature-256", signBody(whSec, body))
	resp, err = http.DefaultClient.Do(reqFail)
	if err != nil || resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 when DeliverTrigger fails, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	failDelivery.Store(false)
	reqRetry, _ := http.NewRequest(http.MethodPost, hookURL, bytes.NewReader(body))
	reqRetry.Header.Set("X-GitHub-Delivery", "gh-deliv-1")
	reqRetry.Header.Set("X-Hub-Signature-256", signBody(whSec, body))
	resp, err = http.DefaultClient.Do(reqRetry)
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 on retry after nonce release, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()
	if len(delivered) != 1 || delivered[0].TriggerKind != "github" {
		t.Fatalf("expected 1 github event delivered, got %+v", delivered)
	}

	// Stop & restart Manager with WebhookPort=0 -> reuses persisted port1
	_ = mgr.Stop()
	mgr2, err := NewManager(ManagerDeps{
		DBFile:       dbFile,
		Secrets:      fakeSecretBox{},
		WebhookPort:  0,
		PollInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("NewManager 2: %v", err)
	}
	if err := mgr2.Start(context.Background()); err != nil {
		t.Fatalf("Start 2: %v", err)
	}
	t.Cleanup(func() { _ = mgr2.Stop() })
	if mgr2.Webhook.Port() != port1 {
		t.Fatalf("expected reused webhook port %d on restart, got %d", port1, mgr2.Webhook.Port())
	}

	// PollGitHubWithDeliver failure must NOT advance cursor
	_, _ = mgr2.Create(ConnectorCreateInput{
		ID:       "gh-poll-c1",
		Provider: ProviderGitHub,
		Name:     "GH Poll C1",
		Enabled:  true,
		Secret:   "tok",
		Settings: map[string]any{"repo": "acme/c1", "mode": "poll", "watch": "issues"},
	})
	cfgPoll, tokPoll, _, _ := mgr2.Store.GetWithSecrets("gh-poll-c1")
	var callN atomic.Int32
	mockDo := func(req *http.Request) (*http.Response, error) {
		n := callN.Add(1)
		bodyJSON := `[{"id": 100}]`
		if n > 1 {
			bodyJSON = `[{"id": 100}, {"id": 101}]`
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"ETag": []string{fmt.Sprintf(`"e%d"`, n)}},
			Body:       io.NopCloser(strings.NewReader(bodyJSON)),
		}, nil
	}
	// Prime baseline (id 100)
	if _, err := PollGitHubWithDeliver(context.Background(), mgr2.Store, cfgPoll, tokPoll, mockDo, nil, 0, func(bots.TriggerEvent) error { return nil }); err != nil {
		t.Fatalf("prime: %v", err)
	}
	// Second poll: fail delivery of id 101 -> must NOT mark id 101 seen
	_, derr := PollGitHubWithDeliver(context.Background(), mgr2.Store, cfgPoll, tokPoll, mockDo, nil, 0, func(bots.TriggerEvent) error {
		return errors.New("inbox write failed")
	})
	if derr == nil {
		t.Fatalf("expected error from PollGitHubWithDeliver when deliver fails")
	}
	var retried []bots.TriggerEvent
	_, err = PollGitHubWithDeliver(context.Background(), mgr2.Store, cfgPoll, tokPoll, mockDo, nil, 0, func(ev bots.TriggerEvent) error {
		retried = append(retried, ev)
		return nil
	})
	if err != nil || len(retried) != 1 {
		t.Fatalf("expected id 101 to remain unconsumed and deliver on retry, got len=%d err=%v", len(retried), err)
	}
}

func startCustomIMAPServer(t *testing.T, capLine string, expungeLog *[]string) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var mu sync.Mutex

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
				_, _ = w.WriteString("* OK mock imap\r\n")
				_ = w.Flush()
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					parts := strings.SplitN(strings.TrimRight(line, "\r\n"), " ", 3)
					if len(parts) < 2 {
						continue
					}
					tag, cmd := parts[0], strings.ToUpper(parts[1])
					arg := ""
					if len(parts) == 3 {
						arg = parts[2]
					}
					switch cmd {
					case "CAPABILITY":
						if capLine != "" {
							_, _ = fmt.Fprintf(w, "* CAPABILITY %s\r\n", capLine)
						}
						_, _ = fmt.Fprintf(w, "%s OK CAPABILITY done\r\n", tag)
					case "LOGIN":
						_, _ = fmt.Fprintf(w, "%s OK LOGIN done\r\n", tag)
					case "SELECT":
						_, _ = fmt.Fprintf(w, "* OK [UIDVALIDITY 1]\r\n%s OK SELECT done\r\n", tag)
					case "UID":
						mu.Lock()
						*expungeLog = append(*expungeLog, "UID "+arg)
						mu.Unlock()
						upper := strings.ToUpper(arg)
						switch {
						case strings.HasPrefix(upper, "SEARCH"):
							_, _ = fmt.Fprintf(w, "* SEARCH 1\r\n%s OK UID SEARCH done\r\n", tag)
						case strings.HasPrefix(upper, "FETCH"):
							hdr := "From: alice@example.com\r\nTo: bob@example.com\r\nSubject: * Tricky ) Header\r\nMessage-ID: <m1@example.com>\r\n\r\n"
							body := "* bullet item inside literal\r\n)\r\nlast line"
							_, _ = fmt.Fprintf(w, "* 1 FETCH (BODY[HEADER.FIELDS (FROM TO SUBJECT DATE MESSAGE-ID)] {%d}\r\n%s BODY[TEXT] {%d}\r\n%s\r\n)\r\n%s OK UID FETCH done\r\n",
								len(hdr), hdr, len(body), body, tag)
						default:
							_, _ = fmt.Fprintf(w, "%s OK UID done\r\n", tag)
						}
					case "EXPUNGE":
						mu.Lock()
						*expungeLog = append(*expungeLog, "EXPUNGE")
						mu.Unlock()
						_, _ = fmt.Fprintf(w, "%s OK EXPUNGE\r\n", tag)
					default:
						_, _ = fmt.Fprintf(w, "%s OK\r\n", tag)
					}
					_ = w.Flush()
				}
			}(c)
		}
	}()
	return "127.0.0.1", ln.Addr().(*net.TCPAddr).Port
}

func TestConnectorsHardening_EmailSSRFMoveAndLiterals(t *testing.T) {
	var ops []string
	host, port := startCustomIMAPServer(t, "IMAP4rev1 MOVE", &ops)

	// S18: Loopback blocked by default when allowLoopbackEmailForTest == false
	allowInsecureTransportForTest = true
	t.Cleanup(func() { allowInsecureTransportForTest = false })

	_, err := dialIMAP(context.Background(), emailEndpoints{IMAPHost: host, IMAPPort: port, RequireTLS: false}, nil)
	var blockedErr *gatewaynet.UpstreamBlockedError
	if !errors.As(err, &blockedErr) {
		t.Fatalf("expected UpstreamBlockedError by default for loopback email host, got %v", err)
	}

	// Enable loopback for local mock tests
	allowLoopbackEmailForTest = true
	t.Cleanup(func() { allowLoopbackEmailForTest = false })

	cfg := ConnectorConfig{
		ID:       "em-test",
		Provider: ProviderEmail,
		Enabled:  true,
		Settings: map[string]any{"imapHost": host, "imapPort": port, "username": "u@example.com", "requireTls": false},
	}

	// A7: FetchMessage must preserve literal lines starting with "* " or ")"
	resp, err := ExecuteEmailAction(context.Background(), cfg, "pw", bots.ConnectorRequest{Action: "email.read"})
	if err != nil {
		t.Fatalf("email.read: %v", err)
	}
	msgs := resp.Output.(map[string]any)["messages"].([]EmailMessage)
	if len(msgs) != 1 || msgs[0].Subject != "* Tricky ) Header" || !strings.Contains(msgs[0].Body, "* bullet item inside literal\n)\nlast line") {
		t.Fatalf("expected literal lines preserved verbatim, got %+v", msgs)
	}

	// S19a: CAPABILITY with MOVE -> UID MOVE
	if _, err := ExecuteEmailAction(context.Background(), cfg, "pw", bots.ConnectorRequest{
		Action: "email.move_label",
		Params: map[string]any{"uid": 1, "targetFolder": "Archive"},
	}); err != nil {
		t.Fatalf("move_label MOVE: %v", err)
	}
	if !containsPrefix(ops, `UID MOVE 1 "Archive"`) || containsPrefix(ops, "EXPUNGE") {
		t.Fatalf("expected UID MOVE without bare EXPUNGE, got %v", ops)
	}

	// S19b: CAPABILITY with UIDPLUS only -> UID EXPUNGE 1 (never bare EXPUNGE)
	var opsUIDPlus []string
	_, port2 := startCustomIMAPServer(t, "IMAP4rev1 UIDPLUS", &opsUIDPlus)
	cfg.Settings["imapPort"] = port2
	if _, err := ExecuteEmailAction(context.Background(), cfg, "pw", bots.ConnectorRequest{
		Action: "email.move_label",
		Params: map[string]any{"uid": 7, "targetFolder": "Trash"},
	}); err != nil {
		t.Fatalf("move_label UIDPLUS: %v", err)
	}
	if !containsPrefix(opsUIDPlus, "UID EXPUNGE 7") || containsPrefix(opsUIDPlus, "EXPUNGE") {
		t.Fatalf("expected UID EXPUNGE 7 without bare EXPUNGE, got %v", opsUIDPlus)
	}

	// S19c: Neither MOVE nor UIDPLUS -> fail safely without moving or bare EXPUNGE
	var opsNone []string
	_, port3 := startCustomIMAPServer(t, "IMAP4rev1", &opsNone)
	cfg.Settings["imapPort"] = port3
	_, err = ExecuteEmailAction(context.Background(), cfg, "pw", bots.ConnectorRequest{
		Action: "email.move_label",
		Params: map[string]any{"uid": 3, "targetFolder": "Archive"},
	})
	if !errors.Is(err, ErrBadConfig) || len(opsNone) != 0 {
		t.Fatalf("expected ErrBadConfig and 0 UID ops when MOVE/UIDPLUS unsupported, got err=%v ops=%v", err, opsNone)
	}
}

func containsPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func TestConnectorsHardening_JournalIntentPauseHITL(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "journal.db")
	var execCount atomic.Int32
	mgr, err := NewManager(ManagerDeps{
		DBFile:  dbFile,
		Secrets: fakeSecretBox{},
		HTTPDo: func(req *http.Request) (*http.Response, error) {
			execCount.Add(1)
			return &http.Response{
				StatusCode: 200,
				Body:       io.NopCloser(strings.NewReader(`{"id": 999}`)),
			}, nil
		},
		GuardLookup: func(_ context.Context, host string) ([]gatewaynet.LookupAddress, error) {
			return []gatewaynet.LookupAddress{{Address: "93.184.216.34", Family: 4}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.Stop() })

	_, err = mgr.Create(ConnectorCreateInput{
		ID:       "wh-c3",
		Provider: ProviderWebhook,
		Name:     "WH C3",
		Enabled:  true,
		Secret:   "sec",
		Settings: map[string]any{"outboundUrl": "https://api.example.com/hook"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate crash in the middle of mutating outbound action leaving 'intent' in journal
	idempKey := "bot:run-c3:n1:webhook.send"
	if err := mgr.Store.RecordExternalIntent(ExternalJournalRecord{
		IdempKey:    idempKey,
		ConnectorID: "wh-c3",
		Action:      "webhook.send",
		RunID:       "run-c3",
		NodeID:      "n1",
	}); err != nil {
		t.Fatal(err)
	}

	// Unapproved recovery attempt MUST pause for HITL instead of blind replay
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		BotID:        "b1",
		RunID:        "run-c3",
		NodeID:       "n1",
		ConnectionID: "wh-c3",
		Action:       "webhook.send",
		HITLApproved: false,
	})
	var pauseErr *bots.PauseForHITL
	if !errors.As(err, &pauseErr) || execCount.Load() != 0 {
		t.Fatalf("expected *bots.PauseForHITL and 0 HTTP calls on interrupted intent, got err=%v calls=%d", err, execCount.Load())
	}

	// Approved replay executes once and settles journal to 'done'
	_, err = mgr.ExecuteAction(context.Background(), bots.ConnectorRequest{
		BotID:        "b1",
		RunID:        "run-c3",
		NodeID:       "n1",
		ConnectionID: "wh-c3",
		Action:       "webhook.send",
		HITLApproved: true,
	})
	if err != nil || execCount.Load() != 1 {
		t.Fatalf("expected approved execution to run once, got err=%v calls=%d", err, execCount.Load())
	}
	rec, found, err := mgr.Store.GetExternalJournal(idempKey)
	if err != nil || !found || rec.Status != "done" {
		t.Fatalf("expected journal status 'done', got found=%v status=%q err=%v", found, rec.Status, err)
	}
}
