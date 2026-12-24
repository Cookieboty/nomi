package taskshost

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func catchErr[T any](fn func() T) (out T, err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	return fn(), nil
}

// Num converts float64 JS numbers into int64.
func Num(v any) int64 {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return 0
}

// CliHarness adapts a lazily bound harness.Orchestrator to tasks.CliHarness.
type CliHarness struct {
	Orch func() *harness.Orchestrator
}

func (h CliHarness) orch() *harness.Orchestrator {
	if h.Orch == nil {
		return nil
	}
	return h.Orch()
}

func (h CliHarness) Bins() map[string]bool {
	out := map[string]bool{}
	o := h.orch()
	if o == nil {
		return out
	}
	bins, _ := o.State().Get("bins").(*util.Obj)
	if bins == nil {
		return out
	}
	for _, k := range bins.Keys() {
		v := bins.Get(k)
		out[k] = v != nil && v != false && v != ""
	}
	return out
}

func (h CliHarness) CreateTab(c tasks.CliCreateTab) (string, error) {
	o := h.orch()
	if o == nil {
		return "", errors.New("harness not ready")
	}
	activate := false
	opts := harness.CreateTabOpts{
		Backend:         c.Backend,
		Cwd:             c.Cwd,
		Title:           c.Title,
		ProjectID:       c.Project,
		PermissionMode:  c.PermissionMode,
		Source:          c.Source,
		ModelOverride:   c.ModelOverride,
		ReasoningEffort: c.ReasoningEffort,
		Activate:        &activate,
		Delegation: &harness.TabDelegationOpts{
			CallID:        c.CallID,
			Goal:          c.Goal,
			TaskID:        c.TaskID,
			GithubAccess:  c.GithubAccess,
			SandboxGrants: c.SandboxGrants,
			ReuseKey:      c.ReuseKey,
		},
	}
	if c.Source == "official" && c.AccountID != "" {
		opts.AccountID = c.AccountID
	}
	tab, err := catchErr(func() *util.Obj { return o.CreateTabWithOpts(opts) })
	if err != nil {
		return "", err
	}
	return util.Str(tab.Get("id")), nil
}

// Tab looks up a harness tab object by ID.
func (h CliHarness) Tab(id string) *util.Obj {
	o := h.orch()
	if o == nil {
		return nil
	}
	tabs, _ := o.ListTabs().Get("tabs").([]any)
	for _, t := range tabs {
		if x, ok := t.(*util.Obj); ok && util.Str(x.Get("id")) == id {
			return x
		}
	}
	return nil
}

func (h CliHarness) HasTab(id string) bool { return h.Tab(id) != nil }

func (h CliHarness) TakenOver(id string) bool {
	t := h.Tab(id)
	if t == nil {
		return false
	}
	d, _ := t.Get("delegation").(*util.Obj)
	return d != nil && d.Get("takenOver") == true
}

func (h CliHarness) StartTab(id, prompt string) (func() (tasks.CliSendResult, error), error) {
	o := h.orch()
	if o == nil {
		return nil, errors.New("harness not ready")
	}
	f, err := catchErr(func() *util.Future[*util.Obj] { return o.SendTaskTab(id, prompt) })
	if err != nil {
		return nil, err
	}
	return func() (tasks.CliSendResult, error) {
		r, err := f.Wait()
		if err != nil {
			return tasks.CliSendResult{}, err
		}
		out := tasks.CliSendResult{Text: util.Str(r.Get("text"))}
		if u, _ := r.Get("usage").(*util.Obj); u != nil {
			out.InputTokens, out.OutputTokens = Num(u.Get("inputTokens")), Num(u.Get("outputTokens"))
			if c, ok := u.Get("costUsd").(float64); ok {
				out.CostUsd = &c
			}
		}
		return out, nil
	}, nil
}

func (h CliHarness) SendTab(id, prompt string) (tasks.CliSendResult, error) {
	wait, err := h.StartTab(id, prompt)
	if err != nil {
		return tasks.CliSendResult{}, err
	}
	return wait()
}

func (h CliHarness) CancelTab(id string) {
	if o := h.orch(); o != nil {
		o.CancelTab(id)
	}
}

func (h CliHarness) SteerTab(id, text string) bool {
	o := h.orch()
	if o == nil {
		return false
	}
	f, err := catchErr(func() *util.Future[bool] { return o.SteerTab(id, text) })
	if err != nil {
		return false
	}
	ok, err := f.Wait()
	return err == nil && ok
}

func (h CliHarness) ReplyPermission(tabID, requestID string, allow bool) bool {
	o := h.orch()
	if o == nil {
		return false
	}
	return o.ReplyTaskPermission(tabID, requestID, allow)
}

