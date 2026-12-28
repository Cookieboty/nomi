package codexrt

import (
	"context"
	"errors"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/rpc"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// startupError marks a failure that happened while the app-server was starting
// or initializing, i.e. before any thread request carried the previous session.
type startupError struct{ err error }

func (e *startupError) Error() string { return e.err.Error() }
func (e *startupError) Unwrap() error { return e.err }

// startupFailed is true ONLY for an actual initialize/startup failure. A
// thread/resume result that merely failed to prove the old session is not a
// startup failure.
func startupFailed(err error) bool {
	var se *startupError
	return errors.As(err, &se)
}

// explicitRefusal is true ONLY for a typed JSON-RPC error answer from the
// official app-server. Timeouts, abandoned contexts, malformed/empty/missing
// results and transport failures are not explicit rejections.
func explicitRefusal(err error) bool {
	if err == nil {
		return false
	}
	var rpcErr *rpc.Error
	return errors.As(err, &rpcErr) && rpcErr.Msg != "" && rpcErr.Msg != rpc.RPCExited
}

// prepare spawns one app-server, initializes it WITHOUT ResumeID (the driver
// would otherwise assume the old thread id when thread/resume omits thread.id)
// and then resumes or starts a thread explicitly.
func (r *Runtime) prepare(ctx context.Context, previous string) (w *worker, sid string, err error, missing bool) {
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return nil, "", errors.New("owner closed"), false
	}
	binID, hasBinID := binaryIdentityFor(r.config.Executable)
	skipped := rejectedCompatKeys(binID, hasBinID)
	for attempt := 0; attempt <= len(windowsCompatOverrides); attempt++ {
		r.mu.Lock()
		closed = r.closed
		r.mu.Unlock()
		if closed {
			return nil, "", errors.New("owner closed"), false
		}
		if ctx.Err() != nil {
			return nil, "", &startupError{ctx.Err()}, false
		}
		var appliedCompat []string
		w, appliedCompat = r.spawnWithCompat(skipped)
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			_ = stop(context.Background(), w)
			return nil, "", errors.New("owner closed"), false
		}
		r.worker = w
		r.mu.Unlock()
		w.mu.Lock()
		drv := w.driver
		w.mu.Unlock()
		if drv == nil {
			return w, "", errors.New("driver unavailable"), false
		}
		// ResumeID is deliberately never passed: initialize alone is not
		// resume evidence, and the old thread is resumed explicitly below.
		start := drv.Start(clisdk.StartOptions{Cwd: r.config.Cwd})
		var startErr error
		if _, err = awaitFuture(ctx, start); err != nil {
			startErr = err
		} else {
			w.mu.Lock()
			failure := w.failure
			drv = w.driver
			w.mu.Unlock()
			if failure != "" {
				if drv == nil || drv.Closed() {
					// The app-server died or closed the protocol during
					// initialize/startup, before any thread request was made.
					startErr = errors.New("native protocol invalid before thread request")
				} else {
					// The process is alive but not usable: not proven startup failure.
					return w, "", errors.New("native protocol invalid"), false
				}
			}
		}
		if startErr == nil {
			break
		}
		if ctx.Err() == nil && len(appliedCompat) > 0 {
			if !stop(ctx, w) {
				return w, "", &startupError{startErr}, false
			}
			w.mu.Lock()
			stderr := w.stderr
			w.mu.Unlock()
			rejected := rejectedOptionalCompatKeys(stderr, appliedCompat)
			var newlyRejected []string
			for _, k := range rejected {
				if !skipped[k] {
					newlyRejected = append(newlyRejected, k)
				}
			}
			if len(newlyRejected) > 0 {
				rememberRejectedCompatKeys(binID, hasBinID, newlyRejected)
				for _, k := range newlyRejected {
					skipped[k] = true
				}
				continue
			}
		}
		return w, "", &startupError{startErr}, false
	}
	if previous != "" {
		sid, err, missing = r.resumeThread(ctx, w, previous)
		return w, sid, err, missing
	}
	sid, err = r.startThread(ctx, w)
	return w, sid, err, false
}

func (r *Runtime) resumeThread(ctx context.Context, w *worker, previous string) (string, error, bool) {
	if w == nil {
		return "", errors.New("owner closed"), false
	}
	w.mu.Lock()
	drv := w.driver
	w.mu.Unlock()
	if drv == nil {
		return "", errors.New("owner closed"), false
	}
	req := drv.Conn.Request("thread/resume", util.NewObj("threadId", previous, "cwd", r.config.Cwd), rpc.RequestOptions{})
	if req == nil {
		return "", errors.New("owner closed"), false
	}
	res, err := awaitFuture(ctx, req)
	if err != nil {
		return "", err, officialMissingThread(err)
	}
	// A withdrawn attempt context already has its own (unknown) outcome:
	// a late answer must not resolve it into a resume proof.
	if ctx.Err() != nil {
		return "", errors.New("thread/resume did not return the exact previous thread id"), false
	}
	var sid, initTitle string
	var ok bool
	// Only the exact requested id proves a resume. Empty results, other
	// thread ids and non-string ids are all unproven.
	if v := threadIDOf(res); v != "" && v == previous {
		sid = v
		ok = true
		id := sid
		drv.ThreadID = &id
		initTitle = threadTitleOf(res)
		if initTitle != "" {
			drv.SessionTitle = initTitle
		}
		w.mu.Lock()
		w.sid = sid
		w.mu.Unlock()
	}
	if !ok || sid == "" {
		return "", errors.New("thread/resume did not return the exact previous thread id"), false
	}
	if initTitle != "" {
		r.emitTitle(initTitle)
	}
	return sid, nil, false
}

func (r *Runtime) startThread(ctx context.Context, w *worker) (string, error) {
	if w == nil {
		return "", errors.New("no worker")
	}
	w.mu.Lock()
	drv := w.driver
	w.mu.Unlock()
	if drv == nil {
		return "", errors.New("owner closed")
	}
	p := drv.EnsureThread(r.config.Cwd)
	if p == nil {
		return "", errors.New("owner closed")
	}
	sid, err := awaitFuture(ctx, p)
	if err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		sid = "" // late answer after cancellation proves nothing
	}
	w.mu.Lock()
	w.sid = sid
	w.mu.Unlock()
	if sid == "" {
		return "", errors.New("app-server returned no thread")
	}
	initTitle := strings.TrimSpace(drv.SessionTitle)
	if initTitle != "" {
		r.emitTitle(initTitle)
	}
	return sid, nil
}

func threadIDOf(res any) string {
	o, _ := res.(*util.Obj)
	if o == nil {
		return ""
	}
	thread, _ := o.Get("thread").(*util.Obj)
	if thread == nil {
		return ""
	}
	s, _ := thread.Get("id").(string)
	return s
}

func threadTitleOf(res any) string {
	o, _ := res.(*util.Obj)
	if o == nil {
		return ""
	}
	if thread, _ := o.Get("thread").(*util.Obj); thread != nil {
		for _, k := range []string{"name", "title"} {
			if s, ok := thread.Get(k).(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	for _, k := range []string{"threadName", "name", "title"} {
		if s, ok := o.Get(k).(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
