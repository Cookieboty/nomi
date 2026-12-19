package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type botConvBridge struct {
	userData string
	router   *contract.Router
}

func newBotConvBridge(userData string, router *contract.Router) delegate.ConvBridge {
	if strings.TrimSpace(userData) == "" {
		return nil
	}
	return &botConvBridge{userData: userData, router: router}
}

var convSafeIDRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func safeBotConvID(taskID string) string {
	clean := convSafeIDRe.ReplaceAllString(strings.TrimSpace(taskID), "_")
	clean = strings.Trim(clean, "_-")
	if clean == "" {
		clean = fmt.Sprintf("%d", time.Now().UnixMilli())
	}
	id := "bot_nomi_" + clean
	if len(id) > 120 {
		id = id[:120]
	}
	return id
}

func (b *botConvBridge) CreateBotConversation(meta delegate.BotConvMeta, title, userPrompt string) (string, error) {
	store := convstore.New(b.userData)
	convID := safeBotConvID(meta.TaskID)
	now := time.Now().UnixMilli()
	name := strings.TrimSpace(title)
	if name == "" {
		name = meta.BotName
	}
	if name == "" {
		name = convID
	}
	metaObj := map[string]any{
		"id":        convID,
		"name":      name,
		"backend":   "nomi",
		"createdAt": now,
		"updatedAt": now,
		"botOrigin": map[string]any{
			"botId":   meta.BotID,
			"botName": meta.BotName,
			"runId":   meta.RunID,
			"nodeId":  meta.NodeID,
			"taskId":  meta.TaskID,
		},
	}
	if strings.TrimSpace(meta.ProjectID) != "" {
		metaObj["projectId"] = strings.TrimSpace(meta.ProjectID)
	}
	metaBytes, err := json.Marshal(metaObj)
	if err != nil {
		return "", err
	}
	msgs := []json.RawMessage{}
	if strings.TrimSpace(userPrompt) != "" {
		uBytes, _ := json.Marshal(map[string]any{
			"id":        convID + "_u1",
			"role":      "user",
			"content":   userPrompt,
			"timestamp": now,
		})
		msgs = append(msgs, uBytes)
	}
	aBytes, _ := json.Marshal(map[string]any{
		"id":            convID + "_a1",
		"role":          "assistant",
		"content":       i18n.T("ui.providers-schedule.task-handoff-initial-reply"),
		"timestamp":     now + 1,
		"handoffTaskId": meta.TaskID,
	})
	msgs = append(msgs, aBytes)
	preview := userPrompt
	if len([]rune(preview)) > 300 {
		preview = string([]rune(preview)[:300])
	}
	if _, err := store.Put(metaBytes, msgs, &preview); err != nil {
		return "", err
	}
	if b.router != nil {
		b.router.EmitTo("conversations.changed", map[string]any{"source": "bot", "ids": []string{convID}, "index": true}, "chat")
	}
	return convID, nil
}

func (b *botConvBridge) AppendBotTurn(convID, role, content, taskID string, changedFiles []string) error {
	store := convstore.New(b.userData)
	now := time.Now().UnixMilli()
	msg := map[string]any{
		"id":        fmt.Sprintf("%s_%s_%d", convID, role, now),
		"role":      role,
		"content":   content,
		"timestamp": now,
	}
	if role == "assistant" && taskID != "" {
		msg["origin"] = "background"
	}
	if len(changedFiles) > 0 {
		msg["delegateChanges"] = map[string]any{"files": changedFiles}
	}
	msgBytes, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	var updatedMeta json.RawMessage
	if existing, ok, merr := store.ConversationMeta(convID); merr == nil && ok {
		var m map[string]any
		if json.Unmarshal(existing, &m) == nil && m != nil {
			m["updatedAt"] = now
			if raw, jerr := json.Marshal(m); jerr == nil {
				updatedMeta = raw
			}
		}
	}
	if err := store.Append(convstore.AppendInput{
		ID:       convID,
		Messages: []json.RawMessage{msgBytes},
		Meta:     updatedMeta,
	}); err != nil {
		return err
	}
	if b.router != nil {
		b.router.EmitTo("conversations.changed", map[string]any{"source": "bot", "ids": []string{convID}}, "chat")
	}
	return nil
}

