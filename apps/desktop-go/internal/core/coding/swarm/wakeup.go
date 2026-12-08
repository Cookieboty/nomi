package swarm

import (
	"fmt"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type pendingWakeup struct {
	swarmID        string
	workerName     string
	tabID          string
	from           string
	kind           BoardKind
	content        string
	prompt         string
	postSeq        int
	isReviewBounce bool
}

type wakeupTarget struct {
	swarmID        string
	workerName     string
	tabID          string
	from           string
	kind           BoardKind
	content        string
	prompt         string
	postSeq        int
	isReviewBounce bool
}

func isTurnStillRunningErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	if msg == "" {
		return false
	}
	if strings.Contains(msg, "previous-turn-still-running") ||
		strings.Contains(msg, "上一轮尚未结束") ||
		strings.Contains(msg, "still running") {
		return true
	}
	if localized := strings.ToLower(strings.TrimSpace(i18n.T("electron.common.previous-turn-still-running"))); localized != "" &&
		strings.Contains(msg, localized) {
		return true
	}
	return false
}

func (s *Service) clearTabWakeupsLocked(tabID string) {
	if tabID != "" && s.pendingWakeups != nil {
		delete(s.pendingWakeups, tabID)
	}
}

func (s *Service) clearSessionWakeupsLocked(sess *Session) {
	if sess == nil || s.pendingWakeups == nil {
		return
	}
	for _, w := range sess.Workers {
		if w.TabID != "" {
			delete(s.pendingWakeups, w.TabID)
		}
	}
}

func (s *Service) tabStillRunning(tabID string) bool {
	if s.d.Harness == nil || tabID == "" {
		return false
	}
	list := s.d.Harness.ListTabs()
	if list == nil {
		return false
	}
	arr, _ := list.Get("tabs").([]any)
	for _, item := range arr {
		tab, _ := item.(*util.Obj)
		if tab == nil || util.Str(tab.Get("id")) != tabID {
			continue
		}
		st := strings.ToLower(util.Str(tab.Get("status")))
		return st == "running" || st == "queued"
	}
	return false
}

func (s *Service) dispatchWorkerTurn(t wakeupTarget) {
	if s.d.Harness == nil || t.tabID == "" {
		return
	}
	_, err := s.d.Harness.SendTab(t.tabID, t.prompt)
	if err == nil {
		if t.postSeq > 0 || t.isReviewBounce {
			s.recordWakeupDelivered(t)
		}
		return
	}

	if isTurnStillRunningErr(err) {
		var snap *Session
		queued := false
		s.mu.Lock()
		sess := s.sessions[t.swarmID]
		if sess != nil && sess.Status == StatusActive {
			if idx := workerIndexLocked(sess, t.workerName); idx >= 0 {
				w := &sess.Workers[idx]
				if w.Status != WorkerStopped && w.Status != WorkerPaused {
					if s.pendingWakeups == nil {
						s.pendingWakeups = map[string][]pendingWakeup{}
					}
					s.pendingWakeups[t.tabID] = append(s.pendingWakeups[t.tabID], pendingWakeup{
						swarmID:        t.swarmID,
						workerName:     t.workerName,
						tabID:          t.tabID,
						from:           t.from,
						kind:           t.kind,
						content:        t.content,
						prompt:         t.prompt,
						postSeq:        t.postSeq,
						isReviewBounce: t.isReviewBounce,
					})
					w.Status = WorkerQueued
					w.Error = ""
					w.UpdatedAt = s.nowMs()
					sess.UpdatedAt = w.UpdatedAt
					s.persistLocked(sess)
					snap = cloneSession(sess)
					queued = true
				}
			}
		}
		s.mu.Unlock()
		if snap != nil {
			s.emitChanged(snap)
		}
		// 若标签在微秒级竞态里已结束而我们刚好错过 OnTabFinished，主动延迟兜底重放一次。
		if queued && !s.tabStillRunning(t.tabID) {
			go func(tid string) {
				time.Sleep(150 * time.Millisecond)
				s.drainPendingWakeup(tid)
			}(t.tabID)
		}
		return
	}

	s.mu.Lock()
	sess := s.sessions[t.swarmID]
	if sess == nil {
		s.mu.Unlock()
		return
	}
	idx := workerIndexLocked(sess, t.workerName)
	if idx >= 0 {
		now := s.nowMs()
		w := &sess.Workers[idx]
		if w.Status == WorkerWorking || w.Status == WorkerQueued {
			if strings.Contains(strings.ToLower(err.Error()), "stopped") {
				w.Status = WorkerStopped
			} else {
				w.Status = WorkerError
				w.Error = err.Error()
			}
			w.UpdatedAt = now
			sess.UpdatedAt = now
			s.persistLocked(sess)
		}
	}
	snap := cloneSession(sess)
	s.mu.Unlock()
	s.emitChanged(snap)
}

