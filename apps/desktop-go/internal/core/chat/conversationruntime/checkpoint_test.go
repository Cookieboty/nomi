package conversationruntime

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type checkpointSink struct {
	last  Checkpoint
	fail  error
	calls int
}

func (s *checkpointSink) Commit(c Checkpoint) error {
	s.calls++
	if s.fail != nil {
		return s.fail
	}
	b, _ := json.Marshal(c)
	return json.Unmarshal(b, &s.last)
}

func TestCheckpointCannotRetroactivelyAttachAfterDispatch(t *testing.T) {
	f := newFakeRuntime("fake")
	c := testSession(t, f, nil)
	sendFake(t, c, "x")
	sink := &checkpointSink{}
	if err := c.AttachCommitter(sink); !errors.Is(err, ErrBusy) || sink.calls != 0 {
		t.Fatal("running turn retroactively claimed durable admission")
	}
}

func TestCheckpointFaultRollsBackAndFreezesAllMutationPaths(t *testing.T) {
	f := newFakeRuntime("fake")
	c := testSession(t, f, nil)
	sink := &checkpointSink{}
	expectErrIs(t, c.AttachCommitter(sink), nil)
	expectErrIs(t, c.Enqueue(Request{MessageID: "queued", TurnID: "qt", Text: "later"}), nil)
	before := c.Checkpoint()
	sink.fail = errors.New("disk full")
	expectErrIs(t, c.DropQueued("queued"), sink.fail)
	afterFailure := c.Checkpoint()
	if !reflect.DeepEqual(before.Queue, afterFailure.Queue) {
		t.Fatal("failed drop leaked in memory")
	}
	if err := c.Enqueue(Request{MessageID: "new", TurnID: "nt", Text: "never"}); err == nil {
		t.Fatal("faulted actor enqueued more work")
	}
	if err := c.DropQueued("queued"); err == nil {
		t.Fatal("faulted actor changed queue")
	}
	_, _ = c.Cancel(context.Background())
	if !reflect.DeepEqual(afterFailure, c.Checkpoint()) {
		t.Fatal("halted actor mutated after persistence failure")
	}
}

func TestCheckpointRejectsMalformedRestoreWithoutDroppingHistory(t *testing.T) {
	f := newFakeRuntime("fake")
	c := testSession(t, f, []Entry{{ID: "old", Role: "user", Text: "original"}})
	sendFake(t, c, "x")
	f.call(t, 0).complete(t, "answer", Activity{Known: true})
	original := c.Checkpoint()
	mutations := map[string]func(*Checkpoint){
		"version":  func(c *Checkpoint) { c.Version++ },
		"order":    func(c *Checkpoint) { c.History[0].Order = 9 },
		"revision": func(c *Checkpoint) { c.History[0].Revision = 2 },
		"raw-null": func(c *Checkpoint) { c.History[0].Raw = []byte("null") },
		"coverage": func(c *Checkpoint) {
			c.Bindings[0].Coverage.Delivered["old"] = RevisionDigest{Rev: 2, Digest: "forged"}
		},
		"partial-overlap": func(c *Checkpoint) {
			c.Bindings[0].Coverage.Partial["old"] = PartialCoverage{Rev: 1, Digest: TextDigest("original"), Ranges: []ByteRange{{0, 1}}}
		},
		"preferred":            func(c *Checkpoint) { c.Preferred = map[string]string{"wrong": c.Bindings[0].ID} },
		"generation":           func(c *Checkpoint) { c.Active.Token.Generation = c.Generation + 1 },
		"plan-size":            func(c *Checkpoint) { c.Active.Plan.PayloadBytes++ },
		"delivered-no-receipt": func(c *Checkpoint) { c.Receipts = nil },
		"receipt":              func(c *Checkpoint) { c.Receipts["bad"] = "invalid" },
		"permission":           func(c *Checkpoint) { c.Selected.Capabilities.PermissionModes = []string{"unknown-autoapprove"} },
		"queue-duplicate":      func(c *Checkpoint) { r := Request{MessageID: "q", TurnID: "t", Text: "q"}; c.Queue = []Request{r, r} },
		"switch-phase": func(c *Checkpoint) {
			c.PendingSwitch = &SwitchState{Phase: "silently-done", From: c.Selected, To: c.Selected}
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			b, _ := json.Marshal(original)
			var bad Checkpoint
			_ = json.Unmarshal(b, &bad)
			mutate(&bad)
			if _, err := RestoreCheckpoint(bad); err == nil {
				t.Fatal("corrupt checkpoint accepted")
			}
			if !reflect.DeepEqual(c.Checkpoint(), original) {
				t.Fatal("rejected restore mutated original session")
			}
		})
	}
}

