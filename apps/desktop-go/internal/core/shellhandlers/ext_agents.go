package shellhandlers

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
)

func extAgentError(err error) error {
	switch {
	case errors.Is(err, extagents.ErrInvalidDriver),
		errors.Is(err, extagents.ErrTooManyDrivers),
		errors.Is(err, extagents.ErrLoopbackBlocked):
		return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	case errors.Is(err, extagents.ErrNotFound):
		return &contract.Error{Code: "NOT_FOUND", Message: err.Error()}
	case errors.Is(err, extagents.ErrPluginManaged):
		return &contract.Error{Code: "FORBIDDEN", Message: err.Error()}
	default:
		return err
	}
}

func installExtAgents(r *contract.Router, svc *extagents.Service) {
	contract.CallTyped(r, gen.ProcExtAgentsList, func(context.Context, contract.Caller, gen.ExtAgentsListInputT) (gen.ExtAgentsListOutputT, error) {
		out, err := contract.Transcode[gen.ExtAgentsListOutputT](svc.List())
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcExtAgentsSave, func(_ context.Context, _ contract.Caller, in gen.ExtAgentsSaveInputT) (gen.ExtAgentsSaveOutputT, error) {
		driver, err := contract.Transcode[extagents.ExternalAgentDriver](in)
		if err != nil {
			return gen.ExtAgentsSaveOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		saved, err := svc.Save(driver)
		if err != nil {
			return gen.ExtAgentsSaveOutputT{}, extAgentError(err)
		}
		return contract.Transcode[gen.ExtAgentsSaveOutputT](saved)
	})

	contract.CallTyped(r, gen.ProcExtAgentsDelete, func(_ context.Context, _ contract.Caller, in gen.ExtAgentsDeleteInputT) (gen.ExtAgentsDeleteOutputT, error) {
		if err := svc.Delete(in.Id); err != nil {
			return nil, extAgentError(err)
		}
		return nil, nil
	})

	contract.CallTyped(r, gen.ProcExtAgentsProbe, func(ctx context.Context, _ contract.Caller, in gen.ExtAgentsProbeInputT) (gen.ExtAgentsProbeOutputT, error) {
		res := svc.Probe(ctx, in.Id)
		return contract.Transcode[gen.ExtAgentsProbeOutputT](res)
	})
}
