package hostadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type mainchatDeleteView interface {
	Delete(id string) error
}

type mainchatRewindView interface {
	Rewind(id, message string, expected *uint64) error
}

func recoveryApprovalCard(detail string) mobilecp.PendingApproval {
	summary := strings.TrimSpace(detail)
	if summary == "" {
		summary = "recovery"
	}
	return mobilecp.PendingApproval{
		ID:      mobilecpPendingApproval,
		Kind:    "plan",
		Summary: summary,
		Options: []mobilecp.ApprovalOption{
			{ID: "new-native", Kind: "recovery", Name: "New session"},
			{ID: "rollback-switch", Kind: "recovery", Name: "Rollback"},
			{ID: "abandon", Kind: "recovery", Name: "Abandon"},
		},
	}
}

func (m *mobilecpSessionSource) convSummaryByID(cid string) (mobilecp.SessionSummary, error) {
	meta, preview, ok := m.convMetaAllowArchived(cid)
	if !ok {
		return mobilecp.SessionSummary{}, mobilecp.ErrSessionNotFound
	}
	pid, pname := m.resolveProjectName(meta.ProjectID, meta.Cwd)
	sum := mobilecp.SessionSummary{
		ID:          mobilecpConvPrefix + cid,
		Kind:        mobilecp.KindConversation,
		Title:       conversationTitle(meta, preview),
		Status:      mobilecp.StatusIdle,
		Backend:     meta.Backend,
		ProjectID:   pid,
		ProjectName: pname,
		UpdatedAt:   meta.UpdatedAt,
		Pinned:      meta.IsPinned(),
		Archived:    meta.Archived(),
	}
	if rt, err := m.runtimeState(cid); err == nil {
		sum.Status = runtimeStatus(rt)
		sum.PendingApprovals = convPendingApprovalCount(rt)
		if rt.Backend != "" {
			sum.Backend = rt.Backend
		}
		sum.Model, sum.ModelLabel, sum.Effort = m.summarizeConvModel(meta, &rt)
	} else {
		sum.Model, sum.ModelLabel, sum.Effort = m.summarizeConvModel(meta, nil)
	}
	return sum, nil
}

func (m *mobilecpSessionSource) tabSummaryByID(tid string) (mobilecp.SessionSummary, error) {
	orch := m.orchestrator()
	if orch == nil || !mobilecpTabIDOK(tid) {
		return mobilecp.SessionSummary{}, mobilecp.ErrSessionNotFound
	}
	var sum mobilecp.SessionSummary
	var found bool
	if err := callOrchSafe(func() {
		if !orch.HasTab(tid) {
			return
		}
		obj := orch.ListTabs()
		if obj == nil {
			return
		}
		items, _ := obj.Get("tabs").([]any)
		for _, x := range items {
			tab, _ := x.(*util.Obj)
			if tab == nil || util.Str(tab.Get("id")) != tid {
				continue
			}
			pid, pname := m.resolveProjectName(util.Str(tab.Get("projectId")), util.Str(tab.Get("cwd")))
			updatedAt, _ := util.Num(tab.Get("updatedAt"))
			sum = mobilecp.SessionSummary{
				ID:          mobilecpTabPrefix + tid,
				Kind:        mobilecp.KindAgentTab,
				Title:       util.Str(tab.Get("title")),
				Status:      tabStatus(tab, orch),
				Backend:     util.Str(tab.Get("backend")),
				ProjectID:   pid,
				ProjectName: pname,
				UpdatedAt:   int64(updatedAt),
			}
			found = true
			return
		}
	}); err != nil || !found {
		return mobilecp.SessionSummary{}, mobilecp.ErrSessionNotFound
	}
	return sum, nil
}

