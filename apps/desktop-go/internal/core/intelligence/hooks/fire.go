package hooks

import (
	"context"
	"fmt"
)

// Fire dispatches an event on svc when non-nil. Call sites use this for best-effort lifecycle wiring.
func Fire(ctx context.Context, svc *Service, event string, payload map[string]string) DispatchTrace {
	if svc == nil {
		if payload == nil {
			payload = map[string]string{}
		}
		return DispatchTrace{Event: event, Payload: payload, Steps: []HookExecution{}}
	}
	return svc.Dispatch(ctx, DispatchInput{Event: event, Payload: payload})
}

// FireAsync dispatches non-blocking lifecycle notifications on svc via its bounded pool.
func FireAsync(svc *Service, event string, payload map[string]string) bool {
	if svc == nil {
		return false
	}
	return svc.DispatchAsync(DispatchInput{Event: event, Payload: payload})
}

// FireBefore returns a blocking error when a before-* hook blocks the action.
func FireBefore(ctx context.Context, svc *Service, event string, payload map[string]string) (map[string]string, error) {
	trace := Fire(ctx, svc, event, payload)
	if trace.Blocked {
		reason := trace.BlockReason
		if reason == "" {
			reason = "blocked by hook"
		}
		return trace.Payload, fmt.Errorf("%w: %s", ErrBlocked, reason)
	}
	return trace.Payload, nil
}
