package acprt

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/rpc"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (r *Runtime) Cancel(ctx context.Context, token cr.AttemptToken) cr.CancelResult {
	if r.config.OnQuestionsCleared != nil {
		r.config.OnQuestionsCleared()
	}
	r.mu.Lock()
	w := r.worker
	owns := r.token == token
	r.mu.Unlock()
	if !owns || w == nil {
		return cr.CancelResult{Kind: cr.CancelUnknown, Detail: "no owned native process stop evidence"}
	}
	w.mu.Lock()
	drv := w.driver
	w.mu.Unlock()
	if drv != nil && !drv.Closed() {
		drv.Interrupt()
	}
	if ctx.Err() != nil {
		ctx = context.Background()
	}
	if stop(ctx, w) {
		return cr.CancelResult{Kind: cr.CancelStopped, Work: cr.Activity{Known: true}}
	}
	return cr.CancelResult{Kind: cr.CancelUnknown, Detail: "native process group termination unconfirmed"}
}

func (r *Runtime) Approve(ctx context.Context, a cr.ApprovalDecision) error {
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
	summary, ok := t.approvals[a.ApprovalID]
	if !ok {
		w.mu.Unlock()
		return cr.ErrStaleEvent
	}
	delete(t.approvals, a.ApprovalID)
	drv := w.driver
	w.mu.Unlock()
	var ans *util.Obj
	if optionID := strings.TrimSpace(a.OptionID); optionID != "" {
		allow := a.Allow
		if _, cerr := drv.CheckPermissionOption(a.ApprovalID, optionID, &allow); cerr != nil {
			w.mu.Lock()
			if w.active == t {
				t.approvals[a.ApprovalID] = summary
			}
			w.mu.Unlock()
			return cerr
		}
		ans = util.NewObj("optionId", optionID, "allow", a.Allow)
	} else {
		dec := "deny"
		if a.Allow {
			dec = "allow"
		}
		ans = util.NewObj("decision", dec)
	}
	if drv.RespondPermission(a.ApprovalID, ans) {
		return nil
	}
	w.mu.Lock()
	if w.active == t {
		t.approvals[a.ApprovalID] = summary
	}
	w.mu.Unlock()
	return cr.ErrStaleEvent
}

// acpSteerMethod reports the plugin-declared interject extension method; an
// empty value means standard ACP (no steering, never advertised).
func acpSteerMethod(backendID string) string {
	cap := builtin.Acp(backendID)
	if cap == nil {
		return ""
	}
	return strings.TrimSpace(cap.SteerMethod)
}

// Steer sends the plugin's interject extension method for the running turn.
// Delivery evidence is the "interject" trace entry queued below.
func (r *Runtime) Steer(ctx context.Context, token cr.AttemptToken, text string) (bool, error) {
	return r.SteerWithOptions(ctx, token, text, cr.SteerOptions{})
}

// SteerWithOptions is Steer with intent: a silent injection joins the turn but
// is not recorded as a user interject.
func (r *Runtime) SteerWithOptions(ctx context.Context, token cr.AttemptToken, text string, opts cr.SteerOptions) (bool, error) {
	if r == nil || ctx == nil || ctx.Err() != nil || strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return false, nil
	}
	if acpSteerMethod(r.config.BackendID) == "" {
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
	tr := event(t, cr.EventTrace)
	tr.Trace = &cr.TraceEntry{
		ID:      "interject-" + strconv.FormatInt(time.Now().UnixMilli(), 36),
		Kind:    "interject",
		Summary: text,
		Status:  "start",
		At:      time.Now().UnixMilli(),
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
	r.modeMu.Lock()
	r.onMode = nil
	r.modeMu.Unlock()
	r.availModesMu.Lock()
	r.onAvailModes = nil
	r.availModesMu.Unlock()
	r.cmdMu.Lock()
	r.onCommands = nil
	r.cmdMu.Unlock()
	r.modelMu.Lock()
	r.onModel = nil
	r.modelMu.Unlock()
	if r.config.OnQuestionsCleared != nil {
		r.config.OnQuestionsCleared()
	}
	r.mu.Lock()
	r.closed = true
	w := r.worker
	r.mu.Unlock()
	var closeSession *util.Future[struct{}]
	if w != nil {
		w.mu.Lock()
		drv := w.driver
		w.mu.Unlock()
		if drv != nil && !drv.Closed() && drv.SupportsCloseSession() && drv.SessionID() != nil {
			closeSession = drv.CloseSession(1500)
		}
	}
	if closeSession != nil {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		_, _ = awaitFuture(closeCtx, closeSession)
		closeCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = stop(ctx, w)
}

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
		if exited && groupGone(pid) {
			w.mu.Lock()
			w.stopped = true
			w.mu.Unlock()
			return true
		}
	}
}

func explicitRefusal(err error) bool {
	if err == nil {
		return false
	}
	var re *rpc.Error
	return errors.As(err, &re) && re.Msg != "" && re.Msg != rpc.RPCExited
}

func officialMissingSession(err error) bool {
	if !explicitRefusal(err) {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(rpc.InnermostMessage(err.Error())))
	return strings.Contains(lower, "session not found") || strings.Contains(lower, "unknown session")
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
