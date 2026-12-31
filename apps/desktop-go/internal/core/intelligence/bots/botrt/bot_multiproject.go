package botrt

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
)

type botConvBridge struct {
	userData       string
	store          *convstore.Store
	router         *contract.Router
	userTurnActive func(string) bool
}

func (b *botConvBridge) conv() *convstore.Store {
	if b.store != nil {
		return b.store
	}
	return convstore.New(b.userData)
}

func newBotConvBridge(userData string, store *convstore.Store, router *contract.Router, isUserTurnActive ...func(string) bool) delegate.ConvBridge {
	if strings.TrimSpace(userData) == "" && store == nil {
		return nil
	}
	var turnFn func(string) bool
	if len(isUserTurnActive) > 0 {
		turnFn = isUserTurnActive[0]
	}
	return &botConvBridge{userData: userData, store: store, router: router, userTurnActive: turnFn}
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
	store := b.conv()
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
	store := b.conv()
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
	if b.userTurnActive != nil {
		return b.userTurnActive(convID)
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

const maxPersistedChangedFiles = 200

func (w *botWork) saveSnapshotLocked() error {
	w.stateMu.Lock()
	cp := w.state
	cp.Plan = slices.Clone(w.state.Plan)
	cp.Receipts = maps.Clone(w.state.Receipts)
	cp.LockedProjects = slices.Clone(w.state.LockedProjects)
	cp.ProjectTxs = slices.Clone(w.state.ProjectTxs)
	cp.DelegatedSessions = slices.Clone(w.state.DelegatedSessions)
	w.stateMu.Unlock()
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
		if tx.ProjectID == projectID && tx.Isolated && tx.WorktreePath != "" && tx.Status != "applied" && tx.Status != "aborted" {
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
	w.stateMu.Lock()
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
	w.stateMu.Unlock()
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

func expandHomeDir(raw string) string {
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if raw == "~" {
				return home
			}
			return filepath.Join(home, raw[2:])
		}
	}
	return raw
}

func (w *botWork) findProjectByIDOrPath(projectID, targetPath string) (bots.ProjectSummary, bool) {
	cleanTarget := expandHomeDir(strings.TrimSpace(targetPath))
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
	if w.projectBound && len(w.allowedProjects) == 1 && projectID == "" {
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
	w.stateMu.Lock()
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
					w.stateMu.Unlock()
					return fmt.Errorf("cannot expand project set after direct in-place writes; ask user via bot_decide first")
				}
			}
		}
	}
	w.state.LockedProjects = normalized
	w.stateMu.Unlock()
	return nil
}

