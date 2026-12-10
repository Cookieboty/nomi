package swarm

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
)

var mentionRe = regexp.MustCompile(`@([a-zA-Z0-9_-]+)`)

func extractMentions(sess *Session, content string, explicit []string) []string {
	known := map[string]string{
		"coordinator": "coordinator",
		"all":         "all",
	}
	for _, w := range sess.Workers {
		known[strings.ToLower(w.Name)] = w.Name
	}
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "@")))
		if key == "" {
			return
		}
		canon, ok := known[key]
		if !ok || seen[canon] {
			return
		}
		seen[canon] = true
		out = append(out, canon)
	}
	for _, m := range explicit {
		add(m)
	}
	for _, sub := range mentionRe.FindAllStringSubmatch(content, -1) {
		if len(sub) > 1 {
			add(sub[1])
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

// PostMessage 向共享消息板发帖，并在命中 @mention 且未触发互审/轮次护栏时异步唤醒对应 worker。
func (s *Service) PostMessage(swarmID, from string, kind BoardKind, content string, explicitMentions []string) (*BoardPost, error) {
	text := strings.TrimSpace(content)
	if text == "" {
		return nil, fmt.Errorf("post content is empty")
	}
	if kind == "" {
		kind = KindUpdate
	}
	from = strings.TrimSpace(from)
	if from == "" {
		from = "user"
	}

	var wakeups []wakeupTarget
	var guardNotices []string
	var snap *Session
	var created BoardPost

	s.mu.Lock()
	sess := s.sessions[swarmID]
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	mentions := extractMentions(sess, text, explicitMentions)
	now := s.nowMs()
	seq := len(sess.Board) + 1
	created = BoardPost{
		ID:        clisdk.RandomUUID(),
		Seq:       seq,
		SwarmID:   swarmID,
		From:      from,
		Mentions:  mentions,
		Kind:      kind,
		Content:   text,
		CreatedAt: now,
	}
	sess.Board = append(sess.Board, created)
	sess.UpdatedAt = now

	if sess.Status == StatusActive && s.d.Harness != nil {
		targets := resolveMentionTargets(sess, from, mentions)
		var triggeredNames []string
		for _, targetName := range targets {
			idx := workerIndexLocked(sess, targetName)
			if idx < 0 {
				continue
			}
			w := &sess.Workers[idx]
			if w.TabID == "" || w.Status == WorkerStopped || w.Status == WorkerPaused {
				continue
			}
			maxRounds := sess.MaxReviewRounds
			if maxRounds <= 0 {
				maxRounds = DefaultMaxReviewRounds
			}
			isReviewBounce := kind == KindReview || (from != "coordinator" && from != "user" && from != "system")
			if isReviewBounce && w.ReviewRound >= maxRounds {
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
			prompt := formatWakeupPrompt(sess, w.Name, from, kind, text, seq)
			// 成员仍在跑/排队（如刚 report_done 但 tab 尚未完全收尾）：排入待重放队列，避免与 Harness 竞态失败。
			if w.Status == WorkerWorking || w.Status == WorkerQueued {
				if s.pendingWakeups == nil {
					s.pendingWakeups = map[string][]pendingWakeup{}
				}
				s.pendingWakeups[w.TabID] = append(s.pendingWakeups[w.TabID], pendingWakeup{
					swarmID:        swarmID,
					workerName:     w.Name,
					tabID:          w.TabID,
					from:           from,
					kind:           kind,
					content:        text,
					prompt:         prompt,
					postSeq:        seq,
					isReviewBounce: isReviewBounce,
				})
				triggeredNames = append(triggeredNames, w.Name)
				continue
			}
			// 先投递、后记账：ReviewRound++ 延后到 dispatchWorkerTurn 成功送达后执行；同时允许唤醒 WorkerError 成员以支持复活。
			w.Status = WorkerWorking
			w.Error = ""
			w.UpdatedAt = now
			triggeredNames = append(triggeredNames, w.Name)
			wakeups = append(wakeups, wakeupTarget{
				swarmID:        swarmID,
				workerName:     w.Name,
				tabID:          w.TabID,
				from:           from,
				kind:           kind,
				content:        text,
				prompt:         prompt,
				postSeq:        seq,
				isReviewBounce: isReviewBounce,
			})
		}
		if len(triggeredNames) > 0 {
			created.TriggeredWorkers = triggeredNames
			sess.Board[len(sess.Board)-1].TriggeredWorkers = append([]string(nil), triggeredNames...)
		}
		for _, notice := range guardNotices {
			nSeq := len(sess.Board) + 1
			sess.Board = append(sess.Board, BoardPost{
				ID:        clisdk.RandomUUID(),
				Seq:       nSeq,
				SwarmID:   swarmID,
				From:      "system",
				Mentions:  []string{"coordinator"},
				Kind:      KindSystem,
				Content:   notice,
				CreatedAt: now,
			})
		}
	}

	s.persistLocked(sess)
	snap = cloneSession(sess)
	s.mu.Unlock()

	s.emitChanged(snap)
	for _, w := range wakeups {
		w := w
		go s.dispatchWorkerTurn(w)
	}
	cp := created
	cp.Mentions = append(make([]string, 0, len(created.Mentions)), created.Mentions...)
	if created.TriggeredWorkers != nil {
		cp.TriggeredWorkers = append(make([]string, 0, len(created.TriggeredWorkers)), created.TriggeredWorkers...)
	}
	return &cp, nil
}

func resolveMentionTargets(sess *Session, from string, mentions []string) []string {
	var targets []string
	seen := map[string]bool{}
	for _, m := range mentions {
		if m == "all" {
			for _, w := range sess.Workers {
				if w.Name != from && !seen[w.Name] {
					seen[w.Name] = true
					targets = append(targets, w.Name)
				}
			}
			continue
		}
		if m != "coordinator" && m != from && !seen[m] {
			seen[m] = true
			targets = append(targets, m)
		}
	}
	return targets
}

func formatWakeupPrompt(sess *Session, workerName, from, kind, content string, seq int) string {
	return fmt.Sprintf(
		"【蜂群消息板通知 #%d】来自 %s（类型：%s）：\n%s\n\n"+
			"请先按需要调用 nomi-swarm 的 swarm_read_board 读取最新进展，完成你（%s）的部分后，"+
			"用 swarm_post_message 或 swarm_report_done 向 @%s 或 @coordinator 汇报结果（总目标：%s）。",
		seq, from, kind, content, workerName, from, sess.Goal,
	)
}

// ReadBoard 读取指定蜂群消息板与成员概况（供 nomi-swarm MCP 只读工具调用）。
func (s *Service) ReadBoard(swarmID string, sinceSeq, limit int) (map[string]any, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[swarmID]
	if sess == nil {
		return nil, ErrNotFound
	}
	posts := make([]BoardPost, 0, len(sess.Board))
	for _, p := range sess.Board {
		if p.Seq > sinceSeq {
			posts = append(posts, p)
		}
	}
	if len(posts) > limit {
		posts = posts[len(posts)-limit:]
	}
	workers := make([]map[string]any, 0, len(sess.Workers))
	for _, w := range sess.Workers {
		workers = append(workers, map[string]any{
			"name":          w.Name,
			"role":          w.Role,
			"cli":           w.CLI,
			"workspaceMode": w.WorkspaceMode,
			"status":        w.Status,
			"turns":         w.Turns,
			"changedFiles":  append([]string(nil), w.ChangedFiles...),
		})
	}
	return map[string]any{
		"swarmId": sess.ID,
		"title":   sess.Title,
		"goal":    sess.Goal,
		"status":  sess.Status,
		"workers": workers,
		"posts":   posts,
	}, nil
}
