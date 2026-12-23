package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func ptr(s string) *string { return &s }

// 「自动」默认原样下发：用户选了什么模型、换了哪个供应商，都不该被我们按名字猜着改档。
// 能不能跑是端点能力问题（分类器附带请求有没有透传），不是模型名问题。
func TestClaudeAutoSentAsIsForAnyModel(t *testing.T) {
	o := &Orchestrator{autoMode: cli.NewAutoModeTable(t.TempDir(), nil)}
	for _, model := range []string{
		"", "claude-fable-5", "amux/claude-fable-5", "amux/deepseek-v4.1-flash", "amux/gpt-6.1-terra",
		"my-relay/some-alias-that-is-claude", "claude-but-not-really",
	} {
		key := cli.AutoModeKey("https://relay.example/v1", model)
		tab := util.NewObj("backend", "claude", "permissionMode", "auto")
		if got := o.claudeLaunchMode(tab, key); got != "auto" {
			t.Errorf("模型 %q：学到跑不通之前必须原样下发 auto，实际 %q", model, got)
		}
		if tab.Get("permissionModeCli") != nil {
			t.Errorf("模型 %q 不该记 permissionModeCli", model)
		}
	}
}

// 即使某个「端点 + 模型」之前记录过自动检查失败，普通会话仍必须原样下发 auto。
func TestClaudeAutoRemainsAutoAfterLearned(t *testing.T) {
	root := t.TempDir()
	o := &Orchestrator{autoMode: cli.NewAutoModeTable(root, nil)}
	key := cli.AutoModeKey("https://relay.example/v1", "amux/deepseek-v4.1-flash")
	o.autoMode.NoteUnsupported(key, "auto_mode_no_check_in_session")

	tab := util.NewObj("backend", "claude", "permissionMode", "auto")
	if got := o.claudeLaunchMode(tab, key); got != "auto" {
		t.Fatalf("学到之后普通会话仍应下发 auto，实际 %q", got)
	}
	if tab.Get("permissionModeCli") != nil {
		t.Fatalf("普通 auto 会话不应写入 permissionModeCli，实际 %v", tab.Get("permissionModeCli"))
	}
	// 换个端点或换个模型 → 重新按 auto 试，不因为别处失败就牵连
	for _, k := range []string{
		cli.AutoModeKey("https://other.example/v1", "amux/deepseek-v4.1-flash"),
		cli.AutoModeKey("https://relay.example/v1", "amux/gpt-6.1-terra"),
		cli.AutoModeKey("", "amux/deepseek-v4.1-flash"),
	} {
		tab := util.NewObj("backend", "claude", "permissionMode", "auto")
		if got := o.claudeLaunchMode(tab, k); got != "auto" {
			t.Errorf("%s 应重新按 auto 下发，实际 %q", k, got)
		}
	}
	// 只有 auto 受影响
	for _, mode := range []string{"plan", "manual", "acceptEdits", "bypass"} {
		tab := util.NewObj("backend", "claude", "permissionMode", mode)
		if got := o.claudeLaunchMode(tab, key); got != mode {
			t.Errorf("%s 不该被改，实际 %q", mode, got)
		}
	}
}

// 学到的结果要落盘：重启后不该再白耗一轮。
func TestAutoModeTablePersists(t *testing.T) {
	root := t.TempDir()
	key := cli.AutoModeKey("https://relay.example/v1", "amux/deepseek-v4.1-flash")
	cli.NewAutoModeTable(root, nil).NoteUnsupported(key, "auto_mode_no_check_in_session")
	again := cli.NewAutoModeTable(root, nil)
	if got := again.Unsupported(key); got != "auto_mode_no_check_in_session" {
		t.Fatalf("重启后应还记得，实际 %q", got)
	}
	if got := again.Unsupported(cli.AutoModeKey("https://relay.example/v1", "other")); got != "" {
		t.Fatalf("不该串到别的模型，实际 %q", got)
	}
}

func TestAutoModeKey(t *testing.T) {
	if got := cli.AutoModeKey("", ""); got != "official|default" {
		t.Errorf("key = %q", got)
	}
	if got := cli.AutoModeKey("https://relay.example/v1", "amux/m"); got != "https://relay.example/v1|amux/m" {
		t.Errorf("key = %q", got)
	}
}

