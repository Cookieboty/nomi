package swarm

import (
	"fmt"
	"sort"
	"strings"
)

func nomiNodeID(convID string) string {
	return "nomi:" + convID
}

func workerNodeID(convID, workerName string) string {
	return "worker:" + convID + ":" + strings.ToLower(strings.TrimSpace(workerName))
}

func addUsage(dst *Usage, add *Usage) {
	if dst == nil || add == nil {
		return
	}
	dst.InputTokens += add.InputTokens
	dst.OutputTokens += add.OutputTokens
	dst.CacheReadTokens += add.CacheReadTokens
	dst.CacheWriteTokens += add.CacheWriteTokens
	dst.CostUsd += add.CostUsd
}

func clusterStatusRank(st Status) int {
	switch st {
	case StatusActive, StatusMerging:
		return 0
	case StatusPaused:
		return 1
	case StatusProposing:
		return 2
	case StatusError:
		return 3
	case StatusDone:
		return 4
	case StatusStopped:
		return 5
	default:
		return 6
	}
}

func pickDominantStatus(nodes []SuperagentNode) Status {
	best := StatusStopped
	bestRank := 999
	for _, n := range nodes {
		if n.Status == "idle" {
			continue
		}
		r := clusterStatusRank(n.Status)
		if r < bestRank {
			bestRank = r
			best = n.Status
		}
	}
	return best
}

func truncateSummary(s string, maxRunes int) string {
	clean := strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(clean)
	if len(r) <= maxRunes {
		return clean
	}
	return string(r[:maxRunes]) + "…"
}

func boardPostToHops(sess *Session, nomiTitle string) []TraceHop {
	if sess == nil {
		return nil
	}
	convID := sess.ConversationID
	nomiID := nomiNodeID(convID)
	workerRole := make(map[string]string, len(sess.Workers))
	for _, w := range sess.Workers {
		workerRole[strings.ToLower(w.Name)] = w.Name
	}

	var hops []TraceHop
	for _, p := range sess.Board {
		// 跨主通知的源端镜像帖由 Notification 统一生成跨主 TraceHop，避免重复计数。
		if p.ToConversationID != "" {
			continue
		}
		if p.Kind == KindSystem {
			isGuard := strings.Contains(p.Content, "互审上限") || strings.Contains(p.Content, "最大轮次")
			isMerge := strings.Contains(p.Content, "合并到主工作区") || strings.Contains(p.Content, "蜂群收口") || strings.Contains(p.Content, "存在冲突")
			if !isGuard && !isMerge {
				continue
			}
			action := "merge"
			if isGuard {
				action = "guard"
			}
			hops = append(hops, TraceHop{
				ID:             p.ID,
				At:             p.CreatedAt,
				SwarmID:        sess.ID,
				ConversationID: convID,
				FromID:         nomiID,
				FromKind:       "system",
				FromLabel:      nomiTitle,
				ToID:           nomiID,
				ToKind:         "nomi",
				ToLabel:        nomiTitle,
				Action:         action,
				Triggered:      false,
				Summary:        truncateSummary(p.Content, 140),
			})
			continue
		}

		fromKind := "worker"
		fromID := workerNodeID(convID, p.From)
		fromLabel := "@" + p.From
		switch strings.ToLower(strings.TrimSpace(p.From)) {
		case "coordinator":
			fromKind = "nomi"
			fromID = nomiID
			fromLabel = nomiTitle
		case "user":
			fromKind = "user"
			fromID = "user:" + convID
			fromLabel = "user"
		case "system":
			fromKind = "system"
			fromID = nomiID
			fromLabel = nomiTitle
		}

		action := "handoff"
		switch p.Kind {
		case KindBrief:
			action = "dispatch"
		case KindReview:
			action = "review"
		case KindQuestion:
			action = "question"
		case KindDecision:
			action = "decision"
		case KindUpdate:
			if fromKind == "worker" {
				action = "report"
			}
		}

		triggeredSet := make(map[string]bool, len(p.TriggeredWorkers))
		for _, tw := range p.TriggeredWorkers {
			triggeredSet[strings.ToLower(tw)] = true
		}

		targets := p.Mentions
		if len(targets) == 0 && len(p.TriggeredWorkers) > 0 {
			targets = p.TriggeredWorkers
		}
		if len(targets) == 0 {
			// 无明确 @ 对象，若由 worker 发出则默认视作向主 Nomi 汇报
			toID := nomiID
			toKind := "nomi"
			toLabel := nomiTitle
			if fromKind == "nomi" {
				toID = "all:" + convID
				toKind = "all"
				toLabel = "@all"
			}
			hops = append(hops, TraceHop{
				ID:             p.ID,
				At:             p.CreatedAt,
				SwarmID:        sess.ID,
				ConversationID: convID,
				FromID:         fromID,
				FromKind:       fromKind,
				FromLabel:      fromLabel,
				ToID:           toID,
				ToKind:         toKind,
				ToLabel:        toLabel,
				Action:         action,
				Triggered:      false,
				Summary:        truncateSummary(p.Content, 140),
			})
			continue
		}

		for idx, rawTarget := range targets {
			tl := strings.ToLower(strings.TrimSpace(rawTarget))
			var toID, toKind, toLabel string
			triggered := triggeredSet[tl]
			switch tl {
			case "coordinator":
				toID = nomiID
				toKind = "nomi"
				toLabel = nomiTitle
			case "all":
				toID = "all:" + convID
				toKind = "all"
				toLabel = "@all"
				triggered = len(p.TriggeredWorkers) > 0
			default:
				canon := tl
				if orig, ok := workerRole[tl]; ok {
					canon = orig
				}
				toID = workerNodeID(convID, canon)
				toKind = "worker"
				toLabel = "@" + canon
			}
			if fromKind == "worker" && toKind == "worker" && p.Kind == KindUpdate {
				action = "handoff"
			}
			hops = append(hops, TraceHop{
				ID:             fmt.Sprintf("%s#%d", p.ID, idx),
				At:             p.CreatedAt,
				SwarmID:        sess.ID,
				ConversationID: convID,
				FromID:         fromID,
				FromKind:       fromKind,
				FromLabel:      fromLabel,
				ToID:           toID,
				ToKind:         toKind,
				ToLabel:        toLabel,
				Action:         action,
				Triggered:      triggered,
				Summary:        truncateSummary(p.Content, 140),
			})
		}
	}
	return hops
}

