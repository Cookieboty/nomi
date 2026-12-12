package drivers

import (
	"sync"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestAppServerV2PermissionsRequestApprovalAndNotifications(t *testing.T) {
	child := newFakeChild()
	child.setOnLine(func(msg *util.Obj) {
		reply := func(result any) { child.send(O("jsonrpc", "2.0", "id", msg.Get("id"), "result", result)) }
		switch msg.Get("method") {
		case "initialize":
			reply(O("userAgent", "codex/0.175.0"))
		case "thread/start":
			reply(O("thread", O("id", "th-v2")))
		case "turn/start":
			reply(O("turn", O("id", "turn-v2")))
		}
	})
	d := NewAppServerDriver(AppServerDriverOptions{
		Child: child,
		NewID: func() string { return "id1" },
	})
	var mu sync.Mutex
	var events []*util.Obj
	var permID string
	d.On(func(e SessionEvent) {
		if e == nil {
			return
		}
		if e.Get("kind") == "permission" {
			mu.Lock()
			permID, _ = e.Get("id").(string)
			mu.Unlock()
		}
		if e.Get("kind") == "harness" {
			mu.Lock()
			events = append(events, util.AsObj(e.Get("event")))
			mu.Unlock()
		}
	})

	if _, err := d.Start(clisdk.StartOptions{Cwd: "/w"}).Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnsureThread("/w").Wait(); err != nil {
		t.Fatal(err)
	}

	turnFut := d.Send(TurnInput{Text: "upgrade"})

	// 1. Server sends v2 notifications during active turn
	note := func(method string, params any) {
		child.send(O("jsonrpc", "2.0", "method", method, "params", params))
	}
	note("turn/started", O("threadId", "th-v2", "turn", O("id", "turn-v2")))
	note("item/autoApprovalReview/started", O("threadId", "th-v2", "turnId", "turn-v2", "reviewId", "r1"))
	note("item/autoApprovalReview/completed", O("threadId", "th-v2", "turnId", "turn-v2", "reviewId", "r1"))
	note("turn/plan/updated", O("threadId", "th-v2", "turnId", "turn-v2", "plan", []any{
		O("step", "inspect schema", "status", "inProgress"),
		O("step", "write tests", "status", "pending"),
	}))
	note("model/rerouted", O("threadId", "th-v2", "turnId", "turn-v2", "fromModel", "gpt-6.2-sol", "toModel", "gpt-6.3-astra", "reason", "capacity"))

	// 2. Server sends item/permissions/requestApproval ServerRequest
	reqPerms := O("network", O("enabled", true))
	child.send(O("jsonrpc", "2.0", "id", 77.0, "method", "item/permissions/requestApproval", "params", O(
		"threadId", "th-v2",
		"turnId", "turn-v2",
		"itemId", "it-1",
		"cwd", "/w",
		"startedAtMs", 1000.0,
		"reason", "Fetch package metadata",
		"permissions", reqPerms,
	)))

	mu.Lock()
	pid := permID
	mu.Unlock()
	if pid == "" {
		t.Fatal("expected permission request emitted for item/permissions/requestApproval")
	}
	if !d.RespondPermission(pid, O("decision", "allow")) {
		t.Fatal("RespondPermission returned false")
	}

	// Complete the turn cleanly
	note("item/agentMessage/delta", O("threadId", "th-v2", "turnId", "turn-v2", "itemId", "m1", "delta", "done"))
	note("turn/completed", O("threadId", "th-v2", "turn", O("id", "turn-v2", "status", "completed")))
	if _, err := turnFut.Wait(); err != nil {
		t.Fatal(err)
	}

	// Verify permission approval JSON-RPC response payload
	var foundPermResp *util.Obj
	for _, msg := range child.messages() {
		if msg.Get("method") != nil {
			continue
		}
		switch id := msg.Get("id").(type) {
		case float64:
			if id == 77 {
				foundPermResp = msg
			}
		case int:
			if id == 77 {
				foundPermResp = msg
			}
		case int64:
			if id == 77 {
				foundPermResp = msg
			}
		}
		if foundPermResp != nil {
			break
		}
	}
	if foundPermResp == nil {
		t.Fatalf("missing response to request id 77: %v", child.snapshotWritten())
	}
	resObj := util.AsObj(foundPermResp.Get("result"))
	if resObj == nil || resObj.Get("scope") != "turn" || util.AsObj(resObj.Get("permissions")).Get("network") == nil {
		t.Fatalf("unexpected permissions approval response: %s", util.Stringify(foundPermResp))
	}

	// Verify all v2 notification mappings
	mu.Lock()
	defer mu.Unlock()
	var hasAutoStart, hasAutoDone, hasPlan, hasNotice bool
	for _, ev := range events {
		switch ev.Get("type") {
		case "status":
			if ev.Get("kind") == "working" && ev.Get("label") == "auto-review" {
				hasAutoStart = true
			}
			if ev.Get("kind") == "clear" {
				hasAutoDone = true
			}
		case "plan":
			entries, _ := ev.Get("entries").([]any)
			if len(entries) == 2 && util.AsObj(entries[0]).Get("status") == "in_progress" {
				hasPlan = true
			}
		case "notice":
			if ev.Get("tag") == "model-rerouted" {
				hasNotice = true
			}
		}
	}
	if !hasAutoStart || !hasAutoDone || !hasPlan || !hasNotice {
		t.Fatalf("missing v2 notifications: autoStart=%v autoDone=%v plan=%v notice=%v events=%s",
			hasAutoStart, hasAutoDone, hasPlan, hasNotice, util.Stringify(events))
	}
}

func TestCodexApprovalSummaryAndExecItemV2Types(t *testing.T) {
	sum := CodexApprovalSummary("item/permissions/requestApproval", O(
		"permissions", O("fileSystem", O("write", []any{"/tmp"}), "network", O("enabled", true)),
	))
	if sum != "permissions: fileSystem, network" {
		t.Fatalf("unexpected permissions summary: %q", sum)
	}

	if got := CodexExecItem(O("type", "enteredReviewMode", "id", "rv1", "review", "PR review")); got == nil || got.Get("type") != "review_mode" || got.Get("action") != "enter" {
		t.Fatalf("unexpected enteredReviewMode mapping: %v", got)
	}
	if got := CodexExecItem(O("type", "subAgentActivity", "id", "sa1", "agentThreadId", "sub-9", "agentPath", "/root/scout", "kind", "started")); got == nil || got.Get("type") != "sub_agent_activity" || got.Get("agent_thread_id") != "sub-9" {
		t.Fatalf("unexpected subAgentActivity mapping: %v", got)
	}
	if got := CodexExecItem(O("type", "sleep", "id", "sl1", "durationMs", 1500.0)); got == nil || got.Get("type") != "sleep" || got.Get("duration_ms") != 1500.0 {
		t.Fatalf("unexpected sleep mapping: %v", got)
	}
	if got := CodexExecItem(O("type", "imageView", "id", "iv1", "path", "/tmp/a.png")); got == nil || got.Get("type") != "image_view" || got.Get("path") != "/tmp/a.png" {
		t.Fatalf("unexpected imageView mapping: %v", got)
	}
}