func (b *botConvBridge) IsUserTurnActive(convID string) bool {
	if mc := worktreeMainchatRef.Load(); mc != nil {
		for _, conv := range mc.ActiveWritingConversations() {
			if conv.ConversationID == convID {
				return true
			}
		}
	}
	return false
}

func shortBotRunID(runID string) string {
	clean := convSafeIDRe.ReplaceAllString(strings.TrimSpace(runID), "")
	if len(clean) > 8 {
		return clean[:8]
	}
	if clean == "" {
		return "run"
	}
	return clean
}

func projectSlugOf(p bots.ProjectSummary) string {
	s := strings.TrimSpace(p.Name)
	if s == "" {
		s = strings.TrimSpace(p.ID)
	}
	s = convSafeIDRe.ReplaceAllString(strings.ToLower(s), "-")
	s = strings.Trim(s, "-_")
	if s == "" {
		return "proj"
	}
	if len(s) > 24 {
		return s[:24]
	}
	return s
}

func (w *botWork) saveSnapshotLocked() error {
	cp := w.state
	cp.Plan = slices.Clone(w.state.Plan)
	cp.LockedProjects = slices.Clone(w.state.LockedProjects)
	cp.ProjectTxs = slices.Clone(w.state.ProjectTxs)
	cp.DelegatedSessions = slices.Clone(w.state.DelegatedSessions)
	return w.store.SaveProgress(w.run, w.node, w.lease, cp)
}

func (w *botWork) acquireLeaseErr(kind, resourceID string, meta map[string]any) error {
	if w == nil || w.store == nil || resourceID == "" {
		return nil
	}
	_, err := w.store.AcquireResourceLease(w.run, w.node, kind, resourceID, meta)
	return err
}

func (w *botWork) releaseLeaseErr(kind, resourceID string) error {
	if w == nil || w.store == nil || resourceID == "" {
		return nil
	}
	return w.store.ReleaseResourceLease(w.run, kind, resourceID)
}

func (w *botWork) acquireLease(kind, resourceID string, meta map[string]any) {
	_ = w.acquireLeaseErr(kind, resourceID, meta)
}

func (w *botWork) releaseLease(kind, resourceID string) {
	_ = w.releaseLeaseErr(kind, resourceID)
}

func (w *botWork) worktreeFor(projectID string) string {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	for _, tx := range w.state.ProjectTxs {
		if tx.ProjectID == projectID && tx.Isolated && tx.WorktreePath != "" && tx.Status != "aborted" {
			return tx.WorktreePath
		}
	}
	return ""
}

func (w *botWork) activeWorktrees() []string {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	var out []string
	for _, tx := range w.state.ProjectTxs {
		if tx.Isolated && tx.WorktreePath != "" && tx.Status != "applied" && tx.Status != "aborted" {
			out = append(out, tx.WorktreePath)
		}
	}
	return out
}

func (w *botWork) recordDelegation(taskID, convID, tabID, projectID, driver, status string) {
	if taskID == "" {
		return
	}
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	ref := bots.DelegatedSessionRef{
		TaskID:         taskID,
		ConversationID: convID,
		TabID:          tabID,
		ProjectID:      projectID,
		Driver:         driver,
		Status:         status,
	}
	replaced := false
	for i, cur := range w.state.DelegatedSessions {
		if cur.TaskID == taskID {
			if ref.ConversationID == "" {
				ref.ConversationID = cur.ConversationID
			}
			if ref.TabID == "" {
				ref.TabID = cur.TabID
			}
			if ref.ProjectID == "" {
				ref.ProjectID = cur.ProjectID
			}
			w.state.DelegatedSessions[i] = ref
			replaced = true
			break
		}
	}
	if !replaced {
		w.state.DelegatedSessions = append(w.state.DelegatedSessions, ref)
	}
	_ = w.saveSnapshotLocked()
}

