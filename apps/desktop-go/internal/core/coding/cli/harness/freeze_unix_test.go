//go:build !windows

package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/agents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func procState(t *testing.T, pid int) string {
	t.Helper()
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("ps %d: %v", pid, err)
	}
	return strings.TrimSpace(string(out))
}

func startSleep(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	return cmd
}

// 冻结让进程停下（T）；关闭、停止标签与退出前都先恢复，不会把进程留在冻结状态
func TestFreezeTabAndAutoThaw(t *testing.T) {
	tmp := t.TempDir()
	idle := 0.0
	o := New(Deps{Root: filepath.Join(tmp, "h"), Home: tmp, DefaultCwd: tmp, Logger: nopLogger{}, Ports: nopPorts{},
		IdleReclaimMs: &idle})
	mk := func() (string, *exec.Cmd) {
		cmd := startSleep(t)
		id := util.Str(o.CreateTab(util.NewObj("backend", "claude", "activate", false)).Get("id"))
		o.trackProc(id, fakeChild{cmd.Process.Pid})
		return id, cmd
	}

	a, ca := mk()
	if o.FreezeTab(a, []int{1, 0}, "memory") {
		t.Fatal("must not freeze pid 0 / 1")
	}
	if !o.FreezeTab(a, []int{ca.Process.Pid}, "memory") {
		t.Fatal("FreezeTab failed")
	}
	if st := procState(t, ca.Process.Pid); !strings.HasPrefix(st, "T") {
		t.Fatalf("frozen process state = %q, want T", st)
	}
	if o.FreezeTab(a, []int{ca.Process.Pid}, "memory") {
		t.Fatal("already frozen tab must not be frozen twice")
	}
	if f := o.FrozenTabs()[a]; f.By != "memory" || len(f.Pids) != 1 {
		t.Fatalf("FrozenTabs = %+v", o.FrozenTabs())
	}
	o.CloseTab(a)
	if st := procState(t, ca.Process.Pid); strings.HasPrefix(st, "T") {
		t.Fatalf("closing a frozen tab must thaw it first, state = %q", st)
	}

	b, cb := mk()
	o.FreezeTab(b, []int{cb.Process.Pid}, "user")
	o.CancelTab(b)
	if st := procState(t, cb.Process.Pid); strings.HasPrefix(st, "T") || len(o.FrozenTabs()) != 0 {
		t.Fatalf("stopping a frozen tab must thaw it first, state = %q", st)
	}

	c, cc := mk()
	o.FreezeTab(c, []int{cc.Process.Pid}, "memory")
	o.Dispose()
	if st := procState(t, cc.Process.Pid); strings.HasPrefix(st, "T") {
		t.Fatalf("Dispose must thaw every frozen tab, state = %q", st)
	}
}

