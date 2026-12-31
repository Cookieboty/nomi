package contract

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
)

type fakeRemoteProxy struct {
	mu       sync.Mutex
	peerID   string
	epoch    int64
	calls    []ClientFrame
	subEvs   map[string]bool
	response func(ClientFrame, func(ServerFrame))
}

func (f *fakeRemoteProxy) ActiveHost() (string, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peerID, f.epoch
}

func (f *fakeRemoteProxy) Forward(_ context.Context, _ string, _ int64, frame ClientFrame, reply func(ServerFrame)) {
	f.mu.Lock()
	f.calls = append(f.calls, frame)
	fn := f.response
	f.mu.Unlock()
	if fn != nil {
		fn(frame, reply)
	}
}

func (f *fakeRemoteProxy) OnSubscriptionChanged(event string, active bool) {
	f.mu.Lock()
	if f.subEvs == nil {
		f.subEvs = map[string]bool{}
	}
	f.subEvs[event] = active
	f.mu.Unlock()
}

func TestRemoteGuardFailClosedAndScope(t *testing.T) {
	r := NewRouter()
	r.Declare("ok.ctrl", "query", false)
	r.DeclareRemote("ok.ctrl", RemotePolicyHostRoutable, "control")
	r.Call("ok.ctrl", func(context.Context, Caller, json.RawMessage) (any, error) { return "ok", nil })

	r.Declare("ok.term", "query", false)
	r.DeclareRemote("ok.term", RemotePolicyHostRoutable, "terminal")
	r.Call("ok.term", func(context.Context, Caller, json.RawMessage) (any, error) { return "term", nil })

	r.Declare("local.only", "query", false)
	r.DeclareRemote("local.only", RemotePolicyLocalOnly, "")
	r.Call("local.only", func(context.Context, Caller, json.RawMessage) (any, error) { return "local", nil })

	r.Declare("denied.proc", "query", false)
	r.DeclareRemote("denied.proc", RemotePolicyRemoteDenied, "")
	r.Call("denied.proc", func(context.Context, Caller, json.RawMessage) (any, error) { return "bad", nil })

	var mu sync.Mutex
	var got []ServerFrame
	sess := r.NewSession(context.Background(), Caller{
		Surface:      "chat",
		ID:           1,
		Remote:       true,
		RemoteScopes: map[string]bool{"control": true},
	}, func(f ServerFrame) {
		mu.Lock()
		got = append(got, f)
		mu.Unlock()
	})

	sess.run(context.Background(), ClientFrame{T: "req", ID: "1", Kind: "call", Name: "ok.ctrl"})
	sess.run(context.Background(), ClientFrame{T: "req", ID: "2", Kind: "call", Name: "ok.term"})
	sess.run(context.Background(), ClientFrame{T: "req", ID: "3", Kind: "call", Name: "local.only"})
	sess.run(context.Background(), ClientFrame{T: "req", ID: "4", Kind: "call", Name: "denied.proc"})

	if len(got) != 4 {
		t.Fatalf("expected 4 frames, got %d", len(got))
	}
	if got[0].T != "res" || got[0].Output != "ok" {
		t.Fatalf("expected ok.ctrl res=ok, got %+v", got[0])
	}
	for i := 1; i < 4; i++ {
		if got[i].T != "err" || got[i].Error == nil || got[i].Error.Code != "FORBIDDEN" {
			t.Fatalf("expected frame %d FORBIDDEN, got %+v", i, got[i])
		}
	}
}

func TestHostMuxRoutingAndEventIsolation(t *testing.T) {
	r := NewRouter()
	r.SetLocalOnlyEventPrefixes([]string{"remotePeers.", "theme."})
	r.Declare("theme.get", "query", false)
	r.DeclareRemote("theme.get", RemotePolicyLocalOnly, "")
	r.Call("theme.get", func(context.Context, Caller, json.RawMessage) (any, error) { return "local-theme", nil })

	r.Declare("conversations.state", "query", false)
	r.DeclareRemote("conversations.state", RemotePolicyHostRoutable, "control")
	r.Call("conversations.state", func(context.Context, Caller, json.RawMessage) (any, error) { return "local-conv", nil })

	r.Declare("screen.snap", "query", false)
	r.DeclareRemote("screen.snap", RemotePolicyRemoteDenied, "")
	r.Call("screen.snap", func(context.Context, Caller, json.RawMessage) (any, error) { return "local-screen", nil })

	proxy := &fakeRemoteProxy{
		peerID: "peer-b",
		epoch:  2,
		response: func(f ClientFrame, reply func(ServerFrame)) {
			reply(ServerFrame{T: "res", ID: f.ID, Output: "remote-conv"})
		},
	}
	r.SetRemoteProxy(proxy)

	var frames []ServerFrame
	sess := r.NewSession(context.Background(), Caller{Surface: "chat", ID: 10}, func(f ServerFrame) {
		frames = append(frames, f)
	})
	sess.Handle([]byte(`{"t":"sub","event":"conversations.changed"}`))
	sess.Handle([]byte(`{"t":"sub","event":"theme.changed"}`))

	sess.run(context.Background(), ClientFrame{T: "req", ID: "a", Kind: "call", Name: "theme.get"})
	sess.run(context.Background(), ClientFrame{T: "req", ID: "b", Kind: "call", Name: "conversations.state"})
	sess.run(context.Background(), ClientFrame{T: "req", ID: "c", Kind: "call", Name: "screen.snap"})

	if frames[0].Output != "local-theme" {
		t.Fatalf("local-only must run locally, got %+v", frames[0])
	}
	if frames[1].Output != "remote-conv" {
		t.Fatalf("host-routable must forward to peer, got %+v", frames[1])
	}
	if frames[2].T != "err" || frames[2].Error.Code != "FORBIDDEN" {
		t.Fatalf("remote-denied must fail closed, got %+v", frames[2])
	}

	// Local routable event must NOT leak to chat window while viewing peer-b.
	if delivered := r.EmitTo("conversations.changed", "local-ev", "chat"); delivered {
		t.Fatalf("local routable event must be suppressed during remote mode")
	}
	// Local-only event MUST still deliver.
	if delivered := r.EmitTo("theme.changed", "dark", "chat"); !delivered {
		t.Fatalf("local-only event must still deliver during remote mode")
	}
	// Remote event with wrong epoch must be dropped.
	if r.EmitRemoteEvent("peer-b", 1, "conversations.changed", "stale") {
		t.Fatalf("stale remote epoch event must be dropped")
	}
	// Remote event with matching peer/epoch delivers.
	if !r.EmitRemoteEvent("peer-b", 2, "conversations.changed", "fresh") {
		t.Fatalf("matching remote event must deliver")
	}
	if frames[len(frames)-1].Data != "fresh" {
		t.Fatalf("expected last event fresh, got %+v", frames[len(frames)-1])
	}
}
