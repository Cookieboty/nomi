package shellhandlers

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/customagents"
)

func customAgentError(err error) error {
	switch {
	case errors.Is(err, customagents.ErrInvalidAgent), errors.Is(err, customagents.ErrTooManyAgents):
		return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	case errors.Is(err, customagents.ErrNotFound):
		return &contract.Error{Code: "NOT_FOUND", Message: err.Error()}
	case errors.Is(err, customagents.ErrPluginManaged):
		return &contract.Error{Code: "FORBIDDEN", Message: err.Error()}
	default:
		return err
	}
}

func installCustomAgents(r *contract.Router, svc *customagents.Service) {
	contract.CallTyped(r, gen.ProcCustomAgentsList, func(context.Context, contract.Caller, gen.CustomAgentsListInputT) (gen.CustomAgentsListOutputT, error) {
		out, err := contract.Transcode[gen.CustomAgentsListOutputT](svc.List())
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcCustomAgentsTemplates, func(context.Context, contract.Caller, gen.CustomAgentsTemplatesInputT) (gen.CustomAgentsTemplatesOutputT, error) {
		out, err := contract.Transcode[gen.CustomAgentsTemplatesOutputT](svc.Templates())
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcCustomAgentsSave, func(_ context.Context, _ contract.Caller, in gen.CustomAgentsSaveInputT) (gen.CustomAgentsSaveOutputT, error) {
		agent, err := contract.Transcode[customagents.CustomAgent](in)
		if err != nil {
			return gen.CustomAgentsSaveOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		saved, err := svc.Save(agent)
		if err != nil {
			return gen.CustomAgentsSaveOutputT{}, customAgentError(err)
		}
		return contract.Transcode[gen.CustomAgentsSaveOutputT](saved)
	})

	contract.CallTyped(r, gen.ProcCustomAgentsDelete, func(_ context.Context, _ contract.Caller, in gen.CustomAgentsDeleteInputT) (gen.CustomAgentsDeleteOutputT, error) {
		if err := svc.Delete(in.Id); err != nil {
			return nil, customAgentError(err)
		}
		return nil, nil
	})

	contract.CallTyped(r, gen.ProcCustomAgentsRenderPrompt, func(_ context.Context, _ contract.Caller, in gen.CustomAgentsRenderPromptInputT) (gen.CustomAgentsRenderPromptOutputT, error) {
		rendered, err := svc.RenderPrompt(customagents.RenderPromptInput{
			ID:        in.Id,
			Variables: in.Variables,
		})
		if err != nil {
			return gen.CustomAgentsRenderPromptOutputT{}, customAgentError(err)
		}
		return gen.CustomAgentsRenderPromptOutputT{RenderedPrompt: rendered}, nil
	})
}
