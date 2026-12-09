package shellhandlers

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
)

func hookError(err error) error {
	switch {
	case errors.Is(err, hooks.ErrInvalidHook),
		errors.Is(err, hooks.ErrTooManyHooks),
		errors.Is(err, hooks.ErrLoopbackBlocked):
		return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	case errors.Is(err, hooks.ErrNotFound):
		return &contract.Error{Code: "NOT_FOUND", Message: err.Error()}
	case errors.Is(err, hooks.ErrPluginManaged):
		return &contract.Error{Code: "FORBIDDEN", Message: err.Error()}
	default:
		return err
	}
}

func installHooks(r *contract.Router, svc *hooks.Service) {
	contract.CallTyped(r, gen.ProcHooksList, func(context.Context, contract.Caller, gen.HooksListInputT) (gen.HooksListOutputT, error) {
		out, err := contract.Transcode[gen.HooksListOutputT](svc.List())
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcHooksEvents, func(context.Context, contract.Caller, gen.HooksEventsInputT) (gen.HooksEventsOutputT, error) {
		out := make(gen.HooksEventsOutputT, 0, len(hooks.SupportedEvents))
		for _, ev := range hooks.SupportedEvents {
			out = append(out, ev)
		}
		return out, nil
	})

	contract.CallTyped(r, gen.ProcHooksSave, func(_ context.Context, _ contract.Caller, in gen.HooksSaveInputT) (gen.HooksSaveOutputT, error) {
		rule, err := contract.Transcode[hooks.HookRule](in)
		if err != nil {
			return gen.HooksSaveOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		saved, err := svc.Save(rule)
		if err != nil {
			return gen.HooksSaveOutputT{}, hookError(err)
		}
		return contract.Transcode[gen.HooksSaveOutputT](saved)
	})

	contract.CallTyped(r, gen.ProcHooksDelete, func(_ context.Context, _ contract.Caller, in gen.HooksDeleteInputT) (gen.HooksDeleteOutputT, error) {
		if err := svc.Delete(in.Id); err != nil {
			return nil, hookError(err)
		}
		return nil, nil
	})

	contract.CallTyped(r, gen.ProcHooksDispatch, func(ctx context.Context, _ contract.Caller, in gen.HooksDispatchInputT) (gen.HooksDispatchOutputT, error) {
		trace := svc.Dispatch(ctx, hooks.DispatchInput{
			Event:   in.Event,
			Payload: in.Payload,
		})
		out, err := contract.Transcode[gen.HooksDispatchOutputT](trace)
		if err != nil {
			return gen.HooksDispatchOutputT{}, err
		}
		out.Steps = contract.NonNilSlice(out.Steps)
		if out.Payload == nil {
			out.Payload = map[string]string{}
		}
		return out, nil
	})
}