func TestCheckpointRoundtripCopiesRawCapabilitiesRangesAndPendingSwitch(t *testing.T) {
	f := newFakeRuntime("fake")
	c := testSession(t, f, []Entry{{ID: "old", Role: "user", Text: "old", Raw: []byte(`{"custom":true}`)}})
	cp := c.Checkpoint()
	cp.PendingSwitch = &SwitchState{Phase: "preparing-target", From: cp.Selected, To: cp.Selected}
	restored, err := RestoreCheckpoint(cp)
	expectErrIs(t, err, nil)
	cp.History[0].Raw[0] = '!'
	cp.PendingSwitch.To.Capabilities.PermissionModes[0] = "unsafe"
	cp.Selected.Capabilities.Degraded[0] = "changed"
	got := restored.Checkpoint()
	if got.History[0].Raw[0] == '!' || got.PendingSwitch.To.Capabilities.PermissionModes[0] == "unsafe" || got.Selected.Capabilities.Degraded[0] == "changed" {
		t.Fatal("restore retained caller pointers")
	}
	got.PendingSwitch.From.Capabilities.PermissionModes[0] = "view-mutation"
	if restored.Checkpoint().PendingSwitch.From.Capabilities.PermissionModes[0] == "view-mutation" {
		t.Fatal("snapshot shared switch slices")
	}
}

func TestLegacyCheckpointInheritsStreamRequestBudgetOnReattach(t *testing.T) {
	f := newFakeRuntime("fake")
	f.caps.Budget = DefaultHandoffBudget
	c := testSession(t, f, nil)
	cp := c.Checkpoint()
	if cp.Selected.Capabilities.RequestBudget != 0 {
		t.Fatalf("expected legacy zero RequestBudget in seed, got %d", cp.Selected.Capabilities.RequestBudget)
	}
	restored, err := RestoreCheckpoint(cp)
	expectErrIs(t, err, nil)

	upgraded := newFakeRuntime("fake")
	upgraded.caps.Budget = DefaultHandoffBudget
	upgraded.caps.RequestBudget = DefaultStreamRequestBudget
	expectErrIs(t, restored.Reattach(sessionTarget(upgraded, "claude")), nil)

	largePrompt := strings.Repeat("a", 123486)
	_, err = restored.StartAt(context.Background(), Request{MessageID: "m_big", TurnID: "t_big", Text: largePrompt}, restored.State().Generation)
	if err != nil {
		t.Fatalf("upgraded runtime after Reattach should accept 123KB prompt, got %v", err)
	}
}

func TestLegacyCheckpointInheritsSteerCapabilityOnReattach(t *testing.T) {
	f := newFakeRuntime("fake")
	f.caps.Steer = false
	c := testSession(t, f, nil)
	restored, err := RestoreCheckpoint(c.Checkpoint())
	expectErrIs(t, err, nil)
	if restored.State().Capabilities.Steer {
		t.Fatal("expected seed checkpoint Steer=false")
	}

	upgraded := newFakeRuntime("fake")
	upgraded.caps.Steer = true
	expectErrIs(t, restored.Reattach(sessionTarget(upgraded, "claude")), nil)
	if !restored.State().Capabilities.Steer {
		t.Fatal("expected Reattach with steerable runtime to refresh Capabilities.Steer=true")
	}
}

