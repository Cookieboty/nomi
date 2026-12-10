package knowledgehandlers

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots/connectors"
)

func installBlackboardsAndConnectors(r *contract.Router, sv Services) {
	// ---------- blackboards.* ----------
	contract.CallTyped(r, gen.ProcBlackboardsList, callSliceSvc[bots.Service, gen.BlackboardsListInputT, gen.BlackboardsListOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, _ gen.BlackboardsListInputT) ([]bots.Blackboard, error) {
		return s.Blackboards.ListBoards()
	}))

	contract.CallTyped(r, gen.ProcBlackboardsGet, callMappedSvc[bots.Service, gen.BlackboardsGetInputT, gen.BlackboardsGetOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BlackboardsGetInputT) (bots.Blackboard, error) {
		b, err := s.Blackboards.GetBoard(in.Id)
		return b, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBlackboardsCreate, callMappedSvc[bots.Service, gen.BlackboardsCreateInputT, gen.BlackboardsCreateOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BlackboardsCreateInputT) (bots.Blackboard, error) {
		b, err := contract.Transcode[bots.Blackboard](in)
		if err != nil {
			return bots.Blackboard{}, badInput(err)
		}
		saved, err := s.Blackboards.CreateBoard(b)
		return saved, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBlackboardsUpdate, callMappedSvc[bots.Service, gen.BlackboardsUpdateInputT, gen.BlackboardsUpdateOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BlackboardsUpdateInputT) (bots.Blackboard, error) {
		b, err := contract.Transcode[bots.Blackboard](in)
		if err != nil {
			return bots.Blackboard{}, badInput(err)
		}
		saved, err := s.Blackboards.UpdateBoard(b)
		return saved, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBlackboardsDelete, callSvc[bots.Service, gen.BlackboardsDeleteInputT, gen.BlackboardsDeleteOutputT](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BlackboardsDeleteInputT) (bool, error) {
		if err := s.Blackboards.DeleteBoard(in.Id); err != nil {
			return false, mapBotErr(err)
		}
		return true, nil
	}))

	contract.CallTyped(r, gen.ProcBlackboardsListEntries, callSliceSvc[bots.Service, gen.BlackboardsListEntriesInputT, gen.BlackboardsListEntriesOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BlackboardsListEntriesInputT) ([]bots.BlackboardEntry, error) {
		limit := 200
		if in.Limit != nil {
			limit = int(*in.Limit)
		}
		return s.Blackboards.ListEntries(in.BoardId, derefStr(in.Prefix), derefStr(in.Kind), limit)
	}))

	contract.CallTyped(r, gen.ProcBlackboardsPutEntry, callMappedSvc[bots.Service, gen.BlackboardsPutEntryInputT, gen.BlackboardsPutEntryOutputT](sv.Bots, "bots", "", func(_ context.Context, s *bots.Service, in gen.BlackboardsPutEntryInputT) (bots.BlackboardEntry, error) {
		var expVer *int
		if in.ExpectedVersion != nil {
			v := int(*in.ExpectedVersion)
			expVer = &v
		}
		saved, err := s.Blackboards.PutManual(bots.BlackboardEntry{
			BoardID: in.BoardId,
			Key:     in.Key,
			Kind:    derefStr(in.Kind),
			Value:   in.Value,
			Tags:    in.Tags,
		}, expVer, derefStr(in.Reason))
		return saved, mapBotErr(err)
	}))

	contract.CallTyped(r, gen.ProcBlackboardsDeleteEntry, callSvc[bots.Service, gen.BlackboardsDeleteEntryInputT, gen.BlackboardsDeleteEntryOutputT](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BlackboardsDeleteEntryInputT) (bool, error) {
		if err := s.Blackboards.DeleteEntry(in.BoardId, in.Key); err != nil {
			return false, mapBotErr(err)
		}
		return true, nil
	}))

	contract.CallTyped(r, gen.ProcBlackboardsListLeases, callSliceSvc[bots.Service, gen.BlackboardsListLeasesInputT, gen.BlackboardsListLeasesOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BlackboardsListLeasesInputT) ([]bots.BlackboardLease, error) {
		return s.Blackboards.ListLeases(in.BoardId)
	}))

	contract.CallTyped(r, gen.ProcBlackboardsReleaseLease, callSvc[bots.Service, gen.BlackboardsReleaseLeaseInputT, gen.BlackboardsReleaseLeaseOutputT](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BlackboardsReleaseLeaseInputT) (bool, error) {
		if err := s.Blackboards.ReleaseLeaseForce(in.BoardId, in.Key); err != nil {
			return false, mapBotErr(err)
		}
		return true, nil
	}))

	contract.CallTyped(r, gen.ProcBlackboardsListRevisions, callSliceSvc[bots.Service, gen.BlackboardsListRevisionsInputT, gen.BlackboardsListRevisionsOutputItem](sv.Bots, "bots", func(_ context.Context, s *bots.Service, in gen.BlackboardsListRevisionsInputT) ([]bots.BlackboardRevision, error) {
		limit := 100
		if in.Limit != nil {
			limit = int(*in.Limit)
		}
		return s.Blackboards.ListRevisions(in.BoardId, derefStr(in.Key), limit)
	}))

	// ---------- connectors.* ----------
	contract.CallTyped(r, gen.ProcConnectorsList, callSliceSvc[connectors.Manager, gen.ConnectorsListInputT, gen.ConnectorsListOutputItem](sv.BotConnectors, "botConnectors", func(_ context.Context, m *connectors.Manager, _ gen.ConnectorsListInputT) ([]connectors.ConnectorConfig, error) {
		return m.List()
	}))

	contract.CallTyped(r, gen.ProcConnectorsCreate, callMappedSvc[connectors.Manager, gen.ConnectorsCreateInputT, gen.ConnectorsCreateOutputT](sv.BotConnectors, "botConnectors", "", func(_ context.Context, m *connectors.Manager, in gen.ConnectorsCreateInputT) (connectors.ConnectorConfig, error) {
		cin, err := contract.Transcode[connectors.ConnectorCreateInput](in)
		if err != nil {
			return connectors.ConnectorConfig{}, badInput(err)
		}
		cfg, err := m.Create(cin)
		if err != nil {
			return connectors.ConnectorConfig{}, &contract.Error{Code: "CONNECTORS_INVALID", Message: err.Error()}
		}
		return cfg, nil
	}))

	contract.CallTyped(r, gen.ProcConnectorsUpdate, callMappedSvc[connectors.Manager, gen.ConnectorsUpdateInputT, gen.ConnectorsUpdateOutputT](sv.BotConnectors, "botConnectors", "", func(_ context.Context, m *connectors.Manager, in gen.ConnectorsUpdateInputT) (connectors.ConnectorConfig, error) {
		cin, err := contract.Transcode[connectors.ConnectorUpdateInput](in)
		if err != nil {
			return connectors.ConnectorConfig{}, badInput(err)
		}
		cfg, err := m.Update(cin)
		if err != nil {
			return connectors.ConnectorConfig{}, &contract.Error{Code: "CONNECTORS_INVALID", Message: err.Error()}
		}
		return cfg, nil
	}))

	contract.CallTyped(r, gen.ProcConnectorsDelete, callSvc[connectors.Manager, gen.ConnectorsDeleteInputT, gen.ConnectorsDeleteOutputT](sv.BotConnectors, "botConnectors", func(_ context.Context, m *connectors.Manager, in gen.ConnectorsDeleteInputT) (bool, error) {
		if err := m.Delete(in.Id); err != nil {
			return false, &contract.Error{Code: "CONNECTORS_INVALID", Message: err.Error()}
		}
		return true, nil
	}))

	contract.CallTyped(r, gen.ProcConnectorsTest, callMappedSvc[connectors.Manager, gen.ConnectorsTestInputT, gen.ConnectorsTestOutputT](sv.BotConnectors, "botConnectors", "", func(ctx context.Context, m *connectors.Manager, in gen.ConnectorsTestInputT) (connectors.TestResult, error) {
		res, err := m.Test(ctx, in.Id)
		if err != nil {
			return res, &contract.Error{Code: "CONNECTORS_INVALID", Message: err.Error()}
		}
		return res, nil
	}))

	contract.CallTyped(r, gen.ProcConnectorsWebhookStatus, callPureSvc[connectors.Manager, gen.ConnectorsWebhookStatusInputT, gen.ConnectorsWebhookStatusOutputT](sv.BotConnectors, "botConnectors", func(_ context.Context, m *connectors.Manager, _ gen.ConnectorsWebhookStatusInputT) connectors.WebhookRouteStatus {
		return m.WebhookStatus()
	}))

	contract.CallTyped(r, gen.ProcConnectorsSetTunnelBaseUrl, callMappedSvc[connectors.Manager, gen.ConnectorsSetTunnelBaseUrlInputT, gen.ConnectorsSetTunnelBaseUrlOutputT](sv.BotConnectors, "botConnectors", "", func(_ context.Context, m *connectors.Manager, in gen.ConnectorsSetTunnelBaseUrlInputT) (connectors.WebhookRouteStatus, error) {
		st, err := m.SetTunnelBaseURL(in.Url)
		if err != nil {
			return connectors.WebhookRouteStatus{}, &contract.Error{Code: "CONNECTORS_INVALID", Message: err.Error()}
		}
		return st, nil
	}))

	contract.CallTyped(r, gen.ProcConnectorsRotateWebhookSecret, callMappedSvc[connectors.Manager, gen.ConnectorsRotateWebhookSecretInputT, gen.ConnectorsRotateWebhookSecretOutputT](sv.BotConnectors, "botConnectors", "", func(_ context.Context, m *connectors.Manager, in gen.ConnectorsRotateWebhookSecretInputT) (map[string]any, error) {
		out, err := m.RotateWebhookSecret(in.Id)
		if err != nil {
			return nil, &contract.Error{Code: "CONNECTORS_INVALID", Message: err.Error()}
		}
		return out, nil
	}))
}