func (h CliHarness) ReplyPermissionOption(tabID, requestID string, allow bool, optionID string) bool {
	o := h.orch()
	if o == nil {
		return false
	}
	return o.ReplyTaskPermissionOption(tabID, requestID, allow, optionID)
}

func (h CliHarness) SyncTabConfig(id, source, accountID, model, effort string) error {
	o := h.orch()
	if o == nil {
		return errors.New("harness not ready")
	}
	found, err := catchErr(func() bool {
		findTab := func() *util.Obj {
			tabs, _ := o.ListTabs().Get("tabs").([]any)
			for _, t := range tabs {
				if x, ok := t.(*util.Obj); ok && util.Str(x.Get("id")) == id {
					return x
				}
			}
			return nil
		}
		cur := findTab()
		if cur == nil {
			return false
		}
		curSource := util.Str(cur.Get("source"))
		curAccount := util.Str(cur.Get("accountId"))
		curModel := util.Str(cur.Get("modelOverride"))

		if source != "" && source != curSource {
			var mp *string
			if model != "" {
				m := model
				mp = &m
			}
			o.SetTabSource(id, source, mp)
			if cur = findTab(); cur == nil {
				return false
			}
			curSource = util.Str(cur.Get("source"))
			curAccount = util.Str(cur.Get("accountId"))
			curModel = util.Str(cur.Get("modelOverride"))
		}
		effSource := source
		if effSource == "" {
			effSource = curSource
		}
		if effSource == "official" && accountID != curAccount {
			if accountID == "" {
				o.SetTabAccount(id, nil)
			} else {
				a := accountID
				o.SetTabAccount(id, &a)
			}
		}
		if model != curModel {
			o.SetTabModel(id, model, "")
		}
		if cur = findTab(); cur == nil {
			return false
		}
		curEffort := util.Str(cur.Get("reasoningEffort"))
		if effort != curEffort {
			if effort == "" {
				o.SetTabReasoningEffort(id, nil)
			} else {
				o.SetTabReasoningEffort(id, effort)
			}
		}
		return true
	})
	if err != nil {
		return err
	}
	if !found {
		return errors.New("tab not found")
	}
	return nil
}

func (h CliHarness) OnEvent(fn func(tasks.CliTabEvent)) func() {
	o := h.orch()
	if o == nil {
		return func() {}
	}
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	var queue []tasks.CliTabEvent
	closed := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			mu.Lock()
			for len(queue) == 0 && !closed {
				cond.Wait()
			}
			if len(queue) == 0 && closed {
				mu.Unlock()
				return
			}
			batch := queue
			queue = nil
			mu.Unlock()
			for _, e := range batch {
				fn(e)
			}
		}
	}()
	enqueue := func(e tasks.CliTabEvent) {
		mu.Lock()
		if !closed {
			queue = append(queue, e)
			cond.Signal()
		}
		mu.Unlock()
	}
	offEvent := o.Events().OnOff("event", func(v any) {
		x, _ := v.(*util.Obj)
		if x == nil {
			return
		}
		ev, _ := x.Get("event").(*util.Obj)
		if ev == nil {
			return
		}
		enqueue(tasks.CliTabEvent{
			TabID: util.Str(x.Get("tabId")), Type: util.Str(ev.Get("type")),
			ID: util.Str(ev.Get("id")), Summary: util.Str(ev.Get("summary")),
			Kind: util.Str(ev.Get("kind")), Reason: util.Str(ev.Get("reason")),
		})
	})
	offUsage := o.Events().OnOff("task-usage", func(v any) {
		x, _ := v.(*util.Obj)
		if x == nil {
			return
		}
		delta := tasks.UsageDelta{}
		known := false
		delta.CostKnown = &known
		if u, _ := x.Get("usage").(*util.Obj); u != nil {
			delta.InputTokens, delta.OutputTokens = Num(u.Get("inputTokens")), Num(u.Get("outputTokens"))
			if cost, ok := u.Get("costUsd").(float64); ok {
				delta.CostUsd = &cost
				known = true
			}
		}
		enqueue(tasks.CliTabEvent{TabID: util.Str(x.Get("tabId")), Usage: &delta})
	})
	return func() {
		offEvent()
		offUsage()
		mu.Lock()
		closed = true
		cond.Broadcast()
		mu.Unlock()
		<-done
	}
}

func (CliHarness) IsStopped(err error) bool {
	var s *harness.StoppedError
	return errors.As(err, &s)
}