func (m *mobilecpSessionSource) patchConvMeta(cid string, managedPatch mainchat.ManagedMetaPatch, applyJSON func(obj map[string]any)) error {
	if m.store == nil {
		return mobilecp.ErrSessionNotFound
	}
	if m.store.IsManaged(cid) {
		mv, ok := m.runtimes.(mainchatModelView)
		if !ok {
			return mobilecp.NewError(mobilecp.CodeUnavailable, "managed metadata updates unavailable")
		}
		if err := mv.UpdateMeta(cid, managedPatch); err != nil {
			if errors.Is(err, convstore.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
				return mobilecp.ErrSessionNotFound
			}
			return mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
		}
		m.notifyConvChanged(cid)
		return nil
	}
	st, err := m.store.State()
	if err != nil {
		return err
	}
	var rawMeta json.RawMessage
	for _, item := range st.Conversations {
		info := decodeMeta(item)
		if info.ID == cid {
			rawMeta = item
			break
		}
	}
	if len(rawMeta) == 0 {
		return mobilecp.ErrSessionNotFound
	}
	obj := map[string]any{}
	if err := json.Unmarshal(rawMeta, &obj); err != nil {
		return err
	}
	applyJSON(obj)
	nextRaw, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	if _, err := m.store.Put(nextRaw, nil, nil); err != nil {
		return err
	}
	m.notifyConvChanged(cid)
	return nil
}

func (m *mobilecpSessionSource) ListWithOptions(ctx context.Context, includeArchived bool) ([]mobilecp.SessionSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := append(m.conversationsWithOptions(includeArchived), m.tabs()...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && betterSession(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	if len(out) > mobilecpListLimit {
		out = out[:mobilecpListLimit]
	}
	return out, nil
}

func (m *mobilecpSessionSource) RenameSession(ctx context.Context, sessionID, title string) (mobilecp.SessionSummary, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SessionSummary{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return mobilecp.SessionSummary{}, mobilecp.NewError(mobilecp.CodeBadInput, "title is required")
	}
	switch {
	case strings.HasPrefix(sessionID, mobilecpConvPrefix):
		cid := sessionID[len(mobilecpConvPrefix):]
		t := title
		err := m.patchConvMeta(cid, mainchat.ManagedMetaPatch{Name: &t}, func(obj map[string]any) {
			obj["name"] = t
		})
		if err != nil {
			return mobilecp.SessionSummary{}, err
		}
		return m.convSummaryByID(cid)
	case strings.HasPrefix(sessionID, mobilecpTabPrefix):
		tid := sessionID[len(mobilecpTabPrefix):]
		orch := m.orchestrator()
		if orch == nil || !mobilecpTabIDOK(tid) {
			return mobilecp.SessionSummary{}, mobilecp.ErrSessionNotFound
		}
		if err := callOrchSafe(func() { orch.RenameTab(tid, title) }); err != nil {
			return mobilecp.SessionSummary{}, mobilecp.ErrSessionNotFound
		}
		return m.tabSummaryByID(tid)
	}
	return mobilecp.SessionSummary{}, mobilecp.ErrSessionNotFound
}

func (m *mobilecpSessionSource) PinSession(ctx context.Context, sessionID string, pinned bool) (mobilecp.SessionSummary, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SessionSummary{}, err
	}
	if !strings.HasPrefix(sessionID, mobilecpConvPrefix) {
		return mobilecp.SessionSummary{}, mobilecp.NewError(mobilecp.CodeBadInput, "only conversations can be pinned")
	}
	cid := sessionID[len(mobilecpConvPrefix):]
	var ptr *int64
	if pinned {
		now := time.Now().UnixMilli()
		ptr = &now
	}
	err := m.patchConvMeta(cid, mainchat.ManagedMetaPatch{PinnedAtSet: true, PinnedAt: ptr}, func(obj map[string]any) {
		if ptr == nil {
			delete(obj, "pinnedAt")
		} else {
			obj["pinnedAt"] = *ptr
		}
	})
	if err != nil {
		return mobilecp.SessionSummary{}, err
	}
	return m.convSummaryByID(cid)
}

func (m *mobilecpSessionSource) ArchiveSession(ctx context.Context, sessionID string, archived bool) (mobilecp.SessionSummary, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SessionSummary{}, err
	}
	if !strings.HasPrefix(sessionID, mobilecpConvPrefix) {
		return mobilecp.SessionSummary{}, mobilecp.NewError(mobilecp.CodeBadInput, "only conversations can be archived")
	}
	cid := sessionID[len(mobilecpConvPrefix):]
	if archived {
		_ = m.Cancel(ctx, sessionID)
	}
	var ptr *int64
	if archived {
		now := time.Now().UnixMilli()
		ptr = &now
	}
	err := m.patchConvMeta(cid, mainchat.ManagedMetaPatch{ArchivedAtSet: true, ArchivedAt: ptr}, func(obj map[string]any) {
		if ptr == nil {
			delete(obj, "archivedAt")
		} else {
			obj["archivedAt"] = *ptr
		}
	})
	if err != nil {
		return mobilecp.SessionSummary{}, err
	}
	return m.convSummaryByID(cid)
}

