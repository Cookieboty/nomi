package swarm

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
)

type tabRef struct {
	swarmID    string
	workerName string
}

type pendingProposal struct {
	proposal Proposal
	ch       chan proposalReply
}

type proposalReply struct {
	accept           bool
	preferredCLIs    []string
	preferredRunners []RunnerSpec
}

type joinableMeta struct {
	Enabled    bool   `json:"enabled"`
	RolePrompt string `json:"rolePrompt,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type Service struct {
	d             Deps
	mu            sync.Mutex
	sessions      map[string]*Session
	byConv        map[string]string
	tabToSwarm    map[string]tabRef
	proposals     map[string]*pendingProposal
	notifications []Notification
	joinables     map[string]joinableMeta
	consults      []ConsultRecord
	convHopDepth  map[string]int
}

func New(d Deps) *Service {
	s := &Service{
		d:            d,
		sessions:     map[string]*Session{},
		byConv:       map[string]string{},
		tabToSwarm:   map[string]tabRef{},
		proposals:    map[string]*pendingProposal{},
		joinables:    map[string]joinableMeta{},
		convHopDepth: map[string]int{},
	}
	s.loadFromDisk()
	return s
}

func (s *Service) nowMs() int64 {
	if s.d.Now != nil {
		return s.d.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

// Start 在指定会话启动一个活跃蜂群。
func (s *Service) Start(in StartInput) (*Session, error) {
	convID := strings.TrimSpace(in.ConversationID)
	goal := strings.TrimSpace(in.Goal)
	if convID == "" || goal == "" {
		return nil, fmt.Errorf("conversationId and goal are required")
	}
	if len(s.installedCLIs()) == 0 && s.d.InstalledCLIs != nil {
		return nil, ErrNoCLI
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		r := []rune(strings.SplitN(goal, "\n", 2)[0])
		if len(r) > 48 {
			title = string(r[:48]) + "…"
		} else {
			title = string(r)
		}
	}

	s.mu.Lock()
	if prevID := s.byConv[convID]; prevID != "" {
		if prev := s.sessions[prevID]; prev != nil &&
			(prev.Status == StatusActive || prev.Status == StatusPaused || prev.Status == StatusMerging) {
			s.mu.Unlock()
			return nil, ErrAlreadyActive
		}
	}
	now := s.nowMs()
	id := "swarm_" + clisdk.RandomUUID()
	prefs := make([]string, 0, len(in.PreferredCLIs))
	seenPref := map[string]bool{}
	for _, c := range in.PreferredCLIs {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" && !seenPref[c] {
			seenPref[c] = true
			prefs = append(prefs, c)
		}
	}
	runners := normalizeRunnerSpecs(in.PreferredRunners)
	for _, r := range runners {
		if !seenPref[r.CLI] {
			seenPref[r.CLI] = true
			prefs = append(prefs, r.CLI)
		}
	}
	var linkedPeers []LinkedPeer
	seenLinked := map[string]bool{}
	for _, pid := range in.LinkedPeerIDs {
		pid = strings.TrimSpace(pid)
		if pid == "" || pid == convID || seenLinked[pid] {
			continue
		}
		seenLinked[pid] = true
		pt := pid
		if meta := s.lookupConversation(pid); meta != nil && strings.TrimSpace(meta.Title) != "" {
			pt = strings.TrimSpace(meta.Title)
		}
		linkedPeers = append(linkedPeers, LinkedPeer{
			ConversationID: pid,
			Title:          pt,
		})
	}
	sess := &Session{
		ID:               id,
		ConversationID:   convID,
		ProjectID:        strings.TrimSpace(in.ProjectID),
		Title:            title,
		Goal:             goal,
		Status:           StatusActive,
		PreferredCLIs:    prefs,
		PreferredRunners: runners,
		LinkedPeers:      linkedPeers,
		MaxReviewRounds:  DefaultMaxReviewRounds,
		Workers:          []Worker{},
		Board: []BoardPost{
			{
				ID:        clisdk.RandomUUID(),
				Seq:       1,
				SwarmID:   id,
				From:      "system",
				Mentions:  []string{},
				Kind:      KindSystem,
				Content:   fmt.Sprintf("蜂群「%s」已启动，等待主控拆解任务并指派成员。", title),
				CreatedAt: now,
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.sessions[id] = sess
	s.byConv[convID] = id
	s.persistLocked(sess)
	snap := cloneSession(sess)
	s.mu.Unlock()

	s.emitChanged(snap)
	return snap, nil
}

// Get 按 ID 取蜂群快照。
func (s *Service) Get(swarmID string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotWithOverlapsLocked(s.sessions[swarmID])
}

// GetByConversation 获取指定会话最近一次关联的蜂群快照。
func (s *Service) GetByConversation(conversationID string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.byConv[strings.TrimSpace(conversationID)]
	if id == "" {
		return nil
	}
	return s.snapshotWithOverlapsLocked(s.sessions[id])
}

func sameScopeForOverlap(a, b *Session) bool {
	if a.ProjectID != "" && b.ProjectID != "" {
		return a.ProjectID == b.ProjectID
	}
	if a.ProjectID != "" || b.ProjectID != "" {
		return false
	}
	aCwd := sessionSourceCwd(a)
	bCwd := sessionSourceCwd(b)
	return aCwd != "" && bCwd != "" && filepath.Clean(aCwd) == filepath.Clean(bCwd)
}

func sessionSourceCwd(sess *Session) string {
	for _, w := range sess.Workers {
		if w.SourceCwd != "" {
			return w.SourceCwd
		}
	}
	return ""
}

func sessionChangedFilesMap(sess *Session) map[string]bool {
	m := map[string]bool{}
	for _, w := range sess.Workers {
		for _, f := range w.ChangedFiles {
			clean := filepath.ToSlash(strings.TrimSpace(f))
			if clean != "" {
				m[clean] = true
			}
		}
	}
	return m
}

func (s *Service) snapshotWithOverlapsLocked(src *Session) *Session {
	snap := cloneSession(src)
	if snap == nil {
		return nil
	}
	overlaps := s.computeOverlapsLocked(src)
	if len(overlaps) > 0 {
		snap.OverlappingSwarms = overlaps
	}
	return snap
}

func (s *Service) computeOverlapsLocked(sess *Session) []FileOverlap {
	if sess == nil || (sess.Status != StatusActive && sess.Status != StatusPaused && sess.Status != StatusMerging) {
		return nil
	}
	mine := sessionChangedFilesMap(sess)
	if len(mine) == 0 {
		return nil
	}
	linked := map[string]bool{}
	for _, lp := range sess.LinkedPeers {
		linked[lp.ConversationID] = true
	}
	var out []FileOverlap
	for _, other := range s.sessions {
		if other == nil || other.ID == sess.ID {
			continue
		}
		if other.Status != StatusActive && other.Status != StatusPaused && other.Status != StatusMerging {
			continue
		}
		if linked[other.ConversationID] || !sameScopeForOverlap(sess, other) {
			continue
		}
		their := sessionChangedFilesMap(other)
		var common []string
		for f := range mine {
			if their[f] {
				common = append(common, f)
			}
		}
		if len(common) > 0 {
			out = append(out, FileOverlap{
				SwarmID:        other.ID,
				ConversationID: other.ConversationID,
				Title:          other.Title,
				Files:          common,
			})
		}
	}
	return out
}

// HasActiveForConversation 判断指定会话是否处于活跃/暂停/合并中的蜂群。
func (s *Service) HasActiveForConversation(conversationID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.byConv[strings.TrimSpace(conversationID)]
	if id == "" {
		return false
	}
	sess := s.sessions[id]
	return sess != nil && (sess.Status == StatusActive || sess.Status == StatusPaused || sess.Status == StatusMerging)
}

// List 返回全部蜂群的紧凑摘要（按更新时间倒序）。
func (s *Service) List() []Summary {
	s.mu.Lock()
	out := make([]Summary, 0, len(s.sessions))
	for _, sess := range s.sessions {
		out = append(out, summarizeSession(sess))
	}
	s.mu.Unlock()
	sortSummaries(out)
	return out
}

// ScopeForTab 返回某个 CLI 标签所属的 (swarmID, workerName)；非蜂群标签返回 ("", "", false)。
func (s *Service) ScopeForTab(tabID string) (swarmID, workerName string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref, exists := s.tabToSwarm[tabID]
	if !exists {
		return "", "", false
	}
	return ref.swarmID, ref.workerName, true
}

// Propose 由 Nomi 在普通对话中主动提议升级为蜂群，并阻塞等待用户点击确认、拒绝、取消或超时。
func (s *Service) Propose(ctx context.Context, in ProposalInput) (accepted bool, sess *Session, err error) {
	convID := strings.TrimSpace(in.ConversationID)
	goal := strings.TrimSpace(in.Goal)
	if convID == "" || goal == "" {
		return false, nil, fmt.Errorf("conversationId and goal are required")
	}
	if s.HasActiveForConversation(convID) {
		return true, s.GetByConversation(convID), nil
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "蜂群协作方案"
	}
	prop := Proposal{
		ProposalID:       "prop_" + clisdk.RandomUUID(),
		ConversationID:   convID,
		ProjectID:        strings.TrimSpace(in.ProjectID),
		Title:            title,
		Goal:             goal,
		Summary:          strings.TrimSpace(in.Summary),
		SuggestedWorkers: append([]ProposedWorker(nil), in.SuggestedWorkers...),
		Status:           "pending",
		CreatedAt:        s.nowMs(),
	}
	if prop.SuggestedWorkers == nil {
		prop.SuggestedWorkers = []ProposedWorker{}
	}
	ch := make(chan proposalReply, 1)
	s.mu.Lock()
	s.proposals[prop.ProposalID] = &pendingProposal{proposal: prop, ch: ch}
	s.mu.Unlock()

	if s.d.Events != nil {
		s.d.Events.Publish("swarm.proposal", prop)
	}

	timer := time.NewTimer(ProposalTimeout)
	defer timer.Stop()

	var reply proposalReply
	var status string
	select {
	case reply = <-ch:
		if reply.accept {
			status = "accepted"
		} else {
			status = "declined"
		}
	case <-ctx.Done():
		status = "declined"
	case <-timer.C:
		status = "expired"
	}

	s.mu.Lock()
	p := s.proposals[prop.ProposalID]
	delete(s.proposals, prop.ProposalID)
	s.mu.Unlock()

	if p != nil {
		doneProp := p.proposal
		doneProp.Status = status
		if s.d.Events != nil {
			s.d.Events.Publish("swarm.proposal", doneProp)
		}
	}

	if status != "accepted" {
		return false, nil, nil
	}
	created, err := s.Start(StartInput{
		ConversationID:   prop.ConversationID,
		ProjectID:        prop.ProjectID,
		Title:            prop.Title,
		Goal:             prop.Goal,
		PreferredCLIs:    reply.preferredCLIs,
		PreferredRunners: reply.preferredRunners,
	})
	if err != nil {
		return false, nil, err
	}
	return true, created, nil
}

// RespondProposal 接收前端用户的接受/拒绝操作并唤醒等待中的 Propose。
func (s *Service) RespondProposal(proposalID string, accept bool, preferredCLIs []string, preferredRunners []RunnerSpec) (bool, *Session, error) {
	s.mu.Lock()
	p := s.proposals[strings.TrimSpace(proposalID)]
	if p == nil {
		s.mu.Unlock()
		return false, nil, ErrNotFound
	}
	prop := p.proposal
	s.mu.Unlock()

	if !accept {
		select {
		case p.ch <- proposalReply{accept: false}:
		default:
		}
		return false, nil, nil
	}

	select {
	case p.ch <- proposalReply{accept: true, preferredCLIs: preferredCLIs, preferredRunners: preferredRunners}:
	default:
	}

	// 等待 Propose 创建会话落地（短暂轮询以确保响应即刻返回最新快照）
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cur := s.GetByConversation(prop.ConversationID); cur != nil && cur.Status == StatusActive {
			return true, cur, nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return true, s.GetByConversation(prop.ConversationID), nil
}

// ReportDone 由成员通过 nomi-swarm MCP 调用，记录完成状态、改动文件并在消息板通知 @coordinator。
func (s *Service) ReportDone(swarmID, workerName, summary string, changedFiles []string) (*BoardPost, error) {
	s.mu.Lock()
	sess := s.sessions[swarmID]
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	idx := workerIndexLocked(sess, workerName)
	if idx < 0 {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	now := s.nowMs()
	w := &sess.Workers[idx]
	w.Status = WorkerDone
	if strings.TrimSpace(summary) != "" {
		w.Summary = strings.TrimSpace(summary)
	}
	if len(changedFiles) > 0 {
		w.ChangedFiles = append([]string(nil), changedFiles...)
	}
	w.UpdatedAt = now
	sess.UpdatedAt = now
	s.persistLocked(sess)
	s.mu.Unlock()

	msg := strings.TrimSpace(summary)
	if msg == "" {
		msg = "已完成负责部分。"
	}
	if len(changedFiles) > 0 {
		msg += "\n改动文件：" + strings.Join(changedFiles, ", ")
	}
	return s.PostMessage(swarmID, workerName, KindUpdate, "@coordinator "+msg, []string{"coordinator"})
}

// MergeWorktrees 在创建合并前检查点后，逐个将 worktree 成员的改动安全合入主工作区。
func (s *Service) MergeWorktrees(ctx context.Context, swarmID string) (*MergeResult, error) {
	s.mu.Lock()
	sess := s.sessions[swarmID]
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	prevStatus := sess.Status
	sess.Status = StatusMerging
	sess.UpdatedAt = s.nowMs()
	projectID := sess.ProjectID
	convID := sess.ConversationID
	workers := append([]Worker(nil), sess.Workers...)
	s.persistLocked(sess)
	snap := cloneSession(sess)
	s.mu.Unlock()
	s.emitChanged(snap)

	var mainCwd string
	for _, w := range workers {
		if w.SourceCwd != "" {
			mainCwd = w.SourceCwd
			break
		}
	}
	if mainCwd == "" {
		mainCwd = s.resolveSourceCwd(projectID)
	}

	var checkpointID string
	if s.d.Checkpoint != nil && convID != "" && mainCwd != "" {
		if cid, cErr := s.d.Checkpoint.Capture(ctx, "conv:"+convID, "swarm-merge-"+shortID(swarmID), mainCwd); cErr == nil {
			checkpointID = cid
		}
	}

	mayWrite := func(dest string) bool {
		if s.d.Desktop == nil {
			return true
		}
		if projectID != "" {
			ws := s.d.Desktop.WorkspaceOf(projectID)
			if !ws.Empty() {
				return s.d.Desktop.GuardIn(ws, dest, "write", true).OK
			}
		}
		return s.d.Desktop.Guard(dest, "write", true).OK
	}

	mergedSet := map[string]bool{}
	conflictedSet := map[string]bool{}
	var mergedList, conflictedList []string
	var releaseTargets []*delegate.IsolationHandle

	for _, w := range workers {
		if w.WorkspaceMode != WorkspaceWorktree || w.WorktreePath == "" || w.GitRoot == "" {
			continue
		}
		changed := delegate.GitChanged(w.WorktreePath)
		var cleanChanged []string
		for _, f := range changed {
			if !strings.HasPrefix(filepath.ToSlash(f), ".nomi-delegate/") {
				cleanChanged = append(cleanChanged, f)
			}
		}
		h := &delegate.IsolationHandle{
			Kind:         delegate.IsoWorktree,
			Cwd:          w.WorktreePath,
			SourceCwd:    w.SourceCwd,
			GitRoot:      w.GitRoot,
			WorktreePath: w.WorktreePath,
			BaseBranch:   w.Branch,
		}
		if len(cleanChanged) == 0 {
			releaseTargets = append(releaseTargets, h)
			continue
		}
		ar := delegate.ApplyWorktreeToMain(h, cleanChanged, mayWrite)
		for _, f := range ar.Applied {
			if !mergedSet[f] {
				mergedSet[f] = true
				mergedList = append(mergedList, f)
			}
		}
		hasProblem := false
		for _, f := range append(append(append([]string{}, ar.Conflicted...), ar.Denied...), ar.Skipped...) {
			hasProblem = true
			if !conflictedSet[f] {
				conflictedSet[f] = true
				conflictedList = append(conflictedList, f)
			}
		}
		if !hasProblem {
			releaseTargets = append(releaseTargets, h)
		}
	}

	for _, h := range releaseTargets {
		delegate.ReleaseIsolation(h, nil)
	}

	ok := len(conflictedList) == 0
	var summary string
	if ok {
		if len(mergedList) == 0 {
			summary = "已完成蜂群收口（无额外 worktree 文件改动需要合并）。"
		} else {
			summary = fmt.Sprintf("已将 %d 个改动文件合并到主工作区：%s", len(mergedList), strings.Join(mergedList, ", "))
		}
	} else {
		summary = fmt.Sprintf("已合并 %d 个文件，另有 %d 个文件存在冲突或未获授权（已保留原 worktree）：%s",
			len(mergedList), len(conflictedList), strings.Join(conflictedList, ", "))
	}

	s.mu.Lock()
	sess = s.sessions[swarmID]
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	now := s.nowMs()
	sess.MergedFiles = mergedList
	sess.ConflictedFiles = conflictedList
	if ok {
		sess.Status = StatusDone
		sess.EndedAt = &now
		for i := range sess.Workers {
			if sess.Workers[i].Status == WorkerWaiting || sess.Workers[i].Status == WorkerWorking {
				sess.Workers[i].Status = WorkerDone
				sess.Workers[i].UpdatedAt = now
			}
		}
	} else {
		if prevStatus == StatusMerging || prevStatus == "" {
			prevStatus = StatusActive
		}
		sess.Status = prevStatus
	}
	sess.Board = append(sess.Board, BoardPost{
		ID:        clisdk.RandomUUID(),
		Seq:       len(sess.Board) + 1,
		SwarmID:   swarmID,
		From:      "system",
		Mentions:  []string{},
		Kind:      KindSystem,
		Content:   summary,
		CreatedAt: now,
	})
	sess.UpdatedAt = now
	s.persistLocked(sess)
	snap = cloneSession(sess)
	s.mu.Unlock()

	s.emitChanged(snap)
	res := &MergeResult{
		Ok:              ok,
		SwarmID:         swarmID,
		MergedFiles:     mergedList,
		ConflictedFiles: conflictedList,
		CheckpointID:    checkpointID,
		Summary:         summary,
	}
	if !ok {
		res.Error = ErrMergeConflict.Error()
	}
	return res, nil
}
