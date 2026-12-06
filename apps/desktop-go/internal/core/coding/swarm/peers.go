package swarm

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
)

func (s *Service) lookupConversation(convID string) *PeerConversation {
	if s.d.ListConversations == nil || convID == "" {
		return nil
	}
	for _, c := range s.d.ListConversations() {
		if c.ConversationID == convID {
			cp := c
			return &cp
		}
	}
	return nil
}

func (s *Service) lookupConversationTitle(convID string) string {
	if c := s.lookupConversation(convID); c != nil && strings.TrimSpace(c.Title) != "" {
		return strings.TrimSpace(c.Title)
	}
	return ""
}

func trimRolePrompt(raw string) string {
	s := strings.TrimSpace(raw)
	runes := []rune(s)
	if len(runes) > MaxJoinableRolePromptLen {
		s = strings.TrimSpace(string(runes[:MaxJoinableRolePromptLen]))
	}
	return s
}

// SetJoinable 设置或取消指定主 Nomi 会话的「可被蜂群」开关，并保留已有角色提示词。
func (s *Service) SetJoinable(convID string, joinable bool) (JoinableSession, error) {
	return s.SetJoinableWithRole(convID, joinable, nil)
}

// SetJoinableWithRole 设置「可被蜂群」状态及可选的角色提示词（传 nil 时保留原提示词），并广播待命会话列表。
func (s *Service) SetJoinableWithRole(convID string, joinable bool, rolePrompt *string) (JoinableSession, error) {
	id := strings.TrimSpace(convID)
	if id == "" {
		return JoinableSession{}, fmt.Errorf("conversationId is required")
	}
	now := s.nowMs()
	s.mu.Lock()
	meta := s.joinables[id]
	if rolePrompt != nil {
		meta.RolePrompt = trimRolePrompt(*rolePrompt)
	}
	meta.Enabled = joinable
	meta.UpdatedAt = now
	if !meta.Enabled && meta.RolePrompt == "" {
		delete(s.joinables, id)
	} else {
		s.joinables[id] = meta
	}
	s.persistJoinablesLocked()
	s.mu.Unlock()

	all := s.ListJoinables("")
	if s.d.Events != nil {
		s.d.Events.Publish("swarm.joinablesChanged", all)
	}
	for _, item := range all {
		if item.ConversationID == id {
			return item, nil
		}
	}
	c := s.lookupConversation(id)
	title := id
	projID := ""
	brief := meta.RolePrompt
	if c != nil {
		if t := strings.TrimSpace(c.Title); t != "" {
			title = t
		}
		projID = c.ProjectID
		if brief == "" {
			brief = strings.TrimSpace(c.Preview)
		}
	}
	return JoinableSession{
		ConversationID: id,
		Title:          title,
		ProjectID:      projID,
		Joinable:       meta.Enabled,
		Brief:          brief,
		RolePrompt:     meta.RolePrompt,
		UpdatedAt:      now,
	}, nil
}

// JoinableRolePrompt 返回会话在「可被蜂群」开启状态下的角色提示词；未开启则返回空字符串。
func (s *Service) JoinableRolePrompt(convID string) string {
	id := strings.TrimSpace(convID)
	if id == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	meta := s.joinables[id]
	if !meta.Enabled {
		return ""
	}
	return meta.RolePrompt
}

// SavedJoinableRolePrompt 返回会话已配置的角色提示词（即便当前暂关闭可被蜂群开关也保留）。
func (s *Service) SavedJoinableRolePrompt(convID string) string {
	id := strings.TrimSpace(convID)
	if id == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.joinables[id].RolePrompt
}