func (m *mobilecpSessionSource) DeleteSession(ctx context.Context, sessionID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(sessionID, mobilecpConvPrefix):
		cid := sessionID[len(mobilecpConvPrefix):]
		if m.store == nil {
			return mobilecp.ErrSessionNotFound
		}
		if _, _, ok := m.convMetaAllowArchived(cid); !ok {
			return mobilecp.ErrSessionNotFound
		}
		if err := m.store.BeginDelete(cid); err != nil {
			return err
		}
		result, assetErr := m.store.Assets().Delete(cid)
		if recErr := m.store.RecordAssetCleanup(cid, result); recErr != nil {
			return recErr
		}
		if assetErr != nil {
			return assetErr
		}
		if delView, ok := m.runtimes.(mainchatDeleteView); ok {
			if err := delView.Delete(cid); err != nil &&
				!errors.Is(err, convstore.ErrNotFound) &&
				!errors.Is(err, convstore.ErrDeleted) &&
				!errors.Is(err, convstore.ErrManagedCorrupt) {
				return err
			}
		}
		if err := m.store.PurgeDeleted(cid); err != nil {
			return err
		}
		if err := m.store.FinishDelete(cid); err != nil {
			return err
		}
		m.notifyConvChanged(cid)
		return nil
	case strings.HasPrefix(sessionID, mobilecpTabPrefix):
		tid := sessionID[len(mobilecpTabPrefix):]
		orch := m.orchestrator()
		if orch == nil || !mobilecpTabIDOK(tid) {
			return mobilecp.ErrSessionNotFound
		}
		var existed bool
		if err := callOrchSafe(func() {
			existed = orch.HasTab(tid)
			if existed {
				orch.CloseTab(tid)
			}
		}); err != nil || !existed {
			return mobilecp.ErrSessionNotFound
		}
		return nil
	}
	return mobilecp.ErrSessionNotFound
}

