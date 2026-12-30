package shellhandlers

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/remotepeers"
)

// InstallRemotePeers registers all local-only remotePeers.* procedures.
func InstallRemotePeers(r *contract.Router, svc func() *remotepeers.Service) {
	need := func() (*remotepeers.Service, error) {
		if s := svc(); s != nil {
			return s, nil
		}
		return nil, unavailable("remotePeers")
	}
	contract.CallTyped(r, gen.ProcRemotePeersState, func(context.Context, contract.Caller, gen.RemotePeersStateInputT) (gen.RemotePeersStateOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersStateOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersStateOutputT](s.State())
	})
	contract.CallTyped(r, gen.ProcRemotePeersSetActiveHost, func(_ context.Context, _ contract.Caller, in gen.RemotePeersSetActiveHostInputT) (gen.RemotePeersSetActiveHostOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersSetActiveHostOutputT{}, err
		}
		res, err := s.SetActiveHost(in.PeerId)
		if err != nil {
			return gen.RemotePeersSetActiveHostOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersSetActiveHostOutputT](res)
	})
	contract.CallTyped(r, gen.ProcRemotePeersListSshHosts, func(context.Context, contract.Caller, gen.RemotePeersListSshHostsInputT) (gen.RemotePeersListSshHostsOutputT, error) {
		s, err := need()
		if err != nil {
			return nil, err
		}
		return contract.Transcode[gen.RemotePeersListSshHostsOutputT](s.ListSSHHosts())
	})
	contract.CallTyped(r, gen.ProcRemotePeersCreateStaticLink, func(_ context.Context, _ contract.Caller, in gen.RemotePeersCreateStaticLinkInputT) (gen.RemotePeersCreateStaticLinkOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersCreateStaticLinkOutputT{}, err
		}
		name, relayURL, relayAccess := "", "", ""
		if in.Name != nil {
			name = *in.Name
		}
		if in.RelayUrl != nil {
			relayURL = *in.RelayUrl
		}
		if in.RelayAccessSecret != nil {
			relayAccess = *in.RelayAccessSecret
		}
		res, err := s.CreateStaticLink(name, in.Scopes, relayURL, relayAccess)
		if err != nil {
			return gen.RemotePeersCreateStaticLinkOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersCreateStaticLinkOutputT](res)
	})
	contract.CallTyped(r, gen.ProcRemotePeersImportStaticLink, func(_ context.Context, _ contract.Caller, in gen.RemotePeersImportStaticLinkInputT) (gen.RemotePeersImportStaticLinkOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersImportStaticLinkOutputT{}, err
		}
		name := ""
		if in.Name != nil {
			name = *in.Name
		}
		res, err := s.ImportStaticLink(in.Link, name)
		if err != nil {
			return gen.RemotePeersImportStaticLinkOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersImportStaticLinkOutputT](res)
	})
	contract.StreamTyped(r, gen.ProcRemotePeersPairViaSsh, func(ctx context.Context, _ contract.Caller, in gen.RemotePeersPairViaSshInputT, emit func(gen.RemotePeersPairViaSshChunkT) error) (gen.RemotePeersPairViaSshOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersPairViaSshOutputT{}, err
		}
		req := remotepeers.SSHPairInput{Host: in.Host, Scopes: in.Scopes}
		if in.User != nil {
			req.User = *in.User
		}
		if in.Port != nil {
			req.Port = int(*in.Port)
		}
		if in.ConfigAlias != nil {
			req.ConfigAlias = *in.ConfigAlias
		}
		if in.KeyPath != nil {
			req.KeyPath = *in.KeyPath
		}
		if in.Name != nil {
			req.Name = *in.Name
		}
		if in.SyncRelay != nil {
			req.SyncRelay = *in.SyncRelay
		}
		res, err := s.PairViaSSH(ctx, req, func(p remotepeers.PairProgress) {
			if c, cerr := contract.Transcode[gen.RemotePeersPairViaSshChunkT](p); cerr == nil {
				_ = emit(c)
			}
		})
		if err != nil {
			return gen.RemotePeersPairViaSshOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersPairViaSshOutputT](res)
	})
	contract.CallTyped(r, gen.ProcRemotePeersPairViaPayload, func(ctx context.Context, _ contract.Caller, in gen.RemotePeersPairViaPayloadInputT) (gen.RemotePeersPairViaPayloadOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersPairViaPayloadOutputT{}, err
		}
		name := ""
		if in.Name != nil {
			name = *in.Name
		}
		res, err := s.PairViaPayload(ctx, in.Url, name)
		if err != nil {
			return gen.RemotePeersPairViaPayloadOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersPairViaPayloadOutputT](res)
	})
	contract.CallTyped(r, gen.ProcRemotePeersPairViaShortCode, func(ctx context.Context, _ contract.Caller, in gen.RemotePeersPairViaShortCodeInputT) (gen.RemotePeersPairViaShortCodeOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersPairViaShortCodeOutputT{}, err
		}
		name := ""
		if in.Name != nil {
			name = *in.Name
		}
		res, err := s.PairViaShortCode(ctx, in.Code, name)
		if err != nil {
			return gen.RemotePeersPairViaShortCodeOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersPairViaShortCodeOutputT](res)
	})
	contract.CallTyped(r, gen.ProcRemotePeersCancelPairing, func(context.Context, contract.Caller, gen.RemotePeersCancelPairingInputT) (gen.RemotePeersCancelPairingOutputT, error) {
		if s := svc(); s != nil {
			s.CancelPairing()
		}
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcRemotePeersRenamePeer, func(_ context.Context, _ contract.Caller, in gen.RemotePeersRenamePeerInputT) (gen.RemotePeersRenamePeerOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersRenamePeerOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersRenamePeerOutputT](s.RenamePeer(in.Id, in.Name))
	})
	contract.CallTyped(r, gen.ProcRemotePeersRemovePeer, func(_ context.Context, _ contract.Caller, in gen.RemotePeersRemovePeerInputT) (gen.RemotePeersRemovePeerOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersRemovePeerOutputT{}, err
		}
		revoke := in.RevokeRemote != nil && *in.RevokeRemote
		return contract.Transcode[gen.RemotePeersRemovePeerOutputT](s.RemovePeer(in.Id, revoke))
	})
	contract.CallTyped(r, gen.ProcRemotePeersReconnect, func(_ context.Context, _ contract.Caller, in gen.RemotePeersReconnectInputT) (gen.RemotePeersReconnectOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersReconnectOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersReconnectOutputT](s.Reconnect(in.Id))
	})
	contract.CallTyped(r, gen.ProcRemotePeersListRemoteDirs, func(ctx context.Context, _ contract.Caller, in gen.RemotePeersListRemoteDirsInputT) (gen.RemotePeersListRemoteDirsOutputT, error) {
		s, err := need()
		if err != nil {
			return gen.RemotePeersListRemoteDirsOutputT{}, err
		}
		peerID, dirPath := "", ""
		if in.PeerId != nil {
			peerID = *in.PeerId
		}
		if in.Path != nil {
			dirPath = *in.Path
		}
		res, err := s.ListRemoteDirs(ctx, peerID, dirPath)
		if err != nil {
			return gen.RemotePeersListRemoteDirsOutputT{}, err
		}
		return contract.Transcode[gen.RemotePeersListRemoteDirsOutputT](res)
	})
}
