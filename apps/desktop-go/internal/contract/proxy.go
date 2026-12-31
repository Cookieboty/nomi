package contract

import (
	"context"
	"sort"
	"strings"
)

const (
	RemotePolicyLocalOnly    = "local-only"
	RemotePolicyHostRoutable = "host-routable"
	RemotePolicyRemoteDenied = "remote-denied"
	LocalHostID              = "local"
)

// RemoteProxy connects Router to an outbound remote peer host multiplexer
// without introducing any dependency from internal/contract on internal/core.
type RemoteProxy interface {
	// ActiveHost returns the currently active remote peer ID and mount epoch.
	// Return ("", 0) or ("local", _) when operating on the local machine.
	ActiveHost() (peerID string, epoch int64)
	// Forward sends a single host-routable contract request to peerID and invokes reply
	// for each resulting ServerFrame (chunk / res / end / err). It blocks until the
	// request finishes or ctx is canceled.
	Forward(ctx context.Context, peerID string, epoch int64, frame ClientFrame, reply func(ServerFrame))
	// OnSubscriptionChanged notifies the proxy when a non-remote chat/settings window
	// subscribes or unsubscribes a routable event.
	OnSubscriptionChanged(event string, active bool)
}

// DeclareRemote records the remote routing policy and required scope for a procedure.
func (r *Router) DeclareRemote(name, policy, scope string) {
	d := r.decl[name]
	d.remotePolicy = policy
	d.remoteScope = scope
	r.decl[name] = d
}

// SetLocalOnlyEventPrefixes configures event prefixes that stay strictly local
// and are never forwarded across machines.
func (r *Router) SetLocalOnlyEventPrefixes(prefixes []string) {
	r.remoteMu.Lock()
	r.localOnlyEventPrefixes = append([]string(nil), prefixes...)
	r.remoteMu.Unlock()
}

// SetRemoteProxy installs (or clears) the HostMux remote proxy backend.
func (r *Router) SetRemoteProxy(p RemoteProxy) {
	r.remoteMu.Lock()
	r.remoteProxy = p
	r.remoteMu.Unlock()
}

func (r *Router) getRemoteProxy() RemoteProxy {
	r.remoteMu.RLock()
	p := r.remoteProxy
	r.remoteMu.RUnlock()
	return p
}

func (r *Router) activeRemoteHostID() string {
	p := r.getRemoteProxy()
	if p == nil {
		return ""
	}
	peerID, _ := p.ActiveHost()
	if peerID == "" || peerID == LocalHostID {
		return ""
	}
	return peerID
}

func (r *Router) isLocalOnlyEvent(event string) bool {
	r.remoteMu.RLock()
	prefixes := r.localOnlyEventPrefixes
	r.remoteMu.RUnlock()
	for _, p := range prefixes {
		if strings.HasPrefix(event, p) {
			return true
		}
	}
	return false
}

func isMuxableSurface(surface string) bool {
	return surface == "chat" || surface == "settings"
}

func (r *Router) notifyRemoteSubChange(event string, added bool) {
	p := r.getRemoteProxy()
	if p == nil {
		return
	}
	r.subMu.RLock()
	bucket := r.subsByEvent[event]
	active := false
	for s := range bucket {
		if !s.caller.Remote && isMuxableSurface(s.caller.Surface) {
			active = true
			break
		}
	}
	r.subMu.RUnlock()
	if added || !active {
		p.OnSubscriptionChanged(event, active)
	}
}

// ActiveRemoteSubscriptions returns the sorted list of routable events currently
// subscribed by local chat/settings windows (used to sync subscriptions on host switch/reconnect).
func (r *Router) ActiveRemoteSubscriptions() []string {
	r.subMu.RLock()
	var out []string
	for ev, bucket := range r.subsByEvent {
		if r.isLocalOnlyEvent(ev) {
			continue
		}
		for s := range bucket {
			if !s.caller.Remote && isMuxableSurface(s.caller.Surface) {
				out = append(out, ev)
				break
			}
		}
	}
	r.subMu.RUnlock()
	sort.Strings(out)
	return out
}

// EmitRemoteEvent delivers an event received from the currently active remote peer
// to subscribed local (non-remote) chat/settings windows. Local-only events are ignored.
func (r *Router) EmitRemoteEvent(peerID string, epoch int64, event string, data any) bool {
	if r.isLocalOnlyEvent(event) {
		return false
	}
	p := r.getRemoteProxy()
	if p == nil {
		return false
	}
	curPeer, curEpoch := p.ActiveHost()
	if curPeer == "" || curPeer == LocalHostID || curPeer != peerID || curEpoch != epoch {
		return false
	}
	r.subMu.RLock()
	bucket := r.subsByEvent[event]
	if len(bucket) == 0 {
		r.subMu.RUnlock()
		return false
	}
	targets := make([]*Session, 0, len(bucket))
	for s := range bucket {
		if !s.caller.Remote && isMuxableSurface(s.caller.Surface) {
			targets = append(targets, s)
		}
	}
	r.subMu.RUnlock()
	if len(targets) == 0 {
		return false
	}
	frame := ServerFrame{T: "event", Event: event, Data: data}
	if len(targets) > 1 {
		if raw, err := EncodeWire(frame); err == nil {
			frame.preEncoded = raw
		}
	}
	for _, s := range targets {
		s.send(frame)
	}
	return true
}

func (s *Session) tryForwardRemote(ctx context.Context, f ClientFrame) bool {
	if s.caller.Remote || !isMuxableSurface(s.caller.Surface) {
		return false
	}
	p := s.r.getRemoteProxy()
	if p == nil {
		return false
	}
	peerID, epoch := p.ActiveHost()
	if peerID == "" || peerID == LocalHostID {
		return false
	}
	d := s.r.decl[f.Name]
	switch d.remotePolicy {
	case RemotePolicyLocalOnly:
		return false
	case RemotePolicyHostRoutable:
		if !s.r.allowed(f.Name, s.caller.Surface) {
			s.send(errFrame(f.ID, &Error{
				Code:    "FORBIDDEN",
				Message: "Surface '" + s.caller.Surface + "' may not call '" + f.Name + "'",
				Data:    map[string]any{"surface": s.caller.Surface},
			}))
			return true
		}
		p.Forward(ctx, peerID, epoch, f, func(resp ServerFrame) {
			curPeer, curEpoch := p.ActiveHost()
			if curPeer != peerID || curEpoch != epoch {
				return // drop stale response from previous host epoch
			}
			s.send(resp)
		})
		return true
	default:
		// remote-denied or undeclared: fail closed without falling back to local execution.
		s.send(errFrame(f.ID, &Error{
			Code:    "FORBIDDEN",
			Message: "Procedure '" + f.Name + "' is not available on remote hosts",
			Data:    map[string]any{"remotePolicy": d.remotePolicy},
		}))
		return true
	}
}
