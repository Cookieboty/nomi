package remotepeers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/mobilecprelay"
)

func TestStaticLinkRelayHostMuxEndToEnd(t *testing.T) {
	security.UseMockKeyring()
	t.Cleanup(func() { security.SetKeyringBackend(nil) })

	relaySrv := mobilecprelay.New(mobilecprelay.Config{})
	hs := httptest.NewServer(relaySrv.Handler())
	t.Cleanup(hs.Close)
	relayURL := "ws" + strings.TrimPrefix(hs.URL, "http")

	// Remote host B router with local-only, host-routable (large >1 MiB), and denied procedures.
	bigPayload := strings.Repeat("Z", 1200*1024)
	hostRouter := contract.NewRouter()
	hostRouter.SetLocalOnlyEventPrefixes([]string{"theme.", "remotePeers."})
	hostRouter.Declare("conversations.state", "query", false)
	hostRouter.DeclareRemote("conversations.state", contract.RemotePolicyHostRoutable, "control")
	hostRouter.Call("conversations.state", func(context.Context, contract.Caller, json.RawMessage) (any, error) {
		return map[string]any{"from": "remote-b", "big": bigPayload}, nil
	})
	hostRouter.Declare("screen.snap", "query", false)
	hostRouter.DeclareRemote("screen.snap", contract.RemotePolicyRemoteDenied, "")
	hostRouter.Call("screen.snap", func(context.Context, contract.Caller, json.RawMessage) (any, error) {
		return "secret-screen", nil
	})

	hostDir := t.TempDir()
	hostCP := mobilecp.New(mobilecp.Options{
		UserData:       hostDir,
		SettingsFile:   filepath.Join(hostDir, "settings.json"),
		ContractRouter: hostRouter,
	})
	if err := hostCP.Start(); err != nil {
		t.Fatalf("hostCP.Start: %v", err)
	}
	t.Cleanup(hostCP.Stop)

	// Local desktop A generates static link, server B imports it.
	localRouter := contract.NewRouter()
	localRouter.SetLocalOnlyEventPrefixes([]string{"theme.", "remotePeers."})
	localRouter.Declare("conversations.state", "query", false)
	localRouter.DeclareRemote("conversations.state", contract.RemotePolicyHostRoutable, "control")
	localRouter.Call("conversations.state", func(context.Context, contract.Caller, json.RawMessage) (any, error) {
		return map[string]any{"from": "local-a"}, nil
	})
	localRouter.Declare("theme.get", "query", false)
	localRouter.DeclareRemote("theme.get", contract.RemotePolicyLocalOnly, "")
	localRouter.Call("theme.get", func(context.Context, contract.Caller, json.RawMessage) (any, error) {
		return "local-theme", nil
	})
	localRouter.Declare("screen.snap", "query", false)
	localRouter.DeclareRemote("screen.snap", contract.RemotePolicyRemoteDenied, "")
	localRouter.Call("screen.snap", func(context.Context, contract.Caller, json.RawMessage) (any, error) {
		return "local-screen", nil
	})

	localSvc := New(Options{
		UserData:      t.TempDir(),
		LocalHostname: "MacBook-A",
		Router:        localRouter,
	})
	t.Cleanup(localSvc.Stop)
	localRouter.SetRemoteProxy(localSvc)

	created, err := localSvc.CreateStaticLink("Server-B", []string{"control"}, relayURL, "")
	if err != nil {
		t.Fatalf("CreateStaticLink: %v", err)
	}
	if _, err := hostCP.ImportStaticLink(created.Link); err != nil {
		t.Fatalf("hostCP.ImportStaticLink: %v", err)
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		st := localSvc.State()
		if len(st.Peers) == 1 && st.Peers[0].Status == StatusOnline {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st := localSvc.State(); len(st.Peers) != 1 || st.Peers[0].Status != StatusOnline {
		t.Fatalf("expected peer online via relay, got %+v", st.Peers)
	}

	// Switch active host to Server-B.
	sw, err := localSvc.SetActiveHost(created.Peer.ID)
	if err != nil {
		t.Fatalf("SetActiveHost: %v", err)
	}

	got := make(chan contract.ServerFrame, 8)
	sess := localRouter.NewSession(context.Background(), contract.Caller{Surface: "chat", ID: 1}, func(f contract.ServerFrame) {
		got <- f
	})
	defer sess.Close()
	sess.Handle([]byte(`{"t":"sub","event":"conversations.changed"}`))
	time.Sleep(100 * time.Millisecond)

	// 1. local-only stays local.
	sess.Handle([]byte(`{"t":"req","id":"1","kind":"call","name":"theme.get"}`))
	f1 := <-got
	if f1.Output != "local-theme" {
		t.Fatalf("expected local-theme, got %+v", f1)
	}

	// 2. host-routable (>1 MiB payload) crosses relay via framechunk.v1.
	sess.Handle([]byte(`{"t":"req","id":"2","kind":"call","name":"conversations.state"}`))
	f2 := <-got
	if f2.T != "res" {
		t.Fatalf("expected res frame, got %+v", f2)
	}
	m, _ := f2.Output.(map[string]any)
	if m["from"] != "remote-b" || len(m["big"].(string)) != len(bigPayload) {
		t.Fatalf("unexpected remote payload: from=%v bigLen=%d", m["from"], len(m["big"].(string)))
	}

	// 3. remote-denied fails closed.
	sess.Handle([]byte(`{"t":"req","id":"3","kind":"call","name":"screen.snap"}`))
	f3 := <-got
	if f3.T != "err" || f3.Error == nil || f3.Error.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for screen.snap, got %+v", f3)
	}

	// 4. Remote event propagates; stale epoch event is dropped.
	hostRouter.Emit("conversations.changed", "from-b-ev")
	select {
	case ev := <-got:
		if ev.T != "event" || ev.Event != "conversations.changed" || ev.Data != "from-b-ev" {
			t.Fatalf("unexpected event frame: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for remote event")
	}
	if localRouter.EmitRemoteEvent(created.Peer.ID, sw.Epoch-1, "conversations.changed", "stale") {
		t.Fatalf("stale epoch event must be dropped")
	}

	// 5. Switch back to local restores local routing.
	if _, err := localSvc.SetActiveHost(contract.LocalHostID); err != nil {
		t.Fatalf("SetActiveHost(local): %v", err)
	}
	sess.Handle([]byte(`{"t":"req","id":"4","kind":"call","name":"conversations.state"}`))
	f4 := <-got
	m4, _ := f4.Output.(map[string]any)
	if m4["from"] != "local-a" {
		t.Fatalf("expected local-a after switching back, got %+v", f4)
	}
}

func TestPairViaSSHRejectsSelfPin(t *testing.T) {
	security.UseMockKeyring()
	t.Cleanup(func() { security.SetKeyringBackend(nil) })

	hostDir := t.TempDir()
	hostCP := mobilecp.New(mobilecp.Options{
		UserData:     hostDir,
		SettingsFile: filepath.Join(hostDir, "settings.json"),
	})
	if err := hostCP.RefreshCert(); err != nil {
		t.Fatalf("RefreshCert: %v", err)
	}
	selfPin := hostCP.TLSPin()
	if selfPin == "" {
		t.Fatalf("expected non-empty local TLS pin")
	}

	var capturedArgs []string
	var capturedStdin []byte
	svc := New(Options{
		UserData:      t.TempDir(),
		LocalHostname: "A",
		LocalRelay:    hostCP,
		SSHRunner: func(_ context.Context, args []string, stdin []byte) ([]byte, []byte, error) {
			capturedArgs = args
			capturedStdin = stdin
			out, _ := json.Marshal(mobilecp.SSHPairResponse{
				DeviceID:    "d-self",
				DeviceToken: "nomi-dev-" + strings.Repeat("a", 64),
				TLSPin:      selfPin,
			})
			return out, nil, nil
		},
	})
	_, err := svc.PairViaSSH(context.Background(), SSHPairInput{
		Host:      "self.local",
		SyncRelay: true,
	}, nil)
	if err == nil {
		t.Fatalf("expected self-pair rejection")
	}
	for _, a := range capturedArgs {
		if strings.Contains(a, "secret") || strings.Contains(a, "nomi-link") {
			t.Fatalf("secret leaked in SSH command args: %v", capturedArgs)
		}
	}
	hasSep := false
	for _, a := range capturedArgs {
		if a == "--" {
			hasSep = true
			break
		}
	}
	if !hasSep {
		t.Fatalf("expected '--' option terminator in SSH command args: %v", capturedArgs)
	}
	if !strings.Contains(string(capturedStdin), selfPin) {
		t.Fatalf("expected clientTlsPin sent over stdin JSON")
	}
}

func TestPairViaSSHRejectsOptionInjection(t *testing.T) {
	security.UseMockKeyring()
	t.Cleanup(func() { security.SetKeyringBackend(nil) })

	called := false
	svc := New(Options{
		UserData:      t.TempDir(),
		LocalHostname: "A",
		SSHRunner: func(_ context.Context, _ []string, _ []byte) ([]byte, []byte, error) {
			called = true
			return nil, nil, nil
		},
	})
	cases := []SSHPairInput{
		{Host: "-oProxyCommand=id"},
		{ConfigAlias: "-F/tmp/evil"},
		{Host: "example.com", User: "-oPermitLocalCommand=yes"},
		{Host: "example.com", KeyPath: "-oProxyCommand=id"},
		{Host: "host with space"},
		{Host: "example.com", Port: 70000},
	}
	for _, tc := range cases {
		_, err := svc.PairViaSSH(context.Background(), tc, nil)
		ce, ok := err.(*contract.Error)
		if !ok || ce.Code != "BAD_INPUT" {
			t.Fatalf("PairViaSSH(%+v): got err=%v, want BAD_INPUT", tc, err)
		}
	}
	if called {
		t.Fatalf("SSHRunner must not be invoked on invalid SSH input")
	}
}