func TestRestoreCheckpointDeepCloneIsolatesAllSlicesMapsAndClearsPlanSeal(t *testing.T) {
	f := newFakeRuntime("fake")
	f.caps.Attachments = true
	f.caps.Bridges = &CapabilityBridges{
		Computer: BridgeState{Status: "native"}, MCP: BridgeState{Status: "native"},
		Persona: BridgeState{Status: "native"}, Memory: BridgeState{Status: "native"},
		Knowledge: BridgeState{Status: "native"}, Skills: BridgeState{Status: "native"},
		Attachments: BridgeState{Status: "bridged"},
	}
	c := testSession(t, f, []Entry{{
		ID:     "old",
		Role:   "user",
		Text:   "original",
		Images: []string{"img-1"},
		Trace:  []TraceEntry{{ID: "tr1", Kind: "tool", Tool: "Bash", Output: "ok", At: 1}},
	}})
	sendFake(t, c, "first")
	f.call(t, 0).complete(t, "answer", Activity{Known: true})

	// 再篡改一条未交付消息使得下一轮 delta Plan.Selections 非空，从而覆盖 Plan.Selections 深拷贝隔离验证
	expectErrIs(t, c.Edit("old", "edited original"), nil)

	// Hold second turn so Active holds live Request / Plan / ApprovalDetails, plus a Queued request
	tok, err := c.StartAt(context.Background(), Request{MessageID: "m-act", TurnID: "t-act", Text: "act", Images: []string{"act-img"}}, c.State().Generation)
	if err != nil {
		t.Fatal(err)
	}
	call := f.call(t, 1)
	expectErrIs(t, call.deliver(), nil)
	ev := call.event(EventApproval)
	ev.ApprovalID = "ap-1"
	ev.ApprovalInfo = &ApprovalInfo{
		ID:      "ap-1",
		Tool:    "Bash",
		Options: []ApprovalOption{{ID: "allow", Name: "Allow"}},
	}
	expectErrIs(t, call.emit(ev), nil)
	expectErrIs(t, c.Enqueue(Request{MessageID: "q1", TurnID: "qt1", Text: "queued", Images: []string{"q-img"}}), nil)
	_ = tok

	cp := c.Checkpoint()
	if cp.Active == nil || cp.Active.Plan.seal == "" || len(cp.Active.ApprovalDetails) == 0 || len(cp.Active.Plan.Selections) == 0 {
		t.Fatalf("expected active turn with sealed plan, selections, and approval details: %+v", cp.Active)
	}

	restored, err := restoreCheckpoint(cp, false)
	expectErrIs(t, err, nil)

	// 恶意原地篡改传入 Checkpoint 的切片和 map
	cp.History[0].Images[0] = "mutated-img"
	cp.History[0].Trace[0].Output = "mutated-output"
	cp.Queue[0].Images[0] = "mutated-q"
	cp.Active.Request.Images[0] = "mutated-act"
	cp.Active.Approvals[0] = "mutated-ap"
	cp.Active.ApprovalDetails[0].Options[0].Name = "Mutated"
	cp.Active.Plan.Selections[0].Ranges[0].End = 99
	if len(cp.Bindings) > 0 && len(cp.Bindings[0].Coverage.Delivered) > 0 {
		cp.Bindings[0].Coverage.Delivered["extra"] = RevisionDigest{Rev: 1, Digest: "bad"}
	}

	got := restored.Checkpoint()
	if got.History[0].Images[0] != "img-1" || got.History[0].Trace[0].Output != "ok" {
		t.Fatalf("History slices aliased caller: %+v", got.History[0])
	}
	if got.Queue[0].Images[0] != "q-img" || got.Active.Request.Images[0] != "act-img" {
		t.Fatalf("Queue or Active.Request slices aliased caller")
	}
	if got.Active.Approvals[0] != "ap-1" || got.Active.ApprovalDetails[0].Options[0].Name != "Allow" {
		t.Fatalf("Approval slices aliased caller: %+v", got.Active.ApprovalDetails)
	}
	if len(got.Active.Plan.Selections) == 0 || got.Active.Plan.Selections[0].Ranges[0].End == 99 || got.Active.Plan.seal != "" || got.Active.Plan.Lineage != nil {
		t.Fatalf("Plan not isolated or seal/Lineage leaked: %+v", got.Active.Plan)
	}
	if len(got.Bindings) > 0 {
		if _, ok := got.Bindings[0].Coverage.Delivered["extra"]; ok {
			t.Fatalf("Binding delivered map aliased caller")
		}
	}
}

