package computer

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestSessionBrokerAXPerAppConcurrencyAndSameAppExclusion(t *testing.T) {
	b := NewSessionBroker(nil)

	botA := LeaseOwner{ID: "bot:run:rA", RunID: "rA", Actor: "Bot A", Priority: PriorityBot}
	botB := LeaseOwner{ID: "bot:run:rB", RunID: "rB", Actor: "Bot B", Priority: PriorityBot}
	fg := LeaseOwner{ID: "chat:c1", Actor: "Nomi", Priority: PriorityForeground}

	// Two bots on different apps acquire AX leases concurrently.
	ctxA, relA, err := b.AcquireAX(context.Background(), botA, "Notes")
	if err != nil {
		t.Fatalf("botA Notes: %v", err)
	}
	_, relB, err := b.AcquireAX(context.Background(), botB, "Mail")
	if err != nil {
		t.Fatalf("botB Mail: %v", err)
	}

	// Re-entrant acquisition for same owner succeeds without deadlock.
	_, relA2, err := b.AcquireAX(context.Background(), botA, "Notes")
	if err != nil {
		t.Fatalf("botA re-entrant Notes: %v", err)
	}
	relA2()

	// Same app from another bot waits until released.
	acquired := make(chan struct{})
	go func() {
		_, r, e := b.AcquireAX(context.Background(), botB, "Notes")
		if e == nil {
			close(acquired)
			r()
		}
	}()
	select {
	case <-acquired:
		t.Fatal("botB should not acquire Notes while botA holds it")
	case <-time.After(40 * time.Millisecond):
	}

	// Foreground user chat preempts botA immediately.
	_, relFG, err := b.AcquireAX(context.Background(), fg, "Notes")
	if err != nil {
		t.Fatalf("fg preempt Notes: %v", err)
	}
	if ctxA.Err() == nil {
		t.Fatal("expected botA lease context canceled on foreground preemption")
	}
	relFG()
	relA()
	relB()

	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("botB should acquire Notes once released")
	}

	// Global pointer lease excludes AX leases from another owner.
	_, relPtr, err := b.AcquirePointer(context.Background(), botA)
	if err != nil {
		t.Fatalf("botA pointer: %v", err)
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, _, err := b.AcquireAX(waitCtx, botB, "Calendar"); err == nil {
		t.Fatal("botB AX should block while botA holds global pointer lease")
	}
	// StopAllBots cancels botA pointer lease and blocks subsequent acquisitions.
	stopped := b.StopAllBots()
	if len(stopped) == 0 || !b.IsRunStopped("rA") {
		t.Fatalf("expected rA stopped, got %v", stopped)
	}
	relPtr()
	if _, _, err := b.AcquireAX(context.Background(), botA, "Notes"); CodeOf(err) != "stopped" {
		t.Fatalf("expected stopped error after StopAllBots, got %v", err)
	}
}