func TestManagedDelegatedClaudeKeepsAuto(t *testing.T) {
	o := &Orchestrator{autoMode: cli.NewAutoModeTable(t.TempDir(), nil)}
	key := cli.AutoModeKey("", "claude-opus-4-6")

	delegated := util.NewObj("backend", "claude", "permissionMode", "auto",
		"delegation", util.NewObj("by", "nomi", "taskId", "t1"))
	if got := o.claudeLaunchMode(delegated, key); got != "auto" {
		t.Fatalf("managed delegated task must launch Claude in auto, got %q", got)
	}
	if delegated.Get("permissionModeCli") != nil {
		t.Fatalf("managed delegated auto must not write permissionModeCli, got %v", delegated.Get("permissionModeCli"))
	}

	// 用户接管后仍按交互标签（auto）下发，且不残留原生档位覆盖。
	delegated.Get("delegation").(*util.Obj).Set("takenOver", true)
	if got := o.claudeLaunchMode(delegated, key); got != "auto" {
		t.Fatalf("takenOver tab should keep auto launch mode, got %q", got)
	}
	if delegated.Get("permissionModeCli") != nil {
		t.Fatalf("takenOver tab should clear permissionModeCli, got %v", delegated.Get("permissionModeCli"))
	}
}

func TestLoopbackGatewayNormalizesCapKeyAcrossPorts(t *testing.T) {
	m := "amux/deepseek-v4.1-flash"
	ov := overrides{model: &m}
	k1 := claudeCapKey(&tabLaunch{env: util.NewObj("ANTHROPIC_BASE_URL", "http://127.0.0.1:51234/anthropic")}, ov)
	k2 := claudeCapKey(&tabLaunch{env: util.NewObj("ANTHROPIC_BASE_URL", "http://localhost:62345/anthropic")}, ov)
	k3 := claudeCapKey(&tabLaunch{env: util.NewObj("ANTHROPIC_BASE_URL", "http://[::1]:59999/anthropic")}, ov)
	want := "nomi-gateway|amux/deepseek-v4.1-flash"
	if k1 != want || k2 != want || k3 != want {
		t.Fatalf("loopback endpoints should normalize to %q, got %q, %q, %q", want, k1, k2, k3)
	}
	ext := claudeCapKey(&tabLaunch{env: util.NewObj("ANTHROPIC_BASE_URL", "https://relay.example/v1")}, ov)
	if ext != "https://relay.example/v1|amux/deepseek-v4.1-flash" {
		t.Fatalf("external endpoint should stay untouched, got %q", ext)
	}
}

func TestDelegatedCreateTabAndRebindAllowInternalBypassAndReuseChecksLaunchMode(t *testing.T) {
	root := t.TempDir()
	idle := float64(0)
	o := New(Deps{Root: filepath.Join(root, "harness"), Home: root, DefaultCwd: root, Logger: nopLogger{}, Ports: nopPorts{}, IdleReclaimMs: &idle})
	defer o.Dispose()
	autoMode := "auto"
	autoApprove := false
	o.SetPermissionDefaults(PermissionDefaultsPatch{
		DefaultPermissionMode: &autoMode,
		AutoApprove:           &autoApprove,
	})

	// 非委派标签未确认 bypass 时不得生效
	plain := o.CreateTab(util.NewObj("backend", "claude", "cwd", root, "permissionMode", "bypass", "activate", false))
	if got := str(plain, "permissionMode"); got != "auto" {
		t.Fatalf("plain tab must ignore unconfirmed bypass, got %q", got)
	}

	// 带 delegation / subagentOf 的内部委派标签允许直接落到 bypass
	delTab := o.CreateTab(util.NewObj("backend", "claude", "cwd", root, "permissionMode", "bypass", "activate", false,
		"delegation", util.NewObj("goal", "test", "taskId", "task-1")))
	if got := str(delTab, "permissionMode"); got != "bypass" {
		t.Fatalf("delegated tab should allow internal bypass, got %q", got)
	}

	subTab := o.CreateTab(util.NewObj("backend", "claude", "cwd", root, "permissionMode", "bypass", "activate", false,
		"subagentOf", util.NewObj("tabId", "parent", "agentId", "a1")))
	if got := str(subTab, "permissionMode"); got != "bypass" {
		t.Fatalf("subagentOf tab should allow internal bypass, got %q", got)
	}

	// RebindDelegation 也能把权限切回 bypass
	reuseTab := o.CreateTab(util.NewObj("backend", "claude", "cwd", root, "permissionMode", "acceptEdits", "activate", false,
		"delegation", util.NewObj("goal", "g0", "taskId", "t0")))
	rid := str(reuseTab, "id")
	expectT0 := "t0"
	if !o.RebindDelegation(rid, RebindDelegationOpts{
		Goal:           "g1",
		TaskID:         "t1",
		ExpectTaskID:   &expectT0,
		PermissionMode: "bypass",
	}) {
		t.Fatal("RebindDelegation returned false")
	}
	if got := str(o.tab(rid), "permissionMode"); got != "bypass" {
		t.Fatalf("RebindDelegation did not apply bypass: got %q", got)
	}

	// reusableClaude 不应因 AutoModeTable 的历史记录拒绝复用 auto 进程
	autoTab := o.CreateTab(util.NewObj("backend", "claude", "cwd", root, "permissionMode", "auto", "activate", false))
	aid := str(autoTab, "id")
	key := cli.AutoModeKey("", "")
	o.mu.Lock()
	o.live.setClaude(aid, &claudeLiveSession{
		child:          gate(fakeChild{}),
		cwd:            root,
		permissionMode: "auto",
		launchMode:     "auto",
		capKey:         key,
		launchSig:      officialLaunch.sig,
		modelSig:       officialLaunch.modelSig,
	})
	gotReuse := o.reusableClaudeLocked(autoTab, officialLaunch)
	liveAuto := o.live.claude[aid]
	o.mu.Unlock()
	if gotReuse == nil {
		t.Fatal("before learning unsupported, live session with matching launchMode=auto should be reusable")
	}
	o.mu.Lock()
	o.noteAutoModeBlockedLocked(aid, liveAuto, util.NewObj("type", "error", "code", "auto_mode_no_check_in_session"))
	if !liveAuto.recycleAfterTurn || liveAuto.launchMode != "auto" {
		o.mu.Unlock()
		t.Fatalf("expected live session to mark recycleAfterTurn while keeping auto, got %+v", liveAuto)
	}
	// AutoModeTable 只记录诊断结果，不能改变普通会话的实际权限档位或复用判断。
	gotReuseAfter := o.reusableClaudeLocked(autoTab, officialLaunch)
	// Cleanup fake session before Dispose calls teardownClaudeLive on driver=nil
	o.live.delClaude(aid)
	o.mu.Unlock()
	if gotReuseAfter == nil {
		t.Fatal("after AutoModeTable learned unsupported, reusableClaude should still reuse launchMode=auto process")
	}
}

