package mainchat

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

// BackgroundResultRecord describes a settled background delegation / handoff
// result to be durably appended into a kernel-managed conversation ledger.
type BackgroundResultRecord struct {
	// EntryID is the stable idempotency key (e.g. "delegate-<taskId>-<attemptId>").
	EntryID        string
	TaskID         string
	Content        string
	Timestamp      int64
	FollowUp       bool
	HasImages      bool
	RuntimeBackend string
	Model          string
	ResponseModel  string
	DurationMs     int64
	Usage          *cr.TurnUsage
}

type pendingExternalResult struct {
	rec         BackgroundResultRecord
	onCommitted func()
}

// RecordBackgroundResult persists a settled background task result into a
// kernel-managed conversation (single writer).
//
// When the conversation is currently busy, the entry is queued and flushed
// automatically once the conversation returns to idle via Registry.changed.
// To prevent lock re-entrancy with callers (such as delegate.Service.announceTask),
// onCommitted is invoked ONLY when committed asynchronously (committedNow == false);
// when committedNow == true, the caller completes finalization synchronously.
func (r *Registry) RecordBackgroundResult(convID string, rec BackgroundResultRecord, onCommitted func()) (handled, committedNow bool, err error) {
	if r == nil || !r.IsManaged(convID) {
		return false, false, nil
	}
	rec.EntryID = strings.TrimSpace(rec.EntryID)
	rec.TaskID = strings.TrimSpace(rec.TaskID)
	if rec.EntryID == "" || len(rec.EntryID) > maxHandoffIDLen || !utf8.ValidString(rec.EntryID) {
		return true, false, fmt.Errorf("%w: invalid background result entry id", cr.ErrBadEdit)
	}
	if strings.TrimSpace(rec.Content) == "" || !utf8.ValidString(rec.Content) {
		return true, false, fmt.Errorf("%w: invalid background result content", cr.ErrBadEdit)
	}
	if rec.Timestamp <= 0 {
		rec.Timestamp = time.Now().UnixMilli()
	}

	a, err := r.get(convID)
	if err != nil {
		if errors.Is(err, convstore.ErrNotFound) || errors.Is(err, convstore.ErrDeleted) {
			return true, true, nil
		}
		return true, false, err
	}

	committed, visible, err := tryCommitBackgroundResult(a, rec)
	if err == nil {
		if committed {
			_ = updateMetaAfterBackgroundResult(a, rec, visible)
			r.changed(convID)
		}
		return true, true, nil
	}
	if !errors.Is(err, cr.ErrBusy) {
		return true, false, err
	}

	// Conversation is busy right now: queue for flush when it returns to idle.
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return true, false, ErrClosed
	}
	if r.pendingExternal == nil {
		r.pendingExternal = map[string][]pendingExternalResult{}
	}
	dup := false
	for _, existing := range r.pendingExternal[convID] {
		if existing.rec.EntryID == rec.EntryID {
			dup = true
			break
		}
	}
	if !dup {
		r.pendingExternal[convID] = append(r.pendingExternal[convID], pendingExternalResult{
			rec:         rec,
			onCommitted: onCommitted,
		})
	}
	r.mu.Unlock()

	// Guard against the turn becoming idle between ReserveExternalAppend and enqueue.
	r.schedulePendingExternalFlush(convID)
	return true, false, nil
}

func (r *Registry) schedulePendingExternalFlush(convID string) {
	if r == nil || convID == "" {
		return
	}
	r.mu.Lock()
	if r.closed || len(r.pendingExternal[convID]) == 0 || r.flushingExternal[convID] {
		r.mu.Unlock()
		return
	}
	if r.flushingExternal == nil {
		r.flushingExternal = map[string]bool{}
	}
	r.flushingExternal[convID] = true
	r.mu.Unlock()

	go r.flushPendingExternal(convID)
}

func (r *Registry) flushPendingExternal(convID string) {
	defer func() {
		r.mu.Lock()
		delete(r.flushingExternal, convID)
		r.mu.Unlock()
	}()

	changed := false
	var callbacks []func()
	for {
		r.mu.Lock()
		if r.closed || len(r.pendingExternal[convID]) == 0 {
			r.mu.Unlock()
			break
		}
		item := r.pendingExternal[convID][0]
		r.mu.Unlock()

		a, err := r.get(convID)
		if err != nil {
			if errors.Is(err, convstore.ErrNotFound) || errors.Is(err, convstore.ErrDeleted) {
				r.popPendingExternal(convID, item.rec.EntryID)
				if item.onCommitted != nil {
					callbacks = append(callbacks, item.onCommitted)
				}
				continue
			}
			// Keep item queued on transient failure.
			break
		}

		committed, visible, err := tryCommitBackgroundResult(a, item.rec)
		if err != nil {
			if errors.Is(err, cr.ErrBusy) {
				break
			}
			// Non-busy error (e.g. closed/storage fault): stop draining now.
			break
		}
		r.popPendingExternal(convID, item.rec.EntryID)
		if committed {
			_ = updateMetaAfterBackgroundResult(a, item.rec, visible)
			changed = true
		}
		if item.onCommitted != nil {
			callbacks = append(callbacks, item.onCommitted)
		}
	}

	if changed {
		r.changed(convID)
	}
	for _, fn := range callbacks {
		fn()
	}
}

