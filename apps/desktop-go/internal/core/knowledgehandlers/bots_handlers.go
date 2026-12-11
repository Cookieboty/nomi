package knowledgehandlers

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

func mapBotErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, bots.ErrNotFound):
		return &contract.Error{Code: "BOTS_NOT_FOUND", Message: err.Error()}
	case errors.Is(err, bots.ErrValidation):
		return &contract.Error{Code: "BOTS_INVALID_DAG", Message: err.Error()}
	case errors.Is(err, bots.ErrBudgetExceeded), errors.Is(err, bots.ErrLoopLimitExceeded), errors.Is(err, bots.ErrCircuitOpen):
		return &contract.Error{Code: "BOTS_BUDGET_EXCEEDED", Message: err.Error()}
	case errors.Is(err, bots.ErrVersionConflict):
		return &contract.Error{Code: "BLACKBOARDS_CONFLICT", Message: err.Error()}
	case errors.Is(err, bots.ErrLeaseHeld):
		return &contract.Error{Code: "BLACKBOARDS_LEASE_HELD", Message: err.Error()}
	default:
		return badInput(err)
	}
}

func installBots(r *contract.Router, sv Services) {
	contract.CallTyped(r, gen.ProcBotsList, callSliceSvc[bots.Service, gen.BotsListInputT, gen.BotsListOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, _ gen.BotsListInputT) ([]bots.BotSpec, error) {
		return s.ListBots()
	}))

	contract.CallTyped(r, gen.ProcBotsGet, callMappedSvc[bots.Service, gen.BotsGetInputT, gen.BotsGetOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsGetInputT) (bots.BotSpec, error) {
		b, err := s.GetBot(in.Id)
		return b, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsCreate, callMappedSvc[bots.Service, gen.BotsCreateInputT, gen.BotsCreateOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsCreateInputT) (bots.BotSpec, error) {
		spec, err := contract.Transcode[bots.BotSpec](in)
		if err != nil {
			return bots.BotSpec{}, badInput(err)
		}
		saved, err := s.CreateBot(spec)
		if err != nil {
			return bots.BotSpec{}, mapBotErr(err)
		}
		return saved, nil
	}))

	contract.CallTyped(r, gen.ProcBotsUpdate, callMappedSvc[bots.Service, gen.BotsUpdateInputT, gen.BotsUpdateOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsUpdateInputT) (bots.BotSpec, error) {
		spec, err := contract.Transcode[bots.BotSpec](in)
		if err != nil {
			return bots.BotSpec{}, badInput(err)
		}
		saved, err := s.UpdateBot(spec)
		if err != nil {
			return bots.BotSpec{}, mapBotErr(err)
		}
		return saved, nil
	}))

	contract.CallTyped(r, gen.ProcBotsDelete, callSvc[bots.Service, gen.BotsDeleteInputT, gen.BotsDeleteOutputT](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsDeleteInputT) (bool, error) {
		if err := s.DeleteBot(in.Id); err != nil {
			return false, mapBotErr(err)
		}
		return true, nil
	}))

	contract.CallTyped(r, gen.ProcBotsSetEnabled, callSvc[bots.Service, gen.BotsSetEnabledInputT, gen.BotsSetEnabledOutputT](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsSetEnabledInputT) (bool, error) {
		if err := s.SetEnabled(in.Id, in.Enabled); err != nil {
			return false, mapBotErr(err)
		}
		return true, nil
	}))

	contract.CallTyped(r, gen.ProcBotsValidateDag, callMappedSvc[bots.Service, gen.BotsValidateDagInputT, gen.BotsValidateDagOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsValidateDagInputT) (bots.ValidationResult, error) {
		dag, err := contract.Transcode[bots.PlaybookDAG](in.Playbook)
		if err != nil {
			return bots.ValidationResult{}, badInput(err)
		}
		var budget bots.BudgetPolicy
		if in.Budget != nil {
			budget, err = contract.Transcode[bots.BudgetPolicy](in.Budget)
			if err != nil {
				return bots.ValidationResult{}, badInput(err)
			}
		}
		var caps bots.CapabilityGrant
		if in.Capabilities != nil {
			caps, err = contract.Transcode[bots.CapabilityGrant](in.Capabilities)
			if err != nil {
				return bots.ValidationResult{}, badInput(err)
			}
		}
		return s.ValidateDAG(dag, budget, caps), nil
	}))

	contract.CallTyped(r, gen.ProcBotsGenerateFromPrompt, callMappedSvc[bots.Service, gen.BotsGenerateFromPromptInputT, gen.BotsGenerateFromPromptOutputT](sv.Bots, "bots", "", func(ctx context.Context, _ *bots.Service, in gen.BotsGenerateFromPromptInputT) (map[string]any, error) {
		var comp bots.PromptCompleteFunc
		if sv.Complete != nil {
			comp = func(c context.Context, sys, usr string) (string, error) {
				return sv.Complete(c, []deps.Msg{{Role: "system", Content: sys}, {Role: "user", Content: usr}})
			}
		}
		spec, val, err := bots.CompilePromptToDAG(ctx, in.Prompt, comp)
		if err != nil {
			return nil, err
		}
		return map[string]any{"bot": spec, "validation": val}, nil
	}))

	contract.CallTyped(r, gen.ProcBotsTriggerManual, callMappedSvc[bots.Service, gen.BotsTriggerManualInputT, gen.BotsTriggerManualOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsTriggerManualInputT) (*bots.BotRun, error) {
		r, err := s.TriggerManual(in.BotId, in.Payload)
		return r, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsListRuns, callSliceSvc[bots.Service, gen.BotsListRunsInputT, gen.BotsListRunsOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsListRunsInputT) ([]bots.BotRun, error) {
		limit := 50
		if in.Limit != nil {
			limit = int(*in.Limit)
		}
		return s.ListRuns(derefStr(in.BotId), limit)
	}))

	contract.CallTyped(r, gen.ProcBotsGetRunDetail, callMappedSvc[bots.Service, gen.BotsGetRunDetailInputT, gen.BotsGetRunDetailOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsGetRunDetailInputT) (bots.RunDetail, error) {
		d, err := s.GetRunDetail(in.Id)
		return d, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsCancelRun, callMappedSvc[bots.Service, gen.BotsCancelRunInputT, gen.BotsCancelRunOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsCancelRunInputT) (bots.BotRun, error) {
		run, err := s.CancelRun(in.Id)
		return run, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsReplayFromStep, callMappedSvc[bots.Service, gen.BotsReplayFromStepInputT, gen.BotsReplayFromStepOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsReplayFromStepInputT) (bots.BotRun, error) {
		run, err := s.ReplayFromStepAsync(in.RunId, in.NodeId)
		return run, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsListTemplates, callSlicePureSvc[bots.Service, gen.BotsListTemplatesInputT, gen.BotsListTemplatesOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, _ gen.BotsListTemplatesInputT) []bots.BotTemplate {
		return s.ListTemplates()
	}))

	contract.CallTyped(r, gen.ProcBotsInstantiateTemplate, callSliceSvc[bots.Service, gen.BotsInstantiateTemplateInputT, gen.BotsInstantiateTemplateOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsInstantiateTemplateInputT) ([]bots.BotSpec, error) {
		out, err := s.InstantiateTemplate(in.TemplateId, derefStr(in.NameOverride))
		return out, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsListLedger, callSliceSvc[bots.Service, gen.BotsListLedgerInputT, gen.BotsListLedgerOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsListLedgerInputT) ([]bots.LedgerRecord, error) {
		limit := 200
		if in.Limit != nil {
			limit = int(*in.Limit)
		}
		return s.ListLedger(in.BotId, derefStr(in.Status), derefStr(in.Tag), limit)
	}))

	contract.CallTyped(r, gen.ProcBotsUpsertLedger, callMappedSvc[bots.Service, gen.BotsUpsertLedgerInputT, gen.BotsUpsertLedgerOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsUpsertLedgerInputT) (bots.LedgerRecord, error) {
		rec, err := contract.Transcode[bots.LedgerRecord](in)
		if err != nil {
			return bots.LedgerRecord{}, badInput(err)
		}
		saved, err := s.UpsertLedger(rec)
		return saved, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsDeleteLedger, callSvc[bots.Service, gen.BotsDeleteLedgerInputT, gen.BotsDeleteLedgerOutputT](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsDeleteLedgerInputT) (bool, error) {
		if err := s.DeleteLedger(in.BotId, in.EntityKey); err != nil {
			return false, mapBotErr(err)
		}
		return true, nil
	}))

	contract.CallTyped(r, gen.ProcBotsListInbox, callSliceSvc[bots.Service, gen.BotsListInboxInputT, gen.BotsListInboxOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsListInboxInputT) ([]bots.HITLInboxItem, error) {
		return s.ListInbox(derefStr(in.BotId), derefStr(in.Status))
	}))

	contract.CallTyped(r, gen.ProcBotsResolveInbox, callMappedSvc[bots.Service, gen.BotsResolveInboxInputT, gen.BotsResolveInboxOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsResolveInboxInputT) (bots.BotRun, error) {
		res, err := contract.Transcode[bots.HITLResolution](in.Resolution)
		if err != nil {
			return bots.BotRun{}, badInput(err)
		}
		run, err := s.ResolveInboxAsync(in.Id, res)
		return run, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsListDlq, callSliceSvc[bots.Service, gen.BotsListDlqInputT, gen.BotsListDlqOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsListDlqInputT) ([]bots.DLQEntry, error) {
		return s.ListDLQ(derefStr(in.BotId), derefStr(in.Status))
	}))

	contract.CallTyped(r, gen.ProcBotsReplayDlq, callMappedSvc[bots.Service, gen.BotsReplayDlqInputT, gen.BotsReplayDlqOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BotsReplayDlqInputT) (*bots.BotRun, error) {
		run, err := s.ReplayDLQ(in.Id, in.PayloadOverride)
		return run, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBotsDismissDlq, callSvc[bots.Service, gen.BotsDismissDlqInputT, gen.BotsDismissDlqOutputT](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BotsDismissDlqInputT) (bool, error) {
		if err := s.DismissDLQ(in.Id); err != nil {
			return false, mapBotErr(err)
		}
		return true, nil
	}))
}