func TestSetTabBackendRecomputesAutoForEachCli(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	idle := 0.0
	o := New(Deps{
		Root: root, Home: root, DefaultCwd: work, Logger: nopLogger{}, Ports: nopPorts{}, IdleReclaimMs: &idle,
	})
	defer o.Dispose()

	tab := o.CreateTab(util.NewObj("backend", "claude", "permissionMode", "auto", "activate", false))
	id := str(tab, "id")
	if got := str(tab, "permissionMode"); got != "auto" {
		t.Fatalf("Claude auto = %q, want auto", got)
	}

	o.SetTabBackend(id, "gemini")
	if got := str(o.tab(id), "permissionMode"); got != "acceptEdits" {
		t.Fatalf("Gemini auto should use acceptEdits as its effective Nomi mode, got %q", got)
	}

	res := o.SetTabPermissionMode(id, "auto", PermOpts{})
	if got := str(res, "permissionMode"); got != "acceptEdits" || !truthy(res.Get("degraded")) {
		t.Fatalf("Gemini auto = %q degraded=%v, want acceptEdits and degraded", got, res.Get("degraded"))
	}

	o.SetTabBackend(id, "kimi")
	if got := str(o.tab(id), "permissionMode"); got != "plan" {
		t.Fatalf("Kimi should degrade Gemini acceptEdits to plan, got %q", got)
	}
	res = o.SetTabPermissionMode(id, "auto", PermOpts{})
	if got := str(res, "permissionMode"); got != "auto" || truthy(res.Get("degraded")) {
		t.Fatalf("Kimi auto = %q degraded=%v, want native auto without degradation", got, res.Get("degraded"))
	}
}

func TestManagedDelegatedClaudeFallsBackAfterAutoModeUnsupported(t *testing.T) {
	o := &Orchestrator{autoMode: cli.NewAutoModeTable(t.TempDir(), nil)}
	key := cli.AutoModeKey("nomi-gateway", "claude-opus-4-6")

	delegated := util.NewObj("backend", "claude", "permissionMode", "auto",
		"delegation", util.NewObj("by", "nomi", "taskId", "t-auto"))
	if got := o.claudeLaunchMode(delegated, key); got != "auto" {
		t.Fatalf("before learning unsupported, delegated Claude should launch in auto, got %q", got)
	}

	o.autoMode.NoteUnsupported(key, "auto_mode_no_check_in_session")
	if got := o.claudeLaunchMode(delegated, key); got != "acceptEdits" {
		t.Fatalf("after learning unsupported, delegated Claude should fall back to acceptEdits, got %q", got)
	}
	if delegated.Get("permissionModeCli") != "acceptEdits" {
		t.Fatalf("expected permissionModeCli=acceptEdits, got %v", delegated.Get("permissionModeCli"))
	}

	// 普通交互标签或用户接管后仍保持 auto
	plain := util.NewObj("backend", "claude", "permissionMode", "auto")
	if got := o.claudeLaunchMode(plain, key); got != "auto" {
		t.Fatalf("plain interactive tab must keep auto, got %q", got)
	}
	taken := util.NewObj("backend", "claude", "permissionMode", "auto",
		"delegation", util.NewObj("by", "nomi", "taskId", "t-auto", "takenOver", true))
	if got := o.claudeLaunchMode(taken, key); got != "auto" {
		t.Fatalf("takenOver tab must keep auto, got %q", got)
	}
}
