package codexrt

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (r *Runtime) Cancel(ctx context.Context, token cr.AttemptToken) cr.CancelResult {
	r.mu.Lock()
	w := r.worker
	owns := r.token == token
	r.mu.Unlock()
	if !owns || w == nil {
		return cr.CancelResult{Kind: cr.CancelUnknown, Detail: "no owned native process stop evidence"}
	}
	if ctx.Err() != nil {
		ctx = context.Background() // bounded; still needs real group-close proof
	}
	if stop(ctx, w) {
		return cr.CancelResult{Kind: cr.CancelStopped, Work: cr.Activity{Known: true}}
	}
	return cr.CancelResult{Kind: cr.CancelUnknown, Detail: "native process group termination unconfirmed"}
}

func (r *Runtime) Approve(ctx context.Context, a cr.ApprovalDecision) error {
	if effectivePermissionMode(r.config.PermissionMode) == "deny" {
		return cr.ErrStaleEvent
	}
	r.mu.Lock()
	closed := r.closed
	w := r.worker
	r.mu.Unlock()
	if ctx.Err() != nil || closed || w == nil {
		return cr.ErrStaleEvent
	}
	w.mu.Lock()
	if w.active == nil || w.active.request.Token != a.Token || w.sid != a.NativeSessionID || w.failure != "" || w.driver == nil {
		w.mu.Unlock()
		return cr.ErrStaleEvent
	}
	t := w.active
	reqObj, ok := t.approvals[a.ApprovalID]
	if !ok {
		w.mu.Unlock()
		return cr.ErrStaleEvent
	}
	delete(t.approvals, a.ApprovalID)
	drv := w.driver
	w.mu.Unlock()
	dec := "deny"
	if a.Allow {
		dec = "allow"
	}
	ans := util.NewObj("decision", dec)
	if optID := strings.TrimSpace(a.OptionID); optID != "" {
		matched := false
		kindMatches := false
		if rawOpts, ok := reqObj.Get("options").([]any); ok {
			for _, rawOpt := range rawOpts {
				o := util.AsObj(rawOpt)
				if o == nil || strings.TrimSpace(util.Str(o.Get("id"))) != optID {
					continue
				}
				matched = true
				kind := strings.ToLower(strings.TrimSpace(util.Str(o.Get("kind"))))
				isReject := strings.Contains(kind, "reject") || strings.Contains(kind, "deny")
				kindMatches = (isReject == !a.Allow)
				break
			}
		}
		if !matched || !kindMatches {
			w.mu.Lock()
			if w.active == t {
				t.approvals[a.ApprovalID] = reqObj
			}
			w.mu.Unlock()
			return cr.ErrStaleEvent
		}
		ans.Set("optionId", optID)
	}
	if drv.RespondPermission(a.ApprovalID, ans) {
		return nil
	}
	w.mu.Lock()
	if w.active == t {
		t.approvals[a.ApprovalID] = reqObj
	}
	w.mu.Unlock()
	return cr.ErrStaleEvent
}

// Steer sends turn/steer for the running turn (expectedTurnId checked by the
// driver). Delivery evidence is the "interject" trace entry queued below.
func (r *Runtime) Steer(ctx context.Context, token cr.AttemptToken, text string) (bool, error) {
	return r.SteerWithOptions(ctx, token, text, cr.SteerOptions{})
}

// SteerWithOptions is Steer with intent: a silent injection joins the turn but
// is not recorded as a user interject.
func (r *Runtime) SteerWithOptions(ctx context.Context, token cr.AttemptToken, text string, opts cr.SteerOptions) (bool, error) {
	if r == nil || ctx == nil || ctx.Err() != nil || strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return false, nil
	}
	r.mu.Lock()
	closed := r.closed
	w := r.worker
	owns := r.token == token
	r.mu.Unlock()
	if closed || w == nil || !owns {
		return false, nil
	}
	w.mu.Lock()
	t := w.active
	if w.failure != "" || w.stopped || t == nil || !t.started || t.terminal || t.request.Token != token || w.driver == nil || w.driver.Closed() {
		w.mu.Unlock()
		return false, nil
	}
	drv := w.driver
	w.mu.Unlock()
	p := drv.Steer(text)
	if p == nil {
		return false, nil
	}
	ok, err := p.Wait()
	if err != nil || !ok {
		return false, nil
	}
	if opts.Silent {
		return true, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.active != t || t.terminal || w.failure != "" {
		return false, nil
	}
	now := time.Now().UnixMilli()
	textAt := util.UTF16Len(t.text)
	tr := event(t, cr.EventTrace)
	tr.Trace = &cr.TraceEntry{
		ID:      "interject-" + strconv.FormatInt(now, 36),
		Kind:    "interject",
		Summary: text,
		At:      now,
		TextAt:  &textAt,
	}
	if failure := w.queueLocked(tr); failure != "" {
		return false, errors.New(failure)
	}
	return true, nil
}

func (r *Runtime) close() {
	r.titleMu.Lock()
	r.onTitle = nil
	r.titleMu.Unlock()
	r.mu.Lock()
	r.closed = true
	w := r.worker
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = stop(ctx, w)
}

// halt requests a process-group kill without waiting for stop proof. It is used
// where the caller can no longer establish (or does not need) proof.
func halt(w *worker) {
	if w == nil {
		return
	}
	w.mu.Lock()
	stopped := w.stopped
	w.mu.Unlock()
	if !stopped {
		w.kill()
	}
}

func stop(ctx context.Context, w *worker) bool {
	if w == nil {
		return true
	}
	w.mu.Lock()
	child := w.child
	stopped := w.stopped
	w.mu.Unlock()
	if stopped {
		return true
	}
	w.kill()
	var pid int
	if child != nil {
		pid = child.Pid
	}
	if pid <= 0 {
		return true
	}
	closedCh := w.closed
	exited := false
	select {
	case <-closedCh:
		exited = true
		closedCh = nil
	default:
	}
	if exited && groupGone(pid) {
		w.mu.Lock()
		w.stopped = true
		w.mu.Unlock()
		return true
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-closedCh:
			exited = true
			closedCh = nil
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		case <-tick.C:
		}
		// Proof needs BOTH the child reported exited and the process group
		// gone. Re-reading the group on every tick (never once on close) means
		// a group still observable right after the child reaped is waited on.
		if exited && groupGone(pid) {
			w.mu.Lock()
			w.stopped = true
			w.mu.Unlock()
			return true
		}
	}
}

func awaitFuture[T any](ctx context.Context, f *util.Future[T]) (T, error) {
	var zero T
	if f == nil {
		return zero, errors.New("missing future")
	}
	select {
	case <-f.Done():
		return f.Wait()
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}