func TestLegacyCheckpointWithoutAttachmentsBridgeValidatesSafely(t *testing.T) {
	f := newFakeRuntime("fake")
	f.caps.Attachments = false
	f.caps.Bridges = &CapabilityBridges{
		Computer: BridgeState{Status: "native"}, MCP: BridgeState{Status: "native"},
		Persona: BridgeState{Status: "native"}, Memory: BridgeState{Status: "native"},
		Knowledge: BridgeState{Status: "native"}, Skills: BridgeState{Status: "native"},
		Attachments: BridgeState{Status: "unsupported"},
	}
	c := testSession(t, f, nil)
	cp := c.Checkpoint()
	// 模拟历史落盘 JSON 中尚未包含 Bridges.Attachments（零值 Status == ""）
	cp.Selected.Capabilities.Bridges.Attachments = BridgeState{}
	if err := ValidateCheckpoint(cp); err != nil {
		t.Fatalf("legacy checkpoint without Attachments bridge should validate, got %v", err)
	}

	cp.Selected.Capabilities.Attachments = true
	if err := ValidateCheckpoint(cp); err == nil {
		t.Fatal("checkpoint claiming Attachments=true without wired Attachments bridge must still fail")
	}

	cp.Selected.Capabilities.Attachments = false
	cp.Selected.Capabilities.Bridges.Attachments.Status = "invalid"
	if err := ValidateCheckpoint(cp); err == nil {
		t.Fatal("invalid non-empty Attachments bridge status must fail")
	}
}

func TestLegacyCheckpointInheritsAttachmentsOnReattach(t *testing.T) {
	f := newFakeRuntime("fake")
	f.caps.Attachments = false
	f.caps.Bridges = &CapabilityBridges{
		Computer: BridgeState{Status: "native"}, MCP: BridgeState{Status: "native"},
		Persona: BridgeState{Status: "native"}, Memory: BridgeState{Status: "native"},
		Knowledge: BridgeState{Status: "native"}, Skills: BridgeState{Status: "native"},
		Attachments: BridgeState{Status: "unsupported"},
	}
	c := testSession(t, f, nil)
	restored, err := RestoreCheckpoint(c.Checkpoint())
	expectErrIs(t, err, nil)
	if restored.State().Capabilities.Attachments {
		t.Fatal("expected seed checkpoint Attachments=false")
	}

	upgraded := newFakeRuntime("fake")
	upgraded.caps.Attachments = true
	upgraded.caps.Bridges = &CapabilityBridges{
		Computer: BridgeState{Status: "native"}, MCP: BridgeState{Status: "native"},
		Persona: BridgeState{Status: "native"}, Memory: BridgeState{Status: "native"},
		Knowledge: BridgeState{Status: "native"}, Skills: BridgeState{Status: "native"},
		Attachments: BridgeState{Status: "bridged", Detail: "codex localImage"},
	}
	expectErrIs(t, restored.Reattach(sessionTarget(upgraded, "claude")), nil)
	st := restored.State()
	if !st.Capabilities.Attachments || st.Capabilities.Bridges == nil || st.Capabilities.Bridges.Attachments.Status != "bridged" {
		t.Fatalf("expected Reattach to upgrade Attachments capability, got %+v", st.Capabilities)
	}
	if _, err := restored.StartAt(context.Background(), Request{
		MessageID: "m_img",
		TurnID:    "t_img",
		Text:      "see image",
		Images:    []string{"data:image/png;base64,iVBORw0KGgo="},
	}, st.Generation); err != nil {
		t.Fatalf("upgraded session after Reattach should accept images, got %v", err)
	}
}