// 崩溃 / 被强杀（没走 Dispose）后，下次启动恢复还冻着的进程；启动时间对不上的（pid 被复用）不碰
func TestFreezeRecoveredAfterCrash(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "h")
	idle := 0.0
	deps := Deps{Root: root, Home: tmp, DefaultCwd: tmp, Logger: nopLogger{}, Ports: nopPorts{}, IdleReclaimMs: &idle}
	cmd := startSleep(t)
	other := startSleep(t)
	func() {
		o := New(deps)
		id := util.Str(o.CreateTab(util.NewObj("backend", "claude", "activate", false)).Get("id"))
		o.trackProc(id, fakeChild{cmd.Process.Pid})
		if !o.FreezeTab(id, []int{cmd.Process.Pid}, "memory") {
			t.Fatal("FreezeTab failed")
		}
		// 不调 Dispose：模拟崩溃
	}()
	if st := procState(t, cmd.Process.Pid); !strings.HasPrefix(st, "T") {
		t.Fatalf("still frozen before restart, state = %q", st)
	}
	// 记录里再塞一个启动时间对不上的（像 pid 被复用了）：它是另一个被冻住的无关进程，恢复时不能碰
	_ = suspendPid(other.Process.Pid)
	t.Cleanup(func() { _ = resumePid(other.Process.Pid) })
	b, _ := os.ReadFile(filepath.Join(root, "frozen.json"))
	b = []byte(strings.Replace(string(b), "]", `,{"pid":`+strconv.Itoa(other.Process.Pid)+`,"start":"not the same process"}]`, 1))
	if err := os.WriteFile(filepath.Join(root, "frozen.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	New(deps)
	if st := procState(t, cmd.Process.Pid); strings.HasPrefix(st, "T") {
		t.Fatalf("restart must resume the process left frozen, state = %q", st)
	}
	if st := procState(t, other.Process.Pid); !strings.HasPrefix(st, "T") {
		t.Fatalf("a process whose start time does not match must not be touched, state = %q", st)
	}
	if _, err := os.Stat(filepath.Join(root, "frozen.json")); err == nil {
		t.Fatal("record is removed after recovery")
	}
}

// 内存守护不冻用户正看着的标签（窗口在前台、当前标签）；用户自己暂停的照冻，切走之后内存守护也能冻
func TestMemoryFreezeSkipsForegroundTab(t *testing.T) {
	tmp := t.TempDir()
	idle := 0.0
	o := New(Deps{Root: filepath.Join(tmp, "h"), Home: tmp, DefaultCwd: tmp, Logger: nopLogger{}, Ports: focusedPorts{},
		IdleReclaimMs: &idle})
	defer o.Dispose()
	cmd := startSleep(t)
	id := util.Str(o.CreateTab(util.NewObj("backend", "codex", "activate", false)).Get("id"))
	o.trackProc(id, fakeChild{cmd.Process.Pid})
	setActive := func(tabID string) {
		o.mu.Lock()
		o.activeTabID = tabID
		o.mu.Unlock()
	}
	setActive(id)
	if o.FreezeTab(id, []int{cmd.Process.Pid}, "memory") {
		t.Fatal("the memory guard must not freeze the tab the user is looking at")
	}
	setActive("")
	if !o.FreezeTab(id, []int{cmd.Process.Pid}, "memory") {
		t.Fatal("a background tab can still be frozen")
	}
	o.ThawTab(id)
	setActive(id)
	if !o.FreezeTab(id, []int{cmd.Process.Pid}, "user") {
		t.Fatal("the user's own pause still applies to the current tab")
	}
}

func waitPidGone(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("process %d is still alive after %v", pid, timeout)
}

// ForceAbortTab 必须跳过 SIGCONT 解冻，直接对冻结的父子进程树发送 SIGKILL 并清空 frozen.json。
func TestForceAbortTabKillsFrozenProcessTree(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "h")
	idle := 0.0
	o := New(Deps{Root: root, Home: tmp, DefaultCwd: tmp, Logger: nopLogger{}, Ports: nopPorts{}, IdleReclaimMs: &idle})
	defer o.Dispose()

	cmd := exec.Command("sh", "-c", "sleep 30 & wait")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitDone := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(waitDone)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-waitDone:
		case <-time.After(time.Second):
		}
	})

	var childPid int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		out, err := exec.Command("pgrep", "-P", strconv.Itoa(cmd.Process.Pid)).Output()
		if err == nil {
			if fields := strings.Fields(string(out)); len(fields) > 0 {
				if p, err := strconv.Atoi(fields[0]); err == nil && p > 1 {
					childPid = p
					break
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if childPid == 0 {
		t.Fatal("failed to find child sleep process")
	}
	t.Cleanup(func() { _ = syscall.Kill(childPid, syscall.SIGKILL) })

	id := util.Str(o.CreateTab(util.NewObj("backend", "codex", "activate", false)).Get("id"))
	o.trackProc(id, fakeChild{cmd.Process.Pid})
	if !o.FreezeTab(id, []int{cmd.Process.Pid, childPid}, "memory") {
		t.Fatal("FreezeTab failed")
	}
	if st := procState(t, cmd.Process.Pid); !strings.HasPrefix(st, "T") {
		t.Fatalf("parent state = %q, want T", st)
	}
	if st := procState(t, childPid); !strings.HasPrefix(st, "T") {
		t.Fatalf("child state = %q, want T", st)
	}
	if _, err := os.Stat(filepath.Join(root, "frozen.json")); err != nil {
		t.Fatalf("expected frozen.json to exist: %v", err)
	}

	if !o.ForceAbortTab(id, []int{cmd.Process.Pid, childPid}) {
		t.Fatal("ForceAbortTab returned false")
	}
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("parent process %d was not reaped after ForceAbortTab", cmd.Process.Pid)
	}
	waitPidGone(t, childPid, 2*time.Second)
	if len(o.FrozenTabs()) != 0 {
		t.Fatalf("FrozenTabs not cleared: %+v", o.FrozenTabs())
	}
	if _, err := os.Stat(filepath.Join(root, "frozen.json")); err == nil {
		t.Fatal("frozen.json should be removed after ForceAbortTab")
	}
}

func TestTrimTabKillsOnlyDescendantProcess(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "h")
	idle := 0.0
	o := New(Deps{Root: root, Home: tmp, DefaultCwd: tmp, Logger: nopLogger{}, Ports: nopPorts{}, IdleReclaimMs: &idle})
	defer o.Dispose()

	parent := exec.Command("sh", "-c", "sleep 30")
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(parent.Process.Pid, syscall.SIGKILL)
		_, _ = parent.Process.Wait()
	})

	child := exec.Command("sleep", "30")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	childDone := make(chan struct{})
	go func() {
		_, _ = child.Process.Wait()
		close(childDone)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(child.Process.Pid, syscall.SIGKILL)
		select {
		case <-childDone:
		case <-time.After(time.Second):
		}
	})

	id := util.Str(o.CreateTab(util.NewObj("backend", "codex", "activate", false)).Get("id"))
	o.trackProc(id, fakeChild{parent.Process.Pid})

	o.mu.Lock()
	o.partial[id] = &partialTurn{}
	o.mu.Unlock()
	var gotSys *util.Obj
	o.Events().On("event", func(v any) {
		ev, _ := v.(*util.Obj)
		if ev == nil || util.Str(ev.Get("tabId")) != id {
			return
		}
		inner, _ := ev.Get("event").(*util.Obj)
		if inner != nil && util.Str(inner.Get("type")) == "system" {
			gotSys = inner
		}
	})

	if !o.TrimTab(id, []int{parent.Process.Pid, child.Process.Pid}, "", "trimmed child", "sleep(1):8.6 GB") {
		t.Fatal("TrimTab returned false")
	}
	select {
	case <-childDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("child process %d was not killed after TrimTab", child.Process.Pid)
	}
	// 根进程必须仍然存活
	if err := syscall.Kill(parent.Process.Pid, 0); err != nil {
		t.Fatalf("root process %d must stay alive after TrimTab: %v", parent.Process.Pid, err)
	}
	if gotSys == nil || util.Str(gotSys.Get("tag")) != "memory" || util.Str(gotSys.Get("text")) != "trimmed child" || util.Str(gotSys.Get("detail")) != "sleep(1):8.6 GB" {
		t.Fatalf("expected system memory event emitted, got %v", gotSys)
	}
}