func TestPixelObservationBindingAndStaleDetection(t *testing.T) {
	var mu sync.Mutex
	curBounds := Bounds{X: 100, Y: 50, Width: 300, Height: 200}
	curWinID := "w1"
	curBundle := "com.example.paint"
	curTime := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	execFn := func(_ context.Context, _ string, args []string, _ string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		var data any
		switch args[0] {
		case "list-apps":
			data = map[string]any{
				"apps": []any{
					map[string]any{"name": "Paint", "bundle_id": curBundle, "pid": 42, "presentation": "regular"},
				},
			}
		case "list-windows":
			data = []any{
				map[string]any{"id": curWinID, "app_name": "Paint", "bounds": map[string]any{"x": curBounds.X, "y": curBounds.Y, "width": curBounds.Width, "height": curBounds.Height}, "is_focused": true},
			}
		default:
			data = map[string]any{}
		}
		b, _ := json.Marshal(map[string]any{"version": "2.6", "ok": true, "command": args[0], "data": data})
		return b, nil
	}

	svc := New(Options{
		Resolve: func() string { return "/bin/agent-desktop" },
		Exec:    execFn,
		Now:     func() time.Time { return curTime },
	})

	obs := svc.RecordObservation(context.Background(), "Paint")
	if obs.ID == "" || obs.BundleID != "com.example.paint" {
		t.Fatalf("unexpected observation: %+v", obs)
	}
	if err := svc.VerifyObservation(context.Background(), obs.ID, 150, 100); err != nil {
		t.Fatalf("valid observation rejected: %v", err)
	}
	if err := svc.VerifyObservation(context.Background(), "obs_missing", 150, 100); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION for unknown id, got %v", err)
	}
	if err := svc.VerifyObservation(context.Background(), obs.ID, 500, 500); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION for out-of-bounds click, got %v", err)
	}

	// Moving window beyond tolerance invalidates observation.
	mu.Lock()
	curBounds.X = 200
	mu.Unlock()
	if err := svc.VerifyObservation(context.Background(), obs.ID, 220, 100); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION for moved window, got %v", err)
	}

	// Restore bounds, advance clock past TTL -> expired.
	mu.Lock()
	curBounds.X = 100
	mu.Unlock()
	curTime = curTime.Add(ObservationTTL + time.Second)
	if err := svc.VerifyObservation(context.Background(), obs.ID, 150, 100); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION for expired observation, got %v", err)
	}

	// Bundle ID swap invalidates fresh observation.
	curTime = curTime.Add(time.Second)
	obs2 := svc.RecordObservation(context.Background(), "Paint")
	mu.Lock()
	curBundle = "com.evil.impostor"
	svc.apps = appsCache{}
	mu.Unlock()
	if err := svc.VerifyObservation(context.Background(), obs2.ID, 150, 100); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION for swapped bundle, got %v", err)
	}
}

type fakeIsoProvider struct {
	supported bool
	list      []SandboxInfo
	execCalls []string
}

func (f *fakeIsoProvider) Kind() string { return "linux-xvfb" }
func (f *fakeIsoProvider) Capabilities(context.Context) IsolationCapabilities {
	return IsolationCapabilities{Supported: f.supported, Headless: f.supported, SupportsPointer: f.supported}
}
func (f *fakeIsoProvider) List(context.Context) ([]SandboxInfo, error) { return f.list, nil }
func (f *fakeIsoProvider) Start(context.Context, string) error         { return nil }
func (f *fakeIsoProvider) Stop(context.Context, string) error          { return nil }
func (f *fakeIsoProvider) Exec(_ context.Context, name, _ string, _ time.Duration, args ...string) (json.RawMessage, error) {
	f.execCalls = append(f.execCalls, name+":"+args[0])
	return json.RawMessage(`{"apps":[]}`), nil
}

func TestDesktopIsolationProviderAdmission(t *testing.T) {
	noneSvc := New(Options{Resolve: func() string { return "/bin/agent-desktop" }, Isolation: noneIsolationProvider{}})
	if noneSvc.IsolationCapabilities(context.Background()).Supported {
		t.Fatal("noneIsolationProvider must report Supported=false")
	}
	if _, ok := noneSvc.ResolveReadySandbox(context.Background(), "sb1"); ok {
		t.Fatal("noneIsolationProvider must not resolve a ready sandbox")
	}

	fake := &fakeIsoProvider{
		supported: true,
		list:      []SandboxInfo{{Name: "sb-dev", State: "running"}},
	}
	svc := New(Options{Resolve: func() string { return "/bin/agent-desktop" }, Isolation: fake})
	sb, ok := svc.ResolveReadySandbox(context.Background(), "")
	if !ok || sb != "sb-dev" {
		t.Fatalf("expected sb-dev ready, got %q ok=%v", sb, ok)
	}
	ctx := WithSandboxOverride(context.Background(), sb)
	if _, err := svc.ListApps(ctx); err != nil {
		t.Fatalf("ListApps in sandbox failed: %v", err)
	}
	if len(fake.execCalls) != 1 || fake.execCalls[0] != "sb-dev:list-apps" {
		t.Fatalf("expected custom isolation Exec routing, got %v", fake.execCalls)
	}
}

