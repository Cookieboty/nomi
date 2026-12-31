package conversationruntime

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrRetired = errors.New("conversationruntime: actor retired; reopen required")

// MemoryAbortSnapshot records the fenced state captured when the memory
// governor aborts an active attempt, enabling bounded post-abort auto-continue.
type MemoryAbortSnapshot struct {
	WasActive  bool
	EntryID    string
	Backend    string
	Reason     string
	Generation uint64
}

// SetNotice attaches a transient notice onto the currently running attempt
// without modifying generation or persisting to disk.
func (c *Session) SetNotice(n RuntimeNotice) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.storageErr != nil || c.active == nil || c.active.phase != PhaseRunning {
		return false
	}
	cp := n
	c.active.notice = &cp
	return true
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// AppendSystemTrace appends a compact inline system event onto the currently
// running attempt's timeline trace so it scrolls naturally with the turn and
// is persisted with the assistant entry.
func (c *Session) AppendSystemTrace(tag, summary, detail string, at int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.storageErr != nil || c.active == nil || c.active.phase != PhaseRunning {
		return false
	}
	summary = strings.TrimSpace(summary)
	tag = strings.TrimSpace(tag)
	detail = strings.TrimSpace(detail)
	if summary == "" || !utf8OK(tag) || !utf8OK(summary) || !utf8OK(detail) {
		return false
	}
	if tag == "" {
		tag = "info"
	}
	if at <= 0 {
		at = time.Now().UnixMilli()
	}
	curText := c.active.text.String()
	if curText == "" {
		curText = c.active.streamText.String()
	}
	textAt := utf16Len(curText)
	entry := TraceEntry{
		ID:      fmt.Sprintf("sys-%s-%d-%d", tag, at, len(c.active.trace)),
		Kind:    "system",
		Tool:    tag,
		Summary: summary,
		Detail:  detail,
		At:      at,
		TextAt:  &textAt,
	}
	c.active.trace = append(c.active.trace, entry)
	if len(c.active.trace) > maxActiveTraceEntries {
		c.active.trace = append([]TraceEntry(nil), c.active.trace[len(c.active.trace)-maxActiveTraceEntries:]...)
	}
	return true
}

func (c *Session) persistMemoryAbortedPartialLocked(a *activeAttempt, reason string) string {
	if a == nil || a.replyID == "" {
		return ""
	}
	if _, exists := c.ledger.Latest(a.replyID); exists {
		return ""
	}
	partialText := a.text.String()
	if partialText == "" {
		partialText = a.streamText.String()
	}
	now := time.Now().UnixMilli()
	var durationMs int64
	if a.startedAt > 0 {
		if d := now - a.startedAt; d > 0 {
			durationMs = d
		}
	}
	model, effort, respModel, usage := c.resolveAttemptMetaLocked(a, "", "", "", nil)
	traceOut := buildAttemptTrace(a, now)
	raw, _ := json.Marshal(map[string]string{"error": reason})
	if _, err := c.ledger.Append(Entry{
		ID:            a.replyID,
		TurnID:        a.request.TurnID,
		Role:          "assistant",
		Origin:        a.target.Identity.DriverID,
		Timestamp:     now,
		Text:          partialText,
		Model:         model,
		Effort:        effort,
		ResponseModel: respModel,
		DurationMs:    durationMs,
		Usage:         usage,
		Trace:         traceOut,
		Raw:           raw,
	}); err != nil {
		return ""
	}
	return a.replyID
}

// AbortForMemory atomically fences an active attempt, persists an assistant
// entry carrying the explicit memory-abort error reason (without Stopped: true),
// and transitions the session to PhaseUncertain so a subsequent SIGKILL-induced
// EventFailed cannot overwrite the reason or duplicate the partial entry.
func (c *Session) AbortForMemory(reason string) MemoryAbortSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.storageErr != nil || c.active == nil {
		return MemoryAbortSnapshot{}
	}
	a := c.active
	switch a.phase {
	case PhasePreparing, PhaseRunning, PhaseCanceling:
	default:
		return MemoryAbortSnapshot{}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "aborted by memory governor; no automatic replay"
	}
	backend := a.target.Identity.DriverID
	// Fence immediately so late runtime EventFailed cannot win the race.
	c.generation++
	entryID := c.persistMemoryAbortedPartialLocked(a, reason)
	a.phase = PhaseUncertain
	a.detail = reason
	a.status = nil
	a.thinkingActive = false
	a.cancel()
	a.approvals = map[string]bool{}
	a.approvalDetails = map[string]ApprovalInfo{}
	c.work = Activity{}
	c.invalidateBindingLocked(a)
	_ = c.persistLocked()
	return MemoryAbortSnapshot{
		WasActive:  true,
		EntryID:    entryID,
		Backend:    backend,
		Reason:     reason,
		Generation: c.generation,
	}
}

// Interrupt fences live work without claiming that external side effects were undone.
func (c *Session) Interrupt(detail string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a := c.active; a != nil && !c.idleLocked(false) {
		c.uncertainLocked(a, detail)
	}
}

// Retire serializes delete with admission; sink publishes tombstone+checkpoint.
func (c *Session) Retire(sink func(Checkpoint) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.idleLocked(false) {
		return ErrBusy
	}
	c.generation++
	err := sink(c.snapshotLocked())
	c.storageErr = ErrRetired
	if c.active != nil {
		c.active.cancel()
	}
	return err
}

func (c *Session) NeedsRuntime() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.target.Runtime == nil
}