func (m *mobilecpSessionSource) ResolveRecovery(ctx context.Context, sessionID, decision string) (mobilecp.SessionSummary, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SessionSummary{}, err
	}
	if !strings.HasPrefix(sessionID, mobilecpConvPrefix) {
		return mobilecp.SessionSummary{}, mobilecp.NewError(mobilecp.CodeBadInput, "recovery is only supported on conversations")
	}
	cid := sessionID[len(mobilecpConvPrefix):]
	st, err := m.runtimeState(cid)
	if err != nil {
		return mobilecp.SessionSummary{}, mobilecp.ErrSessionNotFound
	}
	gen := st.Generation
	if err := m.runtimes.Resolve(cid, decision, true, &gen); err != nil {
		if errors.Is(err, cr.ErrPermission) {
			return mobilecp.SessionSummary{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
		}
		return mobilecp.SessionSummary{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	m.notifyConvChanged(cid)
	return m.convSummaryByID(cid)
}

func (m *mobilecpSessionSource) RewindSession(ctx context.Context, req mobilecp.RewindSessionReq) (mobilecp.RewindSessionResult, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.RewindSessionResult{}, err
	}
	if !strings.HasPrefix(req.SessionID, mobilecpConvPrefix) {
		return mobilecp.RewindSessionResult{}, mobilecp.NewError(mobilecp.CodeBadInput, "rewind is only supported on conversations")
	}
	if m.store == nil {
		return mobilecp.RewindSessionResult{}, mobilecp.ErrSessionNotFound
	}
	cid := req.SessionID[len(mobilecpConvPrefix):]
	rawMsgs, err := m.store.Messages(cid, 0)
	if err != nil {
		return mobilecp.RewindSessionResult{}, mobilecp.ErrSessionNotFound
	}

	targetIdx := -1
	if req.MessageID != "" {
		for i, raw := range rawMsgs {
			if convMessageID(cid, raw, i) == req.MessageID {
				targetIdx = i
				break
			}
		}
		if targetIdx < 0 {
			return mobilecp.RewindSessionResult{}, mobilecp.NewError(mobilecp.CodeNotFound, "message not found")
		}
	} else {
		targetIdx = len(rawMsgs) - 1
	}

	userIdx := -1
	userID := ""
	origText := ""
	for i := targetIdx; i >= 0; i-- {
		msg := convStoredMessage(cid, i, rawMsgs[i])
		if msg.Role == "user" {
			userIdx = i
			userID = msg.ID
			origText = msg.Text
			break
		}
	}
	if userIdx < 0 || userID == "" {
		return mobilecp.RewindSessionResult{}, mobilecp.NewError(mobilecp.CodeBadInput, "no user message found to rewind to")
	}

	textToSend := strings.TrimSpace(req.EditText)
	shouldResend := req.Regenerate || textToSend != ""
	if textToSend == "" && req.Regenerate {
		textToSend = origText
	}
	if shouldResend && strings.TrimSpace(textToSend) == "" {
		return mobilecp.RewindSessionResult{}, mobilecp.NewError(mobilecp.CodeBadInput, "cannot resend empty message")
	}

	if m.store.IsManaged(cid) {
		rw, ok := m.runtimes.(mainchatRewindView)
		if !ok {
			return mobilecp.RewindSessionResult{}, mobilecp.NewError(mobilecp.CodeUnavailable, "rewind is unavailable on this runtime")
		}
		st, err := m.runtimeState(cid)
		if err != nil {
			return mobilecp.RewindSessionResult{}, err
		}
		gen := st.Generation
		if err := rw.Rewind(cid, userID, &gen); err != nil {
			return mobilecp.RewindSessionResult{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
		}
	} else {
		kept := rawMsgs[:userIdx]
		if err := m.store.Replace(cid, kept, nil, nil); err != nil {
			return mobilecp.RewindSessionResult{}, err
		}
	}

	m.mu.Lock()
	delete(m.seen, req.SessionID)
	delete(m.seenInit, req.SessionID)
	delete(m.lastMessages, cid)
	m.mu.Unlock()
	m.notifyConvChanged(cid)

	res := mobilecp.RewindSessionResult{
		SessionID:   req.SessionID,
		RewoundToID: userID,
	}
	if shouldResend {
		if err := m.Send(ctx, req.SessionID, textToSend); err != nil {
			return res, err
		}
		res.Resent = true
		res.ResentText = textToSend
	}
	return res, nil
}

// SendRich 组装 @file 引用和小型文本/代码附件后复用既有发送通道。
func (m *mobilecpSessionSource) SendRich(ctx context.Context, req mobilecp.RichSendReq) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var blocks []string
	for _, ref := range req.FileRefs {
		fc, err := m.ReadWorkspaceFile(ctx, mobilecp.WorkspaceReadFileReq{
			SessionID: req.SessionID,
			RelPath:   ref,
		})
		if err != nil {
			return err
		}
		if fc.IsBinary {
			blocks = append(blocks, fmt.Sprintf("<referenced-file path=%q binary=\"true\" size=\"%d\" />", fc.RelPath, fc.Size))
			continue
		}
		content := fc.Content
		if len(content) > 32<<10 {
			content = content[:32<<10] + "\n... (truncated)"
		}
		blocks = append(blocks, fmt.Sprintf("<referenced-file path=%q>\n%s\n</referenced-file>", fc.RelPath, content))
	}
	for _, att := range req.Attachments {
		blocks = append(blocks, fmt.Sprintf("<attached-file name=%q>\n%s\n</attached-file>", att.Name, att.Content))
	}
	fullText := strings.TrimSpace(req.Text)
	if len(blocks) > 0 {
		prefix := strings.Join(blocks, "\n\n")
		if fullText != "" {
			fullText = prefix + "\n\n" + fullText
		} else {
			fullText = prefix
		}
	}
	if len(req.Images) > 0 {
		return m.SendWithImages(ctx, req.SessionID, fullText, req.Images)
	}
	return m.Send(ctx, req.SessionID, fullText)
}