func (r *Registry) popPendingExternal(convID, entryID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	queue := r.pendingExternal[convID]
	for i := range queue {
		if queue[i].rec.EntryID == entryID {
			queue = append(queue[:i], queue[i+1:]...)
			break
		}
	}
	if len(queue) == 0 {
		delete(r.pendingExternal, convID)
	} else {
		r.pendingExternal[convID] = queue
	}
}

func tryCommitBackgroundResult(a *actor, rec BackgroundResultRecord) (bool, bool, error) {
	if hasLedgerEntryID(a.session.Messages(), rec.EntryID) {
		return false, false, nil
	}
	res, err := a.session.ReserveExternalAppend()
	if err != nil {
		return false, false, err
	}
	defer res.Release()

	entries := a.session.Messages()
	if hasLedgerEntryID(entries, rec.EntryID) {
		return false, false, nil
	}
	hidden := !rec.FollowUp && !rec.HasImages && hasDelegateCardInLedger(entries, rec.TaskID)
	rawObj := map[string]any{
		"origin": "background",
	}
	if backend := strings.TrimSpace(rec.RuntimeBackend); backend != "" {
		rawObj["runtimeBackend"] = backend
	}
	if rec.TaskID != "" {
		rawObj["handoffResultTaskId"] = rec.TaskID
	}
	if hidden {
		rawObj["hidden"] = true
	}
	raw, err := json.Marshal(rawObj)
	if err != nil {
		return false, false, err
	}
	var dur int64
	if rec.DurationMs > 0 {
		dur = rec.DurationMs
	}
	entry := cr.Entry{
		ID:            rec.EntryID,
		TurnID:        "bg_res_" + rec.EntryID,
		Role:          "assistant",
		Origin:        handoffOrigin,
		Timestamp:     rec.Timestamp,
		Text:          rec.Content,
		Model:         strings.TrimSpace(rec.Model),
		ResponseModel: strings.TrimSpace(rec.ResponseModel),
		DurationMs:    dur,
		Usage:         rec.Usage,
		Raw:           raw,
	}
	if _, err := res.Commit([]cr.Entry{entry}); err != nil {
		if errors.Is(err, cr.ErrDuplicateID) {
			return false, false, nil
		}
		return false, false, err
	}
	return true, !hidden, nil
}

func updateMetaAfterBackgroundResult(a *actor, rec BackgroundResultRecord, visible bool) error {
	if a == nil || a.lease == nil {
		return nil
	}
	return a.lease.UpdateMeta(func(meta map[string]any) bool {
		dirty := false
		if rec.Timestamp > 0 {
			cur, has := parseMetaInt64(meta["updatedAt"])
			if !has || rec.Timestamp > cur {
				meta["updatedAt"] = rec.Timestamp
				dirty = true
			}
			if visible {
				if _, hasUnread := parseMetaInt64(meta["unreadAt"]); !hasUnread {
					meta["unreadAt"] = rec.Timestamp
					dirty = true
				}
			}
		}
		return dirty
	})
}

func hasLedgerEntryID(entries []cr.Entry, id string) bool {
	for i := range entries {
		if entries[i].ID == id {
			return true
		}
	}
	return false
}

func hasDelegateCardInLedger(entries []cr.Entry, taskID string) bool {
	if taskID == "" {
		return false
	}
	for i := range entries {
		if entries[i].Tombstone {
			continue
		}
		for _, tr := range entries[i].Trace {
			if tr.Kind != "tool" {
				continue
			}
			if baseToolName(tr.Tool) != "delegate_to_cli" {
				continue
			}
			if delegateOutputTaskID(tr.Output) == taskID {
				return true
			}
		}
	}
	return false
}

func baseToolName(name string) string {
	if i := strings.LastIndex(name, "__"); i >= 0 {
		return name[i+2:]
	}
	if i := strings.LastIndex(name, ":"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func delegateOutputTaskID(output string) string {
	if strings.TrimSpace(output) == "" {
		return ""
	}
	var payload struct {
		OK   bool `json:"ok"`
		Data struct {
			TaskID string `json:"taskId"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(output), &payload) != nil || !payload.OK {
		return ""
	}
	return payload.Data.TaskID
}

// NewBackgroundTurnUsage 复制可选用量字段（全部为 nil 时返回 nil）。
func NewBackgroundTurnUsage(inputTokens, outputTokens *int64, costUsd *float64) *cr.TurnUsage {
	if inputTokens == nil && outputTokens == nil && costUsd == nil {
		return nil
	}
	usage := &cr.TurnUsage{}
	if inputTokens != nil {
		v := *inputTokens
		usage.InputTokens = &v
	}
	if outputTokens != nil {
		v := *outputTokens
		usage.OutputTokens = &v
	}
	if costUsd != nil {
		v := *costUsd
		usage.CostUsd = &v
	}
	return usage
}