func TestSessionBrokerStopAllBotsWakesQueuedBot(t *testing.T) {
	b := NewSessionBroker(nil)
	fg := LeaseOwner{ID: "chat:fg", Actor: "User", Priority: PriorityForeground}
	bot := LeaseOwner{ID: "bot:run:rWait", RunID: "rWait", Actor: "Bot · Waiter", Priority: PriorityBot}

	_, relFG, err := b.AcquireAX(context.Background(), fg, "com.apple.Notes")
	if err != nil {
		t.Fatalf("fg acquire: %v", err)
	}
	defer relFG()

	errCh := make(chan error, 1)
	go func() {
		_, rel, e := b.AcquireAX(context.Background(), bot, "com.apple.Notes")
		if e == nil {
			rel()
		}
		errCh <- e
	}()

	// Wait until bot is queued in broker.botRuns.
	deadline := time.Now().Add(time.Second)
	for {
		b.mu.Lock()
		_, tracked := b.botRuns["rWait"]
		b.mu.Unlock()
		if tracked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("queued bot run was not tracked in broker.botRuns")
		}
		time.Sleep(5 * time.Millisecond)
	}

	stopped := b.StopAllBots()
	if !b.IsRunStopped("rWait") {
		t.Fatalf("expected rWait marked stopped, got %v", stopped)
	}
	select {
	case gotErr := <-errCh:
		if CodeOf(gotErr) != "stopped" {
			t.Fatalf("expected queued bot to wake with stopped error, got %v", gotErr)
		}
	case <-time.After(time.Second):
		t.Fatal("queued bot did not wake up promptly after StopAllBots")
	}
}

func TestFullScreenObservationDetectsSecondaryWindowShiftAndPopup(t *testing.T) {
	var mu sync.Mutex
	wins := []map[string]any{
		{
			"id": "w-main", "app_name": "Editor", "bundle_id": "com.example.editor",
			"bounds": map[string]any{"x": 0, "y": 0, "width": 500, "height": 500}, "is_focused": true,
		},
		{
			"id": "w-side", "app_name": "Notes", "bundle_id": "com.apple.Notes",
			"bounds": map[string]any{"x": 600, "y": 100, "width": 300, "height": 300}, "is_focused": false,
		},
	}
	execFn := func(_ context.Context, _ string, args []string, _ string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		var data any = map[string]any{}
		if args[0] == "list-windows" {
			data = wins
		}
		b, _ := json.Marshal(map[string]any{"version": "2.6", "ok": true, "command": args[0], "data": data})
		return b, nil
	}
	svc := New(Options{Resolve: func() string { return "/bin/agent-desktop" }, Exec: execFn})

	obs := svc.RecordObservation(context.Background(), "")
	if !obs.FullScreen || len(obs.Windows) != 2 {
		t.Fatalf("expected full-screen observation with 2 windows, got %+v", obs)
	}
	if err := svc.VerifyObservation(context.Background(), obs.ID, 650, 150); err != nil {
		t.Fatalf("expected valid full-screen click on secondary window, got %v", err)
	}
	if err := svc.VerifyObservation(context.Background(), obs.ID, 550, 550); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("click outside every observed window must be rejected, got %v", err)
	}

	// Shift unfocused secondary window while focused primary window stays unchanged.
	mu.Lock()
	wins[1]["bounds"] = map[string]any{"x": 640, "y": 100, "width": 300, "height": 300}
	mu.Unlock()
	if err := svc.VerifyObservation(context.Background(), obs.ID, 650, 150); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION when secondary window shifted, got %v", err)
	}

	// Restore secondary window, then add an unexpected popup covering (650, 150).
	mu.Lock()
	wins[1]["bounds"] = map[string]any{"x": 600, "y": 100, "width": 300, "height": 300}
	wins = append(wins, map[string]any{
		"id": "w-popup", "app_name": "Alert", "bundle_id": "com.example.alert",
		"bounds": map[string]any{"x": 620, "y": 120, "width": 120, "height": 80}, "is_focused": false,
	})
	mu.Unlock()
	if err := svc.VerifyObservation(context.Background(), obs.ID, 650, 150); CodeOf(err) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION when popup appeared over click point, got %v", err)
	}
}
