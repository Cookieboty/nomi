package swarm

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func workerIndexLocked(sess *Session, name string) int {
	for i := range sess.Workers {
		if strings.EqualFold(sess.Workers[i].Name, name) {
			return i
		}
	}
	return -1
}

func normalizeWorkerName(raw string, idx int) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" || out == "coordinator" || out == "all" || out == "user" || out == "system" {
		out = fmt.Sprintf("worker-%d", idx+1)
	}
	if len(out) > 24 {
		out = strings.Trim(out[:24], "-_")
	}
	return out
}

func normalizeRunnerSpecs(raw []RunnerSpec) []RunnerSpec {
	if len(raw) == 0 {
		return nil
	}
	out := make([]RunnerSpec, 0, len(raw))
	for _, r := range raw {
		cli := strings.ToLower(strings.TrimSpace(r.CLI))
		if cli == "" {
			continue
		}
		out = append(out, RunnerSpec{
			ID:              strings.TrimSpace(r.ID),
			Label:           strings.TrimSpace(r.Label),
			CLI:             cli,
			Source:          strings.TrimSpace(r.Source),
			AccountID:       strings.TrimSpace(r.AccountID),
			Model:           strings.TrimSpace(r.Model),
			ReasoningEffort: strings.TrimSpace(r.ReasoningEffort),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeRunnerSpecOverrides(base RunnerSpec, in AddWorkerInput) RunnerSpec {
	if v := strings.TrimSpace(in.Source); v != "" {
		base.Source = v
	}
	if v := strings.TrimSpace(in.AccountID); v != "" {
		base.AccountID = v
	}
	if v := strings.TrimSpace(in.Model); v != "" {
		base.Model = v
	}
	if v := strings.TrimSpace(in.ReasoningEffort); v != "" {
		base.ReasoningEffort = v
	}
	return base
}

func (s *Service) pickRunner(in AddWorkerInput, sess *Session) (RunnerSpec, error) {
	installed := s.installedCLIs()
	if len(installed) == 0 {
		return RunnerSpec{}, ErrNoCLI
	}
	has := func(id string) bool {
		for _, x := range installed {
			if x == id {
				return true
			}
		}
		return false
	}

	var usableRunners []RunnerSpec
	for _, r := range sess.PreferredRunners {
		cli := strings.ToLower(strings.TrimSpace(r.CLI))
		if cli != "" && !builtin.InteractiveOnly(cli) && has(cli) {
			cp := r
			cp.CLI = cli
			usableRunners = append(usableRunners, cp)
		}
	}

	req := strings.ToLower(strings.TrimSpace(in.CLI))
	if req != "" && !builtin.InteractiveOnly(req) && has(req) {
		var matched []RunnerSpec
		for _, r := range usableRunners {
			if r.CLI == req {
				matched = append(matched, r)
			}
		}
		if len(matched) > 0 {
			reqModel := strings.TrimSpace(in.Model)
			if reqModel != "" {
				for _, r := range matched {
					if r.Model == reqModel {
						return mergeRunnerSpecOverrides(r, in), nil
					}
				}
			}
			cliUsed := 0
			for _, w := range sess.Workers {
				if strings.EqualFold(w.CLI, req) {
					cliUsed++
				}
			}
			return mergeRunnerSpecOverrides(matched[cliUsed%len(matched)], in), nil
		}
		return mergeRunnerSpecOverrides(RunnerSpec{CLI: req}, in), nil
	}

	if len(usableRunners) > 0 {
		picked := usableRunners[len(sess.Workers)%len(usableRunners)]
		return mergeRunnerSpecOverrides(picked, in), nil
	}

	if s.d.RouteRunner != nil {
		kind := strings.ToLower(strings.TrimSpace(in.Kind))
		if kind == "" {
			roleLow := strings.ToLower(in.Role)
			switch {
			case strings.Contains(roleLow, "review") || strings.Contains(roleLow, "审"):
				kind = "review"
			case strings.Contains(roleLow, "research") || strings.Contains(roleLow, "调研") || strings.Contains(roleLow, "研究"):
				kind = "research"
			case strings.Contains(roleLow, "prd") || strings.Contains(roleLow, "文档"):
				kind = "prd"
			default:
				kind = "coding"
			}
		}
		if routed := s.d.RouteRunner(kind, strings.TrimSpace(in.Complexity)); routed != nil {
			rcli := strings.ToLower(strings.TrimSpace(routed.CLI))
			if rcli != "" && !builtin.InteractiveOnly(rcli) && has(rcli) {
				cp := *routed
				cp.CLI = rcli
				return mergeRunnerSpecOverrides(cp, in), nil
			}
		}
	}

	cliID, err := s.pickCLI(in.CLI, sess.PreferredCLIs, len(sess.Workers))
	if err != nil {
		return RunnerSpec{}, err
	}
	return mergeRunnerSpecOverrides(RunnerSpec{CLI: cliID}, in), nil
}

func (s *Service) pickCLI(requested string, preferred []string, workerCount int) (string, error) {
	installed := s.installedCLIs()
	if len(installed) == 0 {
		return "", ErrNoCLI
	}
	has := func(id string) bool {
		for _, x := range installed {
			if x == id {
				return true
			}
		}
		return false
	}
	req := strings.ToLower(strings.TrimSpace(requested))
	if req != "" && !builtin.InteractiveOnly(req) && has(req) {
		return req, nil
	}
	var usablePref []string
	for _, c := range preferred {
		lc := strings.ToLower(strings.TrimSpace(c))
		if lc != "" && !builtin.InteractiveOnly(lc) && has(lc) {
			usablePref = append(usablePref, lc)
		}
	}
	if len(usablePref) > 0 {
		return usablePref[workerCount%len(usablePref)], nil
	}
	var usableAll []string
	for _, c := range installed {
		if !builtin.InteractiveOnly(c) {
			usableAll = append(usableAll, c)
		}
	}
	if len(usableAll) == 0 {
		return "", ErrNoCLI
	}
	return usableAll[workerCount%len(usableAll)], nil
}

func (s *Service) installedCLIs() []string {
	if s.d.InstalledCLIs == nil {
		return nil
	}
	return s.d.InstalledCLIs()
}

func (s *Service) resolveSourceCwd(projectID string) string {
	if s.d.Desktop != nil && projectID != "" {
		if ws := s.d.Desktop.WorkspaceOf(projectID); !ws.Empty() && ws.Primary != "" {
			return ws.Primary
		}
	}
	if s.d.Harness != nil {
		if cwds := s.d.Harness.RecentCwds(); len(cwds) > 0 && cwds[0] != "" {
			return cwds[0]
		}
	}
	if s.d.DefaultCwd != nil {
		return s.d.DefaultCwd()
	}
	return ""
}

// AddWorker 向活跃蜂群添加一位具名成员，创建其隔离工作区（或继承主目录）与隐藏子任务标签，并异步发轮启动。
func (s *Service) AddWorker(ctx context.Context, swarmID string, in AddWorkerInput) (*Worker, error) {
	if s.d.Harness == nil {
		return nil, fmt.Errorf("harness unavailable")
	}
	brief := strings.TrimSpace(in.Brief)
	if brief == "" {
		return nil, fmt.Errorf("worker brief is required")
	}
	mode := in.WorkspaceMode
	if mode != WorkspaceWorktree {
		mode = WorkspaceInherit
	}
	role := strings.TrimSpace(in.Role)
	if role == "" {
		role = "协作工程师"
	}

	s.mu.Lock()
	sess := s.sessionLocked(swarmID)
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if sess.Status != StatusActive {
		s.mu.Unlock()
		return nil, fmt.Errorf("swarm is not active (status=%s)", sess.Status)
	}
	if len(sess.Workers) >= MaxWorkersPerSwarm {
		s.mu.Unlock()
		return nil, fmt.Errorf("swarm reached maximum worker count (%d)", MaxWorkersPerSwarm)
	}
	name := normalizeWorkerName(in.Name, len(sess.Workers))
	for workerIndexLocked(sess, name) >= 0 {
		name = fmt.Sprintf("%s-%d", name, len(sess.Workers)+1)
	}
	spec, err := s.pickRunner(in, sess)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	cliID := spec.CLI
	projectID := sess.ProjectID
	goal := sess.Goal
	title := sess.Title
	var peers []string
	for _, w := range sess.Workers {
		peers = append(peers, fmt.Sprintf("@%s (%s / %s)", w.Name, w.Role, w.CLI))
	}
	hasSiblingSwarm := false
	for _, other := range s.sessions {
		if other == nil || other.ID == sess.ID {
			continue
		}
		if other.Status == StatusActive || other.Status == StatusPaused || other.Status == StatusMerging {
			if projectID != "" && other.ProjectID == projectID {
				hasSiblingSwarm = true
				break
			}
		}
	}
	s.mu.Unlock()

	sourceCwd := s.resolveSourceCwd(projectID)
	// 若同工作区已存在另一个活跃独立蜂群且本次并非明确只读，自动升格为独立 Git Worktree 防止多蜂群互踩工作区。
	if mode != WorkspaceWorktree && hasSiblingSwarm {
		kindLow := strings.ToLower(strings.TrimSpace(in.Kind))
		roleLow := strings.ToLower(role + " " + brief)
		explicitReadOnly := kindLow == "review" || kindLow == "research" ||
			strings.Contains(roleLow, "只读") || strings.Contains(roleLow, "read-only")
		if !explicitReadOnly && sourceCwd != "" {
			mode = WorkspaceWorktree
		}
	}
	requestedMode := mode
	workCwd := sourceCwd
	var worktreePath, gitRoot, branch, degradeReason string
	worktreeDegraded := false
	if mode == WorkspaceWorktree {
		if sourceCwd == "" {
			mode = WorkspaceInherit
			worktreeDegraded = true
			degradeReason = "未解析到可用项目工作目录"
		} else {
			taskKey := fmt.Sprintf("swarm-%s-%s", shortID(swarmID), name)
			iso, isoErr := delegate.PrepareWorktreeAtHead(sourceCwd, taskKey, "蜂群成员 "+name+" 的隔离 worktree：")
			if isoErr == nil && iso != nil {
				workCwd = iso.Cwd
				gitRoot = iso.GitRoot
				if iso.Kind == delegate.IsoWorktree {
					worktreePath = iso.WorktreePath
					branch = iso.BaseBranch
				} else {
					// 非 git 仓库或空仓库无法建立 worktree，降级记录为 inherit
					mode = WorkspaceInherit
					worktreeDegraded = true
					degradeReason = "源目录不是可隔离的 Git 仓库"
				}
			} else {
				mode = WorkspaceInherit
				worktreeDegraded = true
				if isoErr != nil {
					degradeReason = isoErr.Error()
				} else {
					degradeReason = "创建隔离 worktree 失败"
				}
			}
		}
	}

	permMode := delegate.DelegatePermissionMode(cliID)
	if mode == WorkspaceInherit && strings.Contains(strings.ToLower(role+brief), "只读") {
		permMode = "plan"
	}
	if builtin.InteractiveOnly(cliID) {
		permMode = "auto"
	}

	tabTitle := fmt.Sprintf("蜂群 · %s", name)
	if role != "" {
		tabTitle = fmt.Sprintf("蜂群 · %s（%s）", name, role)
	}
	activate := false
	tabOpts := harness.CreateTabOpts{
		Backend:         cliID,
		Source:          spec.Source,
		AccountID:       spec.AccountID,
		Cwd:             workCwd,
		ProjectID:       projectID,
		Title:           tabTitle,
		ModelOverride:   spec.Model,
		ReasoningEffort: spec.ReasoningEffort,
		PermissionMode:  permMode,
		Activate:        &activate,
		SwarmID:         swarmID,
		SwarmWorker:     name,
		Delegation: &harness.TabDelegationOpts{
			CallID:   "swarm-" + clisdk.RandomUUID(),
			TaskID:   "swarm:" + swarmID + ":" + name,
			Goal:     brief,
			ReuseKey: "swarm:" + swarmID + ":" + name,
		},
	}
	tabObj, err := s.d.Harness.CreateTab(tabOpts)
	if err != nil {
		if worktreePath != "" && gitRoot != "" {
			delegate.ReleaseIsolation(&delegate.IsolationHandle{Kind: delegate.IsoWorktree, WorktreePath: worktreePath, GitRoot: gitRoot}, nil)
		}
		return nil, err
	}
	tabID := util.Str(tabObj.Get("id"))
	model := util.Str(tabObj.Get("modelOverride"))
	if model == "" {
		model = spec.Model
	}

	now := s.nowMs()
	worker := Worker{
		Name:                   name,
		Role:                   role,
		CLI:                    cliID,
		Source:                 spec.Source,
		AccountID:              spec.AccountID,
		Model:                  model,
		ReasoningEffort:        spec.ReasoningEffort,
		WorkspaceMode:          mode,
		RequestedWorkspaceMode: requestedMode,
		WorktreeDegraded:       worktreeDegraded,
		DegradeReason:          degradeReason,
		Status:                 WorkerWorking,
		TabID:                  tabID,
		WorktreePath:           worktreePath,
		SourceCwd:              sourceCwd,
		GitRoot:                gitRoot,
		Branch:                 branch,
		Brief:                  brief,
		ChangedFiles:           []string{},
		UpdatedAt:              now,
	}

	cliModelLabel := cliID
	if model != "" {
		cliModelLabel = cliID + "/" + model
	}

	s.mu.Lock()
	sess = s.sessionLocked(swarmID)
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	sess.Workers = append(sess.Workers, worker)
	s.tabToSwarm[tabID] = tabRef{swarmID: swarmID, workerName: name}
	seq := len(sess.Board) + 1
	sess.Board = append(sess.Board, BoardPost{
		ID:               clisdk.RandomUUID(),
		Seq:              seq,
		SwarmID:          swarmID,
		From:             "coordinator",
		Mentions:         []string{name},
		TriggeredWorkers: []string{name},
		Kind:             KindBrief,
		Content:          fmt.Sprintf("已指派 @%s（%s · %s · %s）：%s", name, role, cliModelLabel, mode, brief),
		CreatedAt:        now,
	})
	if worktreeDegraded {
		sess.Board = append(sess.Board, BoardPost{
			ID:        clisdk.RandomUUID(),
			Seq:       len(sess.Board) + 1,
			SwarmID:   swarmID,
			From:      "system",
			Mentions:  []string{"coordinator"},
			Kind:      KindSystem,
			Content:   fmt.Sprintf("成员 @%s 无法创建隔离 worktree（%s），已降级为 inherit，其改动不会被 swarm_merge 自动合并。", name, degradeReason),
			CreatedAt: now,
		})
	}
	sess.UpdatedAt = now
	s.persistLocked(sess)
	snap := cloneSession(sess)
	s.mu.Unlock()

	s.emitChanged(snap)

	prompt := buildWorkerInitialPrompt(title, goal, name, role, mode, worktreeDegraded, brief, peers)
	go s.dispatchWorkerTurn(wakeupTarget{
		swarmID:    swarmID,
		workerName: name,
		tabID:      tabID,
		prompt:     prompt,
	})

	cp := worker
	return &cp, nil
}

func buildWorkerInitialPrompt(title, goal, name, role, mode string, worktreeDegraded bool, brief string, peers []string) string {
	peerText := "暂无其他成员"
	if len(peers) > 0 {
		peerText = strings.Join(peers, "、")
	}
	modeNote := "你当前直接在项目主目录中运行，如为只读审查请不要修改代码。"
	if mode == WorkspaceWorktree {
		modeNote = "你当前运行在独立的 Git Worktree 隔离目录中，可放心编辑并运行测试，最终由主控统一合并。"
	} else if worktreeDegraded {
		modeNote = "注意：由于源工作目录无法直接建立根级 worktree，你已被降级为 inherit（共享工作区）。请勿在子目录自行创建未跟踪的 git worktree；若你在子仓库另开了分支，务必在汇报中写明仓库路径与分支名。"
	}
	return fmt.Sprintf(
		"你正在参与 Nomi 蜂群协作「%s」。\n"+
			"- 你的身份：@%s（角色：%s）\n"+
			"- 协作队友：%s；主控：@coordinator\n"+
			"- 总目标：%s\n"+
			"- 工作目录策略：%s\n\n"+
			"你的具体任务：\n%s\n\n"+
			"协作规范：\n"+
			"1. 需要了解队友最新进展时，调用 MCP 工具 `swarm_read_board`。\n"+
			"2. 需请求队友协助、提交审查意见或打回修改时，调用 `swarm_post_message` 并在内容里写 `@成员名`。\n"+
			"3. 完成全部负责部分后，务必调用 `swarm_report_done` 提交清晰总结与改动文件列表（不要空口汇报）。",
		title, name, role, peerText, goal, modeNote, brief,
	)
}

// OnTabFinished 监听 Harness 轮次结束事件，自动刷新蜂群成员状态、轮次、用量、改动文件及兜底消息板汇报。
func (s *Service) OnTabFinished(tabID string, ok bool, text, errText string) {
	s.mu.Lock()
	ref, exists := s.tabToSwarm[tabID]
	if !exists {
		s.mu.Unlock()
		return
	}
	sess := s.sessionLocked(ref.swarmID)
	if sess == nil {
		s.mu.Unlock()
		return
	}
	idx := workerIndexLocked(sess, ref.workerName)
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	cwd := sess.Workers[idx].WorktreePath
	if cwd == "" {
		cwd = sess.Workers[idx].SourceCwd
	}
	createdAt := sess.CreatedAt
	workerModel := sess.Workers[idx].Model
	s.mu.Unlock()

	var changed []string
	if cwd != "" {
		if files := delegate.GitChanged(cwd); len(files) > 0 {
			for _, f := range files {
				if !strings.HasPrefix(filepath.ToSlash(f), ".nomi-delegate/") {
					changed = append(changed, f)
				}
			}
		}
	}
	var tabUsage *Usage
	if s.d.TabUsageInWindow != nil && createdAt > 0 {
		tabUsage = s.d.TabUsageInWindow(tabID, workerModel, createdAt-60_000, s.nowMs()+60_000)
	}
	if tabUsage == nil && s.d.Harness != nil {
		tabUsage = s.d.Harness.LastTabUsage(tabID)
	}

	s.mu.Lock()
	sess = s.sessionLocked(ref.swarmID)
	if sess == nil {
		s.mu.Unlock()
		return
	}
	idx = workerIndexLocked(sess, ref.workerName)
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	now := s.nowMs()
	w := &sess.Workers[idx]
	prevTurns := w.Turns
	w.Turns++
	sess.TotalTurns++
	if changed != nil {
		w.ChangedFiles = changed
	}
	if tabUsage != nil {
		w.Usage = tabUsage
		recomputeSessionUsageLocked(sess)
	}
	summary := strings.TrimSpace(text)
	if len([]rune(summary)) > 400 {
		summary = string([]rune(summary)[:400]) + "…"
	}
	if summary != "" {
		w.Summary = summary
	}
	switch {
	case !ok && strings.Contains(strings.ToLower(errText), "stopped"):
		w.Status = WorkerStopped
		w.Error = errText
	case !ok:
		w.Status = WorkerError
		w.Error = errText
	default:
		if w.Status == WorkerWorking || w.Status == WorkerQueued {
			w.Status = WorkerWaiting
		}
		w.Error = ""
	}
	w.UpdatedAt = now
	sess.UpdatedAt = now

	// 若本轮结束后该成员没有主动通过 swarm_post_message/swarm_report_done 发过言，兜底记一条摘要到消息板。
	hasRecentPost := false
	for i := len(sess.Board) - 1; i >= 0; i-- {
		p := sess.Board[i]
		if p.From == w.Name && p.CreatedAt >= now-60_000 && prevTurns == w.Turns-1 {
			hasRecentPost = true
			break
		}
	}
	if !hasRecentPost && (summary != "" || w.Error != "") {
		msg := summary
		kind := KindUpdate
		if w.Error != "" {
			msg = "执行异常：" + w.Error
			kind = KindSystem
		}
		sess.Board = append(sess.Board, BoardPost{
			ID:        clisdk.RandomUUID(),
			Seq:       len(sess.Board) + 1,
			SwarmID:   sess.ID,
			From:      w.Name,
			Mentions:  []string{"coordinator"},
			Kind:      kind,
			Content:   msg,
			CreatedAt: now,
		})
	}
	s.persistLocked(sess)
	snap := s.snapshotWithOverlapsLocked(sess)
	s.mu.Unlock()
	s.emitChanged(snap)
	s.drainPendingWakeup(tabID)
}

func recomputeSessionUsageLocked(sess *Session) {
	var total Usage
	var has bool
	for _, w := range sess.Workers {
		if w.Usage == nil {
			continue
		}
		has = true
		total.InputTokens += w.Usage.InputTokens
		total.OutputTokens += w.Usage.OutputTokens
		total.CacheReadTokens += w.Usage.CacheReadTokens
		total.CacheWriteTokens += w.Usage.CacheWriteTokens
		total.CostUsd += w.Usage.CostUsd
	}
	if has {
		sess.Usage = &total
	}
}

func shortID(id string) string {
	s := strings.ReplaceAll(id, "-", "")
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

// PauseAll 一键冻结当前蜂群的所有运行中成员进程树。
func (s *Service) PauseAll(swarmID string) (*Session, error) {
	type freezeTarget struct {
		name, tabID string
	}
	var targets []freezeTarget
	s.mu.Lock()
	sess := s.sessionLocked(swarmID)
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	for _, w := range sess.Workers {
		if w.TabID != "" && (w.Status == WorkerWorking || w.Status == WorkerQueued) {
			targets = append(targets, freezeTarget{name: w.Name, tabID: w.TabID})
		}
	}
	s.mu.Unlock()

	if s.d.Harness != nil {
		for _, t := range targets {
			pids := s.d.Harness.TabPids(t.tabID)
			s.d.Harness.FreezeTab(t.tabID, pids, "user")
		}
	}

	s.mu.Lock()
	sess = s.sessionLocked(swarmID)
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	now := s.nowMs()
	sess.Status = StatusPaused
	for _, t := range targets {
		if idx := workerIndexLocked(sess, t.name); idx >= 0 {
			sess.Workers[idx].Status = WorkerPaused
			sess.Workers[idx].UpdatedAt = now
		}
	}
	sess.Board = append(sess.Board, BoardPost{
		ID:        clisdk.RandomUUID(),
		Seq:       len(sess.Board) + 1,
		SwarmID:   swarmID,
		From:      "system",
		Mentions:  []string{},
		Kind:      KindSystem,
		Content:   "已暂停全部运行中的蜂群成员。",
		CreatedAt: now,
	})
	sess.UpdatedAt = now
	s.persistLocked(sess)
	snap := cloneSession(sess)
	s.mu.Unlock()

	s.emitChanged(snap)
	return snap, nil
}

// ResumeAll 一键恢复被暂停的蜂群成员。
func (s *Service) ResumeAll(swarmID string) (*Session, error) {
	type thawTarget struct {
		name, tabID string
	}
	var targets []thawTarget
	s.mu.Lock()
	sess := s.sessionLocked(swarmID)
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	for _, w := range sess.Workers {
		if w.TabID != "" && w.Status == WorkerPaused {
			targets = append(targets, thawTarget{name: w.Name, tabID: w.TabID})
		}
	}
	s.mu.Unlock()

	if s.d.Harness != nil {
		for _, t := range targets {
			s.d.Harness.ThawTab(t.tabID)
		}
	}

	s.mu.Lock()
	sess = s.sessionLocked(swarmID)
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	now := s.nowMs()
	sess.Status = StatusActive
	for _, t := range targets {
		if idx := workerIndexLocked(sess, t.name); idx >= 0 {
			sess.Workers[idx].Status = WorkerWorking
			sess.Workers[idx].UpdatedAt = now
		}
	}
	sess.Board = append(sess.Board, BoardPost{
		ID:        clisdk.RandomUUID(),
		Seq:       len(sess.Board) + 1,
		SwarmID:   swarmID,
		From:      "system",
		Mentions:  []string{},
		Kind:      KindSystem,
		Content:   "已恢复全部暂停的蜂群成员。",
		CreatedAt: now,
	})
	sess.UpdatedAt = now
	s.persistLocked(sess)
	snap := cloneSession(sess)
	s.mu.Unlock()

	s.emitChanged(snap)
	return snap, nil
}

// Stop 停止单个成员（workerName != ""）或结束整个蜂群。
func (s *Service) Stop(swarmID, workerName string) (*Session, error) {
	var cancelTabs []string
	var revokeTabs []string

	s.mu.Lock()
	sess := s.sessionLocked(swarmID)
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	now := s.nowMs()
	target := strings.TrimSpace(workerName)
	if target != "" {
		idx := workerIndexLocked(sess, target)
		if idx < 0 {
			s.mu.Unlock()
			return nil, ErrNotFound
		}
		w := &sess.Workers[idx]
		if w.TabID != "" {
			cancelTabs = append(cancelTabs, w.TabID)
			revokeTabs = append(revokeTabs, w.TabID)
			s.clearTabWakeupsLocked(w.TabID)
		}
		w.Status = WorkerStopped
		w.UpdatedAt = now
		sess.Board = append(sess.Board, BoardPost{
			ID:        clisdk.RandomUUID(),
			Seq:       len(sess.Board) + 1,
			SwarmID:   swarmID,
			From:      "system",
			Mentions:  []string{},
			Kind:      KindSystem,
			Content:   fmt.Sprintf("成员 @%s 已停止。", w.Name),
			CreatedAt: now,
		})
	} else {
		sess.Status = StatusStopped
		sess.EndedAt = &now
		s.clearSessionWakeupsLocked(sess)
		for i := range sess.Workers {
			w := &sess.Workers[i]
			if w.TabID != "" {
				if w.Status == WorkerWorking || w.Status == WorkerQueued || w.Status == WorkerPaused {
					cancelTabs = append(cancelTabs, w.TabID)
				}
				revokeTabs = append(revokeTabs, w.TabID)
			}
			if w.Status != WorkerDone && w.Status != WorkerError {
				w.Status = WorkerStopped
				w.UpdatedAt = now
			}
		}
		sess.Board = append(sess.Board, BoardPost{
			ID:        clisdk.RandomUUID(),
			Seq:       len(sess.Board) + 1,
			SwarmID:   swarmID,
			From:      "system",
			Mentions:  []string{},
			Kind:      KindSystem,
			Content:   "蜂群已停止，消息板与改动文件保留供查看。",
			CreatedAt: now,
		})
	}
	sess.UpdatedAt = now
	s.persistLocked(sess)
	snap := cloneSession(sess)
	s.mu.Unlock()

	if s.d.Harness != nil {
		for _, tid := range cancelTabs {
			s.d.Harness.CancelTab(tid)
		}
	}
	if s.d.Mcp != nil {
		for _, tid := range revokeTabs {
			s.d.Mcp.Revoke(tid)
		}
	}

	s.emitChanged(snap)
	return snap, nil
}