// ListJoinables 返回当前开启「可被蜂群」的会话名片列表；若传非空 projectID 则仅返回该工作区。
func (s *Service) ListJoinables(projectID string) []JoinableSession {
	wantProj := strings.TrimSpace(projectID)
	s.mu.Lock()
	jm := make(map[string]joinableMeta, len(s.joinables))
	for k, v := range s.joinables {
		if v.Enabled {
			jm[k] = v
		}
	}
	s.mu.Unlock()

	out := make([]JoinableSession, 0, len(jm))
	seen := map[string]bool{}
	if s.d.ListConversations != nil {
		for _, c := range s.d.ListConversations() {
			meta, ok := jm[c.ConversationID]
			if !ok {
				continue
			}
			seen[c.ConversationID] = true
			if wantProj != "" && c.ProjectID != wantProj {
				continue
			}
			title := strings.TrimSpace(c.Title)
			if title == "" {
				title = c.ConversationID
			}
			brief := meta.RolePrompt
			if brief == "" {
				brief = strings.TrimSpace(c.Preview)
			}
			out = append(out, JoinableSession{
				ConversationID: c.ConversationID,
				Title:          title,
				ProjectID:      c.ProjectID,
				Joinable:       true,
				Brief:          brief,
				RolePrompt:     meta.RolePrompt,
				UpdatedAt:      meta.UpdatedAt,
			})
		}
	}
	// 无 ListConversations 注入（如纯单元测试）时兜底返回已知 ID
	if wantProj == "" {
		for id, meta := range jm {
			if seen[id] {
				continue
			}
			out = append(out, JoinableSession{
				ConversationID: id,
				Title:          id,
				Joinable:       true,
				Brief:          meta.RolePrompt,
				RolePrompt:     meta.RolePrompt,
				UpdatedAt:      meta.UpdatedAt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ConversationID < out[j].ConversationID
	})
	return out
}

// IsJoinable 判断会话是否开启「可被蜂群」。
func (s *Service) IsJoinable(convID string) bool {
	id := strings.TrimSpace(convID)
	if id == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.joinables[id].Enabled
}

// DiscoverablePeers 返回当前会话主 Nomi 在严格隔离前提下「允许看见并调用」的对端对话：
// 1. 当前蜂群已显式联结的对端（@对话 或手动联结）；
// 2. 同一工作区（ProjectID 非空且相等）内已开启「可被蜂群」的待命对话；
// 3. 曾向当前会话发送过通知/问询的来源对话（允许把结果打回或回应）。
// 其余未联结且未开启「可被蜂群」的普通研发对话一律屏蔽隐身，互不干扰。
func (s *Service) DiscoverablePeers(fromConvID, projectID string) []PeerConversation {
	cur := strings.TrimSpace(fromConvID)
	proj := strings.TrimSpace(projectID)
	var all []PeerConversation
	if s.d.ListConversations != nil {
		all = s.d.ListConversations()
	}

	s.mu.Lock()
	linked := map[string]bool{}
	inboundFrom := map[string]bool{}
	if cur != "" {
		if sid := s.byConv[cur]; sid != "" {
			if sess := s.sessions[sid]; sess != nil {
				if proj == "" {
					proj = sess.ProjectID
				}
				for _, p := range sess.LinkedPeers {
					linked[p.ConversationID] = true
				}
			}
		}
		for _, n := range s.notifications {
			if n.ToConversationID == cur && n.FromConversationID != "" {
				inboundFrom[n.FromConversationID] = true
			}
		}
	}
	jm := make(map[string]joinableMeta, len(s.joinables))
	for id, meta := range s.joinables {
		if meta.Enabled {
			jm[id] = meta
		}
	}
	s.mu.Unlock()

	out := make([]PeerConversation, 0)
	seen := map[string]bool{}
	for _, item := range all {
		id := strings.TrimSpace(item.ConversationID)
		if id == "" || id == cur {
			continue
		}
		meta, joinableOn := jm[id]
		isLinked := linked[id]
		isSameProjJoinable := joinableOn && proj != "" && item.ProjectID == proj
		isInbound := inboundFrom[id]
		if !isLinked && !isSameProjJoinable && !isInbound {
			continue
		}
		seen[id] = true
		item.ConversationID = id
		item.Linked = isLinked
		item.Joinable = joinableOn
		if joinableOn && meta.RolePrompt != "" {
			item.RolePrompt = meta.RolePrompt
		}
		switch {
		case isLinked:
			item.Relation = "linked"
		case isSameProjJoinable:
			item.Relation = "joinable"
		default:
			item.Relation = "inbound"
		}
		out = append(out, item)
	}
	return out
}

// ListNomiPeers 供工具调用：只返回严格白名单过滤后可见的协作对话列表。
func (s *Service) ListNomiPeers(fromConvID string) []PeerConversation {
	return s.DiscoverablePeers(fromConvID, "")
}

// canInvokePeerLocked 校验证明：未联结且非同工作区 joinable 且无来信回传关系的独立对话严禁互相调用。
func (s *Service) canInvokePeerLocked(fromConvID, fromProjectID, toConvID string, targetPeer *PeerConversation) bool {
	if fromConvID == "" || toConvID == "" || fromConvID == toConvID {
		return false
	}
	if sid := s.byConv[fromConvID]; sid != "" {
		if sess := s.sessions[sid]; sess != nil {
			if fromProjectID == "" {
				fromProjectID = sess.ProjectID
			}
			for _, lp := range sess.LinkedPeers {
				if lp.ConversationID == toConvID {
					return true
				}
			}
		}
	}
	// 对端直接联结了当前会话，或者曾经主动向当前会话发过通知，均允许回应/闭环
	if sidTo := s.byConv[toConvID]; sidTo != "" {
		if sessTo := s.sessions[sidTo]; sessTo != nil {
			for _, lp := range sessTo.LinkedPeers {
				if lp.ConversationID == fromConvID {
					return true
				}
			}
		}
	}
	for _, n := range s.notifications {
		if n.FromConversationID == toConvID && n.ToConversationID == fromConvID {
			return true
		}
	}
	// 对端开启了「可被蜂群」：要求属于同一工作区（或无 ListConversations 测试环境下已显式注入）
	if meta, ok := s.joinables[toConvID]; ok && meta.Enabled {
		if targetPeer == nil {
			return s.d.ListConversations == nil
		}
		if fromProjectID != "" && targetPeer.ProjectID == fromProjectID {
			return true
		}
	}
	return false
}

// LinkPeer 在指定蜂群（传 swarmId 或 fromConversationId）中联结或取消联结另一主 Nomi 对话。
func (s *Service) LinkPeer(swarmID, fromConvID, peerConvID, title string, unlink bool) (*Session, error) {
	peerID := strings.TrimSpace(peerConvID)
	if peerID == "" {
		return nil, fmt.Errorf("peer conversationId is required")
	}
	peerTitle := strings.TrimSpace(title)
	if !unlink && peerTitle == "" {
		peerTitle = s.lookupConversationTitle(peerID)
	}
	if peerTitle == "" {
		peerTitle = peerID
	}

	s.mu.Lock()
	sid := strings.TrimSpace(swarmID)
	if sid == "" && strings.TrimSpace(fromConvID) != "" {
		sid = s.byConv[strings.TrimSpace(fromConvID)]
	}
	sess := s.sessions[sid]
	if sess == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if peerID == sess.ConversationID {
		s.mu.Unlock()
		return nil, fmt.Errorf("cannot link conversation to itself")
	}
	now := s.nowMs()
	var sysMsg string
	if unlink {
		filtered := sess.LinkedPeers[:0]
		removedTitle := peerTitle
		for _, p := range sess.LinkedPeers {
			if p.ConversationID == peerID {
				if p.Title != "" {
					removedTitle = p.Title
				}
				continue
			}
			filtered = append(filtered, p)
		}
		sess.LinkedPeers = filtered
		sysMsg = fmt.Sprintf("已取消联结主 Nomi 对话「%s」。", removedTitle)
	} else {
		updated := false
		for i := range sess.LinkedPeers {
			if sess.LinkedPeers[i].ConversationID == peerID {
				sess.LinkedPeers[i].Title = peerTitle
				updated = true
				break
			}
		}
		if !updated {
			sess.LinkedPeers = append(sess.LinkedPeers, LinkedPeer{
				ConversationID: peerID,
				Title:          peerTitle,
			})
		}
		sysMsg = fmt.Sprintf("已将主 Nomi 对话「%s」加入本蜂群协作网络，可进行同步问询与结果续接。", peerTitle)
	}
	sess.Board = append(sess.Board, BoardPost{
		ID:        clisdk.RandomUUID(),
		Seq:       len(sess.Board) + 1,
		SwarmID:   sess.ID,
		From:      "system",
		Mentions:  []string{},
		Kind:      KindSystem,
		Content:   sysMsg,
		CreatedAt: now,
	})
	sess.UpdatedAt = now
	s.persistLocked(sess)
	snap := s.snapshotWithOverlapsLocked(sess)
	s.mu.Unlock()

	s.emitChanged(snap)
	return snap, nil
}

// ConsultPeer 对已授权对端或同工作区 joinable 主 Nomi 发起同步只读问询（零写副作用，不唤醒主轮次）。
func (s *Service) ConsultPeer(ctx context.Context, fromConvID, fromProjectID, toConvID, question string) (*ConsultRecord, error) {
	fromID := strings.TrimSpace(fromConvID)
	toID := strings.TrimSpace(toConvID)
	q := strings.TrimSpace(question)
	if fromID == "" || toID == "" || q == "" {
		return nil, fmt.Errorf("fromConversationId, toConversationId and question are required")
	}
	if fromID == toID {
		return nil, fmt.Errorf("cannot consult same conversation")
	}
	if s.d.ConsultConversation == nil {
		return nil, fmt.Errorf("consult runtime unavailable")
	}

	targetPeer := s.lookupConversation(toID)
	fromTitle := s.lookupConversationTitle(fromID)

	s.mu.Lock()
	if !s.canInvokePeerLocked(fromID, strings.TrimSpace(fromProjectID), toID, targetPeer) {
		s.mu.Unlock()
		return nil, ErrPeerNotAuthorized
	}
	var fromSwarmID string
	if sid := s.byConv[fromID]; sid != "" {
		if cur := s.sessions[sid]; cur != nil {
			fromSwarmID = cur.ID
			if fromTitle == "" && cur.Title != "" {
				fromTitle = cur.Title
			}
		}
	}
	s.mu.Unlock()

	if fromTitle == "" {
		fromTitle = "Nomi"
	}
	toTitle := ""
	if targetPeer != nil {
		toTitle = strings.TrimSpace(targetPeer.Title)
	}
	if toTitle == "" {
		toTitle = toID
	}

	answer, err := s.d.ConsultConversation(ctx, toID, fromTitle, q)
	if err != nil {
		return nil, err
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		answer = "（对端对话暂无可提供的相关上下文信息）"
	}

	now := s.nowMs()
	rec := ConsultRecord{
		ID:                 "cns_" + clisdk.RandomUUID(),
		FromSwarmID:        fromSwarmID,
		FromConversationID: fromID,
		FromTitle:          fromTitle,
		ToConversationID:   toID,
		ToTitle:            toTitle,
		Question:           q,
		Answer:             answer,
		CreatedAt:          now,
	}

	var snap *Session
	s.mu.Lock()
	s.consults = append(s.consults, rec)
	s.persistConsultsLocked()
	if fromSwarmID != "" {
		if sess := s.sessions[fromSwarmID]; sess != nil {
			sess.UpdatedAt = now
			s.persistLocked(sess)
			snap = s.snapshotWithOverlapsLocked(sess)
		}
	}
	s.mu.Unlock()

	if snap != nil {
		s.emitChanged(snap)
	}
	cp := rec
	return &cp, nil
}

// NotifyPeer 向另一主 Nomi 对话发送通知或异步续接请求（含授权校验、10 秒防重复与 MaxPeerHopDepth 防乒乓护栏）。
func (s *Service) NotifyPeer(in NotifyPeerInput) (*Notification, error) {
	fromID := strings.TrimSpace(in.FromConversationID)
	toID := strings.TrimSpace(in.ToConversationID)
	content := strings.TrimSpace(in.Content)
	if fromID == "" || toID == "" || content == "" {
		return nil, fmt.Errorf("fromConversationId, toConversationId and content are required")
	}
	if fromID == toID {
		return nil, fmt.Errorf("cannot notify same conversation")
	}
	kind := strings.TrimSpace(in.Kind)
	if kind != "handoff" && kind != "info" && kind != "request" {
		kind = "handoff"
	}
	actor := strings.TrimSpace(in.FromActor)
	if actor == "" {
		actor = "nomi"
	}

	fromPeer := s.lookupConversation(fromID)
	targetPeer := s.lookupConversation(toID)
	lookedFrom := ""
	if fromPeer != nil {
		lookedFrom = strings.TrimSpace(fromPeer.Title)
	}
	lookedTo := ""
	if targetPeer != nil {
		lookedTo = strings.TrimSpace(targetPeer.Title)
	}
	fromProj := strings.TrimSpace(in.FromProjectID)
	if fromProj == "" && fromPeer != nil {
		fromProj = strings.TrimSpace(fromPeer.ProjectID)
	}

	s.mu.Lock()
	if actor == "coordinator" && !s.canInvokePeerLocked(fromID, fromProj, toID, targetPeer) {
		s.mu.Unlock()
		return nil, ErrPeerNotAuthorized
	}

	now := s.nowMs()
	for i := len(s.notifications) - 1; i >= 0; i-- {
		prev := s.notifications[i]
		if now-prev.CreatedAt > 10_000 {
			break
		}
		if prev.FromConversationID == fromID && prev.ToConversationID == toID && prev.Content == content {
			cp := prev
			s.mu.Unlock()
			return &cp, nil
		}
	}

	var fromSwarmID string
	var sess *Session
	if sid := s.byConv[fromID]; sid != "" {
		if cur := s.sessions[sid]; cur != nil {
			sess = cur
			fromSwarmID = cur.ID
		}
	}
	fromTitle := lookedFrom
	if fromTitle == "" && sess != nil && sess.Title != "" {
		fromTitle = sess.Title
	}
	if fromTitle == "" {
		fromTitle = "Nomi"
	}

	baseDepth := s.convHopDepth[fromID]
	if in.HopDepth > baseDepth {
		baseDepth = in.HopDepth
	}
	autoWake := false
	nextDepth := 0
	if in.AutoWake && kind == "handoff" {
		candidateDepth := baseDepth + 1
		if candidateDepth <= MaxPeerHopDepth {
			autoWake = true
			nextDepth = candidateDepth
			s.convHopDepth[toID] = candidateDepth
		}
	}

	note := Notification{
		ID:                 "notif_" + clisdk.RandomUUID(),
		FromSwarmID:        fromSwarmID,
		FromConversationID: fromID,
		FromTitle:          fromTitle,
		FromActor:          actor,
		ToConversationID:   toID,
		Title:              strings.TrimSpace(in.Title),
		Content:            content,
		Kind:               kind,
		Status:             "unread",
		AutoWake:           autoWake,
		HopDepth:           nextDepth,
		CreatedAt:          now,
	}
	s.notifications = append(s.notifications, note)
	s.persistNotificationsLocked()

	var snap *Session
	if sess != nil {
		toLabel := lookedTo
		if toLabel == "" {
			toLabel = toID
		}
		modeNote := "单向通知"
		if autoWake {
			modeNote = fmt.Sprintf("自动续接（第 %d/%d 跳）", nextDepth, MaxPeerHopDepth)
		} else if in.AutoWake {
			modeNote = "已达跨主自动接力深度上限，转为待确认收件箱通知"
		}
		sess.Board = append(sess.Board, BoardPost{
			ID:                  clisdk.RandomUUID(),
			Seq:                 len(sess.Board) + 1,
			SwarmID:             sess.ID,
			From:                actor,
			Mentions:            []string{},
			ToConversationID:    toID,
			ToConversationTitle: toLabel,
			Kind:                KindHandoff,
			Content:             fmt.Sprintf("已向主 Nomi「%s」发起%s：%s", toLabel, modeNote, content),
			CreatedAt:           now,
		})
		sess.UpdatedAt = now
		s.persistLocked(sess)
		snap = s.snapshotWithOverlapsLocked(sess)
	}
	s.mu.Unlock()

	if s.d.Events != nil {
		s.d.Events.Publish("swarm.notify", note)
	}
	if snap != nil {
		s.emitChanged(snap)
	}
	cp := note
	return &cp, nil
}

// Inbox 查询指定对话（或全量未读）的跨对话通知，按创建时间倒序排列。
func (s *Service) Inbox(conversationID string, includeHandled bool) []Notification {
	conv := strings.TrimSpace(conversationID)
	s.mu.Lock()
	out := make([]Notification, 0)
	for _, n := range s.notifications {
		if conv != "" && n.ToConversationID != conv {
			continue
		}
		if !includeHandled && n.Status != "unread" {
			continue
		}
		out = append(out, n)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

// AckNotification 更新一条跨对话通知状态（acknowledged / dismissed）并广播事件；人工确认时重置跳数深度。
func (s *Service) AckNotification(notificationID, status string, autoTriggered bool) (*Notification, error) {
	id := strings.TrimSpace(notificationID)
	st := strings.TrimSpace(status)
	if id == "" || (st != "acknowledged" && st != "dismissed") {
		return nil, fmt.Errorf("invalid notificationId or status")
	}
	s.mu.Lock()
	idx := -1
	for i := range s.notifications {
		if s.notifications[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	s.notifications[idx].Status = st
	if !autoTriggered {
		delete(s.convHopDepth, s.notifications[idx].ToConversationID)
	}
	cp := s.notifications[idx]
	s.persistNotificationsLocked()
	s.mu.Unlock()

	if s.d.Events != nil {
		s.d.Events.Publish("swarm.notify", cp)
	}
	return &cp, nil
}

// HasUnreadNotifications 返回指定对话是否有未读跨对话通知（供工具门控使用）。
func (s *Service) HasUnreadNotifications(conversationID string) bool {
	conv := strings.TrimSpace(conversationID)
	if conv == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.notifications {
		if n.ToConversationID == conv && n.Status == "unread" {
			return true
		}
	}
	return false
}