// DepsConfig configures host dependencies for BuildCliDeps.
type DepsConfig struct {
	Harness             CliHarness
	Desktop             *desktop.Service
	ResolvePreset       func(presetID string) *tasks.CliPresetSpec
	ExternalGitRepoBusy func(realRoot, convID, callID, taskID string) bool
	CloseStaleTabs      func(o *harness.Orchestrator)
	TaskNotReusable     func(taskID string) bool
	Claims              *delegate.Claims
	Edits               *delegate.EditLog
}

// BuildCliDeps builds tasks.CliDeps backed by harness and delegate.
func BuildCliDeps(cfg DepsConfig) tasks.CliDeps {
	d := cfg.Desktop
	reuseKey := func(t tasks.Task, cwd string, spec *tasks.TaskRunSpec) string {
		return ReuseKey(cfg.ResolvePreset, t, cwd, spec)
	}
	return tasks.CliDeps{
		Harness:       cfg.Harness,
		ResolvePreset: cfg.ResolvePreset,
		AutoAll:       func() bool { return d != nil && d.Broker != nil && d.Broker.AutoApprove() },
		NomiAuto:      func() bool { return d != nil && d.Broker != nil && d.Broker.PermissionMode() == "auto" },
		DelegateMode:  delegate.DelegatePermissionMode,
		PrepareIsolation: func(cwd, key, base string) (tasks.CliIsolation, error) {
			iso, err := delegate.PrepareIsolation(cwd, key, base)
			if err != nil {
				return tasks.CliIsolation{}, err
			}
			return tasks.CliIsolation{
				Kind: iso.Kind, Cwd: iso.Cwd, SourceCwd: iso.SourceCwd, GitRoot: iso.GitRoot,
				WorktreePath: iso.WorktreePath, BaseBranch: iso.BaseBranch,
			}, nil
		},
		PrepareIsolationFor: func(t tasks.Task, cwd, key, base string) (tasks.CliIsolation, func(), error) {
			convID := ""
			if t.Origin.ConversationID != nil {
				convID = *t.Origin.ConversationID
			}
			iso, rel, err := delegate.PrepareAdaptiveIsolation(delegate.AdaptiveIsolationOptions{
				SourceCwd:  cwd,
				TaskKey:    key,
				BaseBranch: base,
				Tracker:    delegate.SharedInPlaceTracker,
				ExternalBusy: func(realRoot string) bool {
					if cfg.ExternalGitRepoBusy == nil {
						return false
					}
					return cfg.ExternalGitRepoBusy(realRoot, convID, "", t.ID)
				},
			})
			if err != nil {
				return tasks.CliIsolation{}, nil, err
			}
			projID := ""
			if t.Executor.Project != nil {
				projID = *t.Executor.Project
			}
			return tasks.CliIsolation{
				Kind: iso.Kind, Cwd: iso.Cwd, SourceCwd: iso.SourceCwd, GitRoot: iso.GitRoot,
				WorktreePath: iso.WorktreePath, BaseBranch: iso.BaseBranch, ProjectID: projID,
			}, rel, nil
		},
		ReleaseIsolation: func(iso tasks.CliIsolation) {
			delegate.ReleaseIsolation(isoHandle(iso), nil)
		},
		Land: func(iso tasks.CliIsolation, files []string, title string) tasks.WorktreeApply {
			return ApplyWorktree(d, iso, files, title)
		},
		ReuseKey: reuseKey,
		ReuseTab: func(t tasks.Task, cwd, mode string, spec *tasks.TaskRunSpec) string {
			key := reuseKey(t, cwd, spec)
			o := cfg.Harness.orch()
			if key == "" || o == nil {
				return ""
			}
			if cfg.CloseStaleTabs != nil {
				cfg.CloseStaleTabs(o)
			}
			tabs, _ := o.ListTabs().Get("tabs").([]any)
			id := delegate.FindReusableTab(tabs, key, float64(time.Now().UnixMilli()), func(prev string) bool {
				return cfg.TaskNotReusable != nil && cfg.TaskNotReusable(prev)
			})
			if id == "" {
				return ""
			}
			expectOwner := delegate.ReuseOwner(tabs, id)
			del := harness.RebindDelegationOpts{
				Title:          RuneSlice(t.Title, 60),
				Goal:           RuneSlice(t.Goal, 200),
				TaskID:         t.ID,
				PermissionMode: mode,
				ExpectTaskID:   &expectOwner,
				GithubAccess:   tasks.GithubAccess(t),
				SandboxGrants:  tasks.SandboxGrants(t),
			}
			if t.Executor.CallID != nil && *t.Executor.CallID != "" {
				del.CallID = *t.Executor.CallID
			}
			if ok, err := catchErr(func() bool { return o.RebindDelegation(id, del) }); err != nil || !ok {
				return ""
			}
			return id
		},
		Claim: func(tabID, root, cwd, priority, label string) {
			if cfg.Claims != nil {
				cfg.Claims.Register(tabID, root, cwd, priority, label)
			}
		},
		Unclaim: func(tabID string, changed []string) ([]string, []string) {
			if cfg.Claims == nil {
				return changed, nil
			}
			return cfg.Claims.Finish(tabID).Filter(changed)
		},
		EditsSince: func(tabID, cwd string, from, to int64) []string {
			if cfg.Edits == nil {
				return nil
			}
			return cfg.Edits.Since(tabID, cwd, float64(from), float64(to))
		},
		RecoverTab: func(tabID string, dropSession bool) {
			if o := cfg.Harness.orch(); o != nil {
				_, _ = catchErr(func() bool { return o.RecoverDelegatedTab(tabID, dropSession) })
			}
		},
		GitChanged: delegate.GitChanged,
		BuildPrompt: func(goal, context, doneWhen, outOfScope string) string {
			return delegate.BuildDelegatePrompt(delegate.DelegateBrief{
				Goal: goal, Context: context, DoneWhen: doneWhen, OutOfScope: outOfScope,
			})
		},
		ParseReport: func(text string) *tasks.CliReport {
			r := delegate.ParseDelegateReport(text)
			if r == nil {
				return nil
			}
			out := &tasks.CliReport{
				Done: util.Str(r.Get("done")), Unfinished: util.Str(r.Get("unfinished")),
				NeedsUser: util.Str(r.Get("needsUser")),
			}
			files, _ := r.Get("changedFiles").([]any)
			for _, f := range files {
				out.ChangedFiles = append(out.ChangedFiles, util.Str(f))
			}
			return out
		},
		DirOk: func(dir string) bool { return DirOk(d, dir) },
	}
}