// Clusters 按连通关系聚合所有蜂群编组（单主或多主协同）以及成员间的有向调用轨迹。
func (s *Service) Clusters() []Cluster {
	// 先在无锁前拿一份可用对话标题快照用于兜底解析
	convTitles := map[string]string{}
	if s.d.ListConversations != nil {
		for _, c := range s.d.ListConversations() {
			if c.ConversationID != "" && strings.TrimSpace(c.Title) != "" {
				convTitles[c.ConversationID] = strings.TrimSpace(c.Title)
			}
		}
	}

	s.mu.Lock()
	convSessions := make(map[string]*Session, len(s.byConv))
	for convID, sid := range s.byConv {
		if sess := s.sessions[sid]; sess != nil {
			convSessions[convID] = cloneSession(sess)
		}
	}
	notes := append([]Notification(nil), s.notifications...)
	consults := append([]ConsultRecord(nil), s.consults...)
	s.mu.Unlock()

	if len(convSessions) == 0 {
		return []Cluster{}
	}

	// 并查集：把同源主对话 + linkedPeers + 跨主 Notification 相连的对话归为同一蜂群组。
	parent := map[string]string{}
	var ensure func(id string) string
	ensure = func(id string) string {
		if p, ok := parent[id]; ok {
			if p != id {
				parent[id] = ensure(p)
			}
			return parent[id]
		}
		parent[id] = id
		return id
	}
	union := func(a, b string) {
		ra, rb := ensure(a), ensure(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}

	knownConvs := map[string]bool{}
	for convID := range convSessions {
		knownConvs[convID] = true
		ensure(convID)
	}
	for convID, sess := range convSessions {
		for _, peer := range sess.LinkedPeers {
			if peer.ConversationID != "" {
				knownConvs[peer.ConversationID] = true
				if peer.Title != "" && convTitles[peer.ConversationID] == "" {
					convTitles[peer.ConversationID] = peer.Title
				}
				union(convID, peer.ConversationID)
			}
		}
	}
	for _, n := range notes {
		if n.FromConversationID == "" || n.ToConversationID == "" {
			continue
		}
		if convSessions[n.FromConversationID] == nil && convSessions[n.ToConversationID] == nil {
			continue
		}
		knownConvs[n.FromConversationID] = true
		knownConvs[n.ToConversationID] = true
		if n.FromTitle != "" && convTitles[n.FromConversationID] == "" {
			convTitles[n.FromConversationID] = n.FromTitle
		}
		union(n.FromConversationID, n.ToConversationID)
	}
	for _, c := range consults {
		if c.FromConversationID == "" || c.ToConversationID == "" {
			continue
		}
		if convSessions[c.FromConversationID] == nil && convSessions[c.ToConversationID] == nil {
			continue
		}
		knownConvs[c.FromConversationID] = true
		knownConvs[c.ToConversationID] = true
		if c.FromTitle != "" && convTitles[c.FromConversationID] == "" {
			convTitles[c.FromConversationID] = c.FromTitle
		}
		if c.ToTitle != "" && convTitles[c.ToConversationID] == "" {
			convTitles[c.ToConversationID] = c.ToTitle
		}
		union(c.FromConversationID, c.ToConversationID)
	}

	groups := map[string][]string{}
	for convID := range knownConvs {
		root := ensure(convID)
		groups[root] = append(groups[root], convID)
	}

	resolveTitle := func(convID string, sess *Session) string {
		if t := convTitles[convID]; t != "" {
			return t
		}
		if sess != nil && strings.TrimSpace(sess.Title) != "" {
			return strings.TrimSpace(sess.Title)
		}
		return "Nomi"
	}

	clusters := make([]Cluster, 0, len(groups))
	for root, memberConvs := range groups {
		sort.Strings(memberConvs)
		inGroup := make(map[string]bool, len(memberConvs))
		nodes := make([]SuperagentNode, 0, len(memberConvs))
		var hops []TraceHop
		var totalUsage Usage
		hasUsage := false
		workerCount := 0
		activeWorkerCount := 0
		totalTurns := 0
		var maxUpdated int64

		for _, convID := range memberConvs {
			inGroup[convID] = true
			sess := convSessions[convID]
			title := resolveTitle(convID, sess)
			if sess != nil {
				node := SuperagentNode{
					ConversationID: convID,
					Title:          title,
					ProjectID:      sess.ProjectID,
					SwarmID:        sess.ID,
					Status:         sess.Status,
					Goal:           sess.Goal,
					TotalTurns:     sess.TotalTurns,
					Usage:          sess.Usage,
					Workers:        sess.Workers,
					UpdatedAt:      sess.UpdatedAt,
				}
				if node.Workers == nil {
					node.Workers = []Worker{}
				}
				nodes = append(nodes, node)
				workerCount += len(sess.Workers)
				for _, w := range sess.Workers {
					if w.Status == WorkerWorking || w.Status == WorkerQueued || w.Status == WorkerWaiting || w.Status == WorkerPaused {
						activeWorkerCount++
					}
				}
				totalTurns += sess.TotalTurns
				if sess.Usage != nil {
					hasUsage = true
					addUsage(&totalUsage, sess.Usage)
				}
				if sess.UpdatedAt > maxUpdated {
					maxUpdated = sess.UpdatedAt
				}
				hops = append(hops, boardPostToHops(sess, title)...)
			} else {
				nodes = append(nodes, SuperagentNode{
					ConversationID: convID,
					Title:          title,
					Status:         "idle",
					TotalTurns:     0,
					Workers:        []Worker{},
					UpdatedAt:      0,
				})
			}
		}

		// 将组内的跨主 Nomi 通知与只读问询分别转为 peer_notify / consult 跳
		for _, n := range notes {
			if !inGroup[n.FromConversationID] || !inGroup[n.ToConversationID] {
				continue
			}
			fromTitle := resolveTitle(n.FromConversationID, convSessions[n.FromConversationID])
			toTitle := resolveTitle(n.ToConversationID, convSessions[n.ToConversationID])
			hops = append(hops, TraceHop{
				ID:             n.ID,
				At:             n.CreatedAt,
				SwarmID:        n.FromSwarmID,
				ConversationID: n.FromConversationID,
				FromID:         nomiNodeID(n.FromConversationID),
				FromKind:       "nomi",
				FromLabel:      fromTitle,
				ToID:           nomiNodeID(n.ToConversationID),
				ToKind:         "nomi",
				ToLabel:        toTitle,
				Action:         "peer_notify",
				Triggered:      n.Status == "acknowledged" || n.AutoWake,
				Round:          n.HopDepth,
				Summary:        truncateSummary(n.Content, 140),
			})
			if n.CreatedAt > maxUpdated {
				maxUpdated = n.CreatedAt
			}
		}
		for _, c := range consults {
			if !inGroup[c.FromConversationID] || !inGroup[c.ToConversationID] {
				continue
			}
			fromTitle := resolveTitle(c.FromConversationID, convSessions[c.FromConversationID])
			toTitle := resolveTitle(c.ToConversationID, convSessions[c.ToConversationID])
			hops = append(hops, TraceHop{
				ID:             c.ID,
				At:             c.CreatedAt,
				SwarmID:        c.FromSwarmID,
				ConversationID: c.FromConversationID,
				FromID:         nomiNodeID(c.FromConversationID),
				FromKind:       "nomi",
				FromLabel:      fromTitle,
				ToID:           nomiNodeID(c.ToConversationID),
				ToKind:         "nomi",
				ToLabel:        toTitle,
				Action:         "consult",
				Triggered:      true,
				Summary:        truncateSummary(c.Question+" → "+c.Answer, 140),
			})
			if c.CreatedAt > maxUpdated {
				maxUpdated = c.CreatedAt
			}
		}

		sort.SliceStable(nodes, func(i, j int) bool {
			ri := clusterStatusRank(nodes[i].Status)
			rj := clusterStatusRank(nodes[j].Status)
			if ri != rj {
				return ri < rj
			}
			return nodes[i].UpdatedAt > nodes[j].UpdatedAt
		})
		sort.SliceStable(hops, func(i, j int) bool {
			if hops[i].At != hops[j].At {
				return hops[i].At < hops[j].At
			}
			return hops[i].ID < hops[j].ID
		})
		if hops == nil {
			hops = []TraceHop{}
		}

		dominant := pickDominantStatus(nodes)
		clusterTitle := nodes[0].Title
		if sess := convSessions[nodes[0].ConversationID]; sess != nil && strings.TrimSpace(sess.Title) != "" {
			clusterTitle = strings.TrimSpace(sess.Title)
		}
		var usagePtr *Usage
		if hasUsage {
			usagePtr = &totalUsage
		}
		clusters = append(clusters, Cluster{
			ClusterID:         "cluster_" + root,
			Title:             clusterTitle,
			Status:            dominant,
			NomiCount:         len(nodes),
			WorkerCount:       workerCount,
			ActiveWorkerCount: activeWorkerCount,
			HopCount:          len(hops),
			TotalTurns:        totalTurns,
			Usage:             usagePtr,
			Superagents:       nodes,
			Hops:              hops,
			UpdatedAt:         maxUpdated,
		})
	}

	sort.Slice(clusters, func(i, j int) bool {
		ri := clusterStatusRank(clusters[i].Status)
		rj := clusterStatusRank(clusters[j].Status)
		if (ri <= 2) != (rj <= 2) {
			return ri <= 2
		}
		if clusters[i].UpdatedAt != clusters[j].UpdatedAt {
			return clusters[i].UpdatedAt > clusters[j].UpdatedAt
		}
		return clusters[i].ClusterID < clusters[j].ClusterID
	})
	return clusters
}