func canonicalMatchPath(raw string) string {
	clean := filepath.Clean(raw)
	if eval, err := filepath.EvalSymlinks(clean); err == nil {
		return eval
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if eval, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{eval}, tail...)
			return filepath.Join(parts...)
		}
	}
}

func pathWithinRoot(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	cr := canonicalMatchPath(root)
	ct := canonicalMatchPath(target)
	rel, err := filepath.Rel(cr, ct)
	if err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))) {
		return true
	}
	return strings.EqualFold(cr, ct)
}

func (w *botWork) findProjectByIDOrPath(projectID, targetPath string) (bots.ProjectSummary, bool) {
	cleanTarget := strings.TrimSpace(targetPath)
	if cleanTarget != "" && filepath.IsAbs(cleanTarget) {
		for _, p := range w.allowedProjects {
			roots := append([]string{p.Primary}, p.Folders...)
			for _, r := range roots {
				if pathWithinRoot(r, cleanTarget) {
					return p, true
				}
			}
		}
		for _, tx := range w.state.ProjectTxs {
			if tx.WorktreePath != "" && pathWithinRoot(tx.WorktreePath, cleanTarget) {
				for _, p := range w.allowedProjects {
					if p.ID == tx.ProjectID {
						return p, true
					}
				}
			}
		}
		// Absolute target path is outside every authorized project root and active worktree.
		return bots.ProjectSummary{}, false
	}
	projectID = strings.TrimSpace(projectID)
	if projectID != "" {
		for _, p := range w.allowedProjects {
			if p.ID == projectID {
				return p, true
			}
		}
	}
	if len(w.allowedProjects) == 1 && projectID == "" {
		return w.allowedProjects[0], true
	}
	return bots.ProjectSummary{}, false
}