// DirOk reports whether dir exists and is a known workspace or persistent read-write folder scope.
func DirOk(d *desktop.Service, dir string) bool {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() || d == nil || d.Broker == nil {
		return false
	}
	if d.Broker.IsKnownWorkspace(dir) {
		return true
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	for _, sc := range d.Broker.Scopes() {
		if sc.Kind != "folder" || sc.Mode != "read-write" || sc.Session {
			continue
		}
		rel, err := filepath.Rel(sc.Path, real)
		if err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))) {
			return true
		}
	}
	return false
}

// ApplyWorktree lands a task worktree back into the workspace or a new branch.
func ApplyWorktree(d *desktop.Service, iso tasks.CliIsolation, files []string, title string) tasks.WorktreeApply {
	r := delegate.LandWorktree(isoHandle(iso), files, title, func(dest string) bool {
		if d == nil || d.Broker == nil {
			return false
		}
		if iso.ProjectID != "" {
			return d.Broker.GuardIn(d.Broker.WorkspaceOf(iso.ProjectID), dest, "write", true).OK
		}
		return d.Broker.Guard(dest, "write", true).OK
	})
	if r.Kept {
		log.Printf("[tasks] worktree landing failed, kept %s: %s", iso.WorktreePath, r.Err)
	}
	return tasks.WorktreeApply{
		Applied: r.Apply.Applied, Skipped: r.Apply.Skipped, Conflicted: r.Apply.Conflicted,
		Denied: r.Apply.Denied, Branch: r.Branch,
	}
}

func isoHandle(iso tasks.CliIsolation) *delegate.IsolationHandle {
	return &delegate.IsolationHandle{
		Kind: iso.Kind, Cwd: iso.Cwd, SourceCwd: iso.SourceCwd, GitRoot: iso.GitRoot,
		WorktreePath: iso.WorktreePath, BaseBranch: iso.BaseBranch,
	}
}

// ReuseKey builds the session reuse key for a task and resolved run spec.
func ReuseKey(resolvePreset func(string) *tasks.CliPresetSpec, t tasks.Task, cwd string, spec *tasks.TaskRunSpec) string {
	if t.Origin.ConversationID == nil {
		return ""
	}
	cat := ""
	if t.Category != nil {
		cat = *t.Category
	}
	var run tasks.TaskRunSpec
	if spec != nil {
		run = *spec
	} else {
		resolved, ok := tasks.ResolveTaskRunSpec(resolvePreset, &t.Executor)
		if !ok {
			return ""
		}
		run = resolved
	}
	if run.Cli == "" {
		return ""
	}
	return delegate.ReuseKeyWithSource(*t.Origin.ConversationID, run.Cli, run.Source, run.AccountID, cwd, cat, run.Model, run.ReasoningEffort)
}

// RuneSlice truncates s to at most n runes.
func RuneSlice(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// InstalledClis returns sorted installed CLI ids from h.
func InstalledClis(h CliHarness) []string {
	out := []string{}
	for k, ok := range h.Bins() {
		if ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