// 崩溃重启时，若 frozen.json 里的进程总内存超过阈值，必须直接 SIGKILL 而非 SIGCONT 唤醒；启动时间不匹配的进程不碰。
func TestFreezeCrashRecoveryKillsOversizedProcesses(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "h")
	idle := 0.0
	deps := Deps{Root: root, Home: tmp, DefaultCwd: tmp, Logger: nopLogger{}, Ports: nopPorts{}, IdleReclaimMs: &idle}

	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitDone := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(waitDone)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-waitDone:
		case <-time.After(time.Second):
		}
	})
	other := startSleep(t)

	func() {
		o := New(deps)
		id := util.Str(o.CreateTab(util.NewObj("backend", "claude", "activate", false)).Get("id"))
		o.trackProc(id, fakeChild{cmd.Process.Pid})
		if !o.FreezeTab(id, []int{cmd.Process.Pid}, "memory") {
			t.Fatal("FreezeTab failed")
		}
	}()

	_ = suspendPid(other.Process.Pid)
	t.Cleanup(func() { _ = resumePid(other.Process.Pid) })
	b, _ := os.ReadFile(filepath.Join(root, "frozen.json"))
	b = []byte(strings.Replace(string(b), "]", `,{"pid":`+strconv.Itoa(other.Process.Pid)+`,"start":"not the same process","by":"memory"}]`, 1))
	if err := os.WriteFile(filepath.Join(root, "frozen.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	origLimit := recoverFrozenLimitBytes
	origProcs := recoverFrozenReadProcs
	origPressure := recoverFrozenPressure
	t.Cleanup(func() {
		recoverFrozenLimitBytes = origLimit
		recoverFrozenReadProcs = origProcs
		recoverFrozenPressure = origPressure
	})
	recoverFrozenLimitBytes = func() float64 { return 1 }
	recoverFrozenReadProcs = func() *agents.ProcTable {
		return agents.NewProcTable([]agents.RawProc{
			{Pid: float64(cmd.Process.Pid), Ppid: 1, RSS: 1024, Name: "sleep", Cmd: "sleep 30"},
		})
	}
	recoverFrozenPressure = func() agents.MemPressure {
		return agents.MemPressure{Level: agents.PressureNormal, AvailablePercent: 50}
	}

	New(deps)
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("oversized frozen process %d was not killed during recovery", cmd.Process.Pid)
	}
	if st := procState(t, other.Process.Pid); !strings.HasPrefix(st, "T") {
		t.Fatalf("mismatched process must not be touched, state = %q", st)
	}
	if _, err := os.Stat(filepath.Join(root, "frozen.json")); err == nil {
		t.Fatal("frozen.json should be removed after recovery")
	}
}