func (w *botWork) lockProjects(projects []string) error {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	if len(projects) == 0 {
		return nil
	}
	normalized := make([]string, 0, len(projects))
	for _, raw := range projects {
		pid := strings.TrimSpace(raw)
		if pid == "" {
			continue
		}
		found := false
		for _, ap := range w.allowedProjects {
			if ap.ID == pid {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: project %q is not in allowed scope", bots.ErrActionDenied, pid)
		}
		if !slices.Contains(normalized, pid) {
			normalized = append(normalized, pid)
		}
	}
	if len(w.state.LockedProjects) > 0 {
		hasInPlace := false
		for _, tx := range w.state.ProjectTxs {
			if !tx.Isolated {
				hasInPlace = true
				break
			}
		}
		if hasInPlace {
			for _, pid := range normalized {
				if !slices.Contains(w.state.LockedProjects, pid) {
					return fmt.Errorf("cannot expand project set after direct in-place writes; ask user via bot_decide first")
				}
			}
		}
	}
	w.state.LockedProjects = normalized
	return nil
}

func (w *botWork) ensureWriteScope(_ context.Context, _ string, projectID, targetPath string) (string, error) {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()

	if len(w.allowedProjects) == 0 {
		return "", nil
	}
	proj, ok := w.findProjectByIDOrPath(projectID, targetPath)
	if !ok {
		if len(w.state.LockedProjects) == 1 {
			if p, found := w.findProjectByIDOrPath(w.state.LockedProjects[0], ""); found {
				proj = p
				ok = true
			}
		}
		if !ok {
			if strings.TrimSpace(projectID) != "" {
				return "", fmt.Errorf("project %q is outside authorized workspace", projectID)
			}
			return "", nil
		}
	}

	if len(w.state.LockedProjects) > 0 {
		if !slices.Contains(w.state.LockedProjects, proj.ID) {
			return "", fmt.Errorf("project %q (%s) is outside locked project set %v; declare projects in bot_plan before first write or confirm with user", proj.ID, proj.Name, w.state.LockedProjects)
		}
	} else {
		w.state.LockedProjects = []string{proj.ID}
	}

	for _, tx := range w.state.ProjectTxs {
		if tx.ProjectID == proj.ID && tx.Status != "aborted" {
			if tx.Isolated {
				return tx.WorktreePath, nil
			}
			return "", nil
		}
	}

	gitRoot := delegate.ResolveGitRoot(proj.Primary)
	if gitRoot == "" {
		w.state.ProjectTxs = append(w.state.ProjectTxs, bots.ProjectWorktreeTx{
			ProjectID:   proj.ID,
			ProjectName: proj.Name,
			SourceCwd:   proj.Primary,
			Isolated:    false,
			Status:      "in_place",
		})
		_ = w.saveSnapshotLocked()
		return "", nil
	}

	baseHead := delegate.GitHead(gitRoot)
	baseBranch := delegate.GitCurrentBranch(gitRoot)
	dirtyMain := len(delegate.GitChanged(gitRoot)) > 0
	busyExternal := externalGitRepoBusy(gitRoot, "bot:manual:"+w.botID, "", "")
	mustIsolate := len(w.state.LockedProjects) >= 2 || !w.projectBound || dirtyMain || busyExternal
	if !mustIsolate || baseHead == "" {
		w.state.ProjectTxs = append(w.state.ProjectTxs, bots.ProjectWorktreeTx{
			ProjectID:   proj.ID,
			ProjectName: proj.Name,
			GitRoot:     gitRoot,
			SourceCwd:   proj.Primary,
			BaseBranch:  baseBranch,
			BaseHead:    baseHead,
			Isolated:    false,
			Status:      "in_place",
		})
		_ = w.saveSnapshotLocked()
		return "", nil
	}

	h, err := delegate.PrepareBotWorktree(proj.Primary, shortBotRunID(w.run), projectSlugOf(proj))
	if err != nil {
		return "", err
	}
	w.state.ProjectTxs = append(w.state.ProjectTxs, bots.ProjectWorktreeTx{
		ProjectID:    proj.ID,
		ProjectName:  proj.Name,
		GitRoot:      h.GitRoot,
		SourceCwd:    proj.Primary,
		BaseBranch:   h.BaseBranch,
		BaseHead:     baseHead,
		WorktreePath: h.WorktreePath,
		Isolated:     true,
		Status:       "isolated",
	})
	if err := w.acquireLeaseErr(bots.LeaseKindWorktree, h.WorktreePath, map[string]any{
		"projectId": proj.ID,
		"gitRoot":   h.GitRoot,
		"sourceCwd": proj.Primary,
	}); err != nil {
		delegate.ReleaseIsolation(h, nil)
		return "", fmt.Errorf("record worktree lease: %w", err)
	}
	_ = w.saveSnapshotLocked()
	return h.WorktreePath, nil
}

func (w *botWork) refreshIsolatedChangesLocked() bool {
	hasPendingChanges := false
	for idx := range w.state.ProjectTxs {
		tx := &w.state.ProjectTxs[idx]
		if !tx.Isolated || tx.Status != "isolated" || tx.WorktreePath == "" {
			continue
		}
		changed := delegate.GitChanged(tx.WorktreePath)
		tx.ChangedFiles = changed
		if len(changed) > 0 {
			hasPendingChanges = true
		}
	}
	return hasPendingChanges
}

func (w *botWork) multiProjectImpact() map[string]any {
	w.mpMu.Lock()
	projectsCopy := slices.Clone(w.state.ProjectTxs)
	delegatedCopy := slices.Clone(w.state.DelegatedSessions)
	agg := w.state.AggregateStatus
	revSummary := w.state.ReviewSummary
	w.mpMu.Unlock()
	if agg == "" {
		agg = "pending"
	}
	return map[string]any{
		"summary":           revSummary,
		"aggregateStatus":   agg,
		"projects":          projectsCopy,
		"delegatedSessions": delegatedCopy,
		"completed":         w.state.Completed,
		"plan":              w.state.Plan,
	}
}

func (w *botWork) applyMultiProjectApproval() {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	allApplied := true
	anyIsolated := false
	var lines []string
	mayWrite := func(projectID, dest string) bool {
		if w.broker == nil {
			return true
		}
		if projectID != "" {
			if ws := w.broker.WorkspaceOf(projectID); !ws.Empty() {
				return w.broker.GuardIn(ws, dest, "write", true).OK
			}
		}
		return w.broker.Guard(dest, "write", true).OK
	}

	for idx := range w.state.ProjectTxs {
		tx := &w.state.ProjectTxs[idx]
		if !tx.Isolated || (tx.Status != "isolated" && tx.Status != "conflict_preserved") {
			continue
		}
		anyIsolated = true
		h := &delegate.IsolationHandle{
			Kind:         delegate.IsoWorktree,
			Cwd:          tx.WorktreePath,
			SourceCwd:    tx.SourceCwd,
			GitRoot:      tx.GitRoot,
			WorktreePath: tx.WorktreePath,
			BaseBranch:   tx.BaseBranch,
			BaseCommit:   tx.BaseHead,
		}
		wtHead := delegate.GitHead(tx.WorktreePath)
		curHead := delegate.GitHead(tx.GitRoot)
		if tx.Status == "conflict_preserved" && wtHead != "" && wtHead != tx.BaseHead && delegate.GitIsAncestor(tx.GitRoot, wtHead, curHead) {
			delegate.ReleaseIsolation(h, nil)
			w.releaseLease(bots.LeaseKindWorktree, tx.WorktreePath)
			tx.Status = "applied"
			tx.ConflictMsg = ""
			lines = append(lines, fmt.Sprintf("%s: applied (merged preserved branch)", firstNonEmpty(tx.ProjectName, tx.ProjectID)))
			continue
		}
		changed := delegate.GitChangedSince(tx.WorktreePath, tx.BaseHead)
		tx.ChangedFiles = changed
		if len(changed) == 0 {
			delegate.ReleaseIsolation(h, nil)
			w.releaseLease(bots.LeaseKindWorktree, tx.WorktreePath)
			tx.Status = "applied"
			tx.ConflictMsg = ""
			lines = append(lines, fmt.Sprintf("%s: applied (no file changes)", firstNonEmpty(tx.ProjectName, tx.ProjectID)))
			continue
		}

		conflictReason := ""
		if tx.BaseHead != "" && curHead != tx.BaseHead {
			conflictReason = fmt.Sprintf("main repo HEAD moved (%s -> %s)", shortBotRunID(tx.BaseHead), shortBotRunID(curHead))
		}
		if conflictReason == "" {
			for _, rel := range changed {
				dest := filepath.Join(tx.GitRoot, filepath.FromSlash(rel))
				if !mayWrite(tx.ProjectID, dest) {
					conflictReason = "write denied for " + rel
					break
				}
				if !delegate.IsMainPathClean(tx.GitRoot, rel) {
					conflictReason = "main working tree modified " + rel
					break
				}
			}
		}
		if conflictReason != "" {
			allApplied = false
			if len(delegate.GitChanged(tx.WorktreePath)) > 0 || tx.BranchName == "" {
				branch, err := delegate.PreserveBotConflictBranch(h, shortBotRunID(w.run), firstNonEmpty(tx.ProjectName, tx.ProjectID), w.state.ReviewSummary)
				if err == nil && branch != "" {
					tx.BranchName = branch
				}
			}
			tx.Status = "conflict_preserved"
			tx.ConflictMsg = conflictReason
			_ = w.store.UpdateResourceLeaseMeta(w.run, bots.LeaseKindWorktree, tx.WorktreePath, map[string]any{
				"projectId":  tx.ProjectID,
				"gitRoot":    tx.GitRoot,
				"sourceCwd":  tx.SourceCwd,
				"branchName": tx.BranchName,
				"preserved":  true,
			})
			lines = append(lines, fmt.Sprintf("%s: conflict_preserved (%s; worktree=%s branch=%s)", firstNonEmpty(tx.ProjectName, tx.ProjectID), conflictReason, tx.WorktreePath, tx.BranchName))
			continue
		}

		tx.Status = "prechecked"
		ar := delegate.ApplyWorktreeToMain(h, changed, func(dest string) bool { return mayWrite(tx.ProjectID, dest) })
		if len(ar.Conflicted) > 0 || len(ar.Denied) > 0 || len(ar.Skipped) > 0 {
			allApplied = false
			if len(delegate.GitChanged(tx.WorktreePath)) > 0 || tx.BranchName == "" {
				branch, err := delegate.PreserveBotConflictBranch(h, shortBotRunID(w.run), firstNonEmpty(tx.ProjectName, tx.ProjectID), w.state.ReviewSummary)
				if err == nil && branch != "" {
					tx.BranchName = branch
				}
			}
			tx.Status = "conflict_preserved"
			tx.ConflictMsg = fmt.Sprintf("apply incomplete (conflicted=%v denied=%v skipped=%v)", ar.Conflicted, ar.Denied, ar.Skipped)
			_ = w.store.UpdateResourceLeaseMeta(w.run, bots.LeaseKindWorktree, tx.WorktreePath, map[string]any{
				"projectId":  tx.ProjectID,
				"gitRoot":    tx.GitRoot,
				"sourceCwd":  tx.SourceCwd,
				"branchName": tx.BranchName,
				"preserved":  true,
			})
			lines = append(lines, fmt.Sprintf("%s: conflict_preserved (%s)", firstNonEmpty(tx.ProjectName, tx.ProjectID), tx.ConflictMsg))
			continue
		}

		delegate.ReleaseIsolation(h, nil)
		w.releaseLease(bots.LeaseKindWorktree, tx.WorktreePath)
		tx.Status = "applied"
		tx.ConflictMsg = ""
		lines = append(lines, fmt.Sprintf("%s: applied (%d files)", firstNonEmpty(tx.ProjectName, tx.ProjectID), len(ar.Applied)))
	}

	if !anyIsolated {
		w.state.AggregateStatus = "all_applied"
	} else if allApplied {
		w.state.AggregateStatus = "all_applied"
	} else {
		w.state.AggregateStatus = "partially_applied"
	}
	w.state.Feedback = "multi_project_review " + w.state.AggregateStatus + ": " + strings.Join(lines, "; ")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (a *bootstrapApp) botResourceLeaseReclaimer() func(bots.ResourceLease) error {
	return func(lease bots.ResourceLease) error {
		switch lease.ResourceKind {
		case bots.LeaseKindWorktree:
			if bots.LeasePreserved(lease) {
				return nil
			}
			gitRoot, _ := lease.Meta["gitRoot"].(string)
			sourceCwd, _ := lease.Meta["sourceCwd"].(string)
			if gitRoot != "" && lease.ResourceID != "" {
				delegate.ReleaseIsolation(&delegate.IsolationHandle{
					Kind:         delegate.IsoWorktree,
					GitRoot:      gitRoot,
					SourceCwd:    sourceCwd,
					WorktreePath: lease.ResourceID,
					Cwd:          lease.ResourceID,
				}, nil)
			}
		case bots.LeaseKindDelegatedTask:
			if a.b8 != nil && a.b8.Tasks != nil && lease.ResourceID != "" {
				_, _ = a.b8.Tasks.Command(lease.ResourceID, tasks.Command{Type: "cancel"})
			}
		case bots.LeaseKindCliTab:
			if harnessOrch != nil && lease.ResourceID != "" {
				harnessOrch.CancelTab(lease.ResourceID)
			}
		case bots.LeaseKindWebView:
			if a.browsers != nil && lease.RunID != "" {
				a.browsers.CloseRun(lease.RunID)
			}
		case bots.LeaseKindComputerSession:
			if computerSvc != nil && lease.RunID != "" {
				if broker := computerSvc.SessionBroker(); broker != nil {
					broker.ReleaseOwner("bot:run:" + lease.RunID)
				}
			}
		}
		return nil
	}
}

func (a *bootstrapApp) runBotDriverDelegation(ctx context.Context, req bots.AgentRequest, broker *desktop.PermissionBroker) (bots.AgentResponse, error) {
	if a.toolRegistry == nil {
		return bots.AgentResponse{}, fmt.Errorf("tool registry unavailable for driver %q", req.Driver)
	}
	toolName := "delegate_to_cli"
	if req.Driver == "nomi" {
		toolName = "delegate_to_nomi"
	}
	def, ok := a.toolRegistry.Get(toolName)
	if !ok || def.Execute == nil {
		return bots.AgentResponse{}, fmt.Errorf("delegation tool %q not found", toolName)
	}
	allowedIDs := botAllowedProjectIDs(req.ProjectID, req.ProjectBound, req.Projects)
	store := a.b8.Bots.Store
	state, err := store.LoadProgress(req.RunID, req.NodeID)
	if err != nil {
		return bots.AgentResponse{}, err
	}
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	w := &botWork{
		store:           store,
		run:             req.RunID,
		node:            req.NodeID,
		lease:           bots.StepLease(ctx),
		botID:           req.BotID,
		botName:         req.BotName,
		projectBound:    req.ProjectBound,
		allowedProjects: req.Projects,
		broker:          broker,
		state:           state,
		cancel:          cancel,
	}
	computerPolicy := &harness.ComputerMcpPolicy{Enabled: false}
	if req.Computer != nil {
		scope := w.computerScope(call, req.Computer, cancel)
		computerPolicy.Enabled = req.Computer.AllowAx || req.Computer.AllowPointer
		computerPolicy.Wrap = func(mcpCtx context.Context) context.Context {
			mcpCtx = igtools.WithLiveBotGrant(mcpCtx, w.granted)
			mcpCtx = igtools.WithBotComputer(mcpCtx, scope)
			return withComputerBotActor(mcpCtx, req.BotName)
		}
	}
	call = harness.WithComputerMcpPolicy(call, computerPolicy)
	call = desktop.WithRootProvenance(call, desktop.CallProvenance{
		RootKind:          desktop.ProvenanceBotManual,
		BotID:             req.BotID,
		BotName:           req.BotName,
		RunID:             req.RunID,
		NodeID:            req.NodeID,
		Depth:             0,
		Tainted:           req.Tainted,
		AllowedProjectIDs: allowedIDs,
		WorktreeFor:       w.worktreeFor,
		ActiveWorktrees:   w.activeWorktrees,
		EnsureWriteScope:  w.ensureWriteScope,
		PauseParent:       func() func() { return bots.PauseStepForUser(ctx) },
		AcquireLease:      w.acquireLease,
		ReleaseLease:      w.releaseLease,
		RecordDelegation:  w.recordDelegation,
	})
	in := u.NewObj(
		"goal", req.Brief,
		"done_when", "Complete the requested task and report results.",
		"background", false,
	)
	if toolName == "delegate_to_cli" {
		in.Set("cli", req.Driver)
	}
	if req.ProjectID != "" {
		in.Set("projectId", req.ProjectID)
	}
	if req.Cwd != "" {
		in.Set("cwd", req.Cwd)
	}
	if req.Model != "" {
		in.Set("model", req.Model)
	}
	out, err := def.Execute(call, in, tools.ExecContext{
		ConversationID: botConversationID(req.BotID, req.RunID, req.TriggerKind, req.Tainted),
		ProjectID:      req.ProjectID,
		Cwd:            req.Cwd,
		UserText:       req.Brief,
	})
	if err != nil {
		return bots.AgentResponse{}, err
	}
	if o, ok := out.(*u.Obj); ok {
		if o.Get("ok") == false {
			errObj, _ := o.Get("error").(*u.Obj)
			msg := u.Str(o.Get("error"))
			if errObj != nil {
				msg = u.Str(errObj.Get("message"))
			}
			return bots.AgentResponse{}, fmt.Errorf("driver %s failed: %s", req.Driver, msg)
		}
		data, _ := o.Get("data").(*u.Obj)
		if data == nil {
			data = o
		}
		summary := u.Str(data.Get("summary"))
		if summary == "" {
			summary = u.Stringify(data)
		}
		var arts []string
		if rawFiles, ok := data.Get("changedFiles").([]any); ok {
			for _, f := range rawFiles {
				if fs := u.Str(f); fs != "" {
					arts = append(arts, fs)
				}
			}
		}
		return bots.AgentResponse{Summary: summary, Artifacts: arts, Data: data}, nil
	}
	return bots.AgentResponse{Summary: fmt.Sprint(out), Data: out}, nil
}