func (s *Service) recordWakeupDelivered(t wakeupTarget) {
	s.mu.Lock()
	sess := s.sessions[t.swarmID]
	if sess == nil {
		s.mu.Unlock()
		return
	}
	idx := workerIndexLocked(sess, t.workerName)
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	now := s.nowMs()
	w := &sess.Workers[idx]
	changed := false
	if t.isReviewBounce {
		w.ReviewRound++
		changed = true
	}
	if w.Error != "" {
		w.Error = ""
		changed = true
	}
	if w.Status == WorkerWaiting || w.Status == WorkerDone || w.Status == WorkerError || w.Status == WorkerQueued {
		w.Status = WorkerWorking
		changed = true
	}
	if !changed {
		s.mu.Unlock()
		return
	}
	w.UpdatedAt = now
	sess.UpdatedAt = now
	s.persistLocked(sess)
	snap := cloneSession(sess)
	s.mu.Unlock()
	s.emitChanged(snap)
}

func (s *Service) drainPendingWakeup(tabID string) {
	if tabID == "" || s.d.Harness == nil {
		return
	}
	var target *wakeupTarget
	var snap *Session

	s.mu.Lock()
	q := s.pendingWakeups[tabID]
	if len(q) == 0 {
		s.mu.Unlock()
		return
	}
	delete(s.pendingWakeups, tabID)
	first := q[0]
	sess := s.sessions[first.swarmID]
	if sess == nil || sess.Status != StatusActive {
		s.mu.Unlock()
		return
	}
	idx := workerIndexLocked(sess, first.workerName)
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	w := &sess.Workers[idx]
	if w.TabID != tabID || w.Status == WorkerStopped || w.Status == WorkerPaused {
		s.mu.Unlock()
		return
	}

	now := s.nowMs()
	maxRounds := sess.MaxReviewRounds
	if maxRounds <= 0 {
		maxRounds = DefaultMaxReviewRounds
	}
	var valid []pendingWakeup
	var guardNotices []string
	anyReviewBounce := false
	for _, item := range q {
		if item.isReviewBounce && w.ReviewRound >= maxRounds {
			guardNotices = append(guardNotices, fmt.Sprintf(
				"已达互审上限（%d 轮），已停止自动唤醒 @%s，请 @coordinator 人工或主控裁决。",
				maxRounds, w.Name,
			))
			continue
		}
		if w.Turns >= MaxWorkerTurns {
			guardNotices = append(guardNotices, fmt.Sprintf(
				"成员 @%s 已达单成员最大轮次（%d 轮），已停止自动唤醒，请 @coordinator 介入汇总。",
				w.Name, MaxWorkerTurns,
			))
			continue
		}
		if item.isReviewBounce {
			anyReviewBounce = true
		}
		valid = append(valid, item)
	}
	for _, notice := range guardNotices {
		sess.Board = append(sess.Board, BoardPost{
			ID:        clisdk.RandomUUID(),
			Seq:       len(sess.Board) + 1,
			SwarmID:   sess.ID,
			From:      "system",
			Mentions:  []string{"coordinator"},
			Kind:      KindSystem,
			Content:   notice,
			CreatedAt: now,
		})
	}

	if len(valid) > 0 {
		prompt := valid[0].prompt
		if len(valid) > 1 {
			var lines []string
			for _, item := range valid {
				lines = append(lines, fmt.Sprintf("- #%d 来自 %s（%s）：%s", item.postSeq, item.from, item.kind, item.content))
			}
			prompt = fmt.Sprintf(
				"【蜂群消息板汇总通知（共 %d 条）】\n%s\n\n"+
					"请先调用 nomi-swarm 的 swarm_read_board 读取最新进展，完成你（%s）的部分后，"+
					"用 swarm_post_message 或 swarm_report_done 向 @%s 或 @coordinator 汇报结果（总目标：%s）。",
				len(valid), strings.Join(lines, "\n"), w.Name, valid[len(valid)-1].from, sess.Goal,
			)
		}
		w.Status = WorkerWorking
		w.Error = ""
		w.UpdatedAt = now
		sess.UpdatedAt = now
		last := valid[len(valid)-1]
		target = &wakeupTarget{
			swarmID:        sess.ID,
			workerName:     w.Name,
			tabID:          tabID,
			from:           last.from,
			kind:           last.kind,
			content:        last.content,
			prompt:         prompt,
			postSeq:        last.postSeq,
			isReviewBounce: anyReviewBounce,
		}
	} else if w.Status == WorkerQueued {
		w.Status = WorkerWaiting
		w.UpdatedAt = now
		sess.UpdatedAt = now
	}
	s.persistLocked(sess)
	snap = cloneSession(sess)
	s.mu.Unlock()

	if snap != nil {
		s.emitChanged(snap)
	}
	if target != nil {
		go s.dispatchWorkerTurn(*target)
	}
}