func (w *botWork) ensureWriteScope(ctx context.Context, _ string, projectID, targetPath string) (string, error) {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()

	if w.scratchDir != "" {
		if expandedTarget := expandHomeDir(strings.TrimSpace(targetPath)); expandedTarget != "" && pathWithinRoot(w.scratchDir, expandedTarget) {
			return "", nil
		}
	}
	if len(w.allowedProjects) == 0 {
		return "", nil
	}
	proj, ok := w.findProjectByIDOrPath(projectID, targetPath)
	if !ok {
		expandedTarget := expandHomeDir(strings.TrimSpace(targetPath))
		if !(expandedTarget != "" && filepath.IsAbs(expandedTarget)) && len(w.state.LockedProjects) == 1 {
			if p, found := w.findProjectByIDOrPath(w.state.LockedProjects[0], ""); found {
				proj = p
				ok = true
			}
		}
		if !ok {
			if strings.TrimSpace(projectID) == "" && expandedTarget != "" && filepath.IsAbs(expandedTarget) && w.broker != nil {
				if g := w.broker.Guard(expandedTarget, "write", true); g.OK && w.broker.WithinTaskPaths(ctx, g.Real) {
					return "", nil
				}
			}
			if strings.TrimSpace(projectID) != "" || (expandedTarget != "" && filepath.IsAbs(expandedTarget)) {
				return "", fmt.Errorf("project %q is outside authorized workspace", firstNonEmpty(projectID, targetPath))
			}
			return "", nil
		}
	}

	w.stateMu.Lock()
	if len(w.state.LockedProjects) > 0 {
		if !slices.Contains(w.state.LockedProjects, proj.ID) {
			locked := slices.Clone(w.state.LockedProjects)
			w.stateMu.Unlock()
			return "", fmt.Errorf("project %q (%s) is outside locked project set %v; declare projects in bot_plan before first write or confirm with user", proj.ID, proj.Name, locked)
		}
	} else {
		w.state.LockedProjects = []string{proj.ID}
	}

	for idx := range w.state.ProjectTxs {
		tx := &w.state.ProjectTxs[idx]
		if tx.ProjectID == proj.ID && tx.Status != "applied" && tx.Status != "aborted" {
			if tx.Isolated {
				if st, err := os.Stat(tx.WorktreePath); err == nil && st.IsDir() {
					wtPath := tx.WorktreePath
					w.stateMu.Unlock()
					return wtPath, nil
				}
				tx.Status = "aborted"
				continue
			}
			w.stateMu.Unlock()
			return "", nil
		}
	}
	w.stateMu.Unlock()

	gitRoot := delegate.ResolveGitRoot(proj.Primary)
	if gitRoot == "" {
		w.stateMu.Lock()
		w.state.ProjectTxs = append(w.state.ProjectTxs, bots.ProjectWorktreeTx{
			ProjectID:   proj.ID,
			ProjectName: proj.Name,
			SourceCwd:   proj.Primary,
			Isolated:    false,
			Status:      "in_place",
		})
		w.stateMu.Unlock()
		_ = w.saveSnapshotLocked()
		return "", nil
	}

	baseHead := delegate.GitHead(gitRoot)
	baseBranch := delegate.GitCurrentBranch(gitRoot)
	dirtyMain := len(delegate.GitChanged(gitRoot)) > 0
	busyExternal := w.extBusyFn != nil && w.extBusyFn(gitRoot, "bot:manual:"+w.botID, "", "")
	w.stateMu.Lock()
	lockedCount := len(w.state.LockedProjects)
	w.stateMu.Unlock()
	mustIsolate := lockedCount >= 2 || !w.projectBound || dirtyMain || busyExternal
	if !mustIsolate || baseHead == "" {
		w.stateMu.Lock()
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
		w.stateMu.Unlock()
		_ = w.saveSnapshotLocked()
		return "", nil
	}

	nodeKey := shortBotRunID(w.run) + "-" + sanitizeWorktreeSlug(w.node)
	h, err := delegate.PrepareBotWorktree(proj.Primary, nodeKey, projectSlugOf(proj))
	if err != nil {
		return "", err
	}
	w.stateMu.Lock()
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
	w.stateMu.Unlock()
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

func sanitizeWorktreeSlug(s string) string {
	s = convSafeIDRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	s = strings.Trim(s, "-_")
	if s == "" {
		return "node"
	}
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func capChangedFiles(files []string) ([]string, int) {
	total := len(files)
	if total <= maxPersistedChangedFiles {
		return files, total
	}
	return slices.Clone(files[:maxPersistedChangedFiles]), total
}

func resolveEffectiveWorktreeBase(gitRoot, worktreePath, baseHead string) (effectiveBase, curHead, wtHead string) {
	curHead = delegate.GitHead(gitRoot)
	wtHead = delegate.GitHead(worktreePath)
	effectiveBase = baseHead
	if curHead != "" && wtHead != "" && curHead != effectiveBase && delegate.GitIsAncestor(gitRoot, curHead, wtHead) {
		effectiveBase = curHead
	}
	return effectiveBase, curHead, wtHead
}

func (w *botWork) refreshIsolatedChangesLocked() bool {
	hasPendingChanges := false
	for idx := range w.state.ProjectTxs {
		tx := &w.state.ProjectTxs[idx]
		if !tx.Isolated || tx.Status != "isolated" || tx.WorktreePath == "" {
			continue
		}
		effectiveBase, _, _ := resolveEffectiveWorktreeBase(tx.GitRoot, tx.WorktreePath, tx.BaseHead)
		changed := delegate.GitChangedSince(tx.WorktreePath, effectiveBase)
		capped, total := capChangedFiles(changed)
		w.stateMu.Lock()
		if effectiveBase != tx.BaseHead {
			tx.BaseHead = effectiveBase
		}
		tx.ChangedFiles = capped
		tx.ChangedFileCount = total
		w.stateMu.Unlock()
		if total > 0 {
			hasPendingChanges = true
		}
	}
	return hasPendingChanges
}

func (w *botWork) multiProjectImpactLocked() map[string]any {
	projectsCopy := slices.Clone(w.state.ProjectTxs)
	delegatedCopy := slices.Clone(w.state.DelegatedSessions)
	agg := w.state.AggregateStatus
	revSummary := w.state.ReviewSummary
	completed := w.state.Completed
	retryAttempts := w.state.RetryAttempts
	plan := slices.Clone(w.state.Plan)
	if agg == "" {
		agg = "pending"
	}
	return map[string]any{
		"summary":           revSummary,
		"aggregateStatus":   agg,
		"retryAttempts":     retryAttempts,
		"projects":          projectsCopy,
		"delegatedSessions": delegatedCopy,
		"completed":         completed,
		"plan":              plan,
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

	type pendingTx struct {
		idx            int
		h              *delegate.IsolationHandle
		changed        []string
		conflictReason string
		alreadyDone    bool
		doneNote       string
	}
	var plan []pendingTx

	// Phase 1: precheck all isolated/conflict_preserved repos before landing any file.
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
		effectiveBase, curHead, wtHead := resolveEffectiveWorktreeBase(tx.GitRoot, tx.WorktreePath, tx.BaseHead)
		if effectiveBase != tx.BaseHead {
			tx.BaseHead = effectiveBase
			h.BaseCommit = effectiveBase
		}
		if tx.Status == "conflict_preserved" && wtHead != "" && curHead != "" &&
			((wtHead != effectiveBase && delegate.GitIsAncestor(tx.GitRoot, wtHead, curHead)) ||
				(curHead != effectiveBase && len(delegate.GitChangedSince(tx.WorktreePath, curHead)) == 0)) {
			plan = append(plan, pendingTx{idx: idx, h: h, alreadyDone: true, doneNote: "applied (merged/resolved preserved branch)"})
			continue
		}
		changed := delegate.GitChangedSince(tx.WorktreePath, effectiveBase)
		capped, total := capChangedFiles(changed)
		tx.ChangedFiles = capped
		tx.ChangedFileCount = total
		if len(changed) == 0 {
			plan = append(plan, pendingTx{idx: idx, h: h, alreadyDone: true, doneNote: "applied (no file changes)"})
			continue
		}
		conflictReason := ""
		if effectiveBase != "" && curHead != "" && curHead != effectiveBase {
			if !delegate.GitIsAncestor(tx.GitRoot, effectiveBase, curHead) {
				conflictReason = fmt.Sprintf("main repo HEAD diverged (%s -> %s)", shortBotRunID(effectiveBase), shortBotRunID(curHead))
			} else if overlap := delegate.GitChangedOverlapBetween(tx.GitRoot, effectiveBase, curHead, changed); len(overlap) > 0 {
				conflictReason = fmt.Sprintf("main repo HEAD moved (%s -> %s) and modified %s", shortBotRunID(effectiveBase), shortBotRunID(curHead), overlap[0])
			}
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
		plan = append(plan, pendingTx{idx: idx, h: h, changed: changed, conflictReason: conflictReason})
	}

	// Phase 2: apply clean transactions individually; preserve conflicting ones without touching their main trees.
	for _, item := range plan {
		tx := &w.state.ProjectTxs[item.idx]
		if item.alreadyDone {
			delegate.ReleaseIsolation(item.h, nil)
			w.releaseLease(bots.LeaseKindWorktree, tx.WorktreePath)
			tx.Status = "applied"
			tx.ConflictMsg = ""
			lines = append(lines, fmt.Sprintf("%s: %s", firstNonEmpty(tx.ProjectName, tx.ProjectID), item.doneNote))
			continue
		}
		if item.conflictReason != "" {
			allApplied = false
			if len(delegate.GitChanged(tx.WorktreePath)) > 0 || tx.BranchName == "" {
				branch, err := delegate.PreserveBotConflictBranch(item.h, shortBotRunID(w.run), firstNonEmpty(tx.ProjectName, tx.ProjectID), w.state.ReviewSummary)
				if err == nil && branch != "" {
					tx.BranchName = branch
				}
			}
			tx.Status = "conflict_preserved"
			tx.ConflictMsg = item.conflictReason
			_ = w.store.UpdateResourceLeaseMeta(w.run, bots.LeaseKindWorktree, tx.WorktreePath, map[string]any{
				"projectId":  tx.ProjectID,
				"gitRoot":    tx.GitRoot,
				"sourceCwd":  tx.SourceCwd,
				"branchName": tx.BranchName,
				"preserved":  true,
			})
			lines = append(lines, fmt.Sprintf("%s: conflict_preserved (%s; worktree=%s branch=%s)", firstNonEmpty(tx.ProjectName, tx.ProjectID), item.conflictReason, tx.WorktreePath, tx.BranchName))
			continue
		}

		tx.Status = "prechecked"
		ar := delegate.ApplyWorktreeToMain(item.h, item.changed, func(dest string) bool { return mayWrite(tx.ProjectID, dest) })
		if len(ar.Conflicted) > 0 || len(ar.Denied) > 0 || len(ar.Skipped) > 0 {
			allApplied = false
			if len(delegate.GitChanged(tx.WorktreePath)) > 0 || tx.BranchName == "" {
				branch, err := delegate.PreserveBotConflictBranch(item.h, shortBotRunID(w.run), firstNonEmpty(tx.ProjectName, tx.ProjectID), w.state.ReviewSummary)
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

		delegate.ReleaseIsolation(item.h, nil)
		w.releaseLease(bots.LeaseKindWorktree, tx.WorktreePath)
		tx.Status = "applied"
		tx.ConflictMsg = ""
		lines = append(lines, fmt.Sprintf("%s: applied (%d files)", firstNonEmpty(tx.ProjectName, tx.ProjectID), len(ar.Applied)))
	}

	w.stateMu.Lock()
	if !anyIsolated {
		w.state.AggregateStatus = "all_applied"
	} else if allApplied {
		w.state.AggregateStatus = "all_applied"
	} else {
		w.state.AggregateStatus = "partially_applied"
	}
	w.state.Feedback = "multi_project_review " + w.state.AggregateStatus + ": " + strings.Join(lines, "; ")
	w.stateMu.Unlock()
}

func (w *botWork) preserveRemainingIsolatedBranches() {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	anyApplied := false
	var branches []string
	for idx := range w.state.ProjectTxs {
		tx := &w.state.ProjectTxs[idx]
		if tx.Status == "applied" {
			anyApplied = true
			continue
		}
		if !tx.Isolated || (tx.Status != "isolated" && tx.Status != "conflict_preserved") {
			continue
		}
		h := &delegate.IsolationHandle{
			Kind:         delegate.IsoWorktree,
			Cwd:          tx.WorktreePath,
			SourceCwd:    tx.SourceCwd,
			GitRoot:      tx.GitRoot,
			WorktreePath: tx.WorktreePath,
			BaseBranch:   tx.BaseBranch,
			BaseCommit:   tx.BaseHead,
		}
		if len(delegate.GitChanged(tx.WorktreePath)) > 0 || tx.BranchName == "" {
			branch, err := delegate.PreserveBotConflictBranch(h, shortBotRunID(w.run), firstNonEmpty(tx.ProjectName, tx.ProjectID), w.state.ReviewSummary)
			if err == nil && branch != "" {
				tx.BranchName = branch
			}
		}
		tx.Status = "conflict_preserved"
		_ = w.store.UpdateResourceLeaseMeta(w.run, bots.LeaseKindWorktree, tx.WorktreePath, map[string]any{
			"projectId":  tx.ProjectID,
			"gitRoot":    tx.GitRoot,
			"sourceCwd":  tx.SourceCwd,
			"branchName": tx.BranchName,
			"preserved":  true,
		})
		if tx.BranchName != "" {
			branches = append(branches, tx.BranchName)
		}
	}
	w.stateMu.Lock()
	if anyApplied {
		w.state.AggregateStatus = "partially_applied"
	} else {
		w.state.AggregateStatus = "preserved"
	}
	w.state.RetryAttempts = 0
	if len(branches) > 0 {
		w.state.Feedback = "multi_project_review branch_preserved: " + strings.Join(branches, ", ")
	} else {
		w.state.Feedback = "multi_project_review branch_preserved"
	}
	w.stateMu.Unlock()
}

func (w *botWork) discardRemainingIsolatedChanges() {
	w.mpMu.Lock()
	defer w.mpMu.Unlock()
	for idx := range w.state.ProjectTxs {
		tx := &w.state.ProjectTxs[idx]
		if !tx.Isolated || (tx.Status != "isolated" && tx.Status != "conflict_preserved") {
			continue
		}
		h := &delegate.IsolationHandle{
			Kind:         delegate.IsoWorktree,
			Cwd:          tx.WorktreePath,
			SourceCwd:    tx.SourceCwd,
			GitRoot:      tx.GitRoot,
			WorktreePath: tx.WorktreePath,
			BaseBranch:   tx.BaseBranch,
			BaseCommit:   tx.BaseHead,
		}
		delegate.ReleaseIsolation(h, nil)
		if tx.BranchName != "" {
			delegate.DeleteBotPreservedBranch(tx.GitRoot, tx.BranchName)
		}
		w.releaseLease(bots.LeaseKindWorktree, tx.WorktreePath)
		tx.Status = "aborted"
		tx.ConflictMsg = ""
	}
	w.stateMu.Lock()
	w.state.AggregateStatus = "discarded"
	w.state.RetryAttempts = 0
	w.state.Feedback = "multi_project_review discarded_isolated_changes"
	w.stateMu.Unlock()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (a *Runtime) botResourceLeaseReclaimer() func(bots.ResourceLease) error {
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
			if a.tasksSvc != nil && lease.ResourceID != "" {
				_, _ = a.tasksSvc.Command(lease.ResourceID, tasks.Command{Type: "cancel"})
			}
		case bots.LeaseKindCliTab:
			if o := a.getHarnessOrch(); o != nil && lease.ResourceID != "" {
				o.CancelTab(lease.ResourceID)
			}
		case bots.LeaseKindWebView:
			if a.browsers != nil && lease.RunID != "" {
				a.browsers.CloseRun(lease.RunID)
			}
		case bots.LeaseKindComputerSession:
			if cs := a.getComputerSvc(); cs != nil && lease.RunID != "" {
				if broker := cs.SessionBroker(); broker != nil {
					broker.ReleaseOwner("bot:run:" + lease.RunID)
				}
			}
		}
		return nil
	}
}
