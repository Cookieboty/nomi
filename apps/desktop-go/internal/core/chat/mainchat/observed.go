package mainchat

import (
	"context"
	"errors"
	"sync"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

const streamNotifyInterval = 50 * time.Millisecond

type observedRuntime struct {
	cr.Runtime
	notify         func()
	streamNotify   func()
	onCompleted    func(cr.Event)
	preparePayload func(string) (string, error)
	prepareImages  func([]string) ([]string, error)

	mu         sync.Mutex
	lastStream time.Time
	timer      *time.Timer
	seq        uint64
}

func (o *observedRuntime) Start(ctx context.Context, request cr.RuntimeRequest, accept func(cr.Event) error) cr.SubmitResult {
	if o.preparePayload != nil {
		payload, err := o.preparePayload(request.Plan.Payload)
		if err != nil {
			return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: err.Error()}
		}
		request.WirePayload = &payload
	}
	if o.prepareImages != nil {
		images, err := o.prepareImages(request.Images)
		if err != nil {
			return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: err.Error()}
		}
		request.Images = images
	}
	res := o.Runtime.Start(ctx, request, func(e cr.Event) error {
		err := accept(e)
		if err == nil {
			if e.Kind == cr.EventStream || e.Kind == cr.EventTrace || e.Kind == cr.EventContext || e.Kind == cr.EventMeta {
				immediate := e.Kind != cr.EventStream && !(e.Kind == cr.EventTrace && e.Trace != nil && e.Trace.Kind == "thinking")
				o.scheduleStream(immediate)
				return nil
			}
			if e.Kind == cr.EventCompleted && o.onCompleted != nil {
				o.onCompleted(e)
			}
			o.flushAuthoritative()
			return nil
		}
		if errors.Is(err, cr.ErrUnknownState) || errors.Is(err, cr.ErrPermission) || errors.Is(err, cr.ErrProtocol) {
			o.flushAuthoritative()
		}
		return err
	})
	return res
}

func (o *observedRuntime) scheduleStream(immediate bool) {
	fn := o.streamNotify
	if fn == nil {
		fn = o.notify
	}
	if fn == nil {
		return
	}
	o.mu.Lock()
	elapsed := time.Since(o.lastStream)
	if immediate || elapsed >= streamNotifyInterval {
		if o.timer != nil {
			o.timer.Stop()
			o.timer = nil
		}
		o.seq++
		o.lastStream = time.Now()
		o.mu.Unlock()
		fn()
		return
	}
	if o.timer == nil {
		delay := streamNotifyInterval - elapsed
		armedSeq := o.seq
		o.timer = time.AfterFunc(delay, func() {
			o.mu.Lock()
			if o.seq != armedSeq {
				o.mu.Unlock()
				return
			}
			o.timer = nil
			o.seq++
			o.lastStream = time.Now()
			o.mu.Unlock()
			fn()
		})
	}
	o.mu.Unlock()
}

func (o *observedRuntime) flushAuthoritative() {
	o.mu.Lock()
	o.seq++
	if o.timer != nil {
		o.timer.Stop()
		o.timer = nil
	}
	o.mu.Unlock()
	if o.notify != nil {
		o.notify()
	}
}

// Recover publishes an authority-changing resolution (proven native loss)
// exactly like an event would; unproven preparation does not notify.
func (o *observedRuntime) Recover(ctx context.Context, q cr.RecoveryRequest) cr.RecoveryResult {
	r := o.Runtime.Recover(ctx, q)
	if r.Lost && o.notify != nil {
		o.notify()
	}
	return r
}

// Steer forwards the optional steering capability and publishes the resulting
// trail (interject) like any other trace change; an unsupported runtime is
// rejected here, never silently accepted.
func (o *observedRuntime) Steer(ctx context.Context, token cr.AttemptToken, text string) (bool, error) {
	return o.SteerWithOptions(ctx, token, text, cr.SteerOptions{})
}

// SteerWithOptions is Steer with intent (see cr.SteerableRuntimeWithOptions).
func (o *observedRuntime) SteerWithOptions(ctx context.Context, token cr.AttemptToken, text string, opts cr.SteerOptions) (bool, error) {
	sr, ok := o.Runtime.(cr.SteerableRuntime)
	if !ok {
		return false, cr.ErrPermission
	}
	var accepted bool
	var err error
	if ext, ok := o.Runtime.(cr.SteerableRuntimeWithOptions); ok {
		accepted, err = ext.SteerWithOptions(ctx, token, text, opts)
	} else {
		accepted, err = sr.Steer(ctx, token, text)
	}
	if accepted || err != nil {
		o.flushAuthoritative()
	}
	return accepted, err
}

func (o *observedRuntime) PrepareSwitch(ctx context.Context) error {
	if sw, ok := o.Runtime.(cr.SwitchAwareRuntime); ok {
		return sw.PrepareSwitch(ctx)
	}
	return nil
}

func (o *observedRuntime) Teardown(ctx context.Context) error {
	if sw, ok := o.Runtime.(cr.SwitchAwareRuntime); ok {
		return sw.Teardown(ctx)
	}
	return nil
}

// UnwrapRuntime identifies the shared owner for switch target cleanup.
func (o *observedRuntime) UnwrapRuntime() cr.Runtime { return o.Runtime }
